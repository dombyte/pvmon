package handler

import (
	"encoding/json"
	"net/http"

	"github.com/rs/zerolog"
)

// LogSource is what the log handler needs: the kept lines after a cursor, one JSON object
// each, the next cursor, and whether the lines continue at the given one.
type LogSource interface {
	Since(cursor string) (lines [][]byte, next string, follows bool)
}

// Logs serves GET /api/v1/logs.
type Logs struct {
	src LogSource
	log zerolog.Logger
}

// NewLogs builds the handler.
func NewLogs(src LogSource, log zerolog.Logger) *Logs {
	return &Logs{src: src, log: log}
}

// logsBody wraps the log lines, oldest first. Reset tells the reader to drop what it has.
type logsBody struct {
	Entries []json.RawMessage `json:"entries"`
	Cursor  string            `json:"cursor"`
	Reset   bool              `json:"reset"`
}

// ServeHTTP writes the lines this instance logged since its start, newest ones kept, or
// with ?after=<cursor> those since an earlier answer.
func (h *Logs) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	lines, next, follows := h.src.Since(r.URL.Query().Get("after"))
	body := logsBody{
		Entries: make([]json.RawMessage, 0, len(lines)), Cursor: next, Reset: !follows,
	}
	for _, l := range lines {
		// One broken line must not spoil the answer.
		if json.Valid(l) {
			body.Entries = append(body.Entries, l)
		}
	}
	writeJSON(w, http.StatusOK, body, h.log)
}
