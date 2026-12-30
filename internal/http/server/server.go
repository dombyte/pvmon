// Package server runs the HTTP server lifecycle.
package server

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"
)

// Server wraps http.Server with bounded timeouts.
type Server struct {
	srv *http.Server
}

// Timeouts of the server.
const (
	readHeaderTimeout = 10 * time.Second
	idleTimeout       = 2 * time.Minute
)

// New builds a server; requestTimeout is app.request_timeout.
func New(h http.Handler, requestTimeout time.Duration) *Server {
	return &Server{srv: &http.Server{
		Handler: deadline(h, requestTimeout), ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:  requestTimeout,
		WriteTimeout: requestTimeout, IdleTimeout: idleTimeout,
	}}
}

// longRoute takes longer than app.request_timeout on a large database. Its handler sets
// its own limit and still sees the client leave.
const longRoute = "/api/v1/backup"

// reportRoute reads years of data, which takes long on a small board: it gets reportFactor
// times app.request_timeout (spec 9.1).
const (
	reportRoute  = "/api/v1/report"
	reportFactor = 4
)

// deadline ends the context of a request with app.request_timeout: the write timeout only
// closes the connection, the queries would run on. The WebSocket handler detaches its own
// context, so /ws stays open.
func deadline(h http.Handler, d time.Duration) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// By path: any client can send an Upgrade header.
		if r.URL.Path != "/ws" && r.URL.Path != longRoute {
			ctx, cancel := context.WithTimeout(r.Context(), limit(w, r.URL.Path, d))
			defer cancel()
			r = r.WithContext(ctx)
		}
		h.ServeHTTP(w, r)
	})
}

// limit is the time of a request on path; a longer one than d moves the write timeout too.
func limit(w http.ResponseWriter, path string, d time.Duration) time.Duration {
	if path != reportRoute {
		return d
	}
	d *= reportFactor
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Now().Add(d)) //nolint:errcheck // unsupported writer: unchanged
	return d
}

// Serve accepts connections on ln until Shutdown; it returns nil after a shutdown.
func (s *Server) Serve(ln net.Listener) error {
	if err := s.srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("server: %w", err)
	}
	return nil
}

// Shutdown stops accepting and waits for running requests until ctx ends.
func (s *Server) Shutdown(ctx context.Context) error {
	if err := s.srv.Shutdown(ctx); err != nil {
		return fmt.Errorf("server: shutdown: %w", err)
	}
	return nil
}
