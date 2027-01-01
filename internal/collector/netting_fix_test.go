package collector_test

import (
	"errors"
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/dombyte/pvmon/internal/collector"
	"github.com/dombyte/pvmon/internal/site"
	"github.com/dombyte/pvmon/internal/storage"
)

// registerStepProfile has Solis-like u32 0.01 kWh counters without a resolution: one raw
// count is 10 Wh.
const registerStepProfile = profHead + `  grid:
    role: grid
    channels:
      power: { addr: 104, type: i32, unit: W }
      energy_in: { addr: 100, type: u32, scale: 0.01, unit: kWh, counter: lifetime }
      energy_out: { addr: 102, type: u32, scale: 0.01, unit: kWh, counter: lifetime }
`

// TestNettingCountsRegisterStepAsResolution: counters with 10 Wh raw steps are too coarse
// to net per poll, so the power is integrated and nothing is booked in both directions.
func TestNettingCountsRegisterStepAsResolution(t *testing.T) {
	t.Parallel()
	e := newEnv(t, moreStart)
	s := oneDevice(t, registerStepProfile, site.DeviceSpec{Unit: 1, Netting: "app"}, "grid")
	src := &fnSource{clock: e.clock, f: func(now time.Time) (map[int]uint16, error) {
		// 1.2 kW net import; 3 kW more are counted in both directions (per phase).
		h := now.Sub(moreStart).Hours()
		return gridWords(uint32(math.Floor(h*4200/10))+500, uint32(math.Floor(h*3000/10))+300,
			1200), nil
	}}
	e.runStopped(t, e.build(t, s, map[string]collector.Source{"d1": src}),
		moreStart.Add(time.Hour))
	from, to := moreStart.Add(-time.Hour), moreStart.Add(2*time.Hour)
	assert.InDelta(t, 1200, e.total(t, "grid", "energy_in", from, to).Wh, 5)
	assert.InDelta(t, 0, e.total(t, "grid", "energy_out", from, to).Wh, 5)
}

// TestNettingNearZeroBooksNoRounding: import and export of a per-phase meter grow alike
// and step in different polls. The net is 0, so neither direction gets energy; a real net
// still arrives in full, at most the deadband late.
func TestNettingNearZeroBooksNoRounding(t *testing.T) {
	t.Parallel()
	e := newEnv(t, moreStart)
	s := oneDevice(t, nettingProfile(1), site.DeviceSpec{Unit: 1, Netting: "app"}, "grid")
	src := &fnSource{clock: e.clock, f: func(now time.Time) (map[int]uint16, error) {
		// 300 W counted in both directions, export half a step behind; then 600 W import.
		h := now.Sub(moreStart).Hours()
		imp := 300*h + 600*max(0, h-1)
		return gridWords(uint32(imp)+500, uint32(300*h+0.5)+300, 0), nil
	}}
	e.runStopped(t, e.build(t, s, map[string]collector.Source{"d1": src}),
		moreStart.Add(2*time.Hour))
	idleTo := moreStart.Add(time.Hour)
	for _, ch := range []string{"energy_in", "energy_out"} {
		assert.Zero(t, e.total(t, "grid", ch, moreStart, idleTo).Wh, ch)
	}
	end := moreStart.Add(3 * time.Hour)
	assert.InDelta(t, 600, e.total(t, "grid", "energy_in", idleTo, end).Wh, 3)
	assert.Zero(t, e.total(t, "grid", "energy_out", idleTo, end).Wh)
}

// TestNettingSwitchCountsOnce: the counter state moves with the netting setting, so what
// flowed under the other setting is not booked again.
func TestNettingSwitchCountsOnce(t *testing.T) {
	t.Parallel()
	e := newEnv(t, moreStart)
	src := &fnSource{clock: e.clock, f: func(now time.Time) (map[int]uint16, error) {
		return gridWords(uint32(1000*now.Sub(moreStart).Hours())+5000, 100, 1000), nil
	}}
	for i, mode := range []string{"meter", "app", "meter", "app"} {
		s := oneDevice(t, nettingProfile(1), site.DeviceSpec{Unit: 1, Netting: mode}, "grid")
		e.runStopped(t, e.build(t, s, map[string]collector.Source{"d1": src}),
			moreStart.Add(time.Duration(i+1)*time.Hour))
	}
	got := e.total(t, "grid", "energy_in", moreStart, moreStart.Add(5*time.Hour))
	assert.InDelta(t, 4000, got.Wh, 5)
}

// TestBadZeroAfterStopKeepsTheOutage: a zero as the first reading of a run must not
// become the base.
func TestBadZeroAfterStopKeepsTheOutage(t *testing.T) {
	t.Parallel()
	e := newEnv(t, moreStart)
	zero := false
	src := &fnSource{clock: e.clock, f: func(now time.Time) (map[int]uint16, error) {
		if zero {
			zero = false
			return gridWords(0, 0, 1000), nil
		}
		return gridWords(uint32(2000*now.Sub(moreStart).Hours())+5_000_000, 100, 1000), nil
	}}
	s := oneDevice(t, nettingProfile(1), site.DeviceSpec{Unit: 1}, "grid")
	e.runStopped(t, e.build(t, s, map[string]collector.Source{"d1": src}),
		moreStart.Add(time.Minute))
	e.clock.Advance(24 * time.Hour)
	zero = true
	e.runStopped(t, e.build(t, s, map[string]collector.Source{"d1": src}),
		e.clock.Now().Add(time.Minute))
	got := e.total(t, "grid", "energy_in", moreStart, moreStart.Add(48*time.Hour))
	assert.InDelta(t, 48_000, got.Wh, 100)
}

// TestNettingInvalidCounterKeepsBoth: while one counter is unreadable the other one keeps
// its base too, and books its energy later.
func TestNettingInvalidCounterKeepsBoth(t *testing.T) {
	t.Parallel()
	const prof = `  grid:
    role: grid
    channels:
      power: { addr: 104, type: i32, unit: W }
      energy_in: { addr: 100, type: u32, unit: Wh, counter: lifetime, resolution: 1 }
      energy_out: { addr: 102, type: f32, unit: Wh, counter: lifetime, resolution: 1 }
`
	e := newEnv(t, moreStart)
	src := &fnSource{clock: e.clock, f: func(now time.Time) (map[int]uint16, error) {
		w := gridWords(uint32(1000*now.Sub(moreStart).Hours())+5000, 0, 1000)
		bits := math.Float32bits(100)
		if m := now.Sub(moreStart); m > 20*time.Minute && m < 22*time.Minute {
			bits = math.Float32bits(float32(math.NaN()))
		}
		w[102], w[103] = uint16(bits>>16), uint16(bits)
		return w, nil
	}}
	s := oneDevice(t, profHead+prof, site.DeviceSpec{Unit: 1, Netting: "app"}, "grid")
	e.runStopped(t, e.build(t, s, map[string]collector.Source{"d1": src}),
		moreStart.Add(time.Hour))
	got := e.total(t, "grid", "energy_in", moreStart, moreStart.Add(2*time.Hour))
	assert.InDelta(t, 1000, got.Wh, 3)
}

// TestDailyStoppedForDays: after more than a day the register has reset, also when it
// already shows more than before. A zero as the first reading changes nothing about that.
func TestDailyStoppedForDays(t *testing.T) {
	t.Parallel()
	for name, badZero := range map[string]bool{"clean": false, "bad zero first": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t, moreStart)
			val, zero := uint32(30_000), false
			src := &fnSource{clock: e.clock, f: func(time.Time) (map[int]uint16, error) {
				if zero {
					zero = false
					return gridWords(0, 0, 500), nil
				}
				return gridWords(val, 0, 500), nil
			}}
			s := oneDevice(t, profHead+dailyBlocks, site.DeviceSpec{Unit: 1}, "grid")
			e.runStopped(t, e.build(t, s, map[string]collector.Source{"d1": src}),
				moreStart.Add(time.Minute))
			e.clock.Advance(48 * time.Hour)
			val, zero = 35_000, badZero
			e.runStopped(t, e.build(t, s, map[string]collector.Source{"d1": src}),
				e.clock.Now().Add(20*time.Minute))
			got := e.total(t, "grid", "energy_in", moreStart, moreStart.Add(72*time.Hour))
			assert.InDelta(t, 35_000, got.Wh, 1)
		})
	}
}

// TestDailyDeviceWasOff: a device that was off for days and wakes with its old values has
// not reset, so nothing is booked again.
func TestDailyDeviceWasOff(t *testing.T) {
	t.Parallel()
	e := newEnv(t, moreStart)
	val := uint32(12_000)
	src := &fnSource{clock: e.clock, f: func(time.Time) (map[int]uint16, error) {
		return gridWords(val, 0, 500), nil
	}}
	s := oneDevice(t, profHead+dailyBlocks, site.DeviceSpec{Unit: 1}, "grid")
	e.runStopped(t, e.build(t, s, map[string]collector.Source{"d1": src}),
		moreStart.Add(time.Minute))
	e.clock.Advance(48 * time.Hour)
	e.runStopped(t, e.build(t, s, map[string]collector.Source{"d1": src}),
		e.clock.Now().Add(time.Minute))
	got := e.total(t, "grid", "energy_in", moreStart, moreStart.Add(72*time.Hour))
	assert.Zero(t, got.Wh)
}

// TestDailyStaleSurvivesInvalidRead: a first poll without a valid value books nothing and
// does not use up the reset.
func TestDailyStaleSurvivesInvalidRead(t *testing.T) {
	t.Parallel()
	const prof = `  grid:
    role: grid
    channels:
      power: { addr: 104, type: i32, unit: W }
      energy_in: { addr: 100, type: f32, unit: Wh, counter: daily_reset, reset_group: d, resolution: 1 }
      energy_out: { addr: 102, type: f32, unit: Wh, counter: daily_reset, reset_group: d, resolution: 1 }
`
	e := newEnv(t, moreStart)
	val, bad := float32(12_000), false
	src := &fnSource{clock: e.clock, f: func(time.Time) (map[int]uint16, error) {
		v := val
		if bad {
			v, bad = float32(math.NaN()), false
		}
		w := gridWords(0, 0, 500)
		bits := math.Float32bits(v)
		w[100], w[101] = uint16(bits>>16), uint16(bits)
		return w, nil
	}}
	s := oneDevice(t, profHead+prof, site.DeviceSpec{Unit: 1}, "grid")
	e.runStopped(t, e.build(t, s, map[string]collector.Source{"d1": src}),
		moreStart.Add(time.Minute))
	e.clock.Advance(48 * time.Hour)
	val, bad = 15_000, true
	e.runStopped(t, e.build(t, s, map[string]collector.Source{"d1": src}),
		e.clock.Now().Add(time.Minute))
	got := e.total(t, "grid", "energy_in", moreStart, moreStart.Add(72*time.Hour))
	assert.InDelta(t, 15_000, got.Wh, 1)
}

// TestNettingGlitchThenFailedPoll: power books the time of a held low reading; the
// counter delta that covers it again after a failed poll must not be booked twice.
func TestNettingGlitchThenFailedPoll(t *testing.T) {
	t.Parallel()
	e := newEnv(t, moreStart)
	src := &fnSource{clock: e.clock, f: func(now time.Time) (map[int]uint16, error) {
		m := now.Sub(moreStart)
		imp := uint32(3000*m.Hours()) + 5000
		switch {
		case m >= 24*time.Minute && m < 24*time.Minute+5*time.Second:
			return nil, errors.New("timeout")
		case m >= 10*time.Minute && m < 24*time.Minute:
			imp = 0
		}
		return gridWords(imp, 100, 3000), nil
	}}
	s := oneDevice(t, nettingProfile(100), site.DeviceSpec{Unit: 1, Netting: "app"}, "grid")
	e.runStopped(t, e.build(t, s, map[string]collector.Source{"d1": src}),
		moreStart.Add(time.Hour))
	got := e.total(t, "grid", "energy_in", moreStart, moreStart.Add(2*time.Hour))
	assert.InDelta(t, 3000, got.Wh, 30)
}

// TestRestartDuringLowGlitch: the restored glitch guard counts from the last reading that
// was not held, so the recovered counter is booked in full.
func TestRestartDuringLowGlitch(t *testing.T) {
	t.Parallel()
	e := newEnv(t, moreStart)
	src := &fnSource{clock: e.clock, f: func(now time.Time) (map[int]uint16, error) {
		m := now.Sub(moreStart)
		imp := uint32(3000*m.Hours()) + 5000
		if m >= 10*time.Minute && m < 24*time.Minute {
			imp = 0
		}
		return gridWords(imp, 100, 3000), nil
	}}
	s := oneDevice(t, nettingProfile(1), site.DeviceSpec{Unit: 1}, "grid")
	for _, end := range []time.Duration{23 * time.Minute, time.Hour} {
		e.runStopped(t, e.build(t, s, map[string]collector.Source{"d1": src}),
			moreStart.Add(end))
	}
	got := e.total(t, "grid", "energy_in", moreStart, moreStart.Add(2*time.Hour))
	assert.InDelta(t, 3000, got.Wh, 30)
}

const dailyBlocks = `  grid:
    role: grid
    channels:
      power: { addr: 104, type: i32, unit: W }
      energy_in: { addr: 100, type: u32, unit: Wh, counter: daily_reset, reset_group: d, resolution: 1 }
      energy_out: { addr: 102, type: u32, unit: Wh, counter: daily_reset, reset_group: d, resolution: 1 }
`

// glitchCase disturbs the import counter from minute 10 on.
type glitchCase struct {
	lowUntil, failFrom, failTo, restart time.Duration
	replaced                            bool
}

// words is 4.2 kW in and 1.2 kW out at d, as the case disturbs it.
func (tc glitchCase) words(d time.Duration) (map[int]uint16, error) {
	if d >= tc.failFrom && d < tc.failTo {
		return nil, errors.New("timeout")
	}
	imp := uint32(4200*d.Hours()) + 50_000
	switch {
	case tc.replaced && d >= 10*time.Minute:
		imp -= 50_000
	case d >= 10*time.Minute && d < tc.lowUntil:
		imp = 0
	}
	return gridWords(imp, uint32(1200*d.Hours())+100, 3000), nil
}

// TestNettingGlitchCases: a held reading of one netted counter keeps the other one in
// step, also over a failed poll, a restart or a replaced meter. The net is 3 kW import
// for one hour.
func TestNettingGlitchCases(t *testing.T) {
	t.Parallel()
	const m = time.Minute
	cases := map[string]glitchCase{
		"failed poll on recovery": {lowUntil: 24 * m, failFrom: 24 * m, failTo: 24*m + 5*time.Second},
		"restart as it ends":      {lowUntil: 24 * m, restart: 24 * m},
		"replaced with an outage": {replaced: true, failFrom: 12 * m, failTo: 22 * m},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			checkGlitchCase(t, tc)
		})
	}
}

func checkGlitchCase(t *testing.T, tc glitchCase) {
	t.Helper()
	e := newEnv(t, moreStart)
	src := &fnSource{clock: e.clock, f: func(now time.Time) (map[int]uint16, error) {
		return tc.words(now.Sub(moreStart))
	}}
	s := oneDevice(t, nettingProfile(100), site.DeviceSpec{Unit: 1, Netting: "app"}, "grid")
	for _, end := range []time.Duration{tc.restart, time.Hour} {
		if end > 0 {
			e.runStopped(t, e.build(t, s, map[string]collector.Source{"d1": src}),
				moreStart.Add(end))
		}
	}
	end := moreStart.Add(2 * time.Hour)
	assert.InDelta(t, 3000, e.total(t, "grid", "energy_in", moreStart, end).Wh, 60)
	assert.InDelta(t, 0, e.total(t, "grid", "energy_out", moreStart, end).Wh, 60)
}

// TestDailyStaleDropBooksOnce: a member that booked its reset is not released again when
// a late member confirms through a drop.
func TestDailyStaleDropBooksOnce(t *testing.T) {
	t.Parallel()
	g := collector.NewGroup([]*collector.Daily{
		collector.NewDaily(collector.CounterConfig{Resolution: 1}, ptr(12_000.0), moreStart),
		collector.NewDaily(collector.CounterConfig{Resolution: 1}, ptr(9000.0), moreStart),
	}, 0, berlin, moreStart, time.Time{})
	at := moreStart.Add(48 * time.Hour)
	total := 0.0
	poll := func(after time.Duration, b collector.Reading) {
		for _, d := range g.Update(at.Add(after), false,
			[]collector.Reading{{Value: 15_000, Valid: true}, b}) {
			total += d.Wh
		}
	}
	poll(0, collector.Reading{})
	poll(5*time.Second, collector.Reading{Value: 2000, Valid: true})
	poll(20*time.Minute, collector.Reading{Value: 2000, Valid: true})
	assert.InDelta(t, 17_000, total, 1)
}

func ptr(v float64) *float64 { return &v }

// TestNettingDailyRestartKeepsTime: netted daily counters that stood still for hours and
// step right after a restart book that step in its slot, not as unknown time.
func TestNettingDailyRestartKeepsTime(t *testing.T) {
	t.Parallel()
	e := newEnv(t, moreStart)
	val := uint32(100)
	src := &fnSource{clock: e.clock, f: func(time.Time) (map[int]uint16, error) {
		return gridWords(val, 0, 0), nil
	}}
	s := oneDevice(t, profHead+dailyBlocks, site.DeviceSpec{Unit: 1, Netting: "app"}, "grid")
	e.runStopped(t, e.build(t, s, map[string]collector.Source{"d1": src}),
		moreStart.Add(time.Hour))
	val = 600
	e.runStopped(t, e.build(t, s, map[string]collector.Source{"d1": src}),
		e.clock.Now().Add(time.Minute))
	end := moreStart.Add(2 * time.Hour)
	got := e.total(t, "grid", "energy_in", moreStart, end)
	assert.InDelta(t, 500, got.Wh, 1)
	assert.Zero(t, got.Flags&storage.FlagUnplaced)
}

// A failed poll is integrated: the coarse counters step at different polls, so their
// difference over that poll would book one side only.
func TestNettingIntegratesAcrossAFailedPoll(t *testing.T) {
	t.Parallel()
	e := newEnv(t, moreStart)
	s := oneDevice(t, nettingProfile(10),
		site.DeviceSpec{Unit: 1, Netting: "app", Interval: 5 * time.Second}, "grid")
	src := &fnSource{clock: e.clock, f: func(now time.Time) (map[int]uint16, error) {
		sec := int(now.Sub(moreStart).Seconds())
		if sec%40 == 35 { // the next poll alone sees the import step
			return nil, errors.New("no answer")
		}
		// 900 W in both directions, net 0, the export steps 20 s before the import.
		return gridWords(uint32(10*(sec/40))+500, uint32(10*((sec+20)/40))+300, 0), nil
	}}
	e.runStopped(t, e.build(t, s, map[string]collector.Source{"d1": src}),
		moreStart.Add(time.Hour))
	from, to := moreStart.Add(-time.Hour), moreStart.Add(2*time.Hour)
	assert.InDelta(t, 0, e.total(t, "grid", "energy_in", from, to).Wh, 11)
	assert.InDelta(t, 0, e.total(t, "grid", "energy_out", from, to).Wh, 11)
}
