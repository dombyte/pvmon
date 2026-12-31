package derive

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/site"
	"github.com/dombyte/pvmon/internal/storage"
	"github.com/dombyte/pvmon/internal/util/clocktest"
)

var (
	gridSpec = site.MeterSpec{Device: "meter", Source: "total", Critical: true}
	pvSpec   = site.MeterSpec{Device: "wr1", Source: "pv"}
	pv2Spec  = site.MeterSpec{Device: "wr2", Source: "pv"}
)

// perDay is the energy each series gets on a filled day.
var perDay = map[string]float64{
	"pv/energy_out": 960, "pv2/energy_out": 480, "grid/energy_in": 192,
	"grid/energy_out": 480, "wb/energy_in": 288,
}

// dayN is midnight of the n-th day of the history.
func (h history) dayN(n int) time.Time { return h.day.AddDate(0, 0, n) }

// series creates the series of s from the day n on.
func (h history) series(t *testing.T, s *site.Site, n int) map[storage.SeriesKey]int64 {
	t.Helper()
	var defs []storage.SeriesDef
	for _, si := range s.Series() {
		defs = append(defs, storage.SeriesDef{
			SeriesKey: storage.SeriesKey{Meter: si.Meter, Channel: si.Channel},
			Kind:      si.Kind, Origin: si.Origin, Hidden: si.Hidden, Unit: si.Unit,
			Class: storage.SeriesClass(si.Class),
		})
	}
	ids, err := h.st.Collector().EnsureSeries(context.Background(), Slot(h.dayN(n)), defs)
	require.NoError(t, err)
	return ids
}

// fill writes every slot of the days [from, to) of the series, without those of silent.
func (h history) fill(t *testing.T, ids map[storage.SeriesKey]int64, from, to int,
	silent ...string,
) {
	t.Helper()
	b := storage.Batch{TodayStart: Slot(h.dayN(to))}
	for k, id := range ids {
		wh, ok := perDay[k.Meter+"/"+k.Channel]
		if !ok || slices.Contains(silent, k.Meter) {
			continue
		}
		for slot := Slot(h.dayN(from)); slot < Slot(h.dayN(to)); slot++ {
			b.Energy = append(b.Energy,
				storage.EnergyBucket{SeriesID: id, Slot: slot, Wh: wh / 96})
		}
	}
	require.NoError(t, h.st.Collector().Flush(context.Background(), b))
}

// value is the period of name that holds the day n, seen on the day now.
func (h history) value(t *testing.T, s *site.Site, now int, level Level, n int, name string,
) PeriodValue {
	t.Helper()
	svc, err := New(s, h.st.Read(), h.st.Derive(), clocktest.New(h.dayN(now)),
		h.day.Location())
	require.NoError(t, err)
	res, err := svc.Energy(context.Background(), []string{name}, level, h.dayN(n), h.dayN(n))
	require.NoError(t, err)
	return res[0].Values[0]
}

func assertWh(t *testing.T, want float64, v PeriodValue) {
	t.Helper()
	require.NotNil(t, v.Value.Value)
	assert.InDelta(t, want, *v.Value.Value, 1e-6)
}

func (h history) retire(t *testing.T, s *site.Site, n int) {
	t.Helper()
	var keys []storage.SeriesKey
	for _, si := range s.Series() {
		keys = append(keys, storage.SeriesKey{Meter: si.Meter, Channel: si.Channel})
	}
	require.NoError(t, h.st.Collector().Retire(context.Background(), Slot(h.dayN(n)), keys))
}

func TestPurgedRemovedMeterDoesNotBlankTheYear(t *testing.T) {
	t.Parallel()
	h := newHistory(t)
	two := meterSite(t, map[string]site.MeterSpec{"pv": pvSpec, "pv2": pv2Spec, "grid": gridSpec})
	one := meterSite(t, map[string]site.MeterSpec{"pv": pvSpec, "grid": gridSpec})
	h.fill(t, h.series(t, two, 0), 0, 2)
	h.retire(t, one, 2)
	h.fill(t, h.series(t, one, 2), 2, 5)
	_, err := h.st.Retention().Purge(context.Background(), h.dayN(3))
	require.NoError(t, err)
	v := h.value(t, one, 5, LevelYear, 3, site.QuantityPV)
	assertWh(t, 2*960, v)
}

func TestRemovedDeadMeterKeepsItsMissingDays(t *testing.T) {
	t.Parallel()
	h := newHistory(t)
	two := meterSite(t, map[string]site.MeterSpec{"pv": pvSpec, "pv2": pv2Spec, "grid": gridSpec})
	one := meterSite(t, map[string]site.MeterSpec{"pv": pvSpec, "grid": gridSpec})
	ids := h.series(t, two, 0)
	h.fill(t, ids, 0, 2)
	h.fill(t, ids, 2, 5, "pv2")
	h.retire(t, one, 5)
	v := h.value(t, one, 5, LevelDay, 3, site.QuantityPV)
	assert.False(t, v.Complete)
	assert.NotEmpty(t, v.Missing)
}

func TestCategoryChangeKeepsOwnHistory(t *testing.T) {
	t.Parallel()
	h := newHistory(t)
	with := func(category string) *site.Site {
		return meterSite(t, map[string]site.MeterSpec{
			"pv": pvSpec, "grid": gridSpec,
			"wb": {Device: "warp", Source: "charger", Parent: "site", Category: category},
		})
	}
	h.fill(t, h.series(t, with("wallbox"), 0), 0, 2)
	now := with("other")
	h.fill(t, h.series(t, now, 2), 2, 3)
	assertWh(t, 3*288, h.value(t, now, 3, LevelTotal, 3, "wb/energy_in"))
	assertWh(t, 288, h.value(t, now, 3, LevelDay, 1, "wb/energy_in"))
}

// A meter that was added and has not answered yet counts 0 beside the others; one that did
// not exist yet leaves its quantity without a value and without a missing day.
func TestAddedMeterDoesNotBlankTotals(t *testing.T) {
	t.Parallel()
	h := newHistory(t)
	one := meterSite(t, map[string]site.MeterSpec{"pv": pvSpec, "grid": gridSpec})
	h.fill(t, h.series(t, one, 0), 0, 3)
	two := meterSite(t, map[string]site.MeterSpec{
		"pv": pvSpec, "pv2": pv2Spec, "grid": gridSpec,
		"bat": {Device: "wr1", Source: "battery"},
	})
	h.series(t, two, 2)
	v := h.value(t, two, 3, LevelMonth, 2, site.QuantityConsumption)
	require.NotNil(t, v.Value.Value)
	assert.False(t, v.Complete)
	before := h.value(t, two, 3, LevelDay, 0, site.QuantityBatteryIn)
	assert.Nil(t, before.Value.Value)
	assert.Empty(t, before.Missing)
}

// A day that only some meters have shifts a balance, so a day or month shows none. A year
// keeps it, and a sum keeps what is there.
func TestBalanceNeedsTheSameDays(t *testing.T) {
	t.Parallel()
	h := newHistory(t)
	s := meterSite(t, map[string]site.MeterSpec{"pv": pvSpec, "grid": gridSpec})
	ids := h.series(t, s, 0)
	h.fill(t, ids, 0, 1)
	h.fill(t, ids, 1, 2, "grid")
	h.fill(t, ids, 2, 4)
	for _, name := range []string{site.QuantityConsumption, "site/self_sufficiency"} {
		month := h.value(t, s, 4, LevelMonth, 0, name)
		assert.Nil(t, month.Value.Value, name)
		assert.NotEmpty(t, month.Missing, name)
		assert.NotNil(t, h.value(t, s, 4, LevelYear, 0, name).Value.Value, name)
		assert.NotNil(t, h.value(t, s, 4, LevelDay, 0, name).Value.Value, name)
	}
	assertWh(t, 4*960, h.value(t, s, 4, LevelMonth, 0, site.QuantityPV))
}

// A running day without data of a sleeping meter does not hide the month.
func TestRunningDayDoesNotBlankTheBalance(t *testing.T) {
	t.Parallel()
	h := newHistory(t)
	s := meterSite(t, map[string]site.MeterSpec{"pv": pvSpec, "grid": gridSpec})
	ids := h.series(t, s, 0)
	h.fill(t, ids, 0, 2)
	svc, err := New(s, h.st.Read(), h.st.Derive(),
		clocktest.New(h.dayN(2).Add(time.Hour)), h.day.Location())
	require.NoError(t, err)
	res, err := svc.Energy(context.Background(), []string{site.QuantityConsumption},
		LevelMonth, h.day, h.day)
	require.NoError(t, err)
	assert.NotNil(t, res[0].Values[0].Value.Value)
}
