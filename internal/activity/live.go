package activity

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

// A slow listener only needs the latest timeline. Never block the room on a write.
func (r *room) wake() {
	for ch := range r.listeners {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

type snapshot struct {
	Epoch      string `json:"epoch"`
	Queue      []int  `json:"queue"`
	Sequence   uint64 `json:"sequence"`
	Paused     bool   `json:"paused"`
	Position   int64  `json:"position"`
	Listeners  int    `json:"listeners"`
	ServerTime int64  `json:"serverTime"`
	Revision   uint64 `json:"revision"`
	Seek       uint64 `json:"seek"`
}

// All snapshots (HTTP and WebSocket) share the same ordering.
func (s *Server) snapshot(r *room) snapshot {
	s.revision++
	return snapshot{s.epoch, slices.Clone(r.Queue), r.Sequence, r.Paused, r.Position, len(r.listeners), r.updated.UnixMilli(), s.revision, r.seek}
}

func (s *Server) live(w http.ResponseWriter, req *http.Request) {
	instance := req.PathValue("instance")
	if !instanceID.MatchString(instance) {
		http.Error(w, "Invalid instance", 400)
		return
	}
	key := req.PathValue("channel") + "/" + instance
	opts := &websocket.AcceptOptions{}
	ctx := req.Context()
	if !s.auth.Local {
		opts.OriginPatterns = []string{s.auth.AppID + ".discordsays.com"}
		exp, _ := strconv.ParseInt(req.PathValue("expires"), 10, 64)
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, time.Unix(exp, 0))
		defer cancel()
	}
	conn, err := websocket.Accept(w, req, opts)
	if err != nil {
		return
	}
	defer conn.CloseNow()
	ctx = conn.CloseRead(ctx)
	changed := make(chan struct{}, 1)
	s.mu.Lock()
	r := s.getRoom(key, time.Now())
	if r == nil || len(r.listeners) >= 256 {
		s.mu.Unlock()
		conn.Close(websocket.StatusTryAgainLater, "Room capacity reached")
		return
	}
	if r.listeners == nil {
		r.listeners = make(map[chan struct{}]struct{})
	}
	r.listeners[changed] = struct{}{}
	r.wake()
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(r.listeners, changed)
		r.wake()
		s.mu.Unlock()
	}()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-changed:
		case <-timer.C:
		}
		s.mu.Lock()
		r.advance(time.Now(), s.tracks)
		state := s.snapshot(r)
		s.mu.Unlock()
		// Wake at the track boundary even when nobody sends a command.
		delay := 5 * time.Second
		if !state.Paused && len(state.Queue) > 0 {
			delay = min(delay, time.Duration(s.tracks[state.Queue[0]].Duration-state.Position)*time.Millisecond)
		}
		timer.Reset(delay)
		writeCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		err = wsjson.Write(writeCtx, conn, state)
		cancel()
		if err != nil {
			return
		}
	}
}
