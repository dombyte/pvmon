package collector_test

import (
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

const dailyBlocks = `  grid:
    role: grid
    channels:
      power: { addr: 104, type: i32, unit: W }
      energy_in: { addr: 100, type: u32, unit: Wh, counter: daily_reset, reset_group: d, resolution: 1 }
      energy_out: { addr: 102, type: u32, unit: Wh, counter: daily_reset, reset_group: d, resolution: 1 }
`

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
