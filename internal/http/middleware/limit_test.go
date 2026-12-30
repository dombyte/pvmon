package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/auth"
)

func TestLimiter(t *testing.T) {
	t.Parallel()
	l := NewLimiter(10*time.Millisecond, zerolog.Nop())
	entered, release := make(chan struct{}), make(chan struct{})
	h := l.Wrap(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		entered <- struct{}{}
		<-release
	}))
	serve := func(ctx context.Context, ip string) int {
		ctx = auth.WithClient(ctx, auth.Client{IP: ip})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequestWithContext(ctx, http.MethodGet, "/", nil))
		return w.Code
	}
	done := make(chan int, heavySlots)
	start := func(ip string) {
		go func() { done <- serve(context.Background(), ip) }()
		<-entered
	}
	for range heavyClientSlots {
		start("a")
	}
	assert.Equal(t, http.StatusTooManyRequests, serve(context.Background(), "a"), "client limit")
	for range heavySlots - heavyClientSlots {
		start("b")
	}
	assert.Equal(t, http.StatusTooManyRequests, serve(context.Background(), "c"), "total limit")
	close(release)
	for range heavySlots {
		require.Equal(t, http.StatusOK, <-done)
	}
	assert.Empty(t, l.clients, "no entry stays behind")
}
