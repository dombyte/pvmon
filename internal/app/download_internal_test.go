package app

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/database"
	"github.com/dombyte/pvmon/internal/http/handler"
	"github.com/dombyte/pvmon/internal/util/clocktest"
)

func TestDatabaseDownload(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "pvmon.db")
	db, err := database.Open(ctx, path)
	require.NoError(t, err)
	now := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	require.NoError(t, database.Migrate(ctx, db, nil, now))
	require.NoError(t, db.Close())
	d := &dbDownload{dbPath: path, clock: clocktest.New(now)}
	require.NoError(t, os.MkdirAll(d.dir(), dirMode))
	left := filepath.Join(d.dir(), "pvmon-20261118-000000.000.db.part")
	other := filepath.Join(d.dir(), "holiday.jpg")
	require.NoError(t, os.WriteFile(left, []byte("x"), 0o600))
	require.NoError(t, os.WriteFile(other, []byte("x"), 0o600))
	d.clean(zerolog.Nop())
	assert.NoFileExists(t, left)
	assert.FileExists(t, other)
	require.NoError(t, os.Remove(other))

	f, err := d.Copy(ctx)
	require.NoError(t, err)
	assert.Equal(t, "pvmon-20261119-120000.000.db", f.Name)
	_, err = d.Copy(ctx)
	require.ErrorIs(t, err, handler.ErrBackupBusy)
	data, err := io.ReadAll(f.Body)
	require.NoError(t, err)
	require.NoError(t, f.Body.Close())
	assert.Len(t, data, int(f.Size))
	// Nothing stays on disk, and what was sent is a sound database.
	rest, err := os.ReadDir(d.dir())
	require.NoError(t, err)
	assert.Empty(t, rest)
	out := filepath.Join(dir, "got.db")
	require.NoError(t, os.WriteFile(out, data, 0o600))
	require.NoError(t, database.Verify(ctx, out))

	d.dbPath = filepath.Join(dir, "nodir", "x", "pvmon.db")
	_, err = d.Copy(ctx)
	require.Error(t, err)
	assert.True(t, d.busy.TryLock(), "a failed copy frees the lock")
}

func TestDatabaseDownloadEndsWithTheServer(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "pvmon.db")
	db, err := database.Open(context.Background(), path)
	require.NoError(t, err)
	// Large enough that the copy is still being made when the stop arrives.
	_, err = db.Exec(`CREATE TABLE t AS SELECT zeroblob(20000000) AS b`)
	require.NoError(t, err)
	require.NoError(t, db.Close())
	stopping := make(chan struct{})
	close(stopping)
	d := &dbDownload{dbPath: path, clock: clocktest.New(time.Now()), stopping: stopping}
	_, err = d.Copy(context.Background())
	require.Error(t, err)
}
