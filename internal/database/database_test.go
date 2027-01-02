package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var t0 = time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)

func openTemp(t *testing.T) (*sql.DB, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "pvmon.db")
	db, err := Open(context.Background(), path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return db, path
}

func noBackup(context.Context) error { return errors.New("must not back up") }

func TestMigrateFresh(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, _ := openTemp(t)
	v, err := Version(ctx, db)
	require.NoError(t, err)
	assert.Equal(t, 0, v)
	require.NoError(t, Migrate(ctx, db, noBackup, t0))
	v, err = Version(ctx, db)
	require.NoError(t, err)
	assert.Equal(t, LatestVersion(), v)
	assert.Equal(t, 10, v)
	require.NoError(t, Migrate(ctx, db, noBackup, t0), "idempotent")
	var created string
	require.NoError(t, db.QueryRowContext(ctx,
		`SELECT value FROM meta WHERE key='created_at'`).Scan(&created))
	assert.Equal(t, "1795089600", created)
	var mode string
	require.NoError(t, db.QueryRowContext(ctx, `PRAGMA journal_mode`).Scan(&mode))
	assert.Equal(t, "wal", mode)
	var sync int
	require.NoError(t, db.QueryRowContext(ctx, `PRAGMA synchronous`).Scan(&sync))
	assert.Equal(t, 2, sync, "full: a power cut loses no commit")
}

// Migration 4 turns REAL bucket values into milli-unit integers and drops the cache.
func TestMigrateFixedPointBuckets(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, _ := openTemp(t)
	ms, err := loadMigrations()
	require.NoError(t, err)
	require.NoError(t, migrate(ctx, db, ms[:3], noBackup, t0))
	_, err = db.ExecContext(ctx, `
		INSERT INTO b15_gauge VALUES (1, 10, 738.09523809523807, 690.0, 800.0005, 105);
		INSERT INTO b15_energy VALUES (2, 10, 5.22768973477279, 27400.000000000004, 1),
			(2, 11, 0.0, NULL, 0);
		INSERT INTO derived_cache VALUES ('x|day|2022-01-01', 0, '{}');`)
	require.NoError(t, err)
	require.NoError(t, Migrate(ctx, db, func(context.Context) error { return nil }, t0))

	var avg, lo, hi, cover int64
	require.NoError(t, db.QueryRowContext(ctx,
		`SELECT avg, min, max, cover FROM b15_gauge`).Scan(&avg, &lo, &hi, &cover))
	assert.Equal(t, []int64{738095, 690000, 800001, 105}, []int64{avg, lo, hi, cover})
	rows, err := db.QueryContext(ctx, `SELECT wh, counter, typeof(wh) FROM b15_energy ORDER BY slot`)
	require.NoError(t, err)
	defer rows.Close()
	var got []string
	for rows.Next() {
		var (
			wh      int64
			counter sql.NullInt64
			typ     string
		)
		require.NoError(t, rows.Scan(&wh, &counter, &typ))
		got = append(got, fmt.Sprintf("%d %t %d %s", wh, counter.Valid, counter.Int64, typ))
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, []string{"5228 true 27400000 integer", "0 false 0 integer"}, got)
	var n int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM derived_cache`).Scan(&n))
	assert.Zero(t, n)
}

func TestMigrateTooNewAndBackup(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, _ := openTemp(t)
	require.NoError(t, Migrate(ctx, db, noBackup, t0))
	_, err := db.ExecContext(ctx, `UPDATE meta SET value='99' WHERE key='schema_version'`)
	require.NoError(t, err)
	require.ErrorIs(t, Migrate(ctx, db, noBackup, t0), ErrTooNew)

	_, err = db.ExecContext(ctx, `UPDATE meta SET value='1' WHERE key='schema_version'`)
	require.NoError(t, err)
	ms := []migration{{1, "SELECT 1"}, {2, "CREATE TABLE extra (x INTEGER)"}}
	backups := 0
	ok := func(context.Context) error { backups++; return nil }
	require.NoError(t, migrate(ctx, db, ms, ok, t0))
	assert.Equal(t, 1, backups, "non-empty database is backed up first")
	v, _ := Version(ctx, db)
	assert.Equal(t, 2, v)

	ms = append(ms, migration{3, "CREATE TABLE extra (x)"})
	require.ErrorContains(t, migrate(ctx, db, ms, ok, t0), "migration 3")
	ms = append(ms[:2], migration{3, "SELECT 1"})
	require.ErrorContains(t, migrate(ctx, db, ms, noBackup, t0), "backup before migration")

	_, err = db.ExecContext(ctx, `UPDATE meta SET value='x' WHERE key='schema_version'`)
	require.NoError(t, err)
	_, err = Version(ctx, db)
	require.Error(t, err)
	_, err = db.ExecContext(ctx, `DELETE FROM meta`)
	require.NoError(t, err)
	v, err = Version(ctx, db)
	require.NoError(t, err)
	assert.Equal(t, 0, v)
}

func TestOpenErrors(t *testing.T) {
	t.Parallel()
	_, err := Open(context.Background(), filepath.Join(t.TempDir(), "no", "dir", "x.db"))
	require.Error(t, err)
}

func TestOpenReadOnly(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, path := openTemp(t)
	_, err := db.ExecContext(ctx, `CREATE TABLE t (v INTEGER); INSERT INTO t VALUES (7)`)
	require.NoError(t, err)
	ro, err := OpenReadOnly(ctx, path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = ro.Close() })
	var v int
	require.NoError(t, ro.QueryRowContext(ctx, `SELECT v FROM t`).Scan(&v))
	assert.Equal(t, 7, v)
	_, err = ro.ExecContext(ctx, `INSERT INTO t VALUES (8)`)
	require.Error(t, err, "read-only")
	_, err = OpenReadOnly(ctx, filepath.Join(t.TempDir(), "missing.db"))
	require.Error(t, err, "a missing file is not created")
}

// "#" and "?" end the path of an SQLite URI: unescaped, another file was opened.
func TestOpenPathWithURICharacters(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "a#b?c%20")
	require.NoError(t, os.Mkdir(dir, 0o700))
	path := filepath.Join(dir, "pvmon.db")
	db, err := Open(ctx, path)
	require.NoError(t, err)
	require.NoError(t, db.Close())
	assert.FileExists(t, path)
	ro, err := OpenReadOnly(ctx, path)
	require.NoError(t, err)
	require.NoError(t, ro.Close())
}

func TestBackup(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, path := openTemp(t)
	require.NoError(t, Migrate(ctx, db, noBackup, t0))
	dir := filepath.Join(filepath.Dir(path), "backups")
	key := filepath.Join(filepath.Dir(path), "secret.key")
	require.NoError(t, os.WriteFile(key, []byte("k"), 0o600))
	s := BackupSettings{Dir: dir, MaxBackups: 2}

	first, err := Backup(ctx, db, s, t0)
	require.NoError(t, err)
	oldCopy := first[:len(first)-3] + ".secret.key" // written by an older version
	assert.NoFileExists(t, oldCopy, "the key is not backed up")
	require.NoError(t, os.WriteFile(oldCopy, []byte("k"), 0o600))
	for i := 1; i <= 3; i++ {
		_, err = Backup(ctx, db, s, t0.Add(time.Duration(i)*time.Hour))
		require.NoError(t, err)
	}
	list, err := List(dir)
	require.NoError(t, err)
	require.Len(t, list, 3, "pruned to max_backups and the first of the month")
	assert.Contains(t, list[2], "20261119-120000")
	assert.Contains(t, list[0], "20261119-150000")
	assert.NoFileExists(t, oldCopy, "pruned with its backup")
	newest, err := Newest(dir, t0.Add(100*24*time.Hour))
	require.NoError(t, err)
	assert.Equal(t, t0.Add(3*time.Hour), newest)
	none, err := Newest(t.TempDir(), t0)
	require.NoError(t, err)
	assert.True(t, none.IsZero())

	same, err := Backup(ctx, db, s, t0.Add(3*time.Hour+time.Millisecond))
	require.NoError(t, err, "two jobs in the same second get distinct files")
	assert.Contains(t, same, "20261119-150000.001")
	_, err = Backup(ctx, db, s, t0.Add(3*time.Hour+time.Millisecond))
	require.Error(t, err, "VACUUM INTO an existing file fails")
	_, err = Backup(ctx, db, BackupSettings{Dir: "/proc/nope"}, t0)
	require.Error(t, err)
}

func TestNewestLegacyName(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "pvmon-20261119-120000.db"), nil, 0o600))
	newest, err := Newest(dir, t0.Add(100*24*time.Hour))
	require.NoError(t, err)
	assert.Equal(t, t0, newest)
}

// A renamed copy is the user's file: it is not a backup to count or to delete.
func TestForeignFilesAreNotBackups(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	own := filepath.Join(dir, "pvmon-20261119-120000.000.db")
	foreign := filepath.Join(dir, "pvmon-before-upgrade.db")
	for _, p := range []string{own, foreign} {
		require.NoError(t, os.WriteFile(p, nil, 0o600))
	}
	newest, err := Newest(dir, t0.Add(100*24*time.Hour))
	require.NoError(t, err)
	assert.Equal(t, t0, newest)
	require.NoError(t, Prune(dir, 1, own))
	assert.FileExists(t, foreign)
	assert.FileExists(t, own)
}

func TestVerify(t *testing.T) {
	t.Parallel()
	bad := filepath.Join(t.TempDir(), "bad.db")
	require.NoError(t, os.WriteFile(bad, []byte("not a database at all, definitely"), 0o600))
	require.ErrorIs(t, Verify(context.Background(), bad), ErrBackupInvalid)
	require.ErrorIs(t, Verify(context.Background(), filepath.Join(t.TempDir(), "x", "y.db")),
		ErrBackupInvalid)
	missing := filepath.Join(t.TempDir(), "missing.db")
	require.ErrorIs(t, Verify(context.Background(), missing), ErrBackupInvalid)
	assert.NoFileExists(t, missing, "a check creates nothing")
	require.NoError(t, removeBackup(filepath.Join(t.TempDir(), "gone")))
	require.Error(t, Prune(bad, 1, ""), "not a directory")
}

func TestParseMigrations(t *testing.T) {
	t.Parallel()
	_, err := parseMigrations(fstest.MapFS{"migrations/x_init.sql": {Data: []byte("")}})
	require.ErrorContains(t, err, "bad version")
	_, err = parseMigrations(fstest.MapFS{"migrations/0001_a.sql": {Mode: fs.ModeDir}})
	require.ErrorContains(t, err, "read")
	ms, err := parseMigrations(fstest.MapFS{
		"migrations/0002_b.sql": {Data: []byte("b")},
		"migrations/0001_a.sql": {Data: []byte("a")},
	})
	require.NoError(t, err)
	assert.Equal(t, 1, ms[0].version)
}

func TestMigrateClosed(t *testing.T) {
	t.Parallel()
	db, _ := openTemp(t)
	require.NoError(t, db.Close())
	require.Error(t, Migrate(context.Background(), db, noBackup, t0))
	require.Error(t, applyOne(context.Background(), db, migration{1, "SELECT 1"}, true, t0))
}

// An interrupted backup must not count as one: it would delay the next and push out a
// good one.
func TestBackupFailureLeavesNothing(t *testing.T) {
	t.Parallel()
	db, path := openTemp(t)
	require.NoError(t, Migrate(context.Background(), db, noBackup, t0))
	dir := filepath.Join(filepath.Dir(path), "backups")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := Backup(ctx, db, BackupSettings{Dir: dir, MaxBackups: 2}, t0)
	require.Error(t, err)
	left, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Empty(t, left)
}

// A backup written while the clock was ahead must neither stop further backups nor push
// the one just written out.
func TestBackupAfterClockWasAhead(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "pvmon.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	s := BackupSettings{Dir: t.TempDir(), MaxBackups: 1}
	now := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	_, err = Backup(ctx, db, s, now.AddDate(1, 0, 0))
	require.NoError(t, err)

	newest, err := Newest(s.Dir, now)
	require.NoError(t, err)
	assert.True(t, newest.IsZero(), "a future backup does not count")
	path, err := Backup(ctx, db, s, now)
	require.NoError(t, err)
	assert.FileExists(t, path)
}

func TestListTakesADirectoryNameLiterally(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "pv[1]")
	list, err := List(dir)
	require.NoError(t, err)
	assert.Empty(t, list)
	require.NoError(t, os.MkdirAll(dir, 0o750))
	path := filepath.Join(dir, "pvmon-20261119-120000.000.db")
	require.NoError(t, os.WriteFile(path, nil, 0o600))
	list, err = List(dir)
	require.NoError(t, err)
	assert.Equal(t, []string{path}, list)
}

// Regression: a crash during a backup left a file of the database's size for good.
func TestBackupRemovesUnfinishedOnes(t *testing.T) {
	t.Parallel()
	db, path := openTemp(t)
	require.NoError(t, Migrate(context.Background(), db, noBackup, t0))
	dir := filepath.Join(filepath.Dir(path), "backups")
	require.NoError(t, os.Mkdir(dir, 0o750))
	crashed := filepath.Join(dir, "pvmon-20260101-000000.000.db.part")
	foreign := filepath.Join(dir, "notes.db.part")
	for _, p := range []string{crashed, crashed + "-journal", foreign} {
		require.NoError(t, os.WriteFile(p, []byte("half"), 0o600))
	}
	got, err := Backup(context.Background(), db, BackupSettings{Dir: dir}, t0)
	require.NoError(t, err)
	assert.FileExists(t, got)
	assert.NoFileExists(t, crashed)
	assert.NoFileExists(t, crashed+"-journal")
	assert.FileExists(t, foreign)
}

func TestBackupOfABrokenDatabaseIsDiscarded(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, path := openTemp(t)
	_, err := db.ExecContext(ctx, `CREATE TABLE t (v INTEGER CHECK (v > 0));
		PRAGMA ignore_check_constraints=1; INSERT INTO t VALUES (-1)`)
	require.NoError(t, err)
	dir := filepath.Join(filepath.Dir(path), "backups")
	_, err = Backup(ctx, db, BackupSettings{Dir: dir}, t0)
	require.ErrorIs(t, err, ErrBackupInvalid)
	assert.ErrorContains(t, err, "CHECK constraint failed")
	left, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Empty(t, left)
}

func TestBackupFileErrors(t *testing.T) {
	t.Parallel()
	db, _ := openTemp(t)
	dir := t.TempDir()
	full := filepath.Join(dir, "pvmon-20260101-000000.000.db.part")
	require.NoError(t, os.MkdirAll(filepath.Join(full, "x"), 0o750))
	_, err := Backup(context.Background(), db, BackupSettings{Dir: dir}, t0)
	require.ErrorContains(t, err, "remove backup")

	file := filepath.Join(t.TempDir(), "file")
	require.NoError(t, os.WriteFile(file, nil, 0o600))
	require.ErrorContains(t, removeUnfinished(file), "backup dir")
	_, err = Newest(file, t0)
	require.ErrorContains(t, err, "list backups")
}

func TestMetaErrors(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, _ := openTemp(t)
	err := migrate(ctx, db, []migration{{1, "SELECT 1"}}, noBackup, t0)
	require.ErrorContains(t, err, "migration 1 meta", "no migration made the meta table")
	_, err = db.ExecContext(ctx, `CREATE TABLE meta (key TEXT)`)
	require.NoError(t, err)
	_, err = Version(ctx, db)
	require.ErrorContains(t, err, "read schema_version")
}

// Regression: the scratch image has no directory for temporary files, so a large data
// swap, sort or index build failed there.
func TestTemporaryFilesStayInMemory(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, path := openTemp(t)
	ro, err := OpenReadOnly(ctx, path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = ro.Close() })
	for _, d := range []*sql.DB{db, ro} {
		var store int
		require.NoError(t, d.QueryRowContext(ctx, `PRAGMA temp_store`).Scan(&store))
		assert.Equal(t, 2, store, "memory")
	}
}

func TestPruneKeepsTheFirstBackupOfEachMonth(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	var written string
	for _, stamp := range []string{
		"20260701-000000", "20260801-000000", "20260815-000000", "20260901-000000",
		"20261001-000000", "20261002-000000", "20261003-000000", "20270101-000000",
	} {
		path := filepath.Join(dir, "pvmon-"+stamp+".000.db")
		require.NoError(t, os.WriteFile(path, nil, 0o600))
		if stamp == "20261003-000000" {
			written = path
		}
	}
	require.NoError(t, Prune(dir, 2, written))

	list, err := List(dir)
	require.NoError(t, err)
	var got []string
	for _, p := range list {
		got = append(got, filepath.Base(p)[6:14])
	}
	// The written one and the one before, then the first of October, September and August.
	// The future-dated one is the first of its month: a wrong clock removes no month.
	want := []string{"20270101", "20261003", "20261002", "20261001", "20260901", "20260801"}
	assert.Equal(t, want, got)
}
