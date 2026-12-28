package collector

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/dombyte/pvmon/internal/health"
	"github.com/dombyte/pvmon/internal/profile"
	"github.com/dombyte/pvmon/internal/site"
	"github.com/dombyte/pvmon/internal/util/clocktest"
)

func TestStillCounter(t *testing.T) {
	t.Parallel()
	const step = 100.0
	start := time.Date(2026, 6, 1, 8, 0, 0, 0, time.UTC)
	s := &stillCounter{}
	at := func(min int, value, watts float64, outage bool) bool {
		return s.update(value, watts, step, start.Add(time.Duration(min)*time.Minute), outage)
	}
	assert.False(t, at(0, 5, 1000, false), "first reading")
	assert.False(t, at(60, 5, 1000, false), "not long enough")
	assert.True(t, at(120, 5, 1000, false))
	assert.False(t, at(130, 6, 1000, false), "the counter moved")
	assert.False(t, at(250, 6, 90, false), "180 Wh is below two steps")
	assert.True(t, at(310, 6, 90, false))
	assert.False(t, at(320, 6, 1000, true), "an outage starts again")
	assert.False(t, at(600, 6, -50, false), "no production at night")
}

func TestWatchStale(t *testing.T) {
	t.Parallel()
	x, power := ref{"pv", "energy_out"}, ref{"pv", "power"}
	prof := &profile.Profile{Blocks: map[string]profile.Block{"pv": {Role: profile.RolePV}}}
	r := &deviceRun{
		dev: &site.Device{Interval: time.Minute, Profile: &profile.Loaded{Profile: prof}},
		counters: []*counter{{counterPlan: counterPlan{
			ref: x, power: power, sign: 1, cfg: CounterConfig{Resolution: 100},
		}}},
	}
	vals := decoded{"pv": {
		"energy_out": {Num: 5, Valid: true}, "power": {Num: 1000, Valid: true},
	}}
	now := time.Date(2026, 6, 1, 8, 0, 0, 0, time.UTC)
	for range 121 {
		r.watchStale(vals, now)
		r.lastOK, now = now, now.Add(time.Minute)
	}
	state, _ := r.health(now)
	assert.Equal(t, health.DeviceStale, state)
}

func TestOfflineAfterFailedPoll(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 6, 1, 8, 0, 0, 0, time.UTC)
	for name, tc := range map[string]struct {
		lastOK, answered time.Time
		want             string
	}{
		"just read":  {lastOK: now.Add(-time.Minute), want: health.DeviceOnline},
		"only shown": {answered: now.Add(-time.Minute), want: health.DeviceOnline},
		"clock stepped back": {
			lastOK: now.Add(-time.Minute), answered: now.Add(time.Hour), want: health.DeviceOffline,
		},
		"booked long ago": {
			lastOK: now.Add(-time.Hour), answered: now.Add(-time.Minute), want: health.DeviceOnline,
		},
		"clock behind":     {lastOK: now.Add(2 * time.Hour), want: health.DeviceOffline},
		"never read":       {want: health.DeviceOffline},
		"read an hour ago": {lastOK: now.Add(-time.Hour), want: health.DeviceOffline},
	} {
		r := &deviceRun{
			dev: &site.Device{Interval: time.Minute}, failed: true,
			lastOK: tc.lastOK, answered: tc.answered,
		}
		state, _ := r.health(now)
		assert.Equal(t, tc.want, state, name)
	}
}

// A device with energy from power is booked at once: waiting would lose that energy.
func TestHolding(t *testing.T) {
	t.Parallel()
	c := &Collector{
		s: Settings{BookAfter: time.Minute},
		d: Deps{Clock: clocktest.New(time.Time{})},
	}
	counters := []counterPlan{{}}
	for name, tc := range map[string]struct {
		plan devicePlan
		want bool
	}{
		"counters":    {devicePlan{counters: counters}, true},
		"no counter":  {devicePlan{}, false},
		"netting":     {devicePlan{counters: counters, netting: &nettingPlan{}}, false},
		"integration": {devicePlan{counters: counters, integrates: []integratePlan{{}}}, false},
	} {
		assert.Equal(t, tc.want, c.holding(&deviceRun{plan: &tc.plan}), name)
	}
}
