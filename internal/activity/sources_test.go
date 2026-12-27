package activity

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func TestRemoteSources(t *testing.T) {
	origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "" || r.Header.Get("X-Discord-Proxy-Payload") != "" {
			t.Error("forwarded listener credentials")
		}
		q := r.URL.Query()
		if strings.HasPrefix(r.URL.Path, "/rest/") && q.Get("apiKey") != "private-key" {
			t.Error("library authentication missing")
		}
		switch r.URL.Path {
		case "/rest/getPlaylist.view":
			if q.Get("id") != "shared" {
				t.Error("wrong playlist")
			}
			fmt.Fprint(w, `{"subsonic-response":{"status":"ok","playlist":{"entry":[{"id":"4","title":"Song","artist":"User","duration":10.5,"suffix":"mp3"},{"id":"5","duration":9,"suffix":"flac"}]}}}`)
			return
		case "/rest/stream.view":
			if q.Get("format") != "raw" || q.Get("id") != "4" {
				t.Error("wrong stream")
			}
		case "/test.mp3":
		case "/failure":
			http.Error(w, "private-key", 403)
			return
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
		}
		w.Header().Set("Set-Cookie", "private-key")
		w.Header().Set("Content-Type", "audio/mpeg")
		http.ServeContent(w, r, "audio.mp3", time.Time{}, strings.NewReader("abcdefg"))
	}))
	defer origin.Close()
	manifest := filepath.Join(t.TempDir(), "tracks.json")
	data := fmt.Sprintf(`[{"url":"%s/test.mp3?token=private-key","durationMs":12000,"title":"Test"},{"url":"%s/failure","durationMs":100,"title":"Broken"}]`, origin.URL, origin.URL)
	if err := os.WriteFile(manifest, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := newServer(Sources{Manifest: manifest, LibraryURL: origin.URL, APIKey: "private-key", Playlist: "shared"}, Auth{Local: true}, origin.Client())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if len(s.tracks) != 3 || s.tracks[2].Duration != 10500 {
		t.Fatal("wrong playlist duration or filtering")
	}
	handler := s.Handler(fstest.MapFS{})
	get := func(path, value string, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest("GET", "http://localhost:3333/api/"+path, nil)
		req.Header.Set("Cookie", "listener")
		req.Header.Set("X-Discord-Proxy-Payload", "listener")
		req.Header.Set("Range", value)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("got %d, wanted %d", w.Code, status)
		}
		if strings.Contains(w.Body.String(), "private-key") || strings.Contains(w.Body.String(), origin.URL) || w.Header().Get("Set-Cookie") != "" {
			t.Fatal("upstream details leaked")
		}
		return w
	}
	get("tracks", "", 200)
	for _, path := range []string{"audio/0", "audio/2"} {
		w := get(path, "bytes=1-2", 206)
		if w.Body.String() != "bc" || w.Header().Get("Content-Range") != "bytes 1-2/7" {
			t.Fatal("broken range")
		}
		get(path, "bytes=0-2,4-6", 416)
	}
	get("audio/1", "", 502)
}

func TestRejectInvalidSources(t *testing.T) {
	for _, raw := range []string{"file:///song.mp3", "http://example.org", "https://user:pwd@host/a", "/test"} {
		if https(raw) {
			t.Errorf("accepted %s", raw)
		}
	}
	if _, err := NewWithSources(Sources{LibraryURL: "https://example.org"}, Auth{}); err == nil {
		t.Fatal("accepted missing API key")
	}
}
