package app_test

import (
	"context"
	"database/sql"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/app"
	"github.com/dombyte/pvmon/internal/config"
	"github.com/dombyte/pvmon/internal/database"
	"github.com/dombyte/pvmon/internal/util"
	"github.com/dombyte/pvmon/profiles"
)

func loadWithDB(t *testing.T, dbPath string) *app.Loaded {
	t.Helper()
	yml := "storage: { path: " + dbPath + " }\n"
	l, err := app.LoadConfig(config.Source{Data: []byte(yml)}, profiles.FS())
	require.NoError(t, err)
	return l
}

// olderDB is a database of the schema before the last migration.
func olderDB(t *testing.T) *app.Loaded {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "pvmon.db")
	db, err := database.Open(ctx, path)
	require.NoError(t, err)
	require.NoError(t, database.Migrate(ctx, db, nil, time.Unix(0, 0)))
	setSchema(t, db, database.LatestVersion()-1)
	// What 0010 adds.
	_, err = db.ExecContext(ctx, `ALTER TABLE series DROP COLUMN role;
		ALTER TABLE series DROP COLUMN category; ALTER TABLE series DROP COLUMN nested`)
	require.NoError(t, err)
	require.NoError(t, db.Close())
	return loadWithDB(t, path)
}

func setSchema(t *testing.T, db *sql.DB, v int) {
	t.Helper()
	_, err := db.ExecContext(context.Background(),
		`UPDATE meta SET value=? WHERE key='schema_version'`, v)
	require.NoError(t, err)
}

func backups(t *testing.T, l *app.Loaded) []string {
	t.Helper()
	list, err := database.List(filepath.Join(filepath.Dir(l.Result.Config.Storage.Path), "backups"))
	require.NoError(t, err)
	return list
}

func TestJobBacksUpBeforeAMigration(t *testing.T) {
	t.Parallel()
	l := olderDB(t)
	db, err := app.OpenJobDB(context.Background(), l, time.Unix(1_800_000_000, 0))
	require.NoError(t, err)
	require.NoError(t, db.Close())
	assert.Len(t, backups(t, l), 1)
}

// The server backs up before a migration too; a canceled context stops it right after.
func TestServeBacksUpBeforeAMigration(t *testing.T) {
	t.Parallel()
	l := olderDB(t)
	ctx, cancel := context.WithCancel(context.Background())
	out := &lockedBuffer{}
	h := newServe(t, fakeSources(t))
	h.opts.Loaded, h.opts.Stdout = l, out
	done := make(chan error, 1)
	go func() { done <- app.Serve(ctx, h.opts) }()
	require.Eventually(t, func() bool { return strings.Contains(out.String(), "listening") },
		5*time.Second, 10*time.Millisecond)
	cancel()
	require.NoError(t, <-done)
	assert.Len(t, backups(t, l), 1)
}

func TestServeRefusesANewerDatabase(t *testing.T) {
	t.Parallel()
	l := olderDB(t)
	db, err := database.Open(context.Background(), l.Result.Config.Storage.Path)
	require.NoError(t, err)
	setSchema(t, db, database.LatestVersion()+1)
	require.NoError(t, db.Close())
	err = app.Serve(context.Background(), app.ServeOptions{Loaded: l, Stdout: io.Discard})
	require.ErrorIs(t, err, database.ErrTooNew)
}

func TestServeDataDirectoryIsAFile(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "file")
	require.NoError(t, os.WriteFile(file, nil, 0o600))
	l := loadWithDB(t, filepath.Join(file, "pvmon.db"))
	err := app.Serve(context.Background(), app.ServeOptions{Loaded: l, Stdout: io.Discard})
	require.ErrorContains(t, err, "app: data directory")
}

// An unknown TZ would silently shift every day; the log says so.
func TestServeWarnsAboutAnUnknownTimeZone(t *testing.T) {
	_ = time.Local.String() // load the zone of the test run before TZ changes
	t.Setenv("TZ", "Europe/Atlantis")
	file := filepath.Join(t.TempDir(), "file")
	require.NoError(t, os.WriteFile(file, nil, 0o600))
	l := loadWithDB(t, filepath.Join(file, "pvmon.db")) // ends the start after the warning
	out := &lockedBuffer{}
	err := app.Serve(context.Background(), app.ServeOptions{
		Loaded: l, Stdout: out, Location: time.UTC, // what the fallback gives
	})
	require.Error(t, err)
	assert.Contains(t, out.String(), "unknown time zone, using UTC")
}

func TestLoadStoredErrors(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		prepare func(t *testing.T, path string)
		want    string
	}{
		{"a directory", func(t *testing.T, path string) {
			require.NoError(t, os.Mkdir(path, 0o750))
		}, "open"},
		{"no tables", func(t *testing.T, path string) {
			require.NoError(t, os.WriteFile(path, nil, 0o600))
		}, "no such table"},
		{"broken key", func(t *testing.T, path string) {
			require.NoError(t, os.WriteFile(path, nil, 0o600))
			key := filepath.Join(filepath.Dir(path), "secret.key")
			require.NoError(t, os.WriteFile(key, []byte("?"), 0o600))
		}, "secret key"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "pvmon.db")
			l := loadWithDB(t, path)
			tc.prepare(t, path)
			_, err := app.LoadStored(context.Background(), l, util.NewRealClock())
			require.ErrorContains(t, err, tc.want)
		})
	}
}
