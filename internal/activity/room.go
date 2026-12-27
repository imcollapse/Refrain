// Package activity runs a shared timeline. Each listener decodes their own audio.
package activity

import (
	"errors"
	"time"
)

type command struct {
	Op       string `json:"op"`
	ID       int    `json:"id"`
	Sequence uint64 `json:"sequence"`
	Position int64  `json:"position"`
}

type room struct {
	Queue     []int  `json:"queue"`    // The first entry is playing.
	Sequence  uint64 `json:"sequence"` // Distinguishes consecutive plays of the same file.
	Paused    bool   `json:"paused"`
	Position  int64  `json:"position"`
	updated   time.Time
	listeners map[chan struct{}]struct{}
	seek      uint64
}

func (r *room) skip() {
	r.Queue = r.Queue[1:]
	r.Position = 0
	r.Paused = false
	r.Sequence++
}

// Carry any elapsed time across track boundaries, even with all tabs asleep.
func (r *room) advance(now time.Time, tracks []track) {
	if len(r.Queue) > 0 && !r.Paused {
		// Keep the fraction so frequent polls cannot slow down the clock.
		elapsed := now.Sub(r.updated)
		r.Position += elapsed.Milliseconds()
		now = now.Add(-(elapsed % time.Millisecond))
		for len(r.Queue) > 0 {
			length := tracks[r.Queue[0]].Duration
			if r.Position < length {
				break
			}
			remaining := r.Position - length
			r.skip()
			if len(r.Queue) > 0 {
				r.Position = remaining
			}
		}
	}
	r.updated = now
}

func (r *room) apply(c command, tracks []track) error {
	if c.Op == "add" {
		if c.ID < 0 || c.ID >= len(tracks) || tracks[c.ID].Missing {
			return errors.New("Track unavailable.")
		}
		if len(r.Queue) >= 100 {
			return errors.New("The queue is full.")
		}
		if len(r.Queue) == 0 {
			r.Sequence++
		}
		r.Queue = append(r.Queue, c.ID)
		return nil
	}
	if len(r.Queue) == 0 || c.Sequence != r.Sequence {
		return errors.New("The song changed. Try again.")
	}
	switch c.Op {
	case "pause":
		r.Paused = true
	case "play":
		r.Paused = false
	case "skip":
		r.skip()
	case "seek":
		if c.Position < 0 || c.Position >= tracks[r.Queue[0]].Duration {
			return errors.New("Outside this track.")
		}
		r.Position = c.Position
		r.seek++
	default:
		return errors.New("Unknown control.")
	}
	return nil
}
