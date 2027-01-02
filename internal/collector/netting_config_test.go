package collector_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/collector"
	"github.com/dombyte/pvmon/internal/site"
	"github.com/dombyte/pvmon/internal/storage"
)

// idSpy records the series IDs of every flushed energy bucket.
type idSpy struct {
	storage.CollectorStore
	ids map[int64]bool
}

func (s idSpy) Flush(ctx context.Context, b storage.Batch) error {
	for _, e := range b.Energy {
		s.ids[e.SeriesID] = true
	}
	return s.CollectorStore.Flush(ctx, b)
}

// countingSource moves both counters, 101 by 10 Wh and 102 by 1 Wh per minute.
func countingSource(e *env) *fnSource {
	return &fnSource{clock: e.clock, f: func(now time.Time) (map[int]uint16, error) {
		m := uint16(now.Sub(moreStart).Minutes())
		return map[int]uint16{101: 1000 + 10*m, 102: 1000 + m, 103: 100, 104: 0, 105: 500}, nil
	}}
}

// A channel with history: false has no series. Netting and shares booked it as series 0,
// which the database accepts without an error.
func TestHistoryFalseBooksNoSeriesZero(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		yaml   string
		meters []string
	}{
		"netted direction": {yaml: `  grid:
    role: grid
    channels:
      power: { addr: 104, type: i32, unit: W }
      energy_in: { addr: 101, type: u16, unit: Wh, counter: lifetime, history: false }
      energy_out: { addr: 102, type: u16, unit: Wh, counter: lifetime }
`, meters: []string{"grid"}},
		"share": {yaml: `  grid:
    role: grid
    channels:
      energy_in: { addr: 101, type: u16, unit: Wh, counter: lifetime }
      energy_out: { addr: 102, type: u16, unit: Wh, counter: lifetime }
  pv:
    role: pv
    channels:
      energy_out: { addr: 103, type: u16, unit: Wh, counter: lifetime }
  pv1:
    role: pv
    channels:
      power: { addr: 105, type: u16, unit: W }
      energy_out: { derive: share, of: pv.energy_out, by: power, history: false }
`, meters: []string{"grid", "pv1"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t, moreStart)
			s := oneDevice(t, profHead+c.yaml, site.DeviceSpec{Unit: 1, Netting: "app"},
				c.meters...)
			spy := idSpy{CollectorStore: e.store.Collector(), ids: map[int64]bool{}}
			srcs := map[string]collector.Source{"d1": countingSource(e)}
			e.runStopped(t, e.buildWith(t, spy, s, srcs), minutes(30))
			assert.NotEmpty(t, spy.ids)
			assert.NotContains(t, spy.ids, int64(0))
		})
	}
}

// netting: app with one counter booked nothing at all: there is nothing to net it against.
func TestNettingWithOneCounterBooksIt(t *testing.T) {
	t.Parallel()
	e := newEnv(t, moreStart)
	s := oneDevice(t, profHead+`  grid:
    role: grid
    channels:
      power: { addr: 104, type: i32, unit: W }
      energy_in: { addr: 101, type: u16, unit: Wh, counter: lifetime }
`, site.DeviceSpec{Unit: 1, Netting: "app"}, "grid")
	e.runStopped(t, e.build(t, s, map[string]collector.Source{"d1": countingSource(e)}),
		minutes(30))
	got := e.total(t, "grid", "energy_in", moreStart, minutes(30))
	require.NotZero(t, got.Wh)
	assert.InDelta(t, 290, got.Wh, 10)
}
