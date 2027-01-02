package collector_test

import (
	"context"
	"math"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/collector"
	"github.com/dombyte/pvmon/internal/site"
	"github.com/dombyte/pvmon/internal/storage"
)

// coarseProfile has a backup block with a 0.1 kWh daily counter and its power, as Solis.
const coarseProfile = profHead + `  backup:
    role: backup
    channels:
      power: { addr: 100, type: u16, unit: W }
      energy_in: { addr: 101, type: u16, scale: 0.1, unit: kWh, counter: daily_reset,
        reset_group: daily, resolution: 0.1 }
  grid:
    role: grid
    channels:
      power: { addr: 104, type: i32, unit: W }
`

// load is a backup load: power(t) in W, its energy since moreStart and the coarse counter.
type load struct {
	power func(time.Time) float64
	wh    float64
	last  time.Time
	// extra, if set, is a draw that the counter sees and the power register does not.
	extra func(time.Time) float64
	// reset, if set, is when the device restarts its daily counter at 0.
	reset time.Time
}

func (l *load) words(now time.Time) map[int]uint16 {
	if !l.reset.IsZero() && l.last.Before(l.reset) && !now.Before(l.reset) {
		l.wh = 0
	}
	if !l.last.IsZero() {
		p := l.power(now)
		if l.extra != nil {
			p += l.extra(now)
		}
		l.wh += p * now.Sub(l.last).Hours()
	}
	l.last = now
	// 104/105: the grid power, idle.
	return map[int]uint16{100: uint16(l.power(now)), 101: uint16(math.Floor(l.wh / 100)), 104: 0, 105: 0}
}

// coarseRun polls the load and fails in (failFrom, failTo]; the device runs on meanwhile.
type coarseRun struct {
	e              *env
	s              *site.Site
	l              *load
	failFrom, fail time.Time
}

func newCoarseRun(t *testing.T, power func(time.Time) float64) *coarseRun {
	t.Helper()
	e := newEnv(t, moreStart)
	return &coarseRun{
		e: e, s: oneDevice(t, coarseProfile, site.DeviceSpec{Unit: 1}, "backup", "grid"),
		l: &load{power: power},
	}
}

func (r *coarseRun) source() *fnSource {
	return &fnSource{clock: r.e.clock, f: func(now time.Time) (map[int]uint16, error) {
		w := r.l.words(now)
		if now.After(r.failFrom) && !now.After(r.fail) {
			return nil, context.DeadlineExceeded
		}
		return w, nil
	}}
}

// session runs one collector until end.
func (r *coarseRun) session(t *testing.T, end time.Time) {
	t.Helper()
	src := r.source()
	r.e.runStopped(t, r.e.build(t, r.s, map[string]collector.Source{"d1": src}), end)
}

// idle lets the device run on while pvmon is stopped.
func (r *coarseRun) idle(until time.Time) {
	for r.e.clock.Now().Before(until) {
		r.e.clock.Advance(pollInterval)
		r.l.words(r.e.clock.Now())
	}
}

// slot returns the booked total of the slot that starts at m minutes after moreStart.
func (r *coarseRun) slot(t *testing.T, m int) energyTotal {
	t.Helper()
	from := moreStart.Add(time.Duration(m) * time.Minute)
	return r.e.total(t, "backup", "energy_in", from, from.Add(15*time.Minute))
}

// TestClockCorrectedForward: the board boots days behind and gets the true time later. The
// correction is no silence of the device: a daily counter is not booked a second time.
func TestClockCorrectedForward(t *testing.T) {
	t.Parallel()
	r := newCoarseRun(t, constant(6000))
	r.session(t, minutes(20))
	r.idle(minutes(60))
	boot := moreStart.AddDate(0, 0, -3)
	r.e.clock.Set(boot)
	r.l.last = boot
	c := r.e.build(t, r.s, map[string]collector.Source{"d1": r.source()})
	require.NoError(t, c.Start(context.Background()))
	r.e.runUntil(boot.Add(10*time.Minute), pollInterval)
	step := minutes(70).Sub(r.e.clock.Now())
	r.e.clock.Step(step)
	r.l.last = r.l.last.Add(step - 2*time.Minute) // the counter moved across the step
	r.e.runUntil(minutes(80), pollInterval)
	require.NoError(t, c.Stop())
	tot := r.e.total(t, "backup", "energy_in", boot, minutes(90))
	assert.InDelta(t, 8200, tot.Wh, 500, "20 + 40 + 10 + 2 + 10 min at 6 kW")
	// The correction is no time of the history recorded before the clock went wrong.
	assert.Zero(t, r.slot(t, 0).Flags, "counter")
	// Not the first slot: the first poll of a run flags its own.
	grid := r.e.total(t, "grid", "energy_in", minutes(15), minutes(30))
	assert.Zero(t, grid.Flags&(storage.FlagGap|storage.FlagUnplaced), "power only")
}

// TestBookingWaitsForTheClock: the board boots shortly after the last reading and gets the
// true time two minutes later. Nothing is booked before that, so the downtime energy does
// not land on the wrong clock.
func TestBookingWaitsForTheClock(t *testing.T) {
	t.Parallel()
	r := newCoarseRun(t, constant(6000))
	// A power-only grid block would be integrated, so the device would not wait.
	r.s = oneDevice(t, coarseProfile+`      energy_in: { addr: 101, type: u16, scale: 0.1,
        unit: kWh, counter: daily_reset, reset_group: daily, resolution: 0.1 }
`, site.DeviceSpec{Unit: 1}, "backup", "grid")
	r.session(t, minutes(20))
	r.idle(minutes(140))
	r.e.clock.Set(minutes(21))
	r.e.clock.SetSynced(false)
	r.l.last = minutes(21)
	c, err := collector.New(collector.Settings{
		Site: r.s, Connection: onlyConnection(r.s), Location: berlin,
		Sources:   map[string]collector.Source{"d1": r.source()},
		BookAfter: r.e.clock.Uptime() + 5*time.Minute,
	}, r.e.deps(t, r.e.store.Collector(), quietReporter(t)))
	require.NoError(t, err)
	require.NoError(t, c.Start(context.Background()))
	r.e.runUntil(minutes(23), pollInterval)
	step := minutes(142).Sub(r.e.clock.Now())
	r.e.clock.Step(step)
	r.l.last = r.l.last.Add(step)
	r.e.runUntil(minutes(150), pollInterval)
	require.NoError(t, c.Stop())
	assert.Less(t, r.slot(t, 15).Wh, 2000.0, "not all in the slot of the boot")
	tot := r.e.total(t, "backup", "energy_in", moreStart, minutes(165))
	assert.InDelta(t, 15000, tot.Wh, 500, "150 min at 6 kW")
}

func minutes(m int) time.Time { return moreStart.Add(time.Duration(m) * time.Minute) }

func constant(w float64) func(time.Time) float64 { return func(time.Time) float64 { return w } }

// TestCoarseStepFollowsPower: two idle hours, then 2 kW. The first 0.1 kWh step lands
// where the power flowed, not spread evenly over the idle hours.
func TestCoarseStepFollowsPower(t *testing.T) {
	t.Parallel()
	r := newCoarseRun(t, func(now time.Time) float64 {
		if now.Before(minutes(120)) {
			return 0
		}
		return 2000
	})
	r.session(t, minutes(135))
	idle := r.e.total(t, "backup", "energy_in", moreStart, minutes(120))
	assert.Equal(t, 8, idle.Buckets, "the idle slots are booked")
	// The trapezoid of the poll before the power started (0 W → 2 kW) belongs to 11:45.
	edge := 2000.0 / 2 * pollInterval.Hours()
	assert.InDelta(t, 0, idle.Wh, edge+1e-6, "no energy in the idle hours")
	assert.InDelta(t, 500, r.slot(t, 120).Wh, edge+1e-6, "15 min at 2 kW, in 0.1 kWh steps")
	assert.Zero(t, idle.Flags|r.slot(t, 120).Flags)
}

// TestResetKeepsEnergyInItsPeriod: the first booking after a reset is shaped only by the
// power after it, so the period before the reset ends at its last register value.
func TestResetKeepsEnergyInItsPeriod(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		power  float64
		before time.Duration // reset this long before the slot boundary
	}{
		"on the boundary":          {power: 450},
		"device clock early":       {power: 450, before: 15 * time.Second},
		"high power":               {power: 5000, before: 15 * time.Second},
		"no step before confirmed": {power: 370},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newCoarseRun(t, constant(c.power))
			r.l.reset = minutes(120).Add(-c.before)
			r.session(t, minutes(180))
			// What the register showed just before the reset, plus the new day's energy
			// that really flowed before the boundary.
			register := math.Floor(c.power*(r.l.reset.Sub(moreStart)-pollInterval).Hours()/100) * 100
			want := register + c.power*c.before.Hours()
			// One poll of power may fall on either side of the reset.
			edge := c.power*pollInterval.Hours() + 1
			before := r.e.total(t, "backup", "energy_in", moreStart, minutes(120))
			assert.InDelta(t, want, before.Wh, edge)
		})
	}
}

// TestResetInsideSlotSplitsByPower: after hours without a counter step a load starts half
// a minute before the device resets in the middle of a slot. The slot keeps what flowed
// after the reset, not a share of it by time.
func TestResetInsideSlotSplitsByPower(t *testing.T) {
	t.Parallel()
	const load = 6000.0 // W
	r := newCoarseRun(t, func(now time.Time) float64 {
		switch {
		case now.Before(minutes(22)):
			return 600 // 220 Wh: 200 on the register, so the reset shows as a drop
		case now.Before(minutes(126)):
			return 0
		}
		return load
	})
	r.l.reset = minutes(126).Add(30 * time.Second)
	r.session(t, minutes(165))
	// The 50 Wh before the reset never reached a counter step. One counter step and one
	// poll of power may lie on either side.
	after := load * minutes(135).Sub(r.l.reset).Hours()
	assert.InDelta(t, after, r.slot(t, 120).Wh, 100+load*pollInterval.Hours())
}

// TestStepAfterResetStartsAtReset: the counter still reads 0 when the reset is confirmed.
// Its first step then covers the time since the reset, not since the confirmation.
func TestStepAfterResetStartsAtReset(t *testing.T) {
	t.Parallel()
	const load = 300.0 // W: the first step comes 20 min after the reset
	r := newCoarseRun(t, constant(load))
	r.l.reset = minutes(128)
	r.session(t, minutes(210))
	edge := load*pollInterval.Hours() + 1
	assert.InDelta(t, load*7/60, r.slot(t, 120).Wh, edge, "the new day before the boundary")
	for _, m := range []int{135, 150, 165} {
		assert.InDelta(t, load/4, r.slot(t, m).Wh, edge, "slot %d", m)
	}
}

// TestStepBeforeConfirmationKeepsItsTime: the counter steps while the reset is pending.
// The next step covers the time since that change, not since the confirmation.
func TestStepBeforeConfirmationKeepsItsTime(t *testing.T) {
	t.Parallel()
	const load = 600.0 // W: steps 10 and 20 min after the reset, confirmation after 15
	r := newCoarseRun(t, constant(load))
	r.l.reset = minutes(121)
	r.session(t, minutes(180))
	assert.InDelta(t, load*14/60, r.slot(t, 120).Wh, 10, "the new day before the boundary")
	assert.InDelta(t, load/4, r.slot(t, 135).Wh, 10)
}

// TestResetEndsAnEarlierOutage: a counter stands still from before an outage until the
// reset. Its first step of the new day does not cover that outage.
func TestResetEndsAnEarlierOutage(t *testing.T) {
	t.Parallel()
	r := newCoarseRun(t, func(now time.Time) float64 {
		if now.Before(minutes(30)) || !now.Before(minutes(150)) {
			return 600
		}
		return 0
	})
	r.failFrom, r.fail = minutes(60), minutes(80)
	r.l.reset = minutes(120)
	r.session(t, minutes(195))
	for _, m := range []int{150, 165, 180} {
		assert.Zero(t, r.slot(t, m).Flags&storage.FlagEstimated, "slot %d", m)
	}
}

// TestOutageWhileResetPending: a short outage inside the 15 min of a pending reset. What
// the power does not explain there is a span, never lost.
func TestOutageWhileResetPending(t *testing.T) {
	t.Parallel()
	const load = 4000.0 // W
	r := newCoarseRun(t, constant(load))
	r.l.reset = minutes(121)
	r.failFrom, r.fail = minutes(129), minutes(135).Add(30*time.Second)
	r.session(t, minutes(180))
	tot := r.e.total(t, "backup", "energy_in", minutes(120), minutes(180))
	assert.InDelta(t, load*59/60, tot.Wh, 100+load*pollInterval.Hours())
	require.Len(t, r.e.spans(t, "backup", "energy_in", minutes(120), minutes(180)), 1)
}

// TestCounterWithoutFlowInPowerIsASpan: the counter steps while the power reads 0. Nothing
// tells when that energy flowed, so no slot gets a share of it.
func TestCounterWithoutFlowInPowerIsASpan(t *testing.T) {
	t.Parallel()
	r := newCoarseRun(t, constant(0))
	r.l.extra = func(now time.Time) float64 { return 200 } // draw below the power register
	r.session(t, minutes(65))
	spans := r.e.spans(t, "backup", "energy_in", moreStart, minutes(75))
	require.NotEmpty(t, spans)
	for _, b := range r.e.buckets(t, "backup", "energy_in", moreStart, minutes(60)) {
		assert.Zero(t, b.Wh, "slot %d", b.Slot)
	}
}

// TestRestartKeepsOnlyTheMeasuredPart: after a restart the power measured since then places
// its energy; what flowed while pvmon was stopped stays a span.
func TestRestartKeepsOnlyTheMeasuredPart(t *testing.T) {
	t.Parallel()
	const load = 1200.0 // W: one counter step each 5 min
	r := newCoarseRun(t, constant(load))
	r.session(t, minutes(20))
	r.idle(minutes(50))
	r.session(t, minutes(90))
	spans := r.e.spans(t, "backup", "energy_in", moreStart, minutes(90))
	require.Len(t, spans, 1)
	assert.InDelta(t, load/2, spans[0].Wh, 110, "30 min stopped")
	assert.Equal(t, collector.Slot(minutes(45)), spans[0].Last, "ends at the restart")
	assert.InDelta(t, load/4, r.slot(t, 60).Wh, 100, "measured again")
}

// TestShareOfUnmeteredCounterFollowsItsPower: only a string has a meter. Its share is
// still placed by the power of the parent block, not kept as a span.
func TestShareOfUnmeteredCounterFollowsItsPower(t *testing.T) {
	t.Parallel()
	const profile = profHead + `  pv:
    role: pv
    channels:
      power: { addr: 100, type: u16, unit: W }
      energy_out: { addr: 101, type: u16, scale: 0.1, unit: kWh, counter: daily_reset,
        reset_group: daily, resolution: 0.1 }
  pv1:
    role: pv
    channels:
      power: { addr: 100, type: u16, unit: W }
      energy_out: { derive: share, of: pv.energy_out, by: power }
  grid:
    role: grid
    channels:
      power: { addr: 104, type: i32, unit: W }
`
	e := newEnv(t, moreStart)
	r := &coarseRun{
		e: e, s: oneDevice(t, profile, site.DeviceSpec{Unit: 1}, "pv1", "grid"),
		l: &load{power: constant(1200)},
	}
	r.session(t, minutes(60))
	assert.Empty(t, e.spans(t, "pv1", "energy_out", moreStart, minutes(60)))
	got := e.total(t, "pv1", "energy_out", minutes(15), minutes(30))
	assert.InDelta(t, 300, got.Wh, 100)
}

// TestOneLimit: failed polls and a restart are bridged up to GapAfter and are unmeasured
// beyond it, also across a slot boundary.
func TestOneLimit(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		down    time.Duration
		restart bool
		spans   bool
	}{
		"failed polls": {down: 4 * time.Minute},
		"restart":      {down: 4 * time.Minute, restart: true},
		"long failure": {down: 7 * time.Minute, spans: true},
		"long restart": {down: 7 * time.Minute, restart: true, spans: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newCoarseRun(t, constant(6000)) // a step each minute
			from := minutes(30).Add(-c.down / 2)
			if c.restart {
				r.session(t, from)
				r.idle(from.Add(c.down))
			} else {
				r.failFrom, r.fail = from, from.Add(c.down)
			}
			r.session(t, minutes(60))
			got := r.e.spans(t, "backup", "energy_in", moreStart, minutes(60))
			assert.Equal(t, c.spans, len(got) > 0, "%v", got)
		})
	}
}

// TestShortFailureIsNotEstimated: one failed poll is a slow cycle, not an outage.
func TestShortFailureIsNotEstimated(t *testing.T) {
	t.Parallel()
	r := newCoarseRun(t, constant(1200))
	r.failFrom, r.fail = minutes(20), minutes(20).Add(pollInterval)
	r.session(t, minutes(60))
	tot := r.e.total(t, "backup", "energy_in", moreStart, minutes(60))
	assert.InDelta(t, 1200, tot.Wh, 100)
	assert.Zero(t, tot.Flags&(storage.FlagEstimated|storage.FlagGap))
}

// TestOutageFlagsOnlyItsSlots: a 15-minute outage flags the slots it covers, not the
// slots before it where the counter was read.
func TestOutageFlagsOnlyItsSlots(t *testing.T) {
	t.Parallel()
	r := newCoarseRun(t, constant(1200))
	r.failFrom, r.fail = minutes(20), minutes(35)
	r.session(t, minutes(60))
	assert.Zero(t, r.slot(t, 0).Flags&storage.FlagEstimated, "before the outage")
	assert.NotZero(t, r.slot(t, 15).Flags&storage.FlagEstimated, "the outage starts here")
	assert.NotZero(t, r.slot(t, 30).Flags&storage.FlagEstimated, "the outage ends here")
	assert.Zero(t, r.slot(t, 45).Flags&storage.FlagEstimated, "after the outage")
	tot := r.e.total(t, "backup", "energy_in", moreStart, minutes(60))
	assert.InDelta(t, 1200, tot.Wh, 100, "the counter covers the outage")
	assert.Zero(t, tot.Flags&storage.FlagGap)
}

// TestRestartEstimates: a quick restart flags nothing; a long one flags its downtime only,
// also when the delta that covers it is booked after the restart.
func TestRestartEstimates(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		down      time.Duration
		estimated bool
	}{
		"quick": {down: 20 * time.Second},
		"long":  {down: 20 * time.Minute, estimated: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newCoarseRun(t, constant(600))
			r.session(t, minutes(20))
			r.idle(minutes(20).Add(c.down))
			r.session(t, minutes(75))
			assert.Zero(t, r.slot(t, 0).Flags&storage.FlagEstimated, "before the stop")
			assert.Equal(t, c.estimated, r.slot(t, 30).Flags&storage.FlagEstimated != 0,
				"the downtime")
			assert.Zero(t, r.slot(t, 60).Flags&storage.FlagEstimated, "after the restart")
			tot := r.e.total(t, "backup", "energy_in", moreStart, minutes(75))
			assert.InDelta(t, 750, tot.Wh, 100, "the counter covers the downtime")
		})
	}
}

// TestCoarseLifetimeStepFollowsPower: a lifetime counter in 100 Wh steps keeps its base
// while it does not move, so its first step after idle hours is shaped by the power too.
func TestCoarseLifetimeStepFollowsPower(t *testing.T) {
	t.Parallel()
	e := newEnv(t, moreStart)
	s := oneDevice(t, nettingProfile(100), site.DeviceSpec{Unit: 1}, "grid")
	var wh float64
	last := moreStart
	src := &fnSource{clock: e.clock, f: func(now time.Time) (map[int]uint16, error) {
		p := 0
		if !now.Before(minutes(120)) {
			p = 2000
		}
		wh += float64(p) * now.Sub(last).Hours()
		last = now
		return gridWords(uint32(math.Floor(wh/100)*100)+500_000, 300_000, p), nil
	}}
	e.runStopped(t, e.build(t, s, map[string]collector.Source{"d1": src}), minutes(135))
	edge := 2000.0 / 2 * pollInterval.Hours()
	idle := e.total(t, "grid", "energy_in", moreStart, minutes(120))
	assert.Equal(t, 8, idle.Buckets, "the idle slots are booked")
	assert.InDelta(t, 0, idle.Wh, edge+1e-6, "no energy in the idle hours")
	assert.InDelta(t, 500, e.total(t, "grid", "energy_in", minutes(120), minutes(135)).Wh,
		edge+1e-6, "15 min at 2 kW, in 100 Wh steps")
}

// recordStore records the number of energy rows of every flush.
type recordStore struct {
	storage.CollectorStore
	mu   sync.Mutex
	rows []int
}

func (s *recordStore) Flush(ctx context.Context, b storage.Batch) error {
	s.mu.Lock()
	s.rows = append(s.rows, len(b.Energy))
	s.mu.Unlock()
	return s.CollectorStore.Flush(ctx, b)
}

// TestIdleCounterWritesOnlyNewSlots: a counter that does not move books 0 Wh only since
// its last booking, so every flush writes the same few rows, not a growing span.
func TestIdleCounterWritesOnlyNewSlots(t *testing.T) {
	t.Parallel()
	for name, yaml := range map[string]string{
		"daily":    coarseProfile,
		"lifetime": nettingProfile(100),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t, moreStart)
			s := oneDevice(t, yaml, site.DeviceSpec{Unit: 1}, "grid")
			if name == "daily" {
				s = oneDevice(t, yaml, site.DeviceSpec{Unit: 1}, "backup", "grid")
			}
			src := &fnSource{clock: e.clock, f: func(time.Time) (map[int]uint16, error) {
				w := gridWords(500_000, 300_000, 0)
				w[101] = 7 // the daily counter stands at 0.7 kWh
				return w, nil
			}}
			st := &recordStore{CollectorStore: e.store.Collector()}
			c := e.buildWith(t, st, s, map[string]collector.Source{"d1": src})
			e.runStopped(t, c, minutes(120))
			st.mu.Lock()
			defer st.mu.Unlock()
			assert.Greater(t, len(st.rows), 10)
			const maxRows = 6 // a few series, each the current slot and maybe the one before
			for i, n := range st.rows {
				assert.LessOrEqual(t, n, maxRows, "flush %d", i)
			}
		})
	}
}

// TestNettingOutageUsesLastPoll: with an idle import counter, the net of an outage lands
// in the outage, not spread back to the last change of the import counter.
func TestNettingOutageUsesLastPoll(t *testing.T) {
	t.Parallel()
	e := newEnv(t, moreStart)
	s := oneDevice(t, nettingProfile(1), site.DeviceSpec{Unit: 1, Netting: "app"}, "grid")
	src := &fnSource{clock: e.clock, f: func(now time.Time) (map[int]uint16, error) {
		if now.After(minutes(60)) && !now.After(minutes(80)) {
			return nil, context.DeadlineExceeded
		}
		exp := uint32(now.Sub(moreStart).Hours() * 1200) // 1.2 kW export, import idle
		return gridWords(500_000, 300_000+exp, -1200), nil
	}}
	e.runStopped(t, e.build(t, s, map[string]collector.Source{"d1": src}), minutes(90))
	before := e.total(t, "grid", "energy_out", moreStart, minutes(60))
	assert.InDelta(t, 1200, before.Wh, 5, "the first hour keeps its own export")
	assert.Zero(t, before.Flags&storage.FlagEstimated)
	outage := e.total(t, "grid", "energy_out", minutes(60), minutes(90))
	assert.InDelta(t, 600, outage.Wh, 5)
	assert.NotZero(t, outage.Flags&storage.FlagEstimated)
}

// TestLifetimeRestartAfterIdleDays: a wallbox idle for two days charges while pvmon is
// stopped. The energy lands in the downtime, not on the idle days before it.
func TestLifetimeRestartAfterIdleDays(t *testing.T) {
	t.Parallel()
	e := newEnv(t, moreStart)
	s := oneDevice(t, nettingProfile(1), site.DeviceSpec{Unit: 1}, "grid")
	imp := uint32(500_000)
	src := &fnSource{clock: e.clock, f: func(time.Time) (map[int]uint16, error) {
		return gridWords(imp, 300_000, 0), nil
	}}
	stop := moreStart.Add(48 * time.Hour)
	e.runStopped(t, e.build(t, s, map[string]collector.Source{"d1": src}), stop)
	e.clock.Advance(30 * time.Minute)
	imp += 5000 // 5 kWh charged during the downtime
	e.runStopped(t, e.build(t, s, map[string]collector.Source{"d1": src}),
		stop.Add(45*time.Minute))
	idle := e.total(t, "grid", "energy_in", moreStart, stop.Add(-15*time.Minute))
	assert.InDelta(t, 0, idle.Wh, 1e-6, "the idle days stay at 0")
	down := e.total(t, "grid", "energy_in", stop.Add(-15*time.Minute), stop.Add(45*time.Minute))
	assert.InDelta(t, 5000, down.Wh, 1e-6)
	assert.NotZero(t, down.Flags&storage.FlagEstimated, "the downtime is an outage")
}

// TestRestartWithWrongClock: a board without a battery clock boots with a time before or
// shortly after the last reading. The energy of the downtime is still booked.
func TestRestartWithWrongClock(t *testing.T) {
	t.Parallel()
	for name, boot := range map[string]time.Time{
		"behind": minutes(10), "ahead": minutes(21),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newCoarseRun(t, constant(6000))
			r.session(t, minutes(20))
			r.idle(minutes(140))
			r.e.clock.Set(boot)
			r.l.last = boot
			r.session(t, boot.Add(15*time.Minute))
			tot := r.e.total(t, "backup", "energy_in", moreStart, minutes(45))
			// 20 + 120 min, then 15 min on the wrong clock, at 6 kW
			assert.InDelta(t, 15500, tot.Wh, 500)
		})
	}
}

func onlyConnection(s *site.Site) string {
	for name := range s.Connections {
		return name
	}
	return ""
}
