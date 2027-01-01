//go:build linux

package util

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// Without a boot ID or a time since the boot, waiting readings still have both.
func TestMachineWithoutKernelInfo(t *testing.T) {
	t.Parallel()
	assert.Empty(t, readID(t.TempDir()+"/none"))
	m := realClock{start: time.Unix(0, 0), boot: "b"}.complete(Machine{})
	assert.Equal(t, "b", m.Boot)
	assert.Positive(t, m.Up)
}
