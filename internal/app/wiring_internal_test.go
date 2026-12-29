package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A client that uses all of its slots waits on every route with large answers.
func TestLargeAnswersAreLimited(t *testing.T) {
	t.Parallel()
	r := newUIEnv(t).rt
	routes := r.routes(r.current())
	const more = 20 // above the slots of one client
	entered, release := make(chan struct{}, more), make(chan struct{})
	t.Cleanup(func() { close(release) })
	block := r.heavy.Wrap(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		entered <- struct{}{}
		<-release
	}))
	for range more {
		go block.ServeHTTP(httptest.NewRecorder(),
			httptest.NewRequest(http.MethodGet, "/", nil))
	}
	<-entered
	status := func(path string) int {
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		w := httptest.NewRecorder()
		routes.ServeHTTP(w, httptest.NewRequestWithContext(ctx, http.MethodGet, path, nil))
		return w.Code
	}
	require.Eventually(t, func() bool {
		return status("/api/v1/energy") == http.StatusTooManyRequests
	}, 5*time.Second, time.Millisecond)
	assert.Equal(t, http.StatusTooManyRequests, status("/api/v1/gauge"))
	assert.Equal(t, http.StatusTooManyRequests, status("/api/v1/report"))
	assert.Equal(t, http.StatusOK, status("/api/v1/version"))
}
