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

func TestStartReportsUnreadableTwinState(t *testing.T) {
	t.Parallel()
	busy := errors.New("busy")
	s := &site.Site{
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
	store := storagemocks.NewMockCollectorStore(t)
	store.EXPECT().EnsureSeries(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil)
	store.EXPECT().CounterStates(mock.Anything, mock.Anything).Return(nil, nil)
	store.EXPECT().SeriesID(mock.Anything, mock.Anything).Return(0, busy)
	c := &Collector{
		s: Settings{Site: s, Connection: "c"},
		d: Deps{Store: store, Clock: clocktest.New(branchStart)},
	}
	require.ErrorIs(t, c.Start(context.Background()), busy)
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
