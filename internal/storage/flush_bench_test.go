package storage

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/database"
)

// BenchmarkFlush is the write of one slot of a site with 20 energy and 20 gauge series.
func BenchmarkFlush(b *testing.B) {
	ctx := context.Background()
	db, err := database.Open(ctx, filepath.Join(b.TempDir(), "pvmon.db"))
	require.NoError(b, err)
	defer db.Close()
	require.NoError(b, database.Migrate(ctx, db, nil, time.Unix(0, 0)))
	s, err := New(db, time.UTC)
	require.NoError(b, err)
	batch := func(slot int64) Batch {
		out := Batch{TodayStart: slot}
		for id := int64(1); id <= 20; id++ {
			raw := float64(slot)
			out.Energy = append(out.Energy, EnergyBucket{SeriesID: id, Slot: slot, Wh: 12.5})
			out.Gauges = append(out.Gauges,
				GaugeBucket{SeriesID: id + 20, Slot: slot, Avg: 1, Max: 2, Cover: 900})
			out.Counters = append(out.Counters, CounterState{SeriesID: id, Raw: &raw, At: 1})
		}
		return out
	}
	var slot int64 = minClockSlot
	for b.Loop() {
		slot++
		require.NoError(b, s.Collector().Flush(ctx, batch(slot)))
	}
}
