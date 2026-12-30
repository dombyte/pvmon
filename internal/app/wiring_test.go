package app_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/ws"
)

// The middleware works on its own; this is the chain that Serve builds from it.
func TestMiddlewareIsWired(t *testing.T) {
	t.Parallel()
	h := newServe(t, fakeSources(t))
	h.opts.Loaded = loadServeConfig(t, "PVMON_APP__TRUSTED_PROXIES=127.0.0.1")
	stop := runServe(t, h)
	defer stop()
	c := newAPIClient(t, h.ln)
	c.setup(h.out)

	login := func(origin string) *http.Response {
		req, err := http.NewRequestWithContext(context.Background(), http.MethodPost,
			c.base+"/api/v1/auth/login", strings.NewReader(`{"name":"admin","password":"x"}`))
		require.NoError(t, err)
		req.Header.Set("Origin", origin)
		req.Header.Set("X-Forwarded-For", "203.0.113.7")
		resp, err := c.http.Do(req)
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())
		return resp
	}
	resp := login("http://evil.example")
	assert.Equal(t, http.StatusForbidden, resp.StatusCode, "CSRF")
	assert.NotEmpty(t, resp.Header.Get("Content-Security-Policy"))
	assert.Equal(t, http.StatusUnauthorized, login(c.base).StatusCode)
	_, body := c.do(http.MethodGet, "/api/v1/audit?from=2020-01-01&to=2099-01-01", "")
	assert.Contains(t, body, `"ip":"203.0.113.7"`, "the client behind the trusted proxy")
}

// The hub counts connections per client, not per proxy.
func TestWebSocketLimitPerClientAddress(t *testing.T) {
	t.Parallel()
	h := newServe(t, fakeSources(t))
	h.opts.Loaded = loadServeConfig(t, "PVMON_APP__TRUSTED_PROXIES=127.0.0.1")
	stop := runServe(t, h)
	defer stop()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	// connect returns the error of the first answer: the hub has then decided.
	connect := func(ip string) error {
		conn, _, err := websocket.Dial(ctx, "ws://"+h.ln.Addr().String()+"/ws",
			&websocket.DialOptions{HTTPHeader: http.Header{"X-Forwarded-For": {ip}}})
		require.NoError(t, err)
		t.Cleanup(func() { _ = conn.CloseNow() }) // the server may have closed it
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"ping"}`))
		_, _, err = conn.Read(ctx)
		return err
	}
	require.Eventually(t, func() bool { // the server accepts before the hub runs
		conn, _, err := websocket.Dial(ctx, "ws://"+h.ln.Addr().String()+"/ws", nil)
		if err != nil {
			return false
		}
		return conn.CloseNow() == nil
	}, 10*time.Second, 10*time.Millisecond)
	for range ws.MaxPerAddress {
		require.NoError(t, connect("203.0.113.1"))
	}
	assert.Equal(t, websocket.StatusTryAgainLater,
		websocket.CloseStatus(connect("203.0.113.1")))
	assert.NoError(t, connect("203.0.113.2"), "another client still has a place")
}
