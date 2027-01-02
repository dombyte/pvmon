package storage

import (
	"context"
	"database/sql"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/util"
)

// correctionFixture holds two quarter hours of a grid meter and one outage span.
func correctionFixture(t *testing.T) (*Storage, *sql.DB, int64, map[SeriesKey]int64) {
	t.Helper()
	ctx := context.Background()
	s, db := newStorage(t)
	old := t0.Unix() / SlotSeconds
	in, out, power := SeriesKey{"grid", "energy_in"}, SeriesKey{"grid", "energy_out"},
		SeriesKey{"grid", "power"}
	ids, err := s.Collector().EnsureSeries(ctx, old, []SeriesDef{
		{SeriesKey: in, Kind: 2, Unit: "Wh"},
		{SeriesKey: out, Kind: 2, Unit: "Wh"},
		{SeriesKey: power, Kind: 1, Unit: "W"},
	})
	require.NoError(t, err)
	require.NoError(t, s.Collector().Flush(ctx, Batch{
		Energy: []EnergyBucket{
			{SeriesID: ids[in], Slot: old, Wh: 100},
			{SeriesID: ids[out], Slot: old, Wh: 30},
			{SeriesID: ids[in], Slot: old + 1, Wh: 7},
		},
		Gauges: []GaugeBucket{{
			SeriesID: ids[power], Slot: old, Avg: 2, Min: -1, Max: 5,
			Cover: 900,
		}},
		Spans: []Span{{SeriesID: ids[in], First: old + 2, Last: old + 3, Wh: 4}},
	}))
	return s, db, old, ids
}

func count(t *testing.T, db *sql.DB, query string, args ...any) int64 {
	t.Helper()
	var n int64
	require.NoError(t, db.QueryRowContext(context.Background(), query, args...).Scan(&n))
	return n
}

func TestSwap(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, db, old, ids := correctionFixture(t)
	in, out := ids[SeriesKey{"grid", "energy_in"}], ids[SeriesKey{"grid", "energy_out"}]
	cor := Correction{Meter: "grid", Swap: true, From: old, To: old + 4}
	sums, err := s.Correction().Preview(ctx, cor)
	require.NoError(t, err)
	assert.Equal(t, []ChannelSum{
		{Channel: "energy_in", Buckets: 2, Wh: 107, Spans: 1, SpanWh: 4},
		{Channel: "energy_out", Buckets: 1, Wh: 30},
		{Channel: "power", Gauges: 1},
	}, sums)

	require.NoError(t, s.Correction().Correct(ctx, cor, AuditEntry{At: 1, Action: "data_swap"}))
	sum := `SELECT coalesce(sum(wh),0) FROM b15_energy WHERE series_id=?`
	assert.Equal(t, int64(30_000), count(t, db, sum, in))
	assert.Equal(t, int64(107_000), count(t, db, sum, out))
	assert.Equal(t, int64(1), count(t, db,
		`SELECT count(*) FROM unplaced_energy WHERE series_id=?`, out))
	assert.Equal(t, int64(1), count(t, db, `SELECT count(*) FROM b15_gauge
		WHERE avg=-2000 AND min=-5000 AND max=1000`))
	assert.Equal(t, int64(1), count(t, db, `SELECT count(*) FROM audit_log`))
}

func TestExclude(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, db, old, _ := correctionFixture(t)
	// The range covers only a part of the span: the whole span goes.
	cor := Correction{Meter: "grid", Channel: "energy_in", From: old + 1, To: old + 3}
	require.NoError(t, s.Derive().CachePut(ctx, s.Derive().CacheGen(),
		map[string]string{"Europe/Berlin|grid/energy_in|day|2026-11-19": "{}"}))
	require.Equal(t, int64(1), count(t, db, `SELECT count(*) FROM derived_cache`))
	require.NoError(t, s.Correction().Correct(ctx, cor, AuditEntry{At: 1}))
	assert.Zero(t, count(t, db, `SELECT count(*) FROM derived_cache`), "holds the old sums")
	assert.Equal(t, int64(2), count(t, db, `SELECT count(*) FROM b15_energy`))
	assert.Zero(t, count(t, db, `SELECT count(*) FROM unplaced_energy`))
	assert.Equal(t, int64(1), count(t, db, `SELECT count(*) FROM b15_gauge`))
}

// The span goes as a whole, so the slot it covered outside the range becomes a gap.
func TestExcludeMarksGapOutsideRange(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, db, old, ids := correctionFixture(t)
	in := ids[SeriesKey{"grid", "energy_in"}]
	require.NoError(t, s.Collector().Flush(ctx, Batch{
		Energy: []EnergyBucket{
			{SeriesID: in, Slot: old + 2, Wh: 1, Flags: FlagUnplaced},
			{SeriesID: in, Slot: old + 10, Flags: FlagUnplaced},
		},
		Spans: []Span{{SeriesID: in, First: old + 10, Last: old + 200, Wh: 9}},
	}))
	require.NoError(t, s.Correction().Correct(ctx, Correction{
		Meter: "grid", Channel: "energy_in", From: old + 100, To: old + 101,
	}, AuditEntry{At: 1}))
	assert.Zero(t, count(t, db, `SELECT count(*) FROM b15_energy WHERE slot = ?`, old+10),
		"an empty row of the span would read as 0 kWh")
	cor := Correction{Meter: "grid", Channel: "energy_in", From: old + 3, To: old + 4}
	require.NoError(t, s.Correction().Correct(ctx, cor, AuditEntry{At: 1}))
	assert.Equal(t, int64(1), count(t, db, `SELECT count(*) FROM b15_energy
		WHERE slot = ? AND flags & 2 <> 0`, old+2))
	assert.Equal(t, int64(1), count(t, db,
		`SELECT count(*) FROM b15_energy WHERE flags & 2 <> 0`))
}

func TestCorrectionRefusesWhatItCannotSplit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, db, old, ids := correctionFixture(t)
	in := ids[SeriesKey{"grid", "energy_in"}]
	_, err := db.ExecContext(ctx, `INSERT INTO carry(key, wh, before_slot) VALUES(?, 5, ?)`,
		strconv.FormatInt(in, 10), old)
	require.NoError(t, err)
	midnight := util.Midnight(time.Unix(old*SlotSeconds, 0), s.loc).Unix() / SlotSeconds
	cor := Correction{Meter: "grid", Channel: "energy_in", From: midnight - 1, To: old + 1}
	_, err = s.Correction().Preview(ctx, cor)
	require.ErrorIs(t, err, ErrCarried)
	cor.From = midnight
	_, err = s.Correction().Preview(ctx, cor)
	require.NoError(t, err, "the day on which the carry ends")

	// An imported day is one bucket in its last slot.
	day := util.Midnight(t0, s.loc).AddDate(0, 0, 3)
	slot := func(hours int) int64 {
		return day.Add(time.Duration(hours)*time.Hour).Unix() / SlotSeconds
	}
	require.NoError(t, s.Collector().Flush(ctx, Batch{Energy: []EnergyBucket{
		{
			SeriesID: in, Slot: day.AddDate(0, 0, 1).Unix()/SlotSeconds - 1, Wh: 1,
			Flags: FlagImported,
		},
	}}))
	cor.From, cor.To = slot(0), slot(12)
	_, err = s.Correction().Preview(ctx, cor)
	require.ErrorIs(t, err, ErrImportedDay)
	cor.From, cor.To = slot(12), slot(24)
	_, err = s.Correction().Preview(ctx, cor)
	require.ErrorIs(t, err, ErrImportedDay)
	cor.From = slot(0)
	_, err = s.Correction().Preview(ctx, cor)
	require.NoError(t, err)
}

func TestCorrectionRefused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, db, old, _ := correctionFixture(t)
	_, err := s.Correction().Preview(ctx,
		Correction{Meter: "pv", Channel: "energy_out", From: old, To: old + 1})
	require.ErrorIs(t, err, ErrNoSeries)
	crossing := Correction{Meter: "grid", Swap: true, From: old, To: old + 3}
	require.ErrorIs(t, s.Correction().Correct(ctx, crossing, AuditEntry{At: 1}), ErrSpanCrosses)
	_, err = db.ExecContext(ctx, `INSERT INTO series(meter_id, channel, kind, origin, unit,
		active_from) VALUES('grid', 'energy_in', 2, 1, 'Wh', 1)`)
	require.NoError(t, err)
	_, err = s.Correction().Preview(ctx, crossing)
	require.ErrorIs(t, err, ErrSpanCrosses, "a series without data in the range is ignored")
	empty := Correction{Meter: "grid", Swap: true, From: old + 100, To: old + 101}
	_, err = s.Correction().Preview(ctx, empty)
	require.ErrorIs(t, err, ErrManySeries, "no data tells which generation receives rows")
	_, err = db.ExecContext(ctx, `INSERT INTO b15_energy(series_id, slot, wh)
		VALUES((SELECT max(id) FROM series), ?, 1)`, old)
	require.NoError(t, err)
	_, err = s.Correction().Preview(ctx, crossing)
	require.ErrorIs(t, err, ErrManySeries)
	assert.Zero(t, count(t, db, `SELECT count(*) FROM audit_log`))
}
