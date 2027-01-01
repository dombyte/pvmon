package collector_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/collector"
	"github.com/dombyte/pvmon/internal/profile"
	"github.com/dombyte/pvmon/internal/site"
	"github.com/dombyte/pvmon/internal/storage"
)

// TestOutageEnergyStaysInOutage: the counter is idle, then the load runs only while the
// device cannot be read. The energy is kept as a span of the outage: not on the last slot
// where power was measured, and not spread over the slots.
func TestOutageEnergyStaysInOutage(t *testing.T) {
	t.Parallel()
	r := newCoarseRun(t, func(now time.Time) float64 {
		switch {
		case now.Before(minutes(5)): // some power long before the outage
			return 600
		case !now.Before(minutes(60)) && now.Before(minutes(90)):
			return 4000
		}
		return 0
	})
	r.failFrom, r.fail = minutes(60).Add(-pollInterval), minutes(90)
	r.session(t, minutes(120))
	before := r.e.total(t, "backup", "energy_in", moreStart, minutes(60))
	assert.InDelta(t, 50, before.Wh, 50+1, "only what was measured before")
	// The outage starts in the last of these slots, so only that one is flagged.
	assert.Zero(t, r.e.total(t, "backup", "energy_in", moreStart, minutes(45)).Flags&
		storage.FlagEstimated)
	// Nothing measured when it flowed: it is a span over the outage, not part of a slot.
	// The last successful poll was less than an interval before minute 60, so the span
	// starts with that slot.
	slots := r.e.buckets(t, "backup", "energy_in", minutes(45), minutes(105))
	for _, b := range slots[1:4] {
		assert.NotZero(t, b.Flags&storage.FlagUnplaced, "slot %d", b.Slot)
		assert.Less(t, b.Wh, 1.0, "slot %d", b.Slot)
	}
	spans := r.e.spans(t, "backup", "energy_in", minutes(45), minutes(105))
	require.Len(t, spans, 1)
	assert.InDelta(t, 2000, spans[0].Wh, 101)
	assert.Equal(t, collector.Slot(minutes(60)), spans[0].First)
	assert.Equal(t, collector.Slot(minutes(90)), spans[0].Last)
}

// A power-only meter has no counter that remembers when pvmon stopped.
func TestPowerOnlyRestartLeavesAGap(t *testing.T) {
	t.Parallel()
	e := newEnv(t, moreStart)
	s := oneDevice(t, integProfile("pv"), site.DeviceSpec{Unit: 1}, "main", "grid")
	src := &fnSource{clock: e.clock, f: func(time.Time) (map[int]uint16, error) {
		return map[int]uint16{100: 1}, nil
	}}
	srcs := map[string]collector.Source{"d1": src}
	e.runStopped(t, e.build(t, s, srcs), moreStart.Add(30*time.Minute))
	e.clock.Advance(time.Hour)
	e.runStopped(t, e.build(t, s, srcs), moreStart.Add(2*time.Hour))
	tot := e.total(t, "main", "energy_out", moreStart.Add(45*time.Minute),
		moreStart.Add(time.Hour))
	assert.NotZero(t, tot.Flags&storage.FlagGap)
}

// After a power cut no stop was stored, so nothing tells how long pvmon did not run: the
// slot of the first poll must not look complete.
func TestPowerOnlyCrashLeavesAGap(t *testing.T) {
	t.Parallel()
	e := newEnv(t, moreStart)
	s := oneDevice(t, integProfile("pv"), site.DeviceSpec{Unit: 1}, "main", "grid")
	srcs := map[string]collector.Source{"d1": &fnSource{
		clock: e.clock,
		f:     func(time.Time) (map[int]uint16, error) { return map[int]uint16{100: 1}, nil },
	}}
	ctx, crash := context.WithCancel(context.Background())
	require.NoError(t, e.build(t, s, srcs).Start(ctx))
	e.runUntil(minutes(17), pollInterval)
	crash() // no Stop: no last flush, no stop event
	require.Eventually(t, func() bool { return e.clock.Waiters() == 0 }, time.Second,
		time.Millisecond)
	e.clock.Advance(10 * time.Minute)
	e.runStopped(t, e.build(t, s, srcs), minutes(45))
	crashed := e.total(t, "main", "energy_out", minutes(15), minutes(30))
	assert.NotZero(t, crashed.Flags&storage.FlagGap)
	after := e.total(t, "main", "energy_out", minutes(30), minutes(45))
	assert.Zero(t, after.Flags&storage.FlagGap)
}

// backSource reads the wall clock 7 s behind from cut on. The poll timer is monotonic, so
// a step back does not move it; the fake clock has no such reading.
type backSource struct {
	*fnSource
	cut time.Time
}

func (s backSource) Fetch(ctx context.Context) (profile.Sample, error) {
	smp, err := s.fnSource.Fetch(ctx)
	if !smp.At.Before(s.cut) {
		smp.At = smp.At.Add(-7 * time.Second)
	}
	return smp, err
}

// A small backward step of the clock misses no poll, so the day stays complete.
func TestPowerOnlySmallStepBackLeavesNoGap(t *testing.T) {
	t.Parallel()
	e := newEnv(t, moreStart)
	s := oneDevice(t, integProfile("pv"), site.DeviceSpec{Unit: 1}, "main", "grid")
	src := &fnSource{clock: e.clock, f: func(time.Time) (map[int]uint16, error) {
		return map[int]uint16{100: 1}, nil
	}}
	srcs := map[string]collector.Source{"d1": backSource{src, minutes(20)}}
	e.runStopped(t, e.build(t, s, srcs), minutes(45))
	tot := e.total(t, "main", "energy_out", minutes(15), minutes(30))
	assert.Zero(t, tot.Flags&storage.FlagGap)
	assert.InDelta(t, 250, tot.Wh, 5, "15 min at 1 kW")
}

// A short failure is bridged like a counter's, a longer one stays a gap (spec 5.3).
func TestPowerOnlyBridgesAShortFailureOnly(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		down time.Duration
		gap  bool
	}{{time.Minute, false}, {8 * time.Minute, true}} {
		e := newEnv(t, moreStart)
		s := oneDevice(t, integProfile("pv"), site.DeviceSpec{Unit: 1}, "main", "grid")
		src := &fnSource{clock: e.clock, f: func(at time.Time) (map[int]uint16, error) {
			if !at.Before(minutes(18)) && at.Before(minutes(18).Add(tc.down)) {
				return nil, errors.New("no answer")
			}
			return map[int]uint16{100: 1}, nil
		}}
		e.runStopped(t, e.build(t, s, map[string]collector.Source{"d1": src}), minutes(45))
		tot := e.total(t, "main", "energy_out", minutes(15), minutes(30))
		assert.Equal(t, tc.gap, tot.Flags&storage.FlagGap != 0, "%v down", tc.down)
		if !tc.gap {
			assert.InDelta(t, 250, tot.Wh, 2, "15 min at 1 kW")
		}
	}
}

// A clean restart within the limit leaves no hole: the first reading reaches back to it.
func TestPowerOnlyRestartIsBridged(t *testing.T) {
	t.Parallel()
	e := newEnv(t, moreStart)
	s := oneDevice(t, integProfile("pv"), site.DeviceSpec{Unit: 1}, "main", "grid")
	src := &fnSource{clock: e.clock, f: func(time.Time) (map[int]uint16, error) {
		return map[int]uint16{100: 1}, nil
	}}
	srcs := map[string]collector.Source{"d1": src}
	e.runStopped(t, e.build(t, s, srcs), minutes(20))
	e.clock.Advance(time.Minute)
	e.runStopped(t, e.build(t, s, srcs), minutes(45))
	tot := e.total(t, "main", "energy_out", minutes(15), minutes(30))
	assert.Zero(t, tot.Flags&storage.FlagGap)
	assert.InDelta(t, 250, tot.Wh, 2, "15 min at 1 kW")
}

// A power value that is invalid from the start of a run leaves its slots as a gap.
func TestPowerOnlyInvalidFromTheStartIsAGap(t *testing.T) {
	t.Parallel()
	e := newEnv(t, moreStart)
	s := oneDevice(t, integProfile("pv"), site.DeviceSpec{Unit: 1}, "main", "grid")
	src := &fnSource{clock: e.clock, f: func(time.Time) (map[int]uint16, error) {
		return map[int]uint16{}, nil
	}}
	e.runStopped(t, e.build(t, s, map[string]collector.Source{"d1": src}), minutes(45))
	tot := e.total(t, "main", "energy_out", minutes(15), minutes(30))
	assert.NotZero(t, tot.Flags&storage.FlagGap)
}

// A stop while the device does not answer says nothing about the last reading, so the
// first reading of the next run does not bridge from it.
func TestPowerOnlyStopDuringAFailureLeavesAGap(t *testing.T) {
	t.Parallel()
	e := newEnv(t, moreStart)
	s := oneDevice(t, integProfile("pv"), site.DeviceSpec{Unit: 1}, "main", "grid")
	src := &fnSource{clock: e.clock, f: func(at time.Time) (map[int]uint16, error) {
		if !at.Before(minutes(31)) && at.Before(minutes(43)) {
			return nil, errors.New("down")
		}
		return map[int]uint16{100: 1}, nil
	}}
	srcs := map[string]collector.Source{"d1": src}
	e.runStopped(t, e.build(t, s, srcs), minutes(42))
	e.runStopped(t, e.build(t, s, srcs), minutes(50))
	tot := e.total(t, "main", "energy_out", minutes(30), minutes(45))
	assert.NotZero(t, tot.Flags&storage.FlagGap)
}
