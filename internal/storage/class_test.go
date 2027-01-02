package storage

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A series keeps what it counted as: another class is a new series that goes on with the
// counter, and the old one stays readable.
func TestSeriesClass(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := newStorage(t)
	c := s.Collector()
	key := SeriesKey{"wb", "energy_in"}
	def := func(category string) []SeriesDef {
		d := SeriesDef{SeriesKey: key, Kind: 2, Origin: 1, Unit: "Wh"}
		if category != "?" {
			d.Class = SeriesClass{Role: "consumer", Category: category}
		}
		return []SeriesDef{d}
	}
	const slot = minClockSlot + 100
	ensure := func(at int64, category string) int64 {
		ids, err := c.EnsureSeries(ctx, at, def(category))
		require.NoError(t, err)
		return ids[key]
	}
	first := ensure(slot, "?")
	raw := 5.0
	require.NoError(t, c.Flush(ctx, Batch{
		Energy:   []EnergyBucket{{SeriesID: first, Slot: slot, Wh: 1}},
		Counters: []CounterState{{SeriesID: first, Raw: &raw, At: 1, Seen: 1}},
	}))
	got, err := s.Read().ClassedSeries(ctx)
	require.NoError(t, err)
	assert.Empty(t, got, "an unknown class counts nowhere")
	assert.Equal(t, first, ensure(slot+1, "wallbox"), "an unknown class is filled in")
	assert.Equal(t, first, ensure(slot+2, "wallbox"))
	second := ensure(slot+3, "other")
	assert.NotEqual(t, first, second)
	assert.Equal(t, second, ensure(slot+3, "wallbox"), "no data to keep apart yet")

	states, err := c.CounterStates(ctx, []int64{first, second})
	require.NoError(t, err)
	assert.Equal(t, raw, *states[second].Raw)
	assert.NotContains(t, states, first)
	got, err = s.Read().ClassedSeries(ctx)
	require.NoError(t, err)
	assert.Equal(t, []StoredSeries{{
		ID: first, SeriesKey: key, Closed: true, Last: slot, Until: slot + 3,
		Class: SeriesClass{Role: "consumer", Category: "wallbox"},
	}}, got, "a series without data is left out")
}
