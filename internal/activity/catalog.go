package activity

import (
	"regexp"
	"slices"
	"strings"

	"github.com/imcollapse/Refrain/internal/source"
)

var isrcPattern = regexp.MustCompile(`^[A-Z]{2}[A-Z0-9]{3}[0-9]{7}$`)

func code(raw string) string {
	id := source.NormalizeISRC(raw)
	if !isrcPattern.MatchString(id) {
		return ""
	}
	return id
}

func fold(raw string) string {
	return strings.ToLower(strings.Join(strings.Fields(raw), " "))
}

func nameKey(title, artist string) string {
	if fold(title) == "" || fold(artist) == "" || fold(artist) == "unknown artist" {
		return ""
	}
	return "name:" + fold(title) + "\x00" + fold(artist)
}

type catalogIndex map[string][]int

func (idx catalogIndex) add(id int, t track) {
	keys := []string{nameKey(t.Title, t.Artist), code(t.isrc)}
	for _, link := range t.Links {
		keys = append(keys, "url:"+link)
	}
	for _, k := range keys {
		if k != "" && !slices.Contains(idx[k], id) {
			idx[k] = append(idx[k], id)
		}
	}
}

// Require a unique match. Preserve version labels and never override a
// conflicting ISRC, even when an export has the same artist and title.
func (idx catalogIndex) match(rows []track, r recording) int {
	keys := []string{code(r.isrc)}
	if r.link != "" {
		keys = append(keys, "url:"+r.link)
	}
	keys = append(keys, nameKey(r.title, r.artist))
	for _, key := range keys {
		ids := idx[key]
		if len(ids) == 0 {
			continue
		}
		best := -1
		for _, id := range ids {
			t := rows[id]
			if code(r.isrc) != "" && t.isrc != "" && code(r.isrc) != t.isrc {
				continue
			}
			if t.Duration > 0 && r.ms > 0 && (t.Duration-r.ms > 1500 || r.ms-t.Duration > 1500) {
				continue
			}
			if strings.HasPrefix(key, "name:") && t.Album != "" && r.album != "" && fold(r.album) != fold(t.Album) {
				continue
			}
			if best != -1 {
				return -1
			}
			best = id
		}
		return best
	}
	return -1
}

func appendNew(items []string, s string) []string {
	if s != "" && !slices.Contains(items, s) {
		return append(items, s)
	}
	return items
}

func (s *Server) catalog(dir string) error {
	var imports []recording
	if dir != "" {
		var err error
		imports, err = readExports(dir)
		if err != nil {
			return err
		}
	}
	idx := catalogIndex{}
	var rows []track
	// Local files come first. Only use separate encodings as backups when
	// the same recording ID and duration agree. Keep byte ranges independent.
	for _, t := range s.tracks {
		if t.Source == "Local" && t.Artist == "Unknown artist" {
			if artist, title, ok := strings.Cut(t.Title, " - "); ok && nameKey(title, artist) != "" {
				t.Artist, t.Title = strings.TrimSpace(artist), strings.TrimSpace(title)
			}
		}
		t.isrc = code(t.isrc)
		if t.isrc != "" {
			id := idx.match(rows, recording{isrc: t.isrc, ms: t.Duration})
			if id >= 0 {
				base := &rows[id]
				base.backups = append(base.backups, t)
				base.Copies = append(base.Copies, t.Source)
				for _, link := range t.Links {
					base.Links = appendNew(base.Links, link)
				}
				idx.add(id, *base)
				continue
			}
		}
		idx.add(len(rows), t)
		rows = append(rows, t)
	}
	// Prefer Apple and Spotify titles, even when other exports sort first.
	priority := func(provider string) int {
		switch provider {
		case "Apple Music":
			return 0
		case "Spotify":
			return 1
		}
		return 2
	}
	slices.SortStableFunc(imports, func(a, b recording) int {
		return priority(a.provider) - priority(b.provider)
	})
	missing := catalogIndex{}
	for _, r := range imports {
		if strings.TrimSpace(r.title) == "" || strings.TrimSpace(r.artist) == "" {
			continue
		}
		id := idx.match(rows, r)
		if id < 0 {
			id = missing.match(rows, r)
			if id < 0 {
				id = len(rows)
				rows = append(rows, track{Missing: true, Title: r.title, Artist: r.artist, Album: r.album, isrc: code(r.isrc), Duration: max(0, r.ms)})
			}
		}
		t := &rows[id]
		if len(t.Metadata) == 0 {
			t.Title = r.title
			t.Artist = r.artist
			if r.album != "" {
				t.Album = r.album
			}
		}
		if t.Album == "" {
			t.Album = r.album
		}
		if t.isrc == "" {
			t.isrc = code(r.isrc)
		}
		t.Metadata = appendNew(t.Metadata, r.provider)
		t.Links = appendNew(t.Links, r.link)
		if t.Missing {
			missing.add(id, *t)
		} else {
			idx.add(id, *t)
		}
	}
	s.tracks = rows
	return nil
}
