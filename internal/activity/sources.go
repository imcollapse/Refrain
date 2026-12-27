package activity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Sources are configured by the server owner. Room commands only accept catalog IDs.
type Sources struct {
	Dir, Manifest, MetadataDir   string
	LibraryURL, APIKey, Playlist string
}

func NewWithSources(cfg Sources, auth Auth) (*Server, error) {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.ResponseHeaderTimeout = 10 * time.Second
	tr.DisableCompression = true
	client := &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return newServer(cfg, auth, client)
}

func newServer(cfg Sources, auth Auth, client *http.Client) (*Server, error) {
	s := &Server{auth: auth, rooms: make(map[string]*room), client: client, epoch: strconv.FormatInt(time.Now().UnixNano(), 36)}
	var err error
	if cfg.Dir != "" {
		err = s.addLocal(cfg.Dir)
	}
	if err == nil && cfg.Manifest != "" {
		err = s.addManifest(cfg.Manifest)
	}
	if err == nil && (cfg.LibraryURL != "" || cfg.APIKey != "" || cfg.Playlist != "") {
		err = s.addPlaylist(cfg)
		if err != nil && len(s.tracks) > 0 {
			slog.Warn("starting with other sources", "reason", err)
			err = nil
		}
	}
	if err == nil && len(s.tracks) == 0 {
		err = errors.New("no playable tracks, configure REFRAIN_ACTIVITY_DIR, REFRAIN_ACTIVITY_MANIFEST or an OpenSubsonic playlist")
	}
	if err == nil {
		err = s.catalog(cfg.MetadataDir)
	}
	if err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

const maxDuration = 24 * 60 * 60 * 1000

func https(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.Fragment == ""
}

func (s *Server) addManifest(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var rows []struct {
		Title, Artist, URL, ISRC, Album string
		DurationMs                      int64
		Links                           []string
	}
	if json.Unmarshal(data, &rows) != nil {
		return errors.New("invalid Activity manifest JSON")
	}
	for i, row := range rows {
		if !https(row.URL) || strings.TrimSpace(row.Title) == "" || row.DurationMs <= 0 || row.DurationMs > maxDuration {
			return fmt.Errorf("invalid Activity manifest entry %d, check title, HTTPS URL and durationMs", i+1)
		}
		for _, link := range row.Links {
			if !https(link) {
				return fmt.Errorf("invalid share link in entry %d", i+1)
			}
		}
		s.tracks = append(s.tracks, track{Title: row.Title, Artist: row.Artist, Duration: row.DurationMs, Source: "HTTPS", isrc: row.ISRC, Album: row.Album, upstream: row.URL, Links: row.Links})
	}
	return nil
}

func (s *Server) addPlaylist(cfg Sources) error {
	if !https(cfg.LibraryURL) || strings.Contains(cfg.LibraryURL, "?") || cfg.APIKey == "" || cfg.Playlist == "" {
		return errors.New("OpenSubsonic needs an HTTPS server URL, API key and playlist ID")
	}
	endpoint := func(method, id string) string {
		args := url.Values{"v": {"1.16.1"}, "c": {"refrain"}, "f": {"json"}, "apiKey": {cfg.APIKey}, "id": {id}}
		if method == "stream" {
			args.Set("format", "raw")
		}
		return strings.TrimRight(cfg.LibraryURL, "/") + "/rest/" + method + ".view?" + args.Encode()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", endpoint("getPlaylist", cfg.Playlist), nil)
	if err != nil {
		return errors.New("invalid OpenSubsonic endpoint")
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return errors.New("could not reach OpenSubsonic")
	}
	defer resp.Body.Close()
	var result struct {
		Response struct {
			Status   string
			Playlist struct {
				Entry []struct {
					ID, Title, Artist, Suffix, Album string
					ISRC                             []string
					Duration                         float64
				}
			}
		} `json:"subsonic-response"`
	}
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&result) != nil || result.Response.Status != "ok" {
		return errors.New("could not read OpenSubsonic playlist, check API key and playlist access")
	}
	count := len(s.tracks)
	for _, entry := range result.Response.Playlist.Entry {
		ms := int64(entry.Duration * 1000)
		if !strings.EqualFold(entry.Suffix, "mp3") || entry.ID == "" || ms <= 0 || ms > maxDuration {
			continue
		}
		var code string
		if len(entry.ISRC) > 0 {
			code = entry.ISRC[0]
		}
		s.tracks = append(s.tracks, track{isrc: code, Album: entry.Album, Title: entry.Title, Artist: entry.Artist, Duration: ms, Source: "OpenSubsonic", upstream: endpoint("stream", entry.ID)})
	}
	if len(s.tracks) == count {
		return errors.New("no playable MP3s in OpenSubsonic playlist")
	}
	return nil
}

var byteRange = regexp.MustCompile(`^bytes=([0-9]{1,19}-[0-9]{0,19}|-[0-9]{1,19})$`)

// Never forward Discord credentials to an origin, or upstream cookies, error
// bodies, location headers and signed URLs to the listener.
func (s *Server) stream(w http.ResponseWriter, r *http.Request, target string) {
	fail := func() { http.Error(w, "Audio source unavailable", http.StatusBadGateway) }
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, target, nil)
	if err != nil {
		fail()
		return
	}
	if value := r.Header.Get("Range"); value != "" {
		if !byteRange.MatchString(value) {
			http.Error(w, "Expected a single byte range", 416)
			return
		}
		req.Header.Set("Range", value)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		fail()
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode == 416 {
		w.WriteHeader(416)
		return
	}
	ct, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if (ct != "audio/mpeg" && ct != "audio/mp3" && ct != "application/octet-stream") ||
		(resp.StatusCode != 200 && resp.StatusCode != 206) || resp.Header.Get("Content-Encoding") != "" {
		fail()
		return
	}
	w.Header().Set("Content-Type", "audio/mpeg")
	for _, key := range []string{"Content-Length", "Content-Range", "Accept-Ranges"} {
		if value := resp.Header.Get(key); value != "" {
			w.Header().Set(key, value)
		}
	}
	w.WriteHeader(resp.StatusCode)
	if r.Method != http.MethodHead {
		io.Copy(w, resp.Body)
	}
}
