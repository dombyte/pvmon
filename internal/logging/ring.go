package logging

import (
	"bytes"
	"strconv"
	"strings"
	"sync"
)

// RingSize is how many log lines the UI can show.
const RingSize = 5000

// Ring keeps the newest log lines in memory for the UI. It is empty after a restart.
type Ring struct {
	run   string // tells the cursors of one start from those of another
	mu    sync.Mutex
	lines [][]byte
	next  int // the oldest line once the ring is full
	count int // lines written since the start
}

// Write keeps a copy of one line: zerolog writes one event per call and reuses its buffer.
func (r *Ring) Write(p []byte) (int, error) {
	line := bytes.Clone(bytes.TrimSuffix(p, []byte("\n")))
	r.mu.Lock()
	defer r.mu.Unlock()
	r.count++
	if len(r.lines) < RingSize {
		r.lines = append(r.lines, line)
		return len(p), nil
	}
	r.lines[r.next] = line
	r.next = (r.next + 1) % RingSize
	return len(p), nil
}

// Since returns the lines written after cursor, oldest first, and the cursor for the next
// call. follows is false when cursor cannot be continued (empty, another start, lines
// already dropped): the lines are then all that is kept. The caller must not change them.
func (r *Ring) Since(cursor string) (lines [][]byte, next string, follows bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	all := make([][]byte, 0, len(r.lines))
	all = append(append(all, r.lines[r.next:]...), r.lines[:r.next]...)
	next = r.run + ":" + strconv.Itoa(r.count)
	run, seq, _ := strings.Cut(cursor, ":")
	seen, err := strconv.Atoi(seq)
	if err != nil || run != r.run || seen < 0 || seen > r.count || r.count-seen > len(all) {
		return all, next, false
	}
	return all[len(all)-(r.count-seen):], next, true
}
