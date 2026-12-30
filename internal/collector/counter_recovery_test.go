package collector

import (
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const recoveryStep = 10 // seconds between two polls

// book feeds a lifetime tracker one hour of polls and returns the booked energy.
func book(l *Lifetime, from, to int, value func(s int) float64) (sum float64) {
	for s := from; s <= to; s += recoveryStep {
		sum += l.Update(math.Floor(value(s)), sec(s)).Wh
	}
	return sum
}

func recoveryCfg() CounterConfig {
	return CounterConfig{MaxPower: 70000, Resolution: 1, Outage: 5 * time.Minute}
}

func TestLifetimeBooksACounterThatFellBackAndCountedOn(t *testing.T) {
	t.Parallel()
	for _, watts := range []float64{3000, 100} {
		base := 100000.0
		l := NewLifetime(recoveryCfg(), &base, sec(0))
		l.Update(base, sec(recoveryStep))
		// The device restarts from a value it saved 50 Wh ago.
		sum := book(l, 2*recoveryStep, 3600, func(s int) float64 {
			return base - 50 + watts*float64(s-2*recoveryStep)/3600
		})
		assert.InDelta(t, watts*(3600-2*recoveryStep)/3600, sum, 2, "%v W", watts)
	}
}

func TestLifetimeReturnsFromZeros(t *testing.T) {
	t.Parallel()
	const base = 5_000_000.0
	b := base
	l := NewLifetime(recoveryCfg(), &b, sec(0))
	sum := book(l, recoveryStep, 3600, func(s int) float64 {
		if s > 600 && s <= 1800 { // 20 min of zeros, longer than ResetConfirm
			return 0
		}
		return base + 3000*float64(s)/3600
	})
	assert.InDelta(t, 3000, sum, 2)
}

func TestLifetimeSlowSourceNeedsANewReadToConfirm(t *testing.T) {
	t.Parallel()
	cfg := recoveryCfg()
	cfg.Refresh = 10 * time.Minute
	cfg.Outage += cfg.Refresh
	base := 100000.0
	l := NewLifetime(cfg, &base, sec(0))
	l.Update(base, sec(recoveryStep))
	// After 1 h of outage one answer is 40 kWh too high; the cache repeats it for 10 min.
	sum := book(l, 3610, 3*3600, func(s int) float64 {
		if s < 3610+600 {
			return base + 40000
		}
		return base + 500
	})
	assert.InDelta(t, 500, sum, 1)
}

// A single daily counter shows more after a night than before it: it reset in between.
func TestGroupBooksAResetThatFellIntoAnOutage(t *testing.T) {
	t.Parallel()
	last := time.Date(2026, 1, 10, 20, 0, 0, 0, berlin)
	for _, today := range []float64{1500, 12000} {
		base := 2000.0
		cfg := CounterConfig{MaxPower: 10000, Resolution: 100, Outage: 5 * time.Minute}
		g := NewGroup([]*Daily{NewDaily(cfg, &base, last)}, 0, berlin, last,
			time.Date(2026, 1, 10, 0, 0, 0, 0, berlin))
		sum := 0.0
		for i := range 120 {
			at := time.Date(2026, 1, 11, 14, 0, i*recoveryStep, 0, berlin)
			if i > 0 {
				g.silent = recoveryStep * time.Second
			}
			sum += g.Update(at, i == 0, []Reading{{Value: today, Valid: true}})[0].Wh
		}
		assert.InDelta(t, today, sum, 1)
	}
}

// A short gap next to the reset time is not a missed reset: the device clock can be off.
func TestResetMissedNeedsSlack(t *testing.T) {
	t.Parallel()
	g := NewGroup(nil, 0, berlin, time.Time{}, time.Time{})
	at := func(day, h, m int) time.Time { return time.Date(2026, 1, day, h, m, 0, 0, berlin) }
	assert.False(t, g.resetMissed(at(11, 0, 30), time.Hour))
	assert.False(t, g.resetMissed(at(11, 14, 0), 14*time.Hour+30*time.Minute))
	assert.True(t, g.resetMissed(at(11, 14, 0), 18*time.Hour))
}

// A counter that passed the old value in normal steps has no old counter to return to.
func TestLifetimeForgetsTheOldCounterOncePassed(t *testing.T) {
	t.Parallel()
	base := 100000.0
	l := NewLifetime(recoveryCfg(), &base, sec(0))
	// Idle 20 min on a value below the base: "replaced". Then it counts past the base.
	book(l, recoveryStep, 1200, func(int) float64 { return base - 500 })
	sum := book(l, 1200+recoveryStep, 3600, func(s int) float64 {
		return base - 500 + 3000*float64(s-1200)/3600
	})
	assert.InDelta(t, 2000, sum, 2)
	assert.Nil(t, l.old)
}

// Without a cache, or after the clock went back, the next reading is a new one.
func TestCachedNeedsARefreshAndAPositiveAge(t *testing.T) {
	t.Parallel()
	g := guard{cfg: CounterConfig{Refresh: time.Minute}}
	assert.True(t, g.cached(sec(0), sec(30)))
	assert.False(t, g.cached(sec(0), sec(60)))
	assert.False(t, g.cached(sec(60), sec(0)))
	g.cfg.Refresh = 0
	assert.False(t, g.cached(sec(0), sec(0)))
}

// An inverter reads 0 before it shuts down for the night. In the morning its old counter
// is a plausible step from 0, but it was never a new meter.
func TestLifetimeReturnsFromZerosAfterAnOutage(t *testing.T) {
	t.Parallel()
	const base = 200_000.0
	b := base
	l := NewLifetime(recoveryCfg(), &b, sec(0))
	zeros := book(l, recoveryStep, 2000, func(s int) float64 {
		if s > 600 {
			return 0
		}
		return base
	})
	morning := 2000 + 24*3600
	after := book(l, morning, morning+600, func(int) float64 { return base + 100 })
	assert.InDelta(t, 100, zeros+after, 1)
}

// pvmon restarts while a young counter reads 0: the old value is still the base, so the
// return books only what the counter counted.
func TestLifetimeZerosSurviveARestart(t *testing.T) {
	t.Parallel()
	const base = 100_000.0
	b := base
	l := NewLifetime(recoveryCfg(), &b, sec(0))
	sum := book(l, recoveryStep, 2*3600, func(int) float64 { return 0 })
	stored, _ := l.Base()
	require.NotNil(t, stored)
	l = NewLifetime(recoveryCfg(), stored, sec(2*3600))
	morning := 3 * 3600
	sum += book(l, morning, morning+600, func(int) float64 { return base + 100 })
	assert.InDelta(t, 100, sum, 1)
}
