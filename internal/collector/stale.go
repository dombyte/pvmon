package collector

import (
	"math"
	"time"

	"github.com/dombyte/pvmon/internal/health"
	"github.com/dombyte/pvmon/internal/profile"
	"github.com/dombyte/pvmon/internal/storage"
)

// A device is stale when a PV counter stood still for staleAfterStill while the PV power
// would have moved it staleSteps times (spec 8.2). The second limit prevents false alarms
// at dawn and with coarse counters.
const (
	staleAfterStill = 2 * time.Hour
	staleSteps      = 2
)

// stillCounter follows one PV counter that may be frozen.
type stillCounter struct {
	value         float64
	since, lastAt time.Time
	wh            float64 // PV energy by power since the counter last moved
}

// update takes one reading and reports whether the counter is frozen; watts is the power
// that flows into the counter. An outage starts the watch again.
func (s *stillCounter) update(value, watts, step float64, at time.Time, outage bool) bool {
	if outage || s.since.IsZero() || value != s.value {
		*s = stillCounter{value: value, since: at, lastAt: at}
		return false
	}
	s.wh += math.Max(watts, 0) * at.Sub(s.lastAt).Hours()
	s.lastAt = at
	return at.Sub(s.since) >= staleAfterStill && s.wh >= staleSteps*step
}

// watchStale follows every PV counter of the device that has a power channel. It runs
// before lastOK moves to this poll.
func (r *deviceRun) watchStale(vals decoded, at time.Time) {
	r.stale = false
	outage := r.isOutage(at)
	for _, c := range r.counters {
		v, ok := vals.get(c.ref)
		if !ok || c.sign == 0 || r.dev.Profile.Blocks[c.block].Role != profile.RolePV {
			continue
		}
		p, _ := vals.get(c.power) // without a power nothing says that it should move
		step := math.Max(c.cfg.EffectiveResolution(v.Num), smallStepWh)
		r.stale = c.still.update(v.Num, c.sign*p.Num, step, at, outage) || r.stale
	}
}

// silent reports whether the last success is too old, or none is known. A stored success
// in the future is too old as well: the server clock is behind. Within a run a clock step
// back does not make a device silent.
func (r *deviceRun) silent(now time.Time) bool {
	if !r.answered.IsZero() {
		return now.Sub(r.answered) > staleAfter(r.dev.Interval)
	}
	return r.lastOK.IsZero() || now.Sub(r.lastOK).Abs() > staleAfter(r.dev.Interval)
}

// health is the state of a device that answers or not, with its connection code.
func (r *deviceRun) health(now time.Time) (string, int64) {
	switch {
	case r.failed && r.silent(now):
		return health.DeviceOffline, storage.ConnectionOffline
	case r.stale:
		return health.DeviceStale, storage.ConnectionStale
	}
	return health.DeviceOnline, storage.ConnectionOnline
}
