package collector

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/storage"
)

func TestAccumulatorSpans(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	a := NewAccumulator()
	// Inside one slot the time is known well enough: the bucket takes it.
	a.AddSpan(1, Energy{Wh: 5, From: t0, To: t0.Add(15 * time.Minute)})
	b := a.Batch(0)
	assert.Empty(t, b.Spans)
	require.Len(t, b.Energy, 1)
	assert.InDelta(t, 5, b.Energy[0].Wh, 1e-9)

	e := Energy{Wh: 30, From: t0, To: t0.Add(40 * time.Minute)}
	a.AddSpan(1, e)
	b = a.Batch(0)
	want := []storage.Span{{SeriesID: 1, First: Slot(t0), Last: Slot(t0) + 2, Wh: 30}}
	assert.Equal(t, want, b.Spans)
	require.Len(t, b.Energy, 3)
	for _, row := range b.Energy {
		assert.Zero(t, row.Wh)
		assert.Equal(t, storage.FlagUnplaced, row.Flags)
	}
	assert.True(t, a.Empty())
	a.Restore(b) // the flush failed
	assert.False(t, a.Empty())
	assert.Equal(t, want, a.Batch(0).Spans, "a failed flush loses no span")
}
