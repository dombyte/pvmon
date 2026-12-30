package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/collector"
	cmocks "github.com/dombyte/pvmon/internal/collector/mocks"
	"github.com/dombyte/pvmon/internal/configstore"
	"github.com/dombyte/pvmon/internal/database"
	"github.com/dombyte/pvmon/internal/profile"
	"github.com/dombyte/pvmon/internal/site"
	"github.com/dombyte/pvmon/internal/util"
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

// Regression: the probe reads through the running connection, so changed serial settings
// were tested with the old ones.
func TestProbeRefusesChangedSerialSettings(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r := newUIEnv(t).rt
	bus := func(speed int) configstore.Change {
		return configstore.Change{
			Kind: configstore.KindConnection, ID: "rs485",
			Body: map[string]any{"address": "rtu:///dev/ttyUSB0", "speed": speed},
		}
	}
	_, err := r.PutObjects(ctx, "cli", nil, []configstore.Change{bus(9600), {
		Kind: configstore.KindDevice, ID: "sdm",
		Body: map[string]any{"connection": "rs485", "profile": "eastron/sdm630"},
	}})
	require.NoError(t, err)
	r.buses.set("rtu:///dev/ttyUSB0", noTransport{}) // as the running collector does
	probes := 0
	src := cmocks.NewMockSource(t)
	src.EXPECT().Fetch(mock.Anything).Return(profile.Sample{}, errBoom).Maybe()
	r.o.Probe = func(*site.Site, *site.Device, collector.Transport, util.Clock, zerolog.Logger,
	) (collector.Source, func(), error) {
		probes++
		return src, func() {}, nil
	}
	res, err := r.Probe(ctx, "cli", []configstore.Change{bus(19200)}, "sdm")
	require.NoError(t, err)
	assert.Contains(t, res.Error, "only be tested after saving")
	assert.Zero(t, probes)
	_, err = r.Probe(ctx, "cli", []configstore.Change{bus(9600)}, "sdm")
	require.NoError(t, err)
	assert.Equal(t, 1, probes, "unchanged settings are read")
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

// Relative profile paths: of config.yaml beside it, of the UI in the data directory.
func TestLocalProfileDirectories(t *testing.T) {
	t.Parallel()
	e := newUIEnv(t)
	data := filepath.Join(e.dir, "data")
	require.NoError(t, os.Mkdir(data, 0o700))
	src, err := os.ReadFile("../../profiles/shelly/pro-3em.yaml")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(e.dir, "file.yaml"), src, 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(data, "ui.yaml"), src, 0o600))
	yml := "storage: { path: " + filepath.Join(data, "pvmon.db") + " }\n" +
		"devices: { a: { address: \"http://10.0.0.1\", profile: file.yaml } }\n" +
		"meters: { grid: { device: a, source: total } }\n"
	l := e.rt.current()
	require.NoError(t, os.WriteFile(l.src.File, []byte(yml), 0o600))
	l, err = LoadConfig(l.src, l.builtin)
	require.NoError(t, err)
	l, err = l.WithDB(map[string]any{
		"devices.b.address": "http://10.0.0.2", "devices.b.profile": "ui.yaml",
	}, 1)
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(e.dir, "file.yaml"), l.Site.Devices["a"].Profile.Path)
	assert.Equal(t, filepath.Join(data, "ui.yaml"), l.Site.Devices["b"].Profile.Path)
}
