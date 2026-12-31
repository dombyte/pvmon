package storage

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReclassify(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, db := newStorage(t)
	def := func(meter, role, category string) SeriesDef {
		return SeriesDef{
			SeriesKey: SeriesKey{meter, "energy_in"}, Kind: 2, Origin: 1, Unit: "Wh",
			Class: SeriesClass{Role: role, Category: category},
		}
	}
	ids, err := s.Collector().EnsureSeries(ctx, 100, []SeriesDef{
		def("wb", "consumer", "other"), def("grid", "grid", ""),
	})
	require.NoError(t, err)
	require.NoError(t, s.Collector().Flush(ctx, Batch{Energy: []EnergyBucket{
		{SeriesID: ids[SeriesKey{"wb", "energy_in"}], Slot: 100, Wh: 1},
	}}))
	_, err = s.Collector().EnsureSeries(ctx, 200,
		[]SeriesDef{def("wb", "consumer", "wallbox")})
	require.NoError(t, err)
	c := s.Correction()
	want := SeriesClass{Role: "consumer", Category: "wallbox"}
	got, err := c.Reclassify(ctx, "wb", want, nil)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "other", got[0].Class.Category)

	got, err = c.Reclassify(ctx, "wb", want, &AuditEntry{Actor: "cli", Action: "x"})
	require.NoError(t, err)
	assert.Len(t, got, 1)
	got, err = c.Reclassify(ctx, "wb", want, &AuditEntry{Actor: "cli", Action: "x"})
	require.NoError(t, err)
	assert.Empty(t, got)
	var n int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM audit_log`).Scan(&n))
	assert.Equal(t, 1, n)

	_, err = c.Reclassify(ctx, "grid", want, nil)
	require.ErrorIs(t, err, ErrGridClass)
	_, err = c.Reclassify(ctx, "nope", want, nil)
	require.ErrorIs(t, err, ErrNoSeries)
}
