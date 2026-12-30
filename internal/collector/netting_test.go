package collector_test

import (
	"context"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/collector"
	"github.com/dombyte/pvmon/internal/site"
	"github.com/dombyte/pvmon/internal/storage"
)

// f32NettingBlocks: an SDM630-like grid block with float32 kWh lifetime counters, whose
// effective resolution grows with the reading (spec 6, input selection).
const f32NettingBlocks = `  grid:
    role: grid
    channels:
      power: { addr: 104, type: i32, unit: W }
      energy_in: { addr: 100, type: f32, unit: kWh, counter: lifetime }
      energy_out: { addr: 102, type: f32, unit: kWh, counter: lifetime }
`

func f32w(v float64) (uint16, uint16) {
	b := math.Float32bits(float32(v))
	return uint16(b >> 16), uint16(b)
}

// perPhaseGrid simulates a meter that does not net its phases: 1 kW net import, while
// 300 W are exported on one phase and imported on another at the same time.
type perPhaseGrid struct{ imp, exp float64 } // kWh

func (g *perPhaseGrid) words(dt time.Duration) map[int]uint16 {
	g.imp += 1.3 * dt.Hours()
	g.exp += 0.3 * dt.Hours()
	ih, il := f32w(g.imp)
	eh, el := f32w(g.exp)
	ph, pl := i32w(1000)
	return map[int]uint16{100: ih, 101: il, 102: eh, 103: el, 104: ph, 105: pl}
}

// TestNettingSwitchesToPowerWhenCountersCoarsen starts method 1 on fine f32 counters;
// once the import reading passes 16384 kWh its float32 step exceeds 1 Wh and the device
// switches to method 2. The net stays exact across the switch, and only method 1 books
// cancelled energy.
func TestNettingSwitchesToPowerWhenCountersCoarsen(t *testing.T) {
	t.Parallel()
	e := newEnv(t, moreStart)
	s := oneDevice(t, profHead+f32NettingBlocks, site.DeviceSpec{Unit: 1, Netting: "app"}, "grid")
	g := &perPhaseGrid{imp: 16383.0, exp: 100.0}
	last := moreStart
	src := &fnSource{clock: e.clock, f: func(now time.Time) (map[int]uint16, error) {
		w := g.words(now.Sub(last))
		last = now
		return w, nil
	}}
	c := e.build(t, s, map[string]collector.Source{"d1": src})
	e.runStopped(t, c, moreStart.Add(2*time.Hour))

	from, to := moreStart.Add(-time.Hour), moreStart.Add(3*time.Hour)
	assert.InDelta(t, 2000, e.total(t, "grid", "energy_in", from, to).Wh, 15, "1 kW for 2 h")
	assert.InDelta(t, 0, e.total(t, "grid", "energy_out", from, to).Wh, 1)
	// 1 kWh to the switch at 1.3 kW: about 46 minutes of 300 W cancelled, nothing after.
	cancelled := e.total(t, "grid", "grid_cancelled", from, to).Wh
	assert.InDelta(t, 230, cancelled, 15)
	late := e.total(t, "grid", "grid_cancelled", moreStart.Add(time.Hour), to).Wh
	assert.InDelta(t, 0, late, 0, "method 2 cancels nothing")
}

// TestNettingAcrossOutageBooksCounterNet: with method 2 (coarse counters) only the net of
// the counters is known across an outage; it is booked as import with the gap flag.
func TestNettingAcrossOutageBooksCounterNet(t *testing.T) {
	t.Parallel()
	e := newEnv(t, moreStart)
	s := oneDevice(t, nettingProfile(100), site.DeviceSpec{Unit: 1, Netting: "app"}, "grid")
	outFrom, outTo := moreStart.Add(20*time.Minute), moreStart.Add(50*time.Minute)
	src := &fnSource{clock: e.clock, f: func(now time.Time) (map[int]uint16, error) {
		if !now.Before(outFrom) && now.Before(outTo) {
			return nil, context.DeadlineExceeded
		}
		wh := now.Sub(moreStart).Hours() * 1200 // 1.2 kW import
		imp := uint32(math.Floor(wh/100) * 100)
		return gridWords(imp+500_000, 300_000, 1200), nil
	}}
	c := e.build(t, s, map[string]collector.Source{"d1": src})
	e.runStopped(t, c, moreStart.Add(80*time.Minute))

	from, to := moreStart.Add(-time.Hour), moreStart.Add(2*time.Hour)
	assert.InDelta(t, 1600, e.total(t, "grid", "energy_in", from, to).Wh, 110, "80 min at 1.2 kW")
	// The span starts at the last poll before the outage and ends at the first after it.
	gap := e.total(t, "grid", "energy_in", moreStart.Add(15*time.Minute),
		moreStart.Add(time.Hour))
	assert.Equal(t, storage.FlagEstimated|storage.FlagUnplaced,
		gap.Flags&(storage.FlagEstimated|storage.FlagGap|storage.FlagUnplaced),
		"the outage is a span, not a gap")
	spans := e.spans(t, "grid", "energy_in", from, to)
	require.Len(t, spans, 1)
	assert.InDelta(t, 600, spans[0].Wh, 110)
	require.Len(t, e.spans(t, "grid", "energy_out", from, to), 1,
		"the other direction is unknown in the same slots")
	assert.InDelta(t, 0, e.total(t, "grid", "energy_out", from, to).Wh, 0)
}

// TestNettingPowerKeepsEnergyAcrossInterruptions: with method 2 the polls after a short
// restart and after failed polls have no previous power; their counter net is booked.
func TestNettingPowerKeepsEnergyAcrossInterruptions(t *testing.T) {
	t.Parallel()
	const kw = 12000 // large, so a lost interval shows above the counter steps
	e := newEnv(t, moreStart)
	s := oneDevice(t, nettingProfile(10), site.DeviceSpec{Unit: 1, Netting: "app"}, "grid")
	n := 0
	src := &fnSource{clock: e.clock, f: func(now time.Time) (map[int]uint16, error) {
		if n++; n%4 == 0 {
			return nil, context.DeadlineExceeded
		}
		wh := now.Sub(moreStart).Hours() * kw
		return gridWords(uint32(math.Floor(wh/10)*10)+500_000, 300_000, kw), nil
	}}
	devices := map[string]collector.Source{"d1": src}
	e.runStopped(t, e.build(t, s, devices), moreStart.Add(20*time.Minute))
	e.clock.Advance(4 * time.Minute) // restart below the outage limit
	e.runStopped(t, e.build(t, s, devices), moreStart.Add(44*time.Minute))

	from, to := moreStart.Add(-time.Hour), moreStart.Add(2*time.Hour)
	assert.InDelta(t, kw*44.0/60, e.total(t, "grid", "energy_in", from, to).Wh, 100)
}

// TestSuspendLosesNoEnergy: the uptime stops while the machine is suspended, so a suspend
// looks like a clock that was corrected forward. The counters keep the energy either way.
func TestSuspendLosesNoEnergy(t *testing.T) {
	t.Parallel()
	// Without max_power no step is held, which would hide what the netting itself does.
	unguarded := strings.Replace(profHead, "max_power: 20000\n", "", 1) +
		strings.ReplaceAll(dailyBlocks, "resolution: 1 ", "resolution: 100 ")
	for name, c := range map[string]struct {
		profile    string
		netting    string
		resolution int
	}{
		"counter":        {profile: nettingProfile(10), netting: "device", resolution: 10},
		"netting fine":   {profile: nettingProfile(1), netting: "app", resolution: 1},
		"netting coarse": {profile: nettingProfile(100), netting: "app", resolution: 100},
		"no max power":   {profile: unguarded, netting: "app", resolution: 100},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t, moreStart)
			s := oneDevice(t, c.profile, site.DeviceSpec{Unit: 1, Netting: c.netting}, "grid")
			src := &fnSource{clock: e.clock, f: func(now time.Time) (map[int]uint16, error) {
				wh := now.Sub(moreStart).Hours() * 3000
				res := float64(c.resolution)
				return gridWords(uint32(math.Floor(wh/res)*res)+500_000, 300_000, 3000), nil
			}}
			col := e.build(t, s, map[string]collector.Source{"d1": src})
			require.NoError(t, col.Start(context.Background()))
			e.runUntil(minutes(60), pollInterval)
			e.clock.Step(8 * time.Hour)
			e.runUntil(minutes(600), pollInterval)
			require.NoError(t, col.Stop())
			tot := e.total(t, "grid", "energy_in", moreStart, minutes(660))
			assert.InDelta(t, 30_000, tot.Wh, 150, "10 h at 3 kW")
		})
	}
}

// Both counters read 0 for hours and then return: the energy of that time is a span, not
// the energy of the slot in which they came back.
func TestNettingSpansCountersThatReturnFromZeros(t *testing.T) {
	t.Parallel()
	e := newEnv(t, moreStart)
	s := oneDevice(t, nettingProfile(1), site.DeviceSpec{Unit: 1, Netting: "app"}, "grid")
	src := &fnSource{clock: e.clock, f: func(now time.Time) (map[int]uint16, error) {
		if !now.Before(minutes(20)) && now.Before(minutes(200)) {
			return gridWords(0, 0, 3000), nil
		}
		wh := now.Sub(moreStart).Hours() * 3000
		return gridWords(uint32(wh)+500_000, 300_000, 3000), nil
	}}
	e.runStopped(t, e.build(t, s, map[string]collector.Source{"d1": src}), minutes(210))
	back := e.total(t, "grid", "energy_in", minutes(195), minutes(210))
	assert.Less(t, back.Wh, 1000.0, "15 min at 3 kW")
	spans := e.spans(t, "grid", "energy_in", moreStart, minutes(210))
	require.Len(t, spans, 1)
	assert.InDelta(t, 9000, spans[0].Wh, 100)
	all := e.total(t, "grid", "energy_in", moreStart, minutes(210))
	assert.InDelta(t, 10_500, all.Wh, 100)
}
