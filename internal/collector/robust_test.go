package collector_test

import (
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/collector"
	"github.com/dombyte/pvmon/internal/site"
)

// A board without a battery clock boots in 1970 and the collector restarts before the time
// is set: the 1970 times are not spread over the decades since. Export stays idle on that
// boot, so its base keeps the time of the run before.
func TestRestartAfterUnsetClockWritesNoDecades(t *testing.T) {
	t.Parallel()
	const rowLimit = 100
	for name, app := range map[string]string{"netted": "app", "direct": "meter"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t, moreStart)
			var imp uint32 = 5000
			src := &fnSource{clock: e.clock, f: func(time.Time) (map[int]uint16, error) {
				imp++
				return gridWords(imp, 100, 1000), nil
			}}
			s := oneDevice(t, nettingProfile(1), site.DeviceSpec{Unit: 1, Netting: app}, "grid")
			srcs := map[string]collector.Source{"d1": src}
			session := func(at time.Time) {
				e.clock.Step(at.Sub(e.clock.Now()))
				e.runStopped(t, e.build(t, s, srcs), at.Add(10*time.Minute))
			}
			session(moreStart)
			session(time.Date(1970, 1, 1, 0, 5, 0, 0, time.UTC))
			session(moreStart.Add(time.Hour))
			var rows int
			require.NoError(t, e.db.QueryRow(`SELECT count(*) FROM b15_energy`).Scan(&rows))
			assert.Less(t, rows, rowLimit)
		})
	}
}

// Netted daily counters are held until their reset is confirmed. After an outage over the
// reset the netting waits for them; at a normal reset it goes on and both days stay whole.
func TestNettedDailyCountersAtReset(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		res    float64
		outage time.Duration // on both sides of midnight
	}{
		"outage, netting by power":    {res: 100, outage: 2 * time.Hour},
		"outage, netting by counters": {res: 1, outage: 2 * time.Hour},
		"night, netting by power":     {res: 100},
		"night, netting by counters":  {res: 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			mid := time.Date(2026, 6, 11, 0, 0, 0, 0, berlin)
			start := mid.Add(-4 * time.Hour)
			e := newEnv(t, start)
			prof := dailyBlocks
			if c.res > 1 {
				prof = strings.ReplaceAll(prof, "resolution: 1 ", "resolution: 100 ")
			}
			s := oneDevice(t, profHead+prof, site.DeviceSpec{Unit: 1, Netting: "app"}, "grid")
			src := &fnSource{clock: e.clock, f: func(now time.Time) (map[int]uint16, error) {
				if now.Sub(mid).Abs() < c.outage { // 1 kW runs, nothing is read
					return nil, errors.New("timeout")
				}
				day := mid.AddDate(0, 0, -1)
				if !now.Before(mid) {
					day = mid
				}
				wh := math.Floor(now.Sub(day).Hours()*1000/c.res) * c.res
				return gridWords(uint32(wh), 0, 1000), nil
			}}
			e.runStopped(t, e.build(t, s, map[string]collector.Source{"d1": src}),
				mid.Add(4*time.Hour))
			got := e.total(t, "grid", "energy_in", mid, mid.Add(5*time.Hour))
			assert.InDelta(t, 4000, got.Wh, 100)
			if c.outage == 0 {
				assert.Empty(t, e.spans(t, "grid", "energy_in", start, mid.Add(5*time.Hour)))
			}
		})
	}
}

// NTP sets the clock back while a drop waits for its confirmation: the wait starts again
// from the new time instead of lasting until the clock catches up.
func TestClockBackDuringPendingDrop(t *testing.T) {
	t.Parallel()
	const polls, back = 6 * 720, 24 * time.Hour
	cfg := collector.CounterConfig{Resolution: 1, MaxPower: 20000}
	dailyBase, lifeBase := 9000.0, 9000.0
	d := collector.NewDaily(cfg, &dailyBase, moreStart)
	g := collector.NewGroup([]*collector.Daily{d}, 0, berlin, moreStart, time.Time{})
	l := collector.NewLifetime(cfg, &lifeBase, moreStart)
	var v, daily, life float64
	for i := 1; i <= polls; i++ { // 2 kW from 0, the clock is corrected after 5 min
		at := moreStart.Add(time.Duration(i) * pollInterval)
		if i > 60 {
			at = at.Add(-back)
		}
		v = float64(i) * 2000 * pollInterval.Hours()
		daily += g.Update(at, i == 61, []collector.Reading{{Value: v, Valid: true}})[0].Wh
		life += l.Update(v, at).Wh
	}
	assert.InDelta(t, v, daily, 5)
	assert.InDelta(t, v, life, v/10) // a replaced meter loses up to its first reading
}

// A counter behind an endpoint that is fetched every 15 min or hour steps by all the energy
// of that time at once.
func TestSlowlyFetchedCounterIsBooked(t *testing.T) {
	t.Parallel()
	for _, every := range []time.Duration{time.Minute, 15 * time.Minute, time.Hour} {
		const step, polls = 10 * time.Second, 6 * 360
		at, base := moreStart, 1000.0
		cfg := collector.CounterConfig{Resolution: 1, MaxPower: 22000, Refresh: every}
		l := collector.NewLifetime(cfg, &base, at)
		v, booked := base, 0.0
		for i := 1; i <= polls; i++ {
			at = at.Add(step)
			if el := time.Duration(i) * step; el%every == 0 && i < polls {
				v += 11000 * every.Hours()
			}
			booked += l.Update(v, at).Wh
		}
		assert.InDelta(t, v-base, booked, 1, every.String())
	}
}

// The first reading after an outage may be garbage that a long silence makes plausible: it
// is booked only when the next reading confirms it.
func TestFirstReadingAfterOutageIsConfirmed(t *testing.T) {
	t.Parallel()
	const garbage, real = 9000.0, 3000.0
	cfg := collector.CounterConfig{Resolution: 1, MaxPower: 20000, Outage: collector.GapAfter}
	after := moreStart.Add(time.Hour)
	lifeBase, dailyBase := 1000.0, 1000.0
	l := collector.NewLifetime(cfg, &lifeBase, moreStart)
	d := collector.NewDaily(cfg, &dailyBase, moreStart)
	g := collector.NewGroup([]*collector.Daily{d}, 0, berlin, moreStart, time.Time{})
	var life, daily float64
	for i, v := range []float64{garbage, real, real + 1} {
		at := after.Add(time.Duration(i) * pollInterval)
		life += l.Update(v, at).Wh
		daily += g.Update(at, i == 0, []collector.Reading{{Value: v, Valid: true}})[0].Wh
	}
	assert.InDelta(t, real+1-lifeBase, life, 1e-9)
	assert.InDelta(t, real+1-dailyBase, daily, 1e-9)
}

// Only one reading fits between an outage and the daily reset: the drop confirms it, and its
// energy stays in the old day.
func TestReadingJustBeforeResetKeepsItsDay(t *testing.T) {
	t.Parallel()
	mid := time.Date(2026, 6, 11, 0, 0, 0, 0, berlin)
	start := mid.Add(-6 * time.Hour)
	e := newEnv(t, start)
	s := oneDevice(t, profHead+dailyBlocks, site.DeviceSpec{Unit: 1}, "grid")
	src := &fnSource{clock: e.clock, f: func(now time.Time) (map[int]uint16, error) {
		if now.After(mid.Add(-4*time.Hour)) && now.Before(mid.Add(-pollInterval)) {
			return nil, errors.New("timeout")
		}
		day := mid.AddDate(0, 0, -1)
		if !now.Before(mid) {
			day = mid
		}
		return gridWords(uint32(now.Sub(day).Hours()*1000), 0, 1000), nil
	}}
	e.runStopped(t, e.build(t, s, map[string]collector.Source{"d1": src}), mid.Add(2*time.Hour))
	old := e.total(t, "grid", "energy_in", start, mid)
	assert.InDelta(t, 6000, old.Wh, 30, "from 18:00 to midnight")
	assert.InDelta(t, 2000, e.total(t, "grid", "energy_in", mid, mid.Add(2*time.Hour)).Wh, 30)
}

// A restart while the value of a long silence waits for its confirmation still knows of the
// silence, so the whole value of the new day is booked.
func TestRestartWhileSilentDayIsConfirmed(t *testing.T) {
	t.Parallel()
	const before, after = 30_000, 35_000
	e := newEnv(t, moreStart)
	s := oneDevice(t, profHead+dailyBlocks, site.DeviceSpec{Unit: 1}, "grid")
	value := uint32(before)
	src := &fnSource{clock: e.clock, f: func(time.Time) (map[int]uint16, error) {
		return gridWords(value, 0, 0), nil
	}}
	srcs := map[string]collector.Source{"d1": src}
	e.runStopped(t, e.build(t, s, srcs), moreStart.Add(10*time.Minute))
	value = after
	e.clock.Advance(48 * time.Hour)
	again := e.clock.Now()
	e.runStopped(t, e.build(t, s, srcs), again) // one reading, then the restart
	e.clock.Advance(pollInterval)
	e.runStopped(t, e.build(t, s, srcs), again.Add(10*time.Minute))
	got := e.total(t, "grid", "energy_in", again.Add(-72*time.Hour), again.Add(time.Hour))
	assert.InDelta(t, after, got.Wh, 1)
}
