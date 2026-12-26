package collector_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/collector"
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
