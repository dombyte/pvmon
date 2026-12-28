package handler

import (
	"encoding/json"
	"net/http"

	"github.com/rs/zerolog"
)

// LogSource is what the log handler needs: the kept lines, one JSON object each.
type LogSource interface {
	Lines() [][]byte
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

// logsBody wraps the log lines, oldest first.
type logsBody struct {
	Entries []json.RawMessage `json:"entries"`
}

// ServeHTTP writes the lines this instance logged since its start, newest ones kept.
func (h *Logs) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	lines := h.src.Lines()
	body := logsBody{Entries: make([]json.RawMessage, 0, len(lines))}
	for _, l := range lines {
		// One broken line must not spoil the answer.
		if json.Valid(l) {
			body.Entries = append(body.Entries, l)
		}
	}
	writeJSON(w, http.StatusOK, body, h.log)
}
