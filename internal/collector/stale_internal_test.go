package collector

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/dombyte/pvmon/internal/health"
	"github.com/dombyte/pvmon/internal/profile"
	"github.com/dombyte/pvmon/internal/site"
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
		plan: &devicePlan{counters: []counterPlan{
			{ref: x, power: power, sign: 1, cfg: CounterConfig{Resolution: 100}},
		}},
		still: map[ref]*stillCounter{},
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
