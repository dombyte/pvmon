package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/app"
	"github.com/dombyte/pvmon/internal/database"
	"github.com/dombyte/pvmon/internal/maintenance"
	"github.com/dombyte/pvmon/internal/storage"
	smocks "github.com/dombyte/pvmon/internal/storage/mocks"
	"github.com/dombyte/pvmon/internal/util"
)

// TestMainExits runs main in a second process: it ends with os.Exit.
func TestMainExits(t *testing.T) {
	if os.Getenv("PVMON_TEST_MAIN") != "" {
		os.Args = []string{"pvmon", "frobnicate"}
		main()
		return
	}
	t.Parallel()
	args := []string{"-test.run=^TestMainExits$"}
	if f := flag.Lookup("test.gocoverdir"); f != nil && f.Value.String() != "" {
		args = append(args, "-test.gocoverdir="+f.Value.String())
	}
	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = append(os.Environ(), "PVMON_TEST_MAIN=1")
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	require.ErrorAs(t, err, &exit, string(out))
	assert.Equal(t, exitUsage, exit.ExitCode())
	assert.Contains(t, string(out), `unknown command "frobnicate"`)
}

func TestHostUptime(t *testing.T) {
	t.Parallel()
	up, ok := hostUptime()
	assert.True(t, ok)
	assert.Positive(t, up)
}

// writeConfig writes a config.yaml with its database at <dir>/data/pvmon.db.
func writeConfig(t *testing.T, extra string) (cfg, data string) {
	t.Helper()
	cfg = importConfig(t, t.TempDir())
	raw, err := os.ReadFile(cfg)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(cfg, append(raw, extra...), 0o600))
	return cfg, filepath.Join(filepath.Dir(cfg), "data")
}

// Every job stops at the same broken places of its data directory.
func TestJobsOnBrokenDataDirectory(t *testing.T) {
	t.Parallel()
	jobs := map[string][]string{
		"user": {"user", "add", "admin"},
		"data": {
			"data", "exclude", "--series", "pv/energy_out",
			"--from", "2026-01-01", "--to", "2026-01-02",
		},
		"import": {"import-solis", "--db", "x.db", "--map", "../example/import-solis.map.yaml"},
		"dump":   {"dump", "--device", "wr1"},
		"serve":  {"serve"},
		"sim":    {"simulate"},
	}
	for name, args := range jobs {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cfg, data := writeConfig(t, "")
			require.NoError(t, os.WriteFile(data, nil, 0o600)) // a file, not a directory
			code, _, errOut := cli(t, bytes.NewBufferString("correct horse battery\n"),
				append(args, "-config", cfg)...)
			assert.Equal(t, exitFailure, code, errOut)
		})
	}
}

func TestJobsOnUnreadableDatabase(t *testing.T) {
	t.Parallel()
	cfg, data := writeConfig(t, "")
	require.NoError(t, os.Mkdir(data, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(data, "pvmon.db"),
		bytes.Repeat([]byte("not a database "), 100), 0o600))
	for _, args := range [][]string{
		{"user", "list"},
		{"data", "swap", "--meter", "grid", "--from", "2026-01-01", "--to", "2026-01-02"},
		{"config", "validate"},
		{"dump", "--device", "wr1"},
		{"import-solis", "--db", "x.db", "--map", "x.yaml"},
	} {
		code, _, errOut := cli(t, nil, append(args, "-config", cfg)...)
		assert.Equal(t, exitFailure, code, args)
		assert.Contains(t, errOut, "not a database", args)
	}
}

// A job that cannot make its backup writes nothing.
func TestAuthJobWithoutBackup(t *testing.T) {
	t.Parallel()
	cfg, data := writeConfig(t, "")
	require.NoError(t, os.Mkdir(data, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(data, "backups"), nil, 0o600))
	code, _, errOut := cli(t, bytes.NewBufferString("correct horse battery\n"),
		"user", "add", "admin", "-config", cfg)
	assert.Equal(t, exitFailure, code)
	assert.Contains(t, errOut, "backup")
	code, out, _ := cli(t, nil, "user", "list", "-config", cfg)
	require.Equal(t, exitOK, code)
	assert.Empty(t, out)
	for _, args := range [][]string{
		{"user", "list", "-config", filepath.Join(t.TempDir(), "none.yaml")},
		{
			"data", "swap", "--meter", "g", "--from", "2026-01-01", "--to", "2026-01-02",
			"-config", filepath.Join(t.TempDir(), "none.yaml"),
		},
	} {
		code, _, errOut = cli(t, nil, args...)
		assert.Equal(t, exitFailure, code, args)
		assert.Contains(t, errOut, "config:", args)
	}
	code, _, _ = cli(t, nil, "user")
	assert.Equal(t, exitUsage, code)
}

func TestConfigWarnings(t *testing.T) {
	t.Parallel()
	cfg, _ := writeConfig(t, "nope: 1\n")
	code, _, errOut := cli(t, nil, "config", "validate", "-config", cfg)
	require.Equal(t, exitOK, code, errOut)
	assert.Contains(t, errOut, "warning: ")
	code, _, errOut = cli(t, nil, "user", "list", "-config", cfg)
	require.Equal(t, exitOK, code, errOut)
	code, _, errOut = cli(t, nil, "token", "create", "--name", "forever", "-config", cfg)
	require.Equal(t, exitOK, code, errOut)
	assert.Contains(t, errOut, "nope")
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, errors.New("pipe closed") }

func TestConfigExportToABrokenPipe(t *testing.T) {
	t.Parallel()
	cfg, _ := writeConfig(t, "")
	var errOut bytes.Buffer
	code := run(context.Background(), []string{"config", "export", "-config", cfg}, nil,
		brokenWriter{}, &errOut)
	assert.Equal(t, exitFailure, code)
	assert.Contains(t, errOut.String(), "pipe closed")
}

// loaded returns the configuration of cfg.
func loaded(t *testing.T, cfg string) *app.Loaded {
	t.Helper()
	l, err := loadConfig(cfg)
	require.NoError(t, err)
	return l
}

func testEnv() (env, *bytes.Buffer) {
	var out bytes.Buffer
	return env{ctx: context.Background(), stdout: &out, stderr: &out}, &out
}

func TestJobHelpersFail(t *testing.T) {
	t.Parallel()
	cfg, data := writeConfig(t, "")
	require.NoError(t, os.Mkdir(data, 0o750))
	l := loaded(t, cfg)
	_, _, err := openJob(context.Background(), l, time.Now(), nil)
	require.ErrorContains(t, err, "location")

	e, _ := testEnv()
	l.Result.Config.App.LogLevel = "loud"
	_, err = newAuthService(e, l, nil, util.NewRealClock())
	require.ErrorContains(t, err, "logger")
	require.ErrorContains(t, dumpDevice(e, l, dumpArgs{}), "logger")
}

func TestDumpDeviceWithABadAddress(t *testing.T) {
	t.Parallel()
	l := loaded(t, dumpConfig(t, "http://127.0.0.1:1"))
	l.Site.Connections[l.Site.Devices["goe"].Connection].Address = "::"
	e, _ := testEnv()
	require.ErrorContains(t, dumpDevice(e, l, dumpArgs{device: "goe"}), "app: http goe")
}

func TestReleaseLockReportsItsError(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "pvmon.db")
	lock, err := lockDB(path)
	require.NoError(t, err)
	_, err = lockDB(path)
	require.ErrorIs(t, err, maintenance.ErrLocked)
	var errOut bytes.Buffer
	releaseLock(lock, &errOut)
	assert.Empty(t, errOut.String())
	releaseLock(lock, &errOut)
	assert.Contains(t, errOut.String(), "release lock")
}

func TestCorrectFailures(t *testing.T) {
	t.Parallel()
	a := dataArgs{yes: true, cor: storage.Correction{Meter: "m", Channel: "c", To: 1}}
	sums := []storage.ChannelSum{{Channel: "c", Buckets: 1}}
	boom := errors.New("boom")
	e, out := testEnv()

	st := smocks.NewMockCorrectionStore(t)
	st.EXPECT().Preview(mock.Anything, a.cor).Return(sums, nil)
	st.EXPECT().Correct(mock.Anything, a.cor, mock.Anything).Return(boom)
	err := correct(e, a, st, func() (string, error) { return "", boom }, time.Now())
	require.ErrorIs(t, err, boom)
	assert.NotContains(t, out.String(), "backup:")
	err = correct(e, a, st, func() (string, error) { return "b.db", nil }, time.Now())
	require.ErrorIs(t, err, boom)
	assert.NotContains(t, out.String(), "done")
}

func TestImportFailures(t *testing.T) {
	t.Parallel()
	cfg, data := writeConfig(t, "")
	require.NoError(t, os.Mkdir(data, 0o750))
	l := loaded(t, cfg)
	e, _ := testEnv()
	boom := errors.New("boom")
	target := smocks.NewMockImportStore(t)
	target.EXPECT().ImportSource(mock.Anything).Return("", boom).Once()
	job := maintenance.ImportJob{Target: target, Clock: util.NewRealClock()}
	require.ErrorIs(t, backupFirst(e, l, nil, job), boom)

	db, _, err := openJob(context.Background(), l, time.Now(), time.UTC)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, os.WriteFile(filepath.Join(data, "backups"), nil, 0o600))
	target.EXPECT().ImportSource(mock.Anything).Return("", nil).Once()
	require.ErrorContains(t, backupFirst(e, l, db, job), "backup")

	require.ErrorContains(t, importSolis(e, l, importArgs{db: "/nonexistent.db"}, job),
		"/nonexistent.db")
}

// The database of the job cannot be opened, or the solis database holds a broken row.
func TestImportFailsLate(t *testing.T) {
	t.Parallel()
	_, mapFile, solis := importEnv(t, importMap)
	cfg, data := writeConfig(t, "")
	l := loaded(t, cfg)
	require.NoError(t, os.WriteFile(data, nil, 0o600))
	e, _ := testEnv()
	require.Error(t, importSolis(e, l, importArgs{db: solis}, maintenance.ImportJob{}))

	db, err := database.Open(context.Background(), solis)
	require.NoError(t, err)
	_, err = db.Exec(`UPDATE error_data SET timestamp='yesterday ' || timestamp`)
	require.NoError(t, err)
	require.NoError(t, db.Close())
	cfg, _ = writeConfig(t, "")
	code, _, errOut := runArgs("import-solis", "-config", cfg, "--db", solis, "--map", mapFile)
	assert.Equal(t, exitFailure, code)
	assert.Contains(t, errOut, "yesterday")
}

func TestSeriesLineNamesLaterDays(t *testing.T) {
	t.Parallel()
	got := seriesLine(maintenance.SeriesReport{Key: "k", Target: "a/b", Later: 3})
	assert.Contains(t, got, "3 later days left to pvmon")
}

func TestAuthCommandsOnAClosedDatabase(t *testing.T) {
	t.Parallel()
	cfg, data := writeConfig(t, "")
	require.NoError(t, os.Mkdir(data, 0o750))
	l := loaded(t, cfg)
	db, st, err := openJob(context.Background(), l, time.Now(), time.UTC)
	require.NoError(t, err)
	e, out := testEnv()
	svc, err := newAuthService(e, l, st, util.NewRealClock())
	require.NoError(t, err)
	require.NoError(t, addUser(e, svc, "admin", "correct horse battery", ""))
	require.Error(t, resetPassword(e, svc, "admin", "short"))
	_, err = db.Exec(`UPDATE user SET last_login=1000`)
	require.NoError(t, err)
	require.NoError(t, listUsers(e, svc))
	assert.Contains(t, out.String(), "last login 1970-01-01T")
	require.NoError(t, db.Close())
	require.Error(t, listUsers(e, svc))
	require.Error(t, listTokens(e, svc))
	require.Error(t, createToken(e, svc, "t", 0))
}

// Ctrl-C at the password prompt ends the command: main catches the signal, so the read
// itself is not interrupted.
func TestPasswordPromptEndsWithTheContext(t *testing.T) {
	t.Parallel()
	r, w := io.Pipe()
	t.Cleanup(func() { _ = w.Close() })
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	e, _ := testEnv()
	e.ctx, e.stdin = ctx, r
	_, err := readPassword(e)
	require.ErrorIs(t, err, context.Canceled)
}

func TestSimulationConfigErrors(t *testing.T) {
	t.Parallel()
	_, err := loadSimulation("", filepath.Join(t.TempDir(), "none.yaml"))
	require.ErrorContains(t, err, "config:")
}

func TestSetupWithABadEnvironment(t *testing.T) {
	t.Setenv("PVMON_APP__LOG_LEVEL", "loud")
	_, err := loadSimulation("R1", defaultConfigPath)
	require.ErrorContains(t, err, "app.log_level")
}
