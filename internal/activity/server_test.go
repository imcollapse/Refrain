package activity

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func TestActivity(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	frame := make([]byte, 417)
	copy(frame, []byte{0xff, 0xfb, 0x90, 0x64})
	if err := os.WriteFile(filepath.Join(dir, "sample.mp3"), bytes.Repeat(frame, 100), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := New(dir, Auth{AppID: "123", Key: pub})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	handler := s.Handler(fstest.MapFS{})
	now := time.Now().Unix()
	makeRequest := func(path, body string, id identity) *http.Request {
		method := "GET"
		if body != "" {
			method = "POST"
		}
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		b, _ := json.Marshal(id)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Discord-Proxy-Payload", base64.StdEncoding.EncodeToString(b))
		r.Header.Set("X-Signature-Ed25519", base64.StdEncoding.EncodeToString(ed25519.Sign(priv, b)))
		r.Header.Set("X-Signature-Timestamp", strconv.FormatInt(id.Created, 10))
		return r
	}
	check := func(r *http.Request, status int) string {
		t.Helper()
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s: got %d, want %d", r.URL, w.Code, status)
		}
		return w.Body.String()
	}
	a := identity{"123", "1", "45", now, now + 3600}
	b := a
	b.Channel = "46"
	for _, path := range []string{"/api/tracks", "/api/audio/0", "/api/room/i-1", "/api/room/i-1/live"} {
		check(httptest.NewRequest("GET", path, nil), 401)
		for _, bad := range []identity{{"123", "1", "45", now - 100, now - 10}, {"321", "1", "45", now, now + 3600}, {"123", "1", "", now, now + 3600}} {
			check(makeRequest(path, "", bad), 401)
		}
		r := makeRequest(path, "", a)
		r.Header.Set("X-Signature-Ed25519", "invalid")
		check(r, 401)
	}
	catalog := check(makeRequest("/api/tracks", "", a), 200)
	if strings.Contains(catalog, dir) || strings.Contains(catalog, "file:") || !strings.Contains(catalog, "sample") {
		t.Fatal(catalog)
	}
	r := makeRequest("/api/audio/0", "", a)
	r.Header.Set("Range", "bytes=1-3")
	if got := check(r, 206); got != string(frame[1:4]) {
		t.Fatal("incorrect media range")
	}
	check(makeRequest("/api/audio/42", "", a), 404)
	server := httptest.NewServer(handler)
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	headers := makeRequest("/api/room/i-1/live", "", a).Header
	headers.Set("Origin", "https://123.discordsays.com")
	socket, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+"/api/room/i-1/live", &websocket.DialOptions{HTTPHeader: headers})
	if err != nil {
		t.Fatal(err)
	}
	defer socket.CloseNow()
	var first, after snapshot
	if err := wsjson.Read(ctx, socket, &first); err != nil || first.Listeners != 1 {
		t.Fatal("missing initial state", err)
	}
	const path = "/api/room/i-1"
	check(makeRequest(path, `{"op":"add","id":3}`, a), 409)
	check(makeRequest(path, `{"op":"add","id":0}`, a), 200)
	if err := wsjson.Read(ctx, socket, &after); err != nil || after.Revision <= first.Revision || len(after.Queue) != 1 {
		t.Fatal("missing queue push", err)
	}
	if !strings.Contains(check(makeRequest(path, "", a), 200), `"queue":[0]`) {
		t.Fatal("missing song")
	}
	if !strings.Contains(check(makeRequest(path, "", b), 200), `"queue":[]`) || !strings.Contains(check(makeRequest("/api/room/i-2", "", a), 200), `"queue":[]`) {
		t.Fatal("room leaked")
	}
}

func TestTimeline(t *testing.T) {
	tracks := []track{{Duration: 3000}}
	now := time.Now()
	r := room{updated: now}
	for range 3 {
		if err := r.apply(command{Op: "add"}, tracks); err != nil {
			t.Fatal(err)
		}
	}
	r.advance(now.Add(6500*time.Millisecond), tracks)
	if len(r.Queue) != 1 || r.Position != 500 || r.Sequence != 3 {
		t.Fatal(r)
	}
	if r.apply(command{Op: "skip", Sequence: 1}, tracks) == nil {
		t.Fatal("stale skip")
	}
	if err := r.apply(command{Op: "pause", Sequence: 3}, tracks); err != nil {
		t.Fatal(err)
	}
	r.advance(now.Add(time.Minute), tracks)
	if r.Position != 500 {
		t.Fatal(r)
	}
	if err := r.apply(command{Op: "play", Sequence: 3}, tracks); err != nil {
		t.Fatal(err)
	}
	r.advance(now.Add(2*time.Minute), tracks)
	if len(r.Queue) != 0 || r.Position != 0 {
		t.Fatal(r)
	}
}
