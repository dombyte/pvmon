package derive

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/database"
	"github.com/dombyte/pvmon/internal/site"
	"github.com/dombyte/pvmon/internal/storage"
	"github.com/dombyte/pvmon/internal/util/clocktest"
)

// history is a real store that holds 1 kWh per energy series of a site for one day.
type history struct {
	st  *storage.Storage
	day time.Time
}

func newHistory(t *testing.T) history {
	t.Helper()
	ctx := context.Background()
	db, err := database.Open(ctx, filepath.Join(t.TempDir(), "pvmon.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, database.Migrate(ctx, db, nil, time.Unix(0, 0)))
	st, err := storage.New(db, berlin(t))
	require.NoError(t, err)
	return history{st, time.Date(2026, 11, 19, 0, 0, 0, 0, berlin(t))}
}

// write stores wh per energy series of s in the noon slot of the day after days.
func (h history) write(t *testing.T, s *site.Site, days int, wh float64) {
	t.Helper()
	ctx := context.Background()
	slot := Slot(h.day.AddDate(0, 0, days).Add(12 * time.Hour))
	var defs []storage.SeriesDef
	for _, si := range s.Series() {
		defs = append(defs, storage.SeriesDef{
			SeriesKey: storage.SeriesKey{Meter: si.Meter, Channel: si.Channel},
			Kind:      si.Kind, Origin: si.Origin, Hidden: si.Hidden, Unit: si.Unit,
			Class: storage.SeriesClass(si.Class),
		})
	}
	ids, err := h.st.Collector().EnsureSeries(ctx, slot, defs)
	require.NoError(t, err)
	b := storage.Batch{TodayStart: Slot(h.day.AddDate(0, 0, 10))}
	for _, d := range defs {
		id := ids[d.SeriesKey]
		switch {
		case d.Kind == site.KindEnergy:
			b.Energy = append(b.Energy, storage.EnergyBucket{SeriesID: id, Slot: slot, Wh: wh})
		case d.Channel == "power":
			b.Gauges = append(b.Gauges, storage.GaugeBucket{
				SeriesID: id, Slot: slot, Avg: wh, Min: wh, Max: wh, Cover: 900,
			})
		}
	}
	require.NoError(t, h.st.Collector().Flush(ctx, b))
}

// totals are the site quantities and the PV power of the first day of the history.
func (h history) totals(t *testing.T, s *site.Site) map[string]float64 {
	t.Helper()
	ctx := context.Background()
	svc, err := New(s, h.st.Read(), h.st.Derive(),
		clocktest.New(h.day.AddDate(0, 0, 10)), h.day.Location())
	require.NoError(t, err)
	out := map[string]float64{}
	names := []string{
		site.QuantityPV, site.QuantityGridIn, site.QuantityGridOut,
		site.QuantityConsumption, site.QuantityHouseRest,
	}
	for _, level := range []Level{LevelDay, LevelMonth, LevelYear, LevelTotal} {
		from := h.day
		if level == LevelTotal {
			from = h.day.AddDate(0, 0, 9) // "today", as the API asks
		}
		res, err := svc.Energy(ctx, names, level, from, from)
		require.NoError(t, err)
		for _, r := range res {
			require.NotNil(t, r.Values[0].Value.Value, "%s %s", level, r.Name)
			out[string(level)+" "+r.Name] = *r.Values[0].Value.Value
		}
	}
	g, err := svc.Gauge(ctx, []string{GaugeSitePV}, h.day, h.day)
	require.NoError(t, err)
	require.Len(t, g[0].Points, 1)
	out["gauge pv"] = g[0].Points[0].Avg
	return out
}

// A changed meter list must not change the past: removed, renamed, re-classed and
// replaced meters stay in the totals with what they counted as.
func TestPastTotalsSurviveConfigChanges(t *testing.T) {
	t.Parallel()
	grid := site.MeterSpec{Device: "meter", Source: "total", Critical: true}
	pv := site.MeterSpec{Device: "wr1", Source: "pv"}
	pv2 := site.MeterSpec{Device: "wr2", Source: "pv"}
	before := map[string]site.MeterSpec{
		"pv": pv, "pv2": pv2, "grid": grid,
		"wb": {Device: "warp", Source: "charger", Parent: "site"},
	}
	for name, after := range map[string]map[string]site.MeterSpec{
		"removed": {"pv": pv, "grid": grid},
		"renamed": {
			"roof": pv, "garage": pv2, "net": grid,
			"box": {Device: "warp", Source: "charger", Parent: "site"},
		},
		"other category": {
			"pv": pv, "pv2": pv2, "grid": grid,
			"wb": {Device: "warp", Source: "charger", Parent: "site", Category: "other"},
		},
		"other grid device": {
			"pv": pv, "pv2": pv2,
			"grid2": {Device: "wr1", Source: "grid", Critical: true},
			"wb":    {Device: "warp", Source: "charger", Parent: "site"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHistory(t)
			old := meterSite(t, before)
			h.write(t, old, 0, 1000)
			want := h.totals(t, old) // also warms the cache
			now := meterSite(t, after)
			h.write(t, now, 1, 10)
			got := h.totals(t, now)
			for _, k := range []string{
				"day site/pv", "day site/grid_in", "day site/consumption",
				"day site/house_rest", "gauge pv",
			} {
				assert.InDelta(t, want[k], got[k], 1e-9, k)
			}
			assert.Greater(t, got["total site/pv"], want["total site/pv"], "both generations")
			assert.Greater(t, got["month site/grid_in"], want["month site/grid_in"])
		})
	}
}

// meterSite is buildSite's devices with exactly these meters.
func meterSite(t *testing.T, meters map[string]site.MeterSpec) *site.Site {
	t.Helper()
	spec := siteSpec(t)
	spec.Meters = meters
	s, err := site.Build(spec)
	require.NoError(t, err)
	return s
}

// A dead grid meter replaced later: the days in between have no grid, not zero.
func TestPastGridGapStaysMissing(t *testing.T) {
	t.Parallel()
	pv := site.MeterSpec{Device: "wr1", Source: "pv"}
	h := newHistory(t)
	old := meterSite(t, map[string]site.MeterSpec{
		"pv": pv, "grid": {Device: "meter", Source: "total", Critical: true},
	})
	h.write(t, old, 0, 1000)
	now := meterSite(t, map[string]site.MeterSpec{
		"pv": pv, "grid2": {Device: "wr1", Source: "grid", Critical: true},
	})
	h.write(t, now, 2, 10)
	svc, err := New(now, h.st.Read(), h.st.Derive(),
		clocktest.New(h.day.AddDate(0, 0, 10)), h.day.Location())
	require.NoError(t, err)
	gap := h.day.AddDate(0, 0, 1)
	res, err := svc.Energy(context.Background(),
		[]string{site.QuantityConsumption}, LevelDay, gap, gap)
	require.NoError(t, err)
	assert.Nil(t, res[0].Values[0].Value.Value)
	assert.NotEmpty(t, res[0].Values[0].Missing)
}

// A removed meter whose buckets retention purged lives on in its carry.
func TestPastTotalsSurvivePurge(t *testing.T) {
	t.Parallel()
	grid := site.MeterSpec{Device: "meter", Source: "total", Critical: true}
	pv := site.MeterSpec{Device: "wr1", Source: "pv"}
	h := newHistory(t)
	h.write(t, meterSite(t, map[string]site.MeterSpec{
		"grid": grid, "pv": pv, "pv2": {Device: "wr2", Source: "pv"},
	}), 0, 1000)
	now := meterSite(t, map[string]site.MeterSpec{"grid": grid, "pv": pv})
	h.write(t, now, 40, 10)
	purged, err := h.st.Retention().Purge(context.Background(), h.day.AddDate(0, 0, 20))
	require.NoError(t, err)
	require.NotZero(t, purged)
	svc, err := New(now, h.st.Read(), h.st.Derive(),
		clocktest.New(h.day.AddDate(0, 0, 50)), h.day.Location())
	require.NoError(t, err)
	today := h.day.AddDate(0, 0, 50)
	res, err := svc.Energy(context.Background(), []string{site.QuantityPV}, LevelTotal,
		today, today)
	require.NoError(t, err)
	assert.InDelta(t, 2010, *res[0].Values[0].Value.Value, 1e-9)
}

// A report still shows the only PV system after it was removed, and 0 after that.
func TestPastQuantities(t *testing.T) {
	t.Parallel()
	grid := site.MeterSpec{Device: "meter", Source: "total", Critical: true}
	h := newHistory(t)
	old := meterSite(t, map[string]site.MeterSpec{
		"grid": grid, "pv": {Device: "wr1", Source: "pv"},
	})
	h.write(t, old, 0, 1000)
	removed := func(s *site.Site) bool {
		svc, err := New(s, h.st.Read(), h.st.Derive(),
			clocktest.New(h.day.AddDate(0, 0, 10)), h.day.Location())
		require.NoError(t, err)
		got, err := svc.PastQuantities(context.Background())
		require.NoError(t, err)
		return slices.Contains(got, site.QuantityPV)
	}
	assert.False(t, removed(old))
	now := meterSite(t, map[string]site.MeterSpec{"grid": grid})
	require.NoError(t, h.st.Collector().Retire(context.Background(),
		Slot(h.day.AddDate(0, 0, 1)), []storage.SeriesKey{{Meter: "grid"}}))
	assert.True(t, removed(now))
}
