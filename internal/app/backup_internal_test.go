package app

import (
	"bytes"
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/config"
	"github.com/dombyte/pvmon/internal/database"
	"github.com/dombyte/pvmon/internal/health"
	"github.com/dombyte/pvmon/internal/util/clocktest"
	"github.com/dombyte/pvmon/profiles"
)

func TestBackupJob(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	db, err := database.Open(ctx, filepath.Join(dir, "pvmon.db"))
	require.NoError(t, err)
	defer db.Close()
	clock := clocktest.New(time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC))
	j := &backupJob{slot: make(chan struct{}, 1), dbPath: filepath.Join(dir, "pvmon.db"), s: database.BackupSettings{
		Dir:        filepath.Join(dir, "b"),
		MaxBackups: 2,
	}, interval: 24 * time.Hour, hourly: hourly{clock: clock}, log: zerolog.Nop()}
	j.maybeBackup(ctx)
	j.maybeBackup(ctx) // not due yet
	list, err := database.List(filepath.Join(dir, "b"))
	require.NoError(t, err)
	assert.Len(t, list, 1)
	assert.Equal(t, health.Healthy, j.State())

	j.s.Dir = "/proc/pvmon-backups"
	j.maybeBackup(ctx)
	assert.Equal(t, health.Recovering, j.State())
	require.NoError(t, (&backupJob{}).Stop())
}

// max_backups can be set in the UI, which CLI jobs and migrations do not load.
func TestJobBackupsDoNotPrune(t *testing.T) {
	t.Parallel()
	l, err := LoadConfig(config.Source{Data: []byte("storage: { max_backups: 1 }\n")},
		profiles.FS())
	require.NoError(t, err)
	assert.Zero(t, jobBackupSettings(l).MaxBackups)
	assert.Equal(t, 1, backupSettings(l).MaxBackups)
}

// The backup must not wait for the server's single connection.
func TestBackupRunsBesideTheSharedConnection(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	dir := t.TempDir()
	path := filepath.Join(dir, "pvmon.db")
	db, err := database.Open(ctx, path)
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, database.Migrate(ctx, db, nil, time.Unix(0, 0)))
	tx, err := db.BeginTx(ctx, nil) // holds the only connection, like a flush
	require.NoError(t, err)
	defer func() { require.NoError(t, tx.Rollback()) }()

	j := &backupJob{
		slot:   make(chan struct{}, 1),
		dbPath: path, s: database.BackupSettings{Dir: filepath.Join(dir, "b"), MaxBackups: 2},
		interval: time.Hour, hourly: hourly{clock: clocktest.New(time.Unix(1_700_000_000, 0))},
		log: zerolog.Nop(),
	}
	j.maybeBackup(ctx)
	list, err := database.List(filepath.Join(dir, "b"))
	require.NoError(t, err)
	assert.Len(t, list, 1)
}

// A stopped job does not wait for the backup another job is writing: the supervisor would
// count that as a failed stop and end pvmon.
func TestBackupGivesUpWaitingOnCancel(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	b := &backupJob{slot: make(chan struct{}, 1)}
	b.slot <- struct{}{}
	_, err := b.backup(ctx, time.Time{})
	require.ErrorIs(t, err, context.Canceled)
}

// A settings save stops the job, also while it waits: that is no failed backup.
func TestStoppedBackupJobReportsNoFailure(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var out bytes.Buffer
	b := &backupJob{
		slot: make(chan struct{}, 1), log: zerolog.New(&out),
		hourly: hourly{clock: clocktest.New(time.Unix(0, 0))},
		s:      database.BackupSettings{Dir: t.TempDir()}, interval: time.Hour,
	}
	b.slot <- struct{}{}
	b.maybeBackup(ctx)
	assert.Empty(t, out.String())
	assert.Equal(t, health.Healthy, b.State())
}
