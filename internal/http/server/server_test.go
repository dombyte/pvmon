package server

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/http/router"
)

func TestServeAndShutdown(t *testing.T) {
	t.Parallel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	s := New(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}), time.Second)
	done := make(chan error, 1)
	go func() { done <- s.Serve(ln) }()
	resp, err := http.Get("http://" + ln.Addr().String()) //nolint:noctx // test
	require.NoError(t, err)
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	assert.Equal(t, "ok", string(body))
	require.NoError(t, s.Shutdown(context.Background()))
	require.NoError(t, <-done)
	require.NoError(t, s.Serve(ln), "a shut down server returns nil")
	require.Error(t, New(http.NotFoundHandler(), time.Second).Serve(ln), "closed listener")
}

func TestShutdownDeadline(t *testing.T) {
	t.Parallel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	started := make(chan struct{})
	release := make(chan struct{})
	s := New(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		close(started)
		<-release
	}), time.Minute)
	go func() { _ = s.Serve(ln) }()
	go func() {
		resp, err := http.Get("http://" + ln.Addr().String()) //nolint:noctx // test
		if err == nil {
			_ = resp.Body.Close()
		}
	}()
	<-started
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	require.Error(t, s.Shutdown(ctx), "a running request outlives the deadline")
	close(release)
}

func TestRequestDeadline(t *testing.T) {
	t.Parallel()
	bounded := false
	h := deadline(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, bounded = r.Context().Deadline()
	}), time.Second)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	h.ServeHTTP(httptest.NewRecorder(), req)
	assert.True(t, bounded)
	req.Header.Set("Upgrade", "websocket")
	h.ServeHTTP(httptest.NewRecorder(), req)
	assert.True(t, bounded, "a header alone does not lift the timeout")
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/ws", nil))
	assert.False(t, bounded)
}

// The long route has no request timeout, and its context still ends when the client that
// sent a JSON body leaves.
func TestLongRouteEndsWithTheClient(t *testing.T) {
	t.Parallel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	started := make(chan bool, 1)
	ended := make(chan error, 1)
	s := New(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, limited := r.Context().Deadline()
		started <- limited
		<-r.Context().Done()
		ended <- r.Context().Err()
	}), time.Minute)
	go func() { _ = s.Serve(ln) }()
	t.Cleanup(func() { _ = s.Shutdown(context.Background()) })
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		"http://"+ln.Addr().String()+longRoute, strings.NewReader(`{"password":"pw"}`))
	require.NoError(t, err)
	go func() {
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			_ = resp.Body.Close()
		}
	}()
	assert.False(t, <-started, "no deadline")
	cancel()
	select {
	case err := <-ended:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(5 * time.Second):
		t.Fatal("the context did not end")
	}
}

// A renamed route would get the request timeout back without any other test failing.
func TestLongRouteExists(t *testing.T) {
	t.Parallel()
	assert.Contains(t, router.Patterns(), "POST "+longRoute)
}
