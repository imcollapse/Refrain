package activity

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMetadataAndBackups(t *testing.T) {
	dir := t.TempDir()
	write := func(name, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("Apple.xml", `<?xml version="1.0"?><plist><dict>
 <key>Tracks</key><dict><key>1</key><dict>
 <key>Artist</key><string>Artist</string><key>Name</key><string>One &amp; Two</string>
 <key>Total Time</key><integer>12001</integer><key>ISRC</key><string>US-AAA-26-00001</string>
 <key>Location</key><string>file:///private-data</string></dict></dict>
 <key>Playlists</key><array><dict><key>Name</key><string>private-data</string></dict></array></dict></plist>`)
	write("Playlist1.json", `{"playlists":[{"name":"private-data","items":[{"track":{"trackName":"One & Two","artistName":"artist","albumName":"Example","trackUri":"spotify:track:1234567890123456789012"}},{"episode":{}},{"track":{"trackName":"Missing","artistName":"Studio"}}]}]}`)
	write("links.csv", "Provider,Title,Artist,URL,ISRC\nDeezer,One & Two,Artist,https://www.deezer.com/track/99,USAAA2600001\n")
	s := Server{tracks: []track{
		{Title: "First", Source: "Local", isrc: "usaaa2600001", Duration: 12000},
		{Title: "Backup", Source: "HTTPS", isrc: "USAAA2600001", Duration: 12050, upstream: "https://example.org/private-data"},
	}}
	if err := s.catalog(dir); err != nil {
		t.Fatal(err)
	}
	if len(s.tracks) != 2 {
		t.Fatalf("expected one recording and one unavailable item, got %d", len(s.tracks))
	}
	got := s.tracks[0]
	if got.Title != "One & Two" || got.Album != "Example" || got.Source != "Local" || len(got.backups) != 1 || len(got.Links) != 2 || len(got.Metadata) != 3 || got.Duration != 12000 {
		t.Fatalf("wrong recording: %+v", got)
	}
	b, _ := json.Marshal(s.tracks)
	if strings.Contains(string(b), "private-data") {
		t.Fatal("private information in catalog")
	}
	var r room
	if !s.tracks[1].Missing || r.apply(command{Op: "add", ID: 1}, s.tracks) == nil {
		t.Fatal("unplayable track queued")
	}
}

func TestAvoidWrongVersions(t *testing.T) {
	rows := []track{
		{Title: "A", Artist: "B", Duration: 60000, isrc: "INAAA2600001"},
		{Title: "A", Artist: "B", Duration: 61000, isrc: "INAAA2600002"},
		{Title: "A (Live)", Artist: "B", Duration: 62000},
	}
	idx := catalogIndex{}
	for id, row := range rows {
		idx.add(id, row)
	}
	for _, r := range []recording{
		{title: "A", artist: "B"},
		{title: "A", artist: "B", isrc: "INAAA2600003"},
		{title: "A", artist: "B", ms: 120000, isrc: "INAAA2600001"},
		{title: "A (Remix)", artist: "B"},
	} {
		if idx.match(rows, r) != -1 {
			t.Fatalf("incorrectly matched %+v", r)
		}
	}
	if idx.match(rows, recording{title: "a (LIVE)", artist: "b"}) != 2 {
		t.Fatal("missed unique version")
	}
}

func TestAppleText(t *testing.T) {
	rows, err := tableExport([]byte("Name\tArtist\tAlbum\tTime\rTest\tExample\tMy Album\t60\r"), ".txt")
	if err != nil || len(rows) != 1 || rows[0].ms != 60000 || rows[0].provider != "Apple Music" {
		t.Fatal(rows, err)
	}
}

func TestFilenameAndSpotifyTitle(t *testing.T) {
	dir := t.TempDir()
	data := []byte("Title,Artist,Provider\nExample,Studio,CSV\nEXAMPLE,Studio,Spotify\n")
	if err := os.WriteFile(filepath.Join(dir, "music.csv"), data, 0600); err != nil {
		t.Fatal(err)
	}
	s := Server{tracks: []track{{Source: "Local", Artist: "Unknown artist", Title: "Studio - Example", Duration: 18000}}}
	if err := s.catalog(dir); err != nil {
		t.Fatal(err)
	}
	if len(s.tracks) != 1 || s.tracks[0].Title != "EXAMPLE" {
		t.Fatal(s.tracks)
	}
}
