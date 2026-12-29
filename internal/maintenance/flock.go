// Package maintenance holds the CLI jobs that run with the server stopped: the lock next
// to the database, dumps, backups, import and data correction (spec 13).
package maintenance

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

// ErrLocked means another process (normally the running server) holds the lock.
var ErrLocked = errors.New("maintenance: database is in use (server running?)")

// Lock is a held flock on <db>.lock.
type Lock struct{ f *os.File }

// LockPath returns the lock file of a database path.
func LockPath(dbPath string) string { return dbPath + ".lock" }

// AcquireExclusive takes the lock of the server or of a "stopped" job; it fails with
// ErrLocked while another of them holds it. Two servers would count every energy twice.
func AcquireExclusive(dbPath string) (*Lock, error) {
	const mode = 0o600
	f, err := os.OpenFile(LockPath(dbPath), os.O_CREATE|os.O_RDWR, mode)
	if err != nil {
		return nil, fmt.Errorf("maintenance: open lock: %w", err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close() // lock not taken; the close error adds nothing
		return nil, lockError(err)
	}
	return &Lock{f: f}, nil
}

func lockError(err error) error {
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return ErrLocked
	}
	return fmt.Errorf("maintenance: flock: %w", err)
}

// Release unlocks and closes the lock file.
func (l *Lock) Release() error {
	if err := l.f.Close(); err != nil { // closing the fd releases the flock
		return fmt.Errorf("maintenance: release lock: %w", err)
	}
	return nil
}
