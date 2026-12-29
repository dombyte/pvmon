package collector_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/dombyte/pvmon/internal/collector"
	"github.com/dombyte/pvmon/internal/site"
)

// Regression: turning on reverse on a running meter booked the difference between the two
// registers as energy.
func TestReverseOnARunningMeterBooksNoDifference(t *testing.T) {
	t.Parallel()
	for name, netting := range map[string]string{"meter": "meter", "app": "app"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t, moreStart)
			// 200 kWh apart, less than the meter can produce in a day.
			src := &fnSource{clock: e.clock, f: func(time.Time) (map[int]uint16, error) {
				return gridWords(500_000, 300_000, 0), nil
			}}
			build := func(reverse bool) *collector.Collector {
				s := buildSite(t, inlineProfile(t, nettingProfile(1)),
					map[string]site.DeviceSpec{"d1": {Unit: 1, Netting: netting}},
					map[string]site.MeterSpec{
						"grid": {Device: "d1", Source: "grid", Reverse: reverse},
					})
				return e.build(t, s, map[string]collector.Source{"d1": src})
			}
			e.runStopped(t, build(false), moreStart.Add(5*time.Minute))
			e.runStopped(t, build(true), moreStart.Add(40*time.Minute))

			from, to := moreStart.Add(-time.Hour), moreStart.Add(time.Hour)
			assert.InDelta(t, 0, e.total(t, "grid", "energy_in", from, to).Wh, 0)
			assert.InDelta(t, 0, e.total(t, "grid", "energy_out", from, to).Wh, 0)
		})
	}
}
