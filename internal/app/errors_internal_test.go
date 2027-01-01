package app

import (
	"bytes"
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/collector"
	cmocks "github.com/dombyte/pvmon/internal/collector/mocks"
	"github.com/dombyte/pvmon/internal/config"
	"github.com/dombyte/pvmon/internal/configstore"
	csmocks "github.com/dombyte/pvmon/internal/configstore/mocks"
	"github.com/dombyte/pvmon/internal/database"
	"github.com/dombyte/pvmon/internal/health"
	"github.com/dombyte/pvmon/internal/http/server"
	"github.com/dombyte/pvmon/internal/maintenance"
	"github.com/dombyte/pvmon/internal/profile"
	"github.com/dombyte/pvmon/internal/site"
	"github.com/dombyte/pvmon/internal/storage"
	"github.com/dombyte/pvmon/internal/util"
	"github.com/dombyte/pvmon/internal/util/clocktest"
	"github.com/dombyte/pvmon/profiles"
)

const uiYAML = `
connections:
  lan: { address: "tcp://10.0.0.20:502" }
devices:
  meter: { address: "http://10.0.0.31", profile: shelly/pro-3em }
meters:
  grid: { device: meter, source: total }
`

var errBoom = errors.New("boom")

type uiEnv struct {
	rt   *runtime
	dir  string
	logs *bytes.Buffer
	stop func() error // closes the database
}

// newUIEnv is a runtime over a real database; nothing is started.
func newUIEnv(t *testing.T) *uiEnv {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	yml := uiYAML + "storage: { path: " + filepath.Join(dir, "pvmon.db") + " }\n"
	file := filepath.Join(dir, "config.yaml")
	require.NoError(t, os.WriteFile(file, []byte(yml), 0o600))
	l, err := LoadConfig(config.Source{File: file}, profiles.FS())
	require.NoError(t, err)
	db, err := database.Open(ctx, l.Result.Config.Storage.Path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, database.Migrate(ctx, db, nil, time.Unix(0, 0)))
	st, err := storage.New(db, time.UTC)
	require.NoError(t, err)
	logs := &bytes.Buffer{}
	log := zerolog.New(logs)
	clock := clocktest.New(time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC))
	o := withDefaults(ServeOptions{Loaded: l, Clock: clock, Location: time.UTC})
	cs, snap, loaded, err := openConfig(ctx, o, st, log)
	require.NoError(t, err)
	o.Loaded = loaded
	sup, err := health.NewSupervisor(clock, sweepInterval, func(error) {}, log)
	require.NoError(t, err)
	d := newLiveDeps(o, st)
	rt := newRuntime(runtimeDeps{o: o, sup: sup, d: d, cs: cs, snap: snap}, log)
	return &uiEnv{rt: rt, dir: dir, logs: logs, stop: db.Close}
}

func httpDevice(addr, pw string) map[string]any {
	return map[string]any{
		"address": addr, "profile": "shelly/pro-3em",
		"auth": map[string]any{"user": "u", "password": pw},
	}
}

func TestConfigServiceRefusals(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r := newUIEnv(t).rt
	var ve *configstore.ValidationError
	_, err := r.Object(ctx, "nope", "x")
	require.ErrorIs(t, err, configstore.ErrUnknownKind)
	_, _, err = r.PutObject(ctx, "cli", "nope", "x", nil)
	require.ErrorIs(t, err, configstore.ErrUnknownKind)
	_, _, err = r.PutObject(ctx, "cli", configstore.KindDevice, "Bad ID", nil)
	require.ErrorAs(t, err, &ve)
	assert.Equal(t, "devices.Bad ID", ve.Problems[0].Path)
	_, err = r.DeleteObject(ctx, "cli", configstore.KindDevice, "ghost")
	require.ErrorIs(t, err, configstore.ErrNotFound)
	_, err = r.PutSettings(ctx, "cli", map[string]any{"storage.path": "/tmp/x"})
	require.ErrorIs(t, err, configstore.ErrLocked, "set in the file")
	_, err = r.PutObjects(ctx, "cli", nil, []configstore.Change{{
		Kind: configstore.KindDevice, ID: "two",
		Body: httpDevice("http://10.0.0.32", "${env:HOME}"),
	}})
	require.ErrorAs(t, err, &ve)
	_, err = r.Probe(ctx, "cli", []configstore.Change{{Kind: "nope", ID: "x"}}, "meter")
	require.ErrorIs(t, err, configstore.ErrUnknownKind)
}

// config.yaml is read again for every change: a file broken since the start refuses it.
func TestChangeWithABrokenFile(t *testing.T) {
	t.Parallel()
	e := newUIEnv(t)
	require.NoError(t, os.WriteFile(filepath.Join(e.dir, "config.yaml"), []byte("a: ["), 0o600))
	_, err := e.rt.PutSettings(context.Background(), "cli", map[string]any{"site.name": "X"})
	require.ErrorContains(t, err, "config: load")
	assert.Zero(t, e.rt.snap.Rev)
}

// A device of config.yaml on a UI connection: its password does not follow a new address.
func TestMovedSecretOfALockedDevice(t *testing.T) {
	t.Parallel()
	prev := &site.Site{Devices: map[string]*site.Device{"d": {Connection: "http://a"}}}
	next := &Loaded{
		Result: &config.Result{FileKeys: []string{"devices.d.profile"}},
		Site: &site.Site{Devices: map[string]*site.Device{
			"d": {Connection: "http://b", Password: "pw"},
		}},
	}
	probs := movedSecrets(prev, next, nil)
	require.Len(t, probs, 1)
	assert.Contains(t, probs[0].Message, "set the address there too")
}

// Regression: a change that is stored but cannot be read back was not applied, and every
// later save was a conflict.
func TestCommitAppliesWithoutReadBack(t *testing.T) {
	t.Parallel()
	r := newUIEnv(t).rt
	store := csmocks.NewMockStore(t)
	store.EXPECT().ApplyConfig(mock.Anything, mock.Anything).Return(1, nil)
	store.EXPECT().ConfigState(mock.Anything).Return(storage.ConfigState{}, errBoom)
	cs, err := configstore.New(
		configstore.Settings{SettingKeys: config.UISettingKeys()},
		configstore.Deps{Store: store, Sealer: &configstore.Cipher{}, Clock: r.o.Clock})
	require.NoError(t, err)
	r.cs = cs
	ov, err := r.PutSettings(context.Background(), "cli", map[string]any{"site.name": "X"})
	require.NoError(t, err)
	assert.Equal(t, int64(1), ov.Rev)
	assert.Equal(t, int64(1), r.snap.Rev)
	assert.Equal(t, "X", r.current().Site.Name)
}

// The backup job reads the settings at every run, so nothing is rebuilt for them.
func TestStorageSettingApplies(t *testing.T) {
	t.Parallel()
	r := newUIEnv(t).rt
	_, err := r.PutSettings(context.Background(), "cli",
		map[string]any{"storage.max_backups": 9})
	require.NoError(t, err)
	assert.NotContains(t, r.sup.Names(), "backup", "not registered in this test, not rebuilt")
	assert.Equal(t, 9, r.current().Result.Config.Storage.MaxBackups)
}

func TestOpenConfigErrors(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	open := func(e *uiEnv) error {
		_, _, _, err := openConfig(ctx, e.rt.o, e.rt.d.st, zerolog.New(e.logs))
		return err
	}
	store := func(e *uiEnv, body string) {
		_, err := e.rt.d.st.Config().ApplyConfig(ctx, storage.ConfigChange{
			Put:      []storage.ConfigObject{{Kind: "device", ID: "two", Body: body}},
			Snapshot: "{}", Audit: storage.AuditEntry{Action: "test"},
		})
		require.NoError(t, err)
	}

	e := newUIEnv(t)
	store(e, `{"address":"http://10.0.0.32","profile":"shelly/pro-3em",`+
		`"auth":{"password":"enc:v1:AAAA"}}`)
	require.NoError(t, open(e))
	assert.Contains(t, e.logs.String(), "stored secrets cannot be decrypted")

	e = newUIEnv(t)
	store(e, "{")
	require.ErrorContains(t, open(e), "configstore: device two")

	e = newUIEnv(t)
	require.NoError(t, os.WriteFile(filepath.Join(e.dir, "secret.key"), []byte("?"), 0o600))
	require.ErrorContains(t, open(e), "secret key")

	_, err := CreateConfigStore(newUIEnv(t).rt.current(), e.rt.d.st, nil, false)
	require.Error(t, err)
}

func TestLocalProfileOverrideIsLogged(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	p := &profile.Loaded{Profile: &profile.Profile{ID: "a/b"}, Path: "x.yaml", Overrides: true}
	logOverrides(&site.Site{Devices: map[string]*site.Device{"d": {Profile: p}}},
		zerolog.New(&logs))
	assert.Contains(t, logs.String(), "local profile replaces the built-in one")
}

func TestHTTPHandlerErrors(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newUIEnv(t)
	o := e.rt.o
	o.Clock = nil
	_, err := httpHandler(ctx, o, e.rt, zerolog.Nop())
	require.ErrorContains(t, err, "clock")

	require.NoError(t, e.stop())
	o = e.rt.o
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })
	o.Listen = func(string) (net.Listener, error) { return ln, nil }
	err = runServer(ctx, o, e.rt, zerolog.Nop())
	require.ErrorContains(t, err, "app: auth:")
}

func TestShutdownDeadlineExceeded(t *testing.T) {
	t.Parallel()
	srv := server.New(nil, time.Second)
	err := shutdown(context.Background(), srv, make(chan error), time.Nanosecond, zerolog.Nop())
	require.ErrorContains(t, err, "shutdown deadline exceeded")
}

func TestLogClose(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	logClose(func() error { return errBoom }, "release lock", zerolog.New(&logs))
	assert.Contains(t, logs.String(), "release lock")
}

func TestTrustedProxies(t *testing.T) {
	t.Parallel()
	got := trustedProxies([]string{"10.0.0.1", "nonsense"})
	require.Len(t, got, 1)
	assert.Equal(t, "10.0.0.1/32", got[0].String())
}

// Without its dependencies nothing is built.
func TestFactoriesNeedAClock(t *testing.T) {
	t.Parallel()
	e := newUIEnv(t)
	l := e.rt.current()
	_, err := CreateAuth(l, e.rt.d.st, nil, zerolog.Nop())
	require.Error(t, err)

	s := l.Site
	for _, c := range s.Connections {
		var clock util.Clock
		if len(c.Devices) == 0 {
			c.Devices = []string{"meter"} // the connection of the file has no device yet
		}
		_, _, err := RealSources(s, c, clock, zerolog.Nop())
		require.Error(t, err, c.Address)
	}
	ms, md := probeSite(t, "tcp://127.0.0.1:1", "eastron/sdm630")
	_, _, err = RealProbe(ms, md, nil, nil, zerolog.Nop())
	require.Error(t, err)
	bus, err := CreateModbusConn(ms.Connections[md.Connection], clocktest.New(time.Now()),
		zerolog.Nop())
	require.NoError(t, err)
	_, _, err = RealProbe(ms, md, bus, nil, zerolog.Nop())
	require.ErrorContains(t, err, "fetcher d")
}

// A source that cannot be built fails the probe; a read that fails is its result.
func TestProbeFailures(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r := newUIEnv(t).rt
	r.o.Probe = func(*site.Site, *site.Device, collector.Transport, util.Clock, zerolog.Logger,
	) (collector.Source, func(), error) {
		return nil, nil, errBoom
	}
	_, err := r.Probe(ctx, "cli", nil, "meter")
	require.ErrorIs(t, err, errBoom)

	released := false
	src := cmocks.NewMockSource(t)
	src.EXPECT().Fetch(mock.Anything).Return(profile.Sample{}, errBoom)
	r.o.Probe = func(*site.Site, *site.Device, collector.Transport, util.Clock, zerolog.Logger,
	) (collector.Source, func(), error) {
		return src, func() { released = true }, nil
	}
	res, err := r.Probe(ctx, "cli", nil, "meter")
	require.NoError(t, err)
	assert.Equal(t, "boom", res.Error)
	assert.True(t, released, "the connection of the probe is closed")
	require.NotEmpty(t, res.Blocks)
	assert.Nil(t, res.Blocks[0].Channels[0].Value)
}

func TestDailyJobErrors(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newRetentionEnv(t)
	l := e.job.current()
	e.job.backup = func(context.Context) error { return errBoom }
	e.fill(t)
	require.ErrorIs(t, e.job.purge(ctx, l, e.now), errBoom, "no purge without a backup")

	var logs bytes.Buffer
	e.job.log = zerolog.New(&logs)
	e.job.tick(ctx)
	assert.Equal(t, health.Recovering, e.job.State())
	assert.Contains(t, logs.String(), "daily job failed")

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	require.ErrorContains(t, e.job.warmUp(canceled, l, e.now), "app: warm up")
	e.drop(t, "b15_energy")
	require.ErrorContains(t, e.job.warmUp(ctx, l, e.now), "app: warm up")
	e.job.loc = nil
	require.ErrorContains(t, e.job.warmUp(ctx, l, e.now), "location")
}

func TestDownloadCleanupAndCopyErrors(t *testing.T) {
	t.Parallel()
	d := &dbDownload{dbPath: filepath.Join(t.TempDir(), "pvmon.db")}
	stuck := filepath.Join(d.dir(), "pvmon-x.db", "child")
	require.NoError(t, os.MkdirAll(stuck, 0o750))
	var logs bytes.Buffer
	d.clean(zerolog.New(&logs))
	assert.Contains(t, logs.String(), "remove an unfinished database download")

	_, _, err := take(filepath.Join(d.dir(), "gone.db"))
	require.ErrorIs(t, err, os.ErrNotExist)
	assert.NotErrorIs(t, err, os.ErrInvalid, "a file that was never opened is not closed")

	// It opens, but its name cannot be removed.
	_, _, err = take(filepath.Dir(stuck))
	require.ErrorContains(t, err, "remove")

	f, err := os.Create(filepath.Join(t.TempDir(), "copy.db"))
	require.NoError(t, err)
	require.NoError(t, f.Close())
	unlocked := false
	err = unlocking{f, func() { unlocked = true }}.Close()
	require.ErrorIs(t, err, os.ErrClosed)
	assert.True(t, unlocked, "the next download may start")
}

type deadListener struct{ net.Listener }

func (deadListener) Accept() (net.Conn, error) { return nil, errBoom }

// A server that stops accepting is fatal.
func TestServeFailsWhenTheListenerDies(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	yml := "storage: { path: " + filepath.Join(dir, "pvmon.db") + " }\nsite: { title: x }\n"
	l, err := LoadConfig(config.Source{Data: []byte(yml)}, profiles.FS())
	require.NoError(t, err)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	var out strings.Builder
	err = Serve(context.Background(), ServeOptions{
		Loaded: l, Stdout: zerolog.SyncWriter(&out), Location: time.UTC,
		Listen: func(string) (net.Listener, error) { return deadListener{ln}, nil },
	})
	require.ErrorIs(t, err, health.ErrHealthFatal)
	require.ErrorIs(t, err, errBoom)
	assert.Contains(t, out.String(), `unknown or removed key \"site.title\"`)
}

// Only one server may own a database.
func TestSecondServerIsRefused(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "pvmon.db")
	lock, err := lockServer(path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = lock.Release() })
	_, err = lockServer(path)
	require.ErrorIs(t, err, maintenance.ErrLocked)
}

func TestMigratedNeedsALocation(t *testing.T) {
	t.Parallel()
	e := newUIEnv(t)
	db, err := database.Open(context.Background(), filepath.Join(t.TempDir(), "pvmon.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	o := e.rt.o
	o.Location = nil
	_, err = migrated(context.Background(), o, db)
	require.ErrorContains(t, err, "app: ")
}

// Saving refuses a retention that would delete years after a typo.
func TestSaveRefusesShortRetention(t *testing.T) {
	t.Parallel()
	r := newUIEnv(t).rt
	ctx := context.Background()
	_, err := r.PutSettings(ctx, "cli", map[string]any{"storage.retention": "10d"})
	var ve *configstore.ValidationError
	require.ErrorAs(t, err, &ve)
	assert.Equal(t, "storage.retention", ve.Problems[0].Path)
	_, err = r.PutSettings(ctx, "cli", map[string]any{"storage.retention": "2y"})
	require.NoError(t, err)
}

func TestUnusableStoredConfigurationIsAnError(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newUIEnv(t)
	_, err := e.rt.d.st.Config().ApplyConfig(ctx, storage.ConfigChange{
		Put: []storage.ConfigObject{{
			Kind: "device", ID: "two", Body: `{"address":"http://10.0.0.32","profile":"nope"}`,
		}},
		Snapshot: "{}", Audit: storage.AuditEntry{Action: "test"},
	})
	require.NoError(t, err)
	_, _, _, err = openConfig(ctx, e.rt.o, e.rt.d.st, zerolog.New(e.logs))
	require.ErrorContains(t, err, "UI configuration")

	// Removed meters that cannot be ended are reported.
	require.NoError(t, e.stop())
	e.rt.retireSeries(e.rt.current().Site)
	assert.Contains(t, e.logs.String(), "removed meters not ended")
	assert.Empty(t, siteWarnings(nil))
}
