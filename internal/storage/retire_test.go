package storage

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A meter that leaves and comes back starts a new series without the old counter, so the
// time it was away is neither counted twice nor reported as missing.
func TestRetire(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := newStorage(t)
	c := s.Collector()
	def := func(meter, channel string, hidden bool) SeriesDef {
		return SeriesDef{
			SeriesKey: SeriesKey{meter, channel}, Kind: 2, Origin: 1, Unit: "Wh",
			Hidden: hidden,
		}
	}
	a := SeriesKey{"a", "energy_in"}
	defs := []SeriesDef{
		def("a", "energy_in", false), def("a", "raw", true),
		def("b", "energy_in", false), def("b", "gone", false),
	}
	const slot = minClockSlot + 100
	ids, err := c.EnsureSeries(ctx, slot, defs)
	require.NoError(t, err)
	raw := 5.0
	require.NoError(t, c.Flush(ctx, Batch{Counters: []CounterState{
		{SeriesID: ids[a], Raw: &raw, At: 1, Seen: 1},
	}}))
	require.NoError(t, c.Retire(ctx, slot+1, []SeriesKey{{"b", "energy_in"}}))
	active := func(meter, channel string) bool {
		_, err := c.SeriesID(ctx, SeriesKey{meter, channel})
		return err == nil
	}
	assert.False(t, active("a", "energy_in"))
	assert.False(t, active("a", "raw"), "hidden inputs of a removed meter too")
	assert.False(t, active("b", "gone"))
	assert.True(t, active("b", "energy_in"))

	again, err := c.EnsureSeries(ctx, slot, defs[:1])
	require.NoError(t, err, "back within the slot it began in")
	assert.NotEqual(t, ids[a], again[a])
	states, err := c.CounterStates(ctx, []int64{ids[a], again[a]})
	require.NoError(t, err)
	assert.Empty(t, states)
}

// A clock behind the data must not re-class it; an import goes before every change.
func TestClassChangeBehindData(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, db := newStorage(t)
	c := s.Collector()
	key := SeriesKey{"wb", "energy_in"}
	def := func(category string) []SeriesDef {
		return []SeriesDef{{
			SeriesKey: key, Kind: 2, Origin: 1, Unit: "Wh",
			Class: SeriesClass{Role: "consumer", Category: category},
		}}
	}
	const slot = minClockSlot + 100
	ids, err := c.EnsureSeries(ctx, slot, def("wallbox"))
	require.NoError(t, err)
	require.NoError(t, c.Flush(ctx, Batch{Energy: []EnergyBucket{
		{SeriesID: ids[key], Slot: slot + 5, Wh: 1},
	}}))
	next, err := c.EnsureSeries(ctx, slot-50, def("other"))
	require.NoError(t, err)
	assert.NotEqual(t, ids[key], next[key])
	var from int64
	require.NoError(t, db.QueryRowContext(ctx, `SELECT active_from FROM series WHERE id=?`,
		next[key]).Scan(&from))
	assert.Equal(t, int64(slot+6), from)
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { require.NoError(t, tx.Rollback()) }()
	oldest, err := oldestSeries(ctx, tx, slot, def("other")[0])
	require.NoError(t, err)
	assert.Equal(t, ids[key], oldest)
}

// An import after a rename would blank the time before it, so it is refused; a series of
// an unset clock begins with its data.
func TestImportAfterRenameAndUnsetClock(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, db := newStorage(t)
	c := s.Collector()
	def := func(meter string) SeriesDef {
		return SeriesDef{
			SeriesKey: SeriesKey{meter, "energy_out"}, Kind: 2, Origin: 1, Unit: "Wh",
			Class: SeriesClass{Role: "pv"},
		}
	}
	const slot = minClockSlot + 100
	ids, err := c.EnsureSeries(ctx, slot, []SeriesDef{def("pv")})
	require.NoError(t, err)
	require.NoError(t, c.Flush(ctx, Batch{Energy: []EnergyBucket{
		{SeriesID: ids[def("pv").SeriesKey], Slot: slot, Wh: 1},
	}}))
	require.NoError(t, c.Retire(ctx, slot+1, []SeriesKey{{"roof", "energy_out"}}))
	renamed, err := c.EnsureSeries(ctx, 5, []SeriesDef{def("roof")})
	require.NoError(t, err)
	id := renamed[def("roof").SeriesKey]
	require.NoError(t, c.Flush(ctx, Batch{Energy: []EnergyBucket{
		{SeriesID: id, Slot: slot + 2, Wh: 1},
	}}))
	from, err := s.Read().ActiveFrom(ctx, []int64{id})
	require.NoError(t, err)
	assert.Equal(t, int64(slot+2), from[id])

	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { require.NoError(t, tx.Rollback()) }()
	_, err = oldestSeries(ctx, tx, 10, def("roof"))
	require.ErrorIs(t, err, ErrMeterChanged)
	_, err = oldestSeries(ctx, tx, 10, def("pv"))
	require.NoError(t, err, "the renamed meter itself can still take it")
}
