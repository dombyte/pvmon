package collector

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// A drained accumulator has nothing left to write; a restored batch has its marks again.
func TestBatchDrainsReplayedMarks(t *testing.T) {
	t.Parallel()
	a := NewAccumulator()
	a.Replayed("d", 2)
	b := a.Batch(0)
	assert.True(t, a.Empty())
	a.Restore(b)
	assert.Equal(t, b.Replayed, a.Batch(0).Replayed)
}
