package collector

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/health"
	"github.com/dombyte/pvmon/internal/profile"
	"github.com/dombyte/pvmon/internal/site"
	"github.com/dombyte/pvmon/internal/storage"
	storagemocks "github.com/dombyte/pvmon/internal/storage/mocks"
	"github.com/dombyte/pvmon/internal/transport/modbus"
	"github.com/dombyte/pvmon/internal/util/clocktest"
)

var branchStart = time.Date(2026, 6, 1, 8, 0, 0, 0, time.UTC)

func TestTwinStateErrors(t *testing.T) {
	t.Parallel()
	busy := errors.New("busy")
	key := storage.SeriesKey{Meter: "grid", Channel: "grid_import_raw"}
	for name, expect := range map[string]func(*storagemocks.MockCollectorStore){
		"series": func(s *storagemocks.MockCollectorStore) {
			s.EXPECT().SeriesID(mock.Anything, key).Return(0, busy)
		},
		"states": func(s *storagemocks.MockCollectorStore) {
			s.EXPECT().SeriesID(mock.Anything, key).Return(7, nil)
			s.EXPECT().CounterStates(mock.Anything, []int64{7}).Return(nil, busy)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			store := storagemocks.NewMockCollectorStore(t)
			expect(store)
			c := &Collector{d: Deps{Store: store}}
			pl := &devicePlan{counters: []counterPlan{{twin: &key}}}
			err := c.adoptTwins(context.Background(), pl, nil, nil)
			require.ErrorIs(t, err, busy)
		})
	}
}

// startSite is a device with one grid meter that has a lifetime counter.
func startSite() *site.Site {
	return &site.Site{
		Connections: map[string]*site.Connection{"c": {Devices: []string{"d"}}},
		Devices: map[string]*site.Device{"d": {
			ID: "d", Meters: []string{"grid"},
			Profile: &profile.Loaded{Profile: &profile.Profile{Blocks: map[string]profile.Block{
				"g": {Role: profile.RoleGrid, Channels: map[string]profile.Channel{
					"energy_in": {Counter: profile.CounterLifetime, Unit: "Wh"},
				}},
			}}},
			Blocks: []string{"g"},
		}},
		Meters: map[string]*site.Meter{
			"grid": {ID: "grid", Device: "d", Source: "g", Role: profile.RoleGrid},
		},
	}
}

func TestStartReportsUnreadableState(t *testing.T) {
	t.Parallel()
	busy := errors.New("busy")
	for name, expect := range map[string]func(*storagemocks.MockCollectorStore_Expecter){
		"twin": func(s *storagemocks.MockCollectorStore_Expecter) {
			s.SeriesID(mock.Anything, mock.Anything).Return(0, busy)
		},
		"waiting readings": func(s *storagemocks.MockCollectorStore_Expecter) {
			s.SeriesID(mock.Anything, mock.Anything).Return(0, storage.ErrNotFound)
			s.LastStatus(mock.Anything, "d").Return(nil, nil)
			s.Pending(mock.Anything, "d").Return(nil, busy)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			store := storagemocks.NewMockCollectorStore(t)
			store.EXPECT().EnsureSeries(mock.Anything, mock.Anything, mock.Anything).
				Return(nil, nil)
			store.EXPECT().CounterStates(mock.Anything, mock.Anything).Return(nil, nil)
			expect(store.EXPECT())
			c := &Collector{
				s: Settings{Site: startSite(), Connection: "c"},
				d: Deps{Store: store, Clock: clocktest.New(branchStart), Log: zerolog.Nop()},
			}
			require.ErrorIs(t, c.Start(context.Background()), busy)
		})
	}
}

func TestLogs(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	c := &Collector{d: Deps{Log: zerolog.New(&out)}}
	c.logClockStep(time.Second)
	assert.Empty(t, out.String())
	c.logClockStep(-time.Hour)
	assert.Contains(t, out.String(), "system clock jumped")

	r := &deviceRun{dev: &site.Device{ID: "a"}, state: health.DeviceStale}
	c.logState(r, nil)
	assert.Contains(t, out.String(), "device stale")
	r.state = health.DeviceOffline
	c.logState(r, modbus.ErrIllegalAddress)
	assert.Contains(t, out.String(), "try read: direct")
}

// A batch after a long outage gets the long timeout and reports progress.
func TestLargeBatchFlush(t *testing.T) {
	t.Parallel()
	clock := clocktest.New(branchStart)
	store := storagemocks.NewMockCollectorStore(t)
	c := &Collector{
		s: Settings{Location: time.UTC}, d: Deps{Store: store, Clock: clock},
		acc: NewAccumulator(),
	}
	for i := range largeBatch + 1 {
		c.acc.AddEnergy(int64(i), Energy{To: branchStart})
	}
	store.EXPECT().Flush(mock.Anything, mock.Anything).RunAndReturn(
		func(ctx context.Context, b storage.Batch) error {
			deadline, ok := ctx.Deadline()
			assert.True(t, ok)
			assert.Greater(t, time.Until(deadline), flushTimeout)
			clock.Advance(time.Minute)
			b.Progress()
			return nil
		})
	require.NoError(t, c.flush(context.Background(), branchStart, largeFlushTimeout))
	assert.Equal(t, branchStart.Add(time.Minute), c.beat.Last())
}

// A busy database must block neither the loop nor a stop for long.
func TestBlockingCallsAreBounded(t *testing.T) {
	t.Parallel()
	store := storagemocks.NewMockCollectorStore(t)
	store.EXPECT().AddStatus(mock.Anything, mock.Anything).RunAndReturn(
		func(ctx context.Context, _ []storage.StatusEvent) error {
			deadline, ok := ctx.Deadline()
			assert.True(t, ok)
			assert.LessOrEqual(t, time.Until(deadline), flushTimeout)
			return nil
		})
	c := &Collector{d: Deps{Store: store}}
	c.saveStatus(context.Background(), []storage.StatusEvent{{Device: "d"}})
	assert.Less(t, flushTimeout+modbus.MaxTimeout, health.StopTimeout)
}

// A clock that was behind is corrected: every instant taken with it moves up to the last
// poll, so the correction is no time that passed.
func TestCatchUpRaisesEveryInstant(t *testing.T) {
	t.Parallel()
	const poll = 5 * time.Second
	old, floor := branchStart.AddDate(0, 0, -3), branchStart.Add(-poll)
	was := func() *reading { return &reading{at: old} }
	daily := &Daily{guard: guard{base: was()}, last: *was(), low: *was()}
	g := &Group{last: old, start: old, members: []*Daily{daily}}
	life := &counter{life: &Lifetime{guard: guard{base: was()}, drop: was()}}
	life.still = stillCounter{since: old}
	integ := &Integrator{prev: was()}
	r := &deviceRun{
		dev: &site.Device{Interval: poll}, lastOK: old, netAt: old, heard: time.Hour,
		counters: []*counter{life, {daily: daily}},
		groups:   map[string]*groupRun{"daily": {g: g}},
		integ:    map[ref]*Integrator{{"g", "power"}: integ},
	}
	r.catchUp(branchStart, r.heard+poll)
	for name, got := range map[string]time.Time{
		"last poll": r.lastOK, "netting": r.netAt, "integrator": integ.prev.at,
		"group": g.last, "reset start": g.start, "lifetime drop": life.life.drop.at,
		"daily change": daily.last.at, "daily low": daily.low.at,
	} {
		assert.Equal(t, floor, got, name)
	}
	assert.Zero(t, life.still, "the watch for a frozen counter starts again")
}

// A drop that is pending when the clock is corrected still waits its 15 min.
func TestCatchUpDoesNotConfirmAPendingDrop(t *testing.T) {
	t.Parallel()
	base, old := 5000.0, branchStart.AddDate(0, 0, -3)
	life := &counter{life: NewLifetime(CounterConfig{}, &base, old)}
	daily := &counter{daily: NewDaily(CounterConfig{}, &base, old)}
	g := NewGroup([]*Daily{daily.daily}, 0, time.UTC, old, time.Time{})
	r := &deviceRun{
		dev: &site.Device{Interval: time.Minute}, lastOK: old.Add(time.Minute),
		heard: time.Hour, counters: []*counter{life, daily},
		groups: map[string]*groupRun{"daily": {g: g}},
	}
	update := func(at time.Time) (Delta, Delta) {
		return life.life.Update(1, at), g.Update(at, false, []Reading{{0, true}})[0]
	}
	update(old.Add(time.Minute))
	r.catchUp(branchStart, r.heard+time.Minute)
	l, d := update(branchStart)
	assert.True(t, l.Held, "lifetime")
	assert.True(t, d.Held, "daily")
	l, d = update(branchStart.Add(ResetConfirm))
	assert.Equal(t, EventReplaced, l.Event)
	assert.True(t, d.ResetSeen)
}

func TestLimitCoversTwoSlowIntervals(t *testing.T) {
	t.Parallel()
	for interval, want := range map[time.Duration]time.Duration{
		5 * time.Second: GapAfter, 10 * time.Minute: 20 * time.Minute,
	} {
		r := &deviceRun{dev: &site.Device{Interval: interval}}
		assert.Equal(t, want, r.limit())
	}
}

// An idle counter did not change for hours but was read until the stop.
func TestRestoreCountsFromTheLastRead(t *testing.T) {
	t.Parallel()
	raw, read := 5000.0, branchStart.Add(-time.Minute)
	key := storage.SeriesKey{Meter: "m", Channel: "energy_in"}
	r := newDeviceRun(runInput{
		dev: &site.Device{}, loc: time.UTC, ids: map[storage.SeriesKey]int64{key: 1},
		plan: &devicePlan{counters: []counterPlan{{kind: profile.CounterLifetime, input: key}}},
		states: map[int64]storage.CounterState{1: {
			Raw: &raw, At: read.Add(-9 * time.Hour).UnixMilli(), Seen: read.UnixMilli(),
		}},
	})
	assert.True(t, read.Equal(r.lastOK))
}

func TestReversedStateKeepsOnlyTheReset(t *testing.T) {
	t.Parallel()
	raw, reversed := 5000.0, true
	st := storage.CounterState{Raw: &raw, At: 1, Seen: 2, ResetAt: 3, Reversed: &reversed}
	assert.Equal(t, storage.CounterState{ResetAt: 3}, ofRegister(st, false, ""))
	assert.Equal(t, st, ofRegister(st, true, ""))
}

// The poll after a skipped one nets from the counters, never from the power across it.
func TestSkippedNettingForgetsThePower(t *testing.T) {
	t.Parallel()
	r := &deviceRun{netInt: Integrator{prev: &reading{v: 1000, at: branchStart}}}
	r.skipNetting(&booking{at: branchStart.Add(time.Minute)}, &nettingPlan{})
	_, ok := r.netInt.Update(1000, branchStart.Add(2*time.Minute), false)
	assert.False(t, ok)
}

func TestCatchUpRaisesPendingReset(t *testing.T) {
	t.Parallel()
	g := newGroup(1, 0)
	g.pending = &pendingReset{at: branchStart, prev: branchStart.Add(-time.Second)}
	floor := branchStart.Add(time.Hour)
	g.raise(floor)
	assert.Equal(t, floor, g.pending.at)
	assert.Equal(t, floor, g.pending.prev)
}

func TestExpectedResetBeforeTodaysTime(t *testing.T) {
	t.Parallel()
	g := newGroup(1, 9*time.Hour)
	g.loc = time.UTC
	want := time.Date(2026, 5, 31, 9, 0, 0, 0, time.UTC)
	assert.Equal(t, want, g.expectedReset(branchStart), "configured rollover")
	g.lastReset = want.AddDate(0, 0, -3)
	assert.Equal(t, want, g.expectedReset(branchStart), "learned time")
}

// A member that rose while the group was not yet reset books that rise with the reset.
func TestResetBooksHeldRise(t *testing.T) {
	t.Parallel()
	members := []*Daily{
		NewDaily(CounterConfig{}, nil, time.Time{}),
		NewDaily(CounterConfig{}, nil, time.Time{}),
	}
	g := NewGroup(members, 0, time.UTC, time.Time{}, time.Time{})
	var got []Delta
	for _, p := range []struct {
		at   time.Duration
		a, b float64
	}{
		{0, 500, 500},
		{time.Minute, 0, 600},     // a has reset, b not yet: its rise is held
		{2 * time.Minute, 0, 10},  // b resets too
		{20 * time.Minute, 5, 20}, // confirmed
	} {
		got = g.Update(branchStart.Add(p.at), false,
			[]Reading{{p.a, true}, {p.b, true}})
	}
	assert.InDelta(t, 120, got[1].Wh, 1e-9, "20 new plus 100 held")
}

// Two counters that jump at once are both held: nothing is netted from them.
func TestDoubtedCounters(t *testing.T) {
	t.Parallel()
	imp, exp := ref{"g", "energy_in"}, ref{"g", "energy_out"}
	np := &nettingPlan{imp: imp, exp: exp}
	r := &deviceRun{byRef: map[ref]*counter{
		imp: {life: &Lifetime{}}, exp: {life: &Lifetime{}},
	}}
	b := &booking{deltas: map[ref]Delta{exp: {Held: true}}}
	assert.True(t, r.doubted(b, np))
	assert.False(t, r.doubted(&booking{}, np))
}

func TestUnpairedHidesImportWhenExportIsHeld(t *testing.T) {
	t.Parallel()
	imp, exp := ref{"g", "energy_in"}, ref{"g", "energy_out"}
	base := 1000.0
	life := func() *counter {
		return &counter{life: NewLifetime(CounterConfig{MaxPower: 1000}, &base, branchStart)}
	}
	r := &deviceRun{byRef: map[ref]*counter{imp: life(), exp: life()}}
	vals := decoded{"g": {
		"energy_in": {Num: 1000, Valid: true}, "energy_out": {Num: 9e6, Valid: true},
	}}
	got := r.unpaired(&nettingPlan{imp: imp, exp: exp}, vals, branchStart.Add(time.Second))
	assert.Equal(t, []ref{imp}, got)
}

func TestIDListThatIsNoList(t *testing.T) {
	t.Parallel()
	prof := &profile.Profile{Blocks: map[string]profile.Block{"m": {
		Channels: map[string]profile.Channel{"power": {
			ValueID: &profile.ValueID{IDs: "ids"}, Field: profile.Field{Endpoint: "values"},
		}},
	}}}
	f := &Fetcher{dev: &site.Device{Profile: &profile.Loaded{Profile: prof}}}
	assert.True(t, f.idsStale(map[string]json.RawMessage{
		"ids": []byte(`{"error":1}`), "values": []byte(`[1]`),
	}))
}

func TestPlanWithoutPowerOrDirection(t *testing.T) {
	t.Parallel()
	blk := profile.Block{Role: profile.RoleBattery, Channels: map[string]profile.Channel{
		"soc": {},
	}}
	prof := &profile.Profile{Blocks: map[string]profile.Block{"b": blk, "p": {
		Role: profile.RolePV, Channels: map[string]profile.Channel{"power": {}},
	}}}
	d := &site.Device{Profile: &profile.Loaded{Profile: prof}}
	assert.Zero(t, powerSign(d, nil, ref{"b", "energy_in"}), "no power channel")
	assert.Zero(t, powerSign(d, nil, ref{"p", "energy_in"}), "a pv power never flows in")
	pl := &devicePlan{}
	planIntegration(pl, &site.Meter{Role: profile.RoleBattery, Source: "b"}, blk)
	assert.Empty(t, pl.integrates, "nothing to integrate")
}

// The counters of a grid block used as inverter diagnostic are placed by the grid's power:
// import feeds energy_in.
func TestPowerSignOfADiagnosticGridBlock(t *testing.T) {
	t.Parallel()
	blk := profile.Block{Role: "grid", Channels: map[string]profile.Channel{"power": {}}}
	d := &site.Device{Profile: &profile.Loaded{Profile: &profile.Profile{
		Blocks: map[string]profile.Block{"grid": blk},
	}}}
	m := &site.Meter{Role: "inverter", Block: blk}
	assert.InDelta(t, 1, powerSign(d, m, ref{"grid", "energy_in"}), 0)
	assert.InDelta(t, -1, powerSign(d, m, ref{"grid", "energy_out"}), 0)
}
