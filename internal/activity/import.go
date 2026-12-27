package activity

import (
	"bytes"
	"encoding/binary"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"
)

// Only read recording metadata. Exported paths, account details and private
// playlist descriptions never belong in the Activity catalog.
type recording struct {
	title, artist, album, isrc, link, provider string
	ms                                         int64
}

var spotifyID = regexp.MustCompile(`^(?:spotify:track:|https://open\.spotify\.com/track/)([a-zA-Z0-9]{22})(?:[?#].*)?$`)

func spotifyURL(uri string) string {
	if m := spotifyID.FindStringSubmatch(uri); m != nil {
		return "https://open.spotify.com/track/" + m[1]
	}
	return ""
}

func spotifyExport(data []byte) ([]recording, error) {
	var archive struct {
		Playlists []struct {
			Items []struct {
				Track *struct {
					TrackName, ArtistName, AlbumName, TrackURI, ISRC string
					DurationMs                                       int64
				}
			}
		}
	}
	if json.Unmarshal(data, &archive) != nil || archive.Playlists == nil {
		return nil, errors.New("expected Spotify Playlist*.json")
	}
	var out []recording
	for _, p := range archive.Playlists {
		for _, item := range p.Items {
			if t := item.Track; t != nil {
				out = append(out, recording{t.TrackName, t.ArtistName, t.AlbumName, t.ISRC, spotifyURL(t.TrackURI), "Spotify", t.DurationMs})
			}
		}
	}
	return out, nil
}

// Apple's plist uses alternating <key> and value nodes inside dictionaries.
// Read the Tracks dictionary only, skipping embedded artwork and all other keys.
func plistDict(d *xml.Decoder, visit func(string, xml.StartElement) error) error {
	var key string
	for {
		tok, err := d.Token()
		if err != nil {
			return err
		}
		switch e := tok.(type) {
		case xml.EndElement:
			return nil
		case xml.StartElement:
			if e.Name.Local == "key" {
				if err := d.DecodeElement(&key, &e); err != nil {
					return err
				}
				continue
			}
			if err := visit(key, e); err != nil {
				return err
			}
			key = ""
		}
	}
}

func appleExport(data []byte) ([]recording, error) {
	d := xml.NewDecoder(bytes.NewReader(data))
	var out []recording
	found := false
	for {
		tok, err := d.Token()
		if err != nil {
			return nil, errors.New("expected Apple Music XML playlist")
		}
		start, ok := tok.(xml.StartElement)
		if !ok || start.Name.Local != "dict" {
			continue
		}
		err = plistDict(d, func(key string, node xml.StartElement) error {
			if key != "Tracks" || node.Name.Local != "dict" {
				return d.Skip()
			}
			found = true
			return plistDict(d, func(_ string, item xml.StartElement) error {
				if item.Name.Local != "dict" {
					return d.Skip()
				}
				row := recording{provider: "Apple Music"}
				err := plistDict(d, func(k string, value xml.StartElement) error {
					switch k {
					case "Name":
						return d.DecodeElement(&row.title, &value)
					case "Artist":
						return d.DecodeElement(&row.artist, &value)
					case "Album":
						return d.DecodeElement(&row.album, &value)
					case "Total Time":
						return d.DecodeElement(&row.ms, &value)
					case "ISRC":
						return d.DecodeElement(&row.isrc, &value)
					case "Store ID", "Apple Music Track ID":
						var id string
						if err := d.DecodeElement(&id, &value); err != nil {
							return err
						}
						if n, err := strconv.ParseUint(id, 10, 64); err == nil && n > 0 {
							row.link = "https://music.apple.com/us/song/" + id
						}
						return nil
					}
					return d.Skip()
				})
				if err == nil {
					out = append(out, row)
				}
				return err
			})
		})
		if err != nil {
			return nil, err
		}
		if !found {
			return nil, errors.New("missing Tracks dictionary")
		}
		return out, nil
	}
}

// Apple Music text exports use tab-separated columns, sometimes UTF-16LE.
func tableExport(data []byte, ext string) ([]recording, error) {
	if bytes.HasPrefix(data, []byte{0xff, 0xfe}) {
		var units []uint16
		for i := 2; i+1 < len(data); i += 2 {
			units = append(units, binary.LittleEndian.Uint16(data[i:]))
		}
		data = []byte(string(utf16.Decode(units)))
	}
	input := strings.TrimPrefix(string(data), "\ufeff")
	if !strings.Contains(input, "\n") {
		input = strings.ReplaceAll(input, "\r", "\n")
	}
	r := csv.NewReader(strings.NewReader(input))
	if ext != ".csv" {
		r.Comma = '\t'
	}
	header, err := r.Read()
	if err != nil {
		return nil, err
	}
	fields := map[string]int{}
	for i, name := range header {
		fields[strings.ToLower(strings.TrimSpace(name))] = i
	}
	var out []recording
	for {
		row, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		get := func(keys ...string) string {
			for _, k := range keys {
				if i, ok := fields[k]; ok {
					return strings.TrimSpace(row[i])
				}
			}
			return ""
		}
		title := get("title", "name", "track name")
		artist := get("artist", "artist name", "artist name(s)")
		if title == "" || artist == "" {
			continue
		}
		provider := get("provider")
		link := get("url", "track url", "track uri")
		if u := spotifyURL(link); u != "" {
			link = u
			provider = "Spotify"
		}
		if link != "" && !https(link) {
			return nil, errors.New("invalid public track link")
		}
		if provider == "" {
			if ext == ".csv" {
				provider = "CSV"
			} else {
				provider = "Apple Music"
			}
		}
		ms, _ := strconv.ParseInt(get("durationms", "duration (ms)", "duration_ms"), 10, 64)
		if ms == 0 {
			sec, _ := strconv.ParseInt(get("time"), 10, 64)
			ms = sec * 1000
		}
		out = append(out, recording{title, artist, get("album", "album name"), get("isrc"), link, provider, ms})
	}
	if len(out) == 0 {
		return nil, errors.New("expected title and artist columns")
	}
	return out, nil
}

func readExports(dir string) ([]recording, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var all []recording
	for _, entry := range entries {
		if !entry.Type().IsRegular() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		ext := strings.ToLower(filepath.Ext(entry.Name()))
		switch ext {
		case ".xml", ".json", ".csv", ".tsv", ".txt":
		default:
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		var rows []recording
		switch ext {
		case ".json":
			rows, err = spotifyExport(data)
		case ".xml":
			rows, err = appleExport(data)
		default:
			rows, err = tableExport(data, ext)
		}
		if err != nil {
			return nil, fmt.Errorf("metadata %s: %w", entry.Name(), err)
		}
		all = append(all, rows...)
	}
	if len(all) == 0 {
		return nil, errors.New("no playlist metadata found in REFRAIN_METADATA_DIR")
	}
	return all, nil
}
