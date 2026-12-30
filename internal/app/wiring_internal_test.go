package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/database"
)

// Regression: config.yaml is read again for every change, and a new storage.path in it
// made the backups copy another database than the open one.
func TestBackupsKeepTheOpenDatabase(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newUIEnv(t)
	other := filepath.Join(e.dir, "other")
	require.NoError(t, os.WriteFile(filepath.Join(e.dir, "config.yaml"),
		[]byte(uiYAML+"storage: { path: "+filepath.Join(other, "pvmon.db")+" }\n"), 0o600))
	_, err := e.rt.PutSettings(ctx, "cli", map[string]any{"site.name": "X"})
	require.NoError(t, err)
	require.NoError(t, e.rt.backupNow(ctx))
	list, err := database.List(filepath.Join(e.dir, "backups"))
	require.NoError(t, err)
	assert.Len(t, list, 1)
	assert.NoDirExists(t, other)
}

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
