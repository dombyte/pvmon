package collector

import (
	"time"

	"github.com/dombyte/pvmon/internal/util"
)

// drift compares, for one local day, the net of the grid counters with the net that app
// netting booked (spec 6). It is for the log only, so it lives in memory.
type drift struct {
	day         time.Time
	raw, booked float64 // Wh, import − export
}

// roll starts day; it returns the finished day when there was one.
func (d *drift) roll(day time.Time) (drift, bool) {
	if day.Equal(d.day) {
		return drift{}, false
	}
	done := *d
	*d = drift{day: day}
	return done, !done.day.IsZero()
}

// logDrift reports the finished day of a device with app netting.
func (c *Collector) logDrift(r *deviceRun, at time.Time) {
	if r.plan.netting == nil {
		return
	}
	d, ok := r.drift.roll(util.Midnight(at, c.s.Location))
	if !ok {
		return
	}
	c.d.Log.Info().Str("device", r.dev.ID).Str("day", d.day.Format(time.DateOnly)).
		Float64("counter_net_wh", d.raw).Float64("booked_net_wh", d.booked).
		Float64("drift_wh", d.raw-d.booked).Msg("netting drift")
}
