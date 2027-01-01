package database

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Only a file system that cannot sync a directory is no failed backup.
func TestCannotSync(t *testing.T) {
	t.Parallel()
	wrapped := func(e error) error {
		return fmt.Errorf("x: %w", &fs.PathError{Op: "sync", Path: "d", Err: e})
	}
	assert.True(t, cannotSync(wrapped(syscall.EINVAL)))
	assert.True(t, cannotSync(wrapped(syscall.ENOTSUP)))
	assert.False(t, cannotSync(wrapped(syscall.EIO)))
	assert.False(t, cannotSync(wrapped(syscall.ENOSPC)))
}

// A backup that cannot be written to disk is no backup.
func TestPublishFailures(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	require.Error(t, publish(filepath.Join(dir, "none"), filepath.Join(dir, "x")))
	tmp := filepath.Join(dir, "tmp")
	require.NoError(t, os.WriteFile(tmp, nil, 0o600))
	require.Error(t, publish(tmp, dir), "a directory cannot be replaced")

	// A directory without read permission takes the file but cannot be synced.
	locked := t.TempDir()
	require.NoError(t, os.WriteFile(tmp, nil, 0o600))
	require.NoError(t, os.Chmod(locked, 0o300))
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) })
	require.Error(t, publish(tmp, filepath.Join(locked, "x")))

	name := filepath.Join(dir, backupPrefix+"20261119-120000"+backupExt)
	assert.Equal(t, []string{name}, firstOfMonths([]string{"foreign", name}))
}
