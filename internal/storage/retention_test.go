package storage

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A purge that fails at any of its writes deletes and carries nothing.
func TestPurgeIsAtomic(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, on := range []string{
		"INSERT ON carry", "DELETE ON b15_energy", "DELETE ON b15_gauge",
		"DELETE ON unplaced_energy", "DELETE ON status_event", "DELETE ON audit_log",
		"DELETE ON derived_cache", "INSERT ON meta",
	} {
		t.Run(on, func(t *testing.T) {
			t.Parallel()
			s, db := newStorage(t)
			cut := t0.Add(48 * time.Hour)
			ids, err := s.Collector().EnsureSeries(ctx, 0,
				[]SeriesDef{{SeriesKey: SeriesKey{"pv", "energy_out"}, Kind: 2, Unit: "Wh"}})
			require.NoError(t, err)
			id := ids[SeriesKey{"pv", "energy_out"}]
			old := t0.Unix() / SlotSeconds
			require.NoError(t, s.Collector().Flush(ctx, Batch{
				Energy: []EnergyBucket{{SeriesID: id, Slot: old, Wh: 5}},
				Gauges: []GaugeBucket{{SeriesID: id, Slot: old, Cover: 900}},
				Spans:  []Span{{SeriesID: id, First: old, Last: old + 1, Wh: 2}},
			}))
			require.NoError(t, s.Collector().AddStatus(ctx, []StatusEvent{
				{Device: "d", Register: "r", At: 1, Code: 1},
				{Device: "d", Register: "r", At: 2, Code: 2},
			}))
			require.NoError(t, s.Auth().AddAudit(ctx, AuditEntry{At: 1, Action: "login"}))
			day := "Europe/Berlin|pv/energy_out|day|2000-01-01"
			require.NoError(t, s.Derive().CachePut(ctx, s.Derive().CacheGen(),
				map[string]string{day: "{}"}))
			_, err = db.ExecContext(ctx, `CREATE TRIGGER fail BEFORE `+on+
				` BEGIN SELECT RAISE(ABORT, 'boom'); END`)
			require.NoError(t, err)

			_, err = s.Retention().Purge(ctx, cut)
			require.ErrorContains(t, err, "boom")
			var n int
			require.NoError(t, db.QueryRowContext(ctx, `SELECT
				(SELECT count(*) FROM b15_energy) + (SELECT count(*) FROM b15_gauge) +
				(SELECT count(*) FROM unplaced_energy) + (SELECT count(*) FROM status_event) +
				(SELECT count(*) FROM audit_log) + (SELECT count(*) FROM derived_cache)`).Scan(&n))
			assert.Equal(t, 7, n)
			require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM carry`).Scan(&n))
			assert.Zero(t, n)

			_, err = db.ExecContext(ctx, `DROP TRIGGER fail`)
			require.NoError(t, err)
			rows, err := s.Retention().Purge(ctx, cut)
			require.NoError(t, err)
			assert.Equal(t, int64(5), rows)
			carry, err := s.Read().Carry(ctx, []int64{id})
			require.NoError(t, err)
			assert.InDelta(t, 7, carry[id], 1e-9)
		})
	}
}

func TestRetentionHasData(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, db := newStorage(t)
	found, err := s.Retention().HasData(ctx, 0, 10)
	require.NoError(t, err)
	assert.False(t, found)
	require.NoError(t, db.Close())
	_, err = s.Retention().HasData(ctx, 0, 10)
	require.Error(t, err)
	_, err = s.Retention().Purge(ctx, t0)
	require.Error(t, err)
}

// A reader that computed a sum before the purge must not cache it afterwards.
func TestCachePutAfterPurge(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := newStorage(t)
	key := SeriesKey{"pv", "energy_out"}
	ids, err := s.Collector().EnsureSeries(ctx, 0, []SeriesDef{{SeriesKey: key, Kind: 2}})
	require.NoError(t, err)
	require.NoError(t, s.Collector().Flush(ctx, Batch{
		Energy: []EnergyBucket{{SeriesID: ids[key], Slot: 10, Wh: 5}},
	}))
	gen := s.Derive().CacheGen()
	_, err = s.Retention().Purge(ctx, t0)
	require.NoError(t, err)
	month := "Europe/Berlin|pv/energy_out|month|2026-11"
	require.NoError(t, s.Derive().CachePut(ctx, gen, map[string]string{month: "{}"}))
	got, err := s.Derive().CacheGet(ctx, []string{month})
	require.NoError(t, err)
	assert.Empty(t, got)
}
