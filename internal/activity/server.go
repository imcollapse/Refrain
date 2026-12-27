package activity

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/imcollapse/Refrain/internal/source"
	"github.com/imcollapse/Refrain/internal/source/files"
)

type track struct {
	Title    string `json:"title"`
	Artist   string `json:"artist"`
	Duration int64  `json:"duration"`
	file     source.Track
}

type Server struct {
	local  *files.Local
	tracks []track
	auth   Auth
	mu     sync.Mutex
	rooms  map[string]*room
	swept  time.Time
}

func New(dir string, auth Auth) (*Server, error) {
	if dir == "" {
		return nil, errors.New("set REFRAIN_ACTIVITY_DIR to a dedicated folder of shareable MP3 files")
	}
	local, err := files.NewLocal(dir, slog.Default())
	if err != nil {
		return nil, err
	}
	s := &Server{local: local, auth: auth, rooms: make(map[string]*room)}
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path != dir && strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || !strings.EqualFold(filepath.Ext(path), ".mp3") {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		t, err := local.Track(context.Background(), filepath.ToSlash(rel))
		if err != nil || t.DurationMs <= 0 {
			slog.Warn("skipping unreadable track", "path", rel)
			return nil
		}
		s.tracks = append(s.tracks, track{t.Title, t.Author, t.DurationMs, t})
		return nil
	})
	if err == nil && len(s.tracks) == 0 {
		err = errors.New("no playable MP3 files in REFRAIN_ACTIVITY_DIR")
	}
	if err != nil {
		local.Close()
		return nil, err
	}
	return s, nil
}

func (s *Server) Close() error { return s.local.Close() }

func send(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func (s *Server) Handler(web fs.FS) http.Handler {
	mux := http.NewServeMux()
	for _, name := range []string{"index.html", "app.js", "style.css"} {
		route := "/" + name
		if name == "index.html" {
			route = "/{$}"
		}
		mux.HandleFunc("GET "+route, func(w http.ResponseWriter, r *http.Request) {
			http.ServeFileFS(w, r, web, name)
		})
	}
	mux.HandleFunc("GET /config", func(w http.ResponseWriter, r *http.Request) {
		send(w, map[string]any{"appId": s.auth.AppID, "local": s.auth.Local})
	})
	api := http.NewServeMux()
	api.HandleFunc("GET /api/tracks", func(w http.ResponseWriter, r *http.Request) { send(w, s.tracks) })
	api.HandleFunc("GET /api/audio/{id}", s.audio)
	api.HandleFunc("GET /api/room/{instance}", s.state)
	api.HandleFunc("POST /api/room/{instance}", s.state)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		channel := s.auth.channel(r)
		if channel == "" {
			http.Error(w, "Open this Activity in a Discord channel. Check Proxy Authentication if this persists.", 401)
			return
		}
		r.SetPathValue("channel", channel)
		api.ServeHTTP(w, r)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if s.auth.Local && r.Host != "127.0.0.1:3333" && r.Host != "localhost:3333" {
			http.Error(w, "Local preview only", 403)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func (s *Server) audio(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || id < 0 || id >= len(s.tracks) {
		http.NotFound(w, r)
		return
	}
	stream, err := s.local.Open(r.Context(), s.tracks[id].file)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer stream.Body.Close()
	f, ok := stream.Body.(*os.File)
	if !ok {
		http.Error(w, "Cannot seek this track", 500)
		return
	}
	w.Header().Set("Content-Type", "audio/mpeg")
	http.ServeContent(w, r, "track.mp3", time.Time{}, f)
}

var instanceID = regexp.MustCompile(`^[a-zA-Z0-9_.:-]{1,200}$`)

func (s *Server) state(w http.ResponseWriter, r *http.Request) {
	instance := r.PathValue("instance")
	if !instanceID.MatchString(instance) {
		http.Error(w, "Invalid instance", 400)
		return
	}
	key := r.PathValue("channel") + "/" + instance
	var c command
	if r.Method == http.MethodPost {
		b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1024))
		if err != nil || r.Header.Get("Content-Type") != "application/json" || json.Unmarshal(b, &c) != nil || c.Op == "" {
			http.Error(w, "Invalid control", 400)
			return
		}
	}
	s.mu.Lock()
	now := time.Now()
	if now.Sub(s.swept) > time.Minute {
		for k, room := range s.rooms {
			if now.Sub(room.updated) > 30*time.Minute {
				delete(s.rooms, k)
			}
		}
		s.swept = now
	}
	current := s.rooms[key]
	if current == nil {
		if len(s.rooms) >= 4096 {
			s.mu.Unlock()
			http.Error(w, "Too many rooms", 503)
			return
		}
		current = &room{Queue: []int{}}
		s.rooms[key] = current
	}
	current.advance(now, s.tracks)
	if c.Op != "" {
		if err := current.apply(c, s.tracks); err != nil {
			s.mu.Unlock()
			http.Error(w, err.Error(), 409)
			return
		}
	}
	snapshot := *current
	snapshot.Queue = slices.Clone(current.Queue)
	s.mu.Unlock()
	send(w, snapshot)
}
