package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"syscall"
	"time"
)

// Backup file naming: pvmon-<UTC timestamp>.db.
const (
	backupPrefix = "pvmon-"
	backupExt    = ".db"
	partExt      = ".part" // a backup that is not finished
	// Older versions copied secret.key next to each backup; Prune removes those copies.
	keyExt = ".secret.key"
	// stampLayout has milliseconds so two CLI jobs in the same second get distinct files;
	// legacyLayout is the name of backups written before.
	stampLayout  = "20060102-150405.000"
	legacyLayout = "20060102-150405"
	dirMode      = 0o750
	keptMonths   = 3
)

// ErrBackupInvalid means integrity_check of a new backup failed; the file was deleted.
var ErrBackupInvalid = errors.New("database: backup failed integrity check")

// BackupSettings locates the backups.
type BackupSettings struct {
	Dir        string // backup directory
	MaxBackups int    // 0 = do not prune
}

// Backup writes a verified online backup (VACUUM INTO + integrity_check) and prunes old
// backups. It returns the backup path. secret.key is never part of a backup: a leaked
// backup must not decrypt the stored secrets.
func Backup(ctx context.Context, db *sql.DB, s BackupSettings, now time.Time) (string, error) {
	if err := os.MkdirAll(s.Dir, dirMode); err != nil {
		return "", fmt.Errorf("database: backup dir: %w", err)
	}
	if err := removeUnfinished(s.Dir); err != nil {
		return "", err
	}
	path := filepath.Join(s.Dir, backupPrefix+now.UTC().Format(stampLayout)+backupExt)
	if err := vacuumInto(ctx, db, path); err != nil {
		return "", err
	}
	if s.MaxBackups == 0 {
		return path, nil // a CLI job or migration: it does not know the UI's limit
	}
	return path, Prune(s.Dir, s.MaxBackups, path)
}

// removeUnfinished deletes what a crash during a backup left behind: a file of the size of
// the database each time. The callers never run two backups of one directory at once.
func removeUnfinished(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("database: backup dir: %w", err)
	}
	var errs []error
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, backupPrefix) && strings.Contains(name, backupExt+partExt) {
			errs = append(errs, removeBackup(filepath.Join(dir, name)))
		}
	}
	return errors.Join(errs...)
}

// vacuumInto writes and verifies path under a temporary name, so that an interrupted or
// failed backup never looks like a backup (to Newest and Prune).
func vacuumInto(ctx context.Context, db *sql.DB, path string) error {
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("database: vacuum into %s: %w", path, os.ErrExist)
	}
	tmp := path + partExt
	if _, err := db.ExecContext(ctx, `VACUUM INTO ?`, tmp); err != nil {
		return errors.Join(fmt.Errorf("database: vacuum into %s: %w", path, err),
			removeBackup(tmp))
	}
	if err := Verify(ctx, tmp); err != nil {
		return errors.Join(err, removeBackup(tmp))
	}
	return publish(tmp, path)
}

// publish gives a verified backup its name. It is on disk before older backups are pruned:
// SQLite does not sync a VACUUM INTO copy.
func publish(tmp, path string) error {
	if err := syncPath(tmp); err != nil {
		return errors.Join(err, removeBackup(tmp))
	}
	if err := os.Rename(tmp, path); err != nil {
		return wrap("backup", err)
	}
	// Some network file systems cannot sync a directory; the backup is complete anyway.
	if err := syncPath(filepath.Dir(path)); err != nil && !cannotSync(err) {
		return err
	}
	return nil
}

func cannotSync(err error) bool {
	return errors.Is(err, syscall.EINVAL) || errors.Is(err, errors.ErrUnsupported)
}

// syncPath writes a file or a directory to disk.
func syncPath(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return wrap("sync", err)
	}
	return wrap("sync "+path, errors.Join(f.Sync(), f.Close()))
}

// Verify runs PRAGMA integrity_check on a database file.
func Verify(ctx context.Context, path string) error {
	// Open would create a missing file and pass it.
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("%w: %w", ErrBackupInvalid, err)
	}
	db, err := Open(ctx, path)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrBackupInvalid, err)
	}
	defer db.Close()
	var res string
	err = db.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&res)
	if err == nil && res != "ok" {
		err = errors.New(res)
	}
	if err != nil {
		return fmt.Errorf("%w: %w", ErrBackupInvalid, err)
	}
	return nil
}

func removeBackup(path string) error {
	err := os.Remove(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("database: remove backup: %w", err)
	}
	return nil
}

// List returns the backups in dir, newest first. Only files with the name of a backup count:
// a renamed copy stays.
func List(dir string) ([]string, error) {
	// No glob: the directory may have a name like "pv[1]".
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("database: list backups: %w", err)
	}
	var matches []string
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, backupPrefix) || !strings.HasSuffix(name, backupExt) {
			continue
		}
		if _, err := backupTime(name); err == nil {
			matches = append(matches, filepath.Join(dir, name))
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(matches)))
	return matches, nil
}

// Newest returns the time of the newest backup up to now, zero without one. A backup
// written while the clock was ahead does not count: it would stop all further backups.
func Newest(dir string, now time.Time) (time.Time, error) {
	list, err := List(dir)
	if err != nil {
		return time.Time{}, err
	}
	for _, path := range list {
		t, err := backupTime(path)
		if err != nil || !t.After(now) {
			return t, err
		}
	}
	return time.Time{}, nil
}

func backupTime(path string) (time.Time, error) {
	stamp := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(path), backupPrefix),
		backupExt)
	t, err := time.Parse(stampLayout, stamp)
	if err != nil {
		t, err = time.Parse(legacyLayout, stamp)
	}
	return t, wrap("parse backup time", err)
}

// Prune deletes all but the newest keep backups, the first backup of each of the last
// keptMonths months and their old key copies: an error found late still has a clean copy.
// A name newer than the backup just written is future-dated (the clock was ahead): those
// go first.
func Prune(dir string, keep int, written string) error {
	list, err := List(dir)
	if err != nil {
		return err
	}
	all, past := list, list
	if i := slices.Index(list, written); i > 0 {
		past, list = list[i:], slices.Concat(list[i:], list[:i])
	}
	// Also of the newer names: with an unset clock every real backup looks like one.
	monthly := append(firstOfMonths(past), firstOfMonths(all)...)
	var errs []error
	for i := max(keep, 1); i < len(list); i++ {
		if !slices.Contains(monthly, list[i]) {
			errs = append(errs, removeBackup(list[i]))
		}
		errs = append(errs, removeBackup(strings.TrimSuffix(list[i], backupExt)+keyExt))
	}
	return errors.Join(errs...)
}

// firstOfMonths returns the oldest backup of each of the newest keptMonths months in
// list, which is sorted newest first.
func firstOfMonths(list []string) []string {
	var out []string
	month := ""
	for _, path := range list {
		t, err := backupTime(path)
		if err != nil {
			continue // List returns only names with a time
		}
		if m := t.Format("2006-01"); m != month {
			if len(out) == keptMonths {
				break
			}
			month, out = m, append(out, path)
		}
		out[len(out)-1] = path
	}
	return out
}
