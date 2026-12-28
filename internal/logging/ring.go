package logging

import (
	"bytes"
	"sync"
)

// RingSize is how many log lines the UI can show.
const RingSize = 5000

// Ring keeps the newest log lines in memory for the UI. It is empty after a restart.
type Ring struct {
	mu    sync.Mutex
	lines [][]byte
	next  int // the oldest line once the ring is full
}

// Write keeps a copy of one line: zerolog writes one event per call and reuses its buffer.
func (r *Ring) Write(p []byte) (int, error) {
	line := bytes.Clone(bytes.TrimSuffix(p, []byte("\n")))
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.lines) < RingSize {
		r.lines = append(r.lines, line)
		return len(p), nil
	}
	r.lines[r.next] = line
	r.next = (r.next + 1) % RingSize
	return len(p), nil
}

// Lines returns the kept lines, oldest first. The caller must not change them.
func (r *Ring) Lines() [][]byte {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([][]byte, 0, len(r.lines))
	out = append(out, r.lines[r.next:]...)
	return append(out, r.lines[:r.next]...)
}
