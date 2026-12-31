package database

import (
	"fmt"
	"io/fs"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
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
