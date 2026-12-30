package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/rs/zerolog"

	"github.com/dombyte/pvmon/internal/database"
	"github.com/dombyte/pvmon/internal/http/handler"
	"github.com/dombyte/pvmon/internal/util"
)

// downloadDir, beside the database, holds the copy of a download while it is made. The
// name is pvmon's own: the data directory can be any folder of the user.
const downloadDir = ".pvmon-download"

// dbDownload makes the copies for the database download, one at a time.
type dbDownload struct {
	dbPath string
	clock  util.Clock
	// stopping ends with the server; a download in progress ends with it.
	stopping <-chan struct{}
	busy     sync.Mutex
}

func (d *dbDownload) dir() string { return filepath.Join(filepath.Dir(d.dbPath), downloadDir) }

// clean removes what a crash left behind; call it before the first Copy. It deletes only
// files with the name of a copy.
func (d *dbDownload) clean(log zerolog.Logger) {
	// No glob: the data directory may have a name like "pv[1]".
	entries, err := os.ReadDir(d.dir())
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	for _, e := range entries {
		if ok, _ := filepath.Match("pvmon-*.db*", e.Name()); ok { //nolint:errcheck // fixed pattern
			err = errors.Join(err, os.Remove(filepath.Join(d.dir(), e.Name())))
		}
	}
	if err != nil {
		log.Warn().Err(err).Msg("remove an unfinished database download")
	}
}

// Copy implements handler.BackupSource with a verified backup.
func (d *dbDownload) Copy(ctx context.Context) (handler.BackupFile, error) {
	if !d.busy.TryLock() {
		return handler.BackupFile{}, handler.ErrBackupBusy
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	// A stop of pvmon also ends a copy that is still being made.
	go func() {
		select {
		case <-d.stopping:
			cancel()
		case <-ctx.Done():
		}
	}()
	f, size, err := d.open(ctx)
	if err != nil {
		d.busy.Unlock()
		return handler.BackupFile{}, err
	}
	return handler.BackupFile{
		Name: filepath.Base(f.Name()), Size: size, Body: unlocking{f, d.busy.Unlock},
		Stopping: d.stopping,
	}, nil
}

// open makes the copy and removes its name at once: it is gone when the file is closed.
func (d *dbDownload) open(ctx context.Context) (*os.File, int64, error) {
	job := &backupJob{
		slot: make(chan struct{}, 1), dbPath: d.dbPath,
		s: database.BackupSettings{Dir: d.dir()},
	}
	path, err := job.backup(ctx, d.clock.Now())
	if err != nil {
		return nil, 0, err
	}
	return take(path)
}

// take opens the copy and removes its name.
func take(path string) (*os.File, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, fmt.Errorf("app: %w", errors.Join(err, os.Remove(path)))
	}
	st, serr := os.Stat(path)
	if err = errors.Join(serr, os.Remove(path)); err != nil {
		return nil, 0, fmt.Errorf("app: %w", errors.Join(err, f.Close()))
	}
	return f, st.Size(), nil
}

// unlocking is the copy; closing it lets the next download start.
type unlocking struct {
	*os.File
	unlock func()
}

func (u unlocking) Close() error {
	defer u.unlock()
	if err := u.File.Close(); err != nil {
		return fmt.Errorf("app: %w", err)
	}
	return nil
}
