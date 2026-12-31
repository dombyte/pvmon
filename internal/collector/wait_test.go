package collector_test

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/collector"
	"github.com/dombyte/pvmon/internal/site"
)

const (
	waitWatts = 3600.0 // of the constant load
	behind    = time.Hour
)

// waitEnv is a device with a counter of a constant load on a machine whose clock is not
// synchronised. It booked for 10 minutes, then was off for an hour.
type waitEnv struct {
	e     *env
	s     *site.Site
	srcs  map[string]collector.Source
	truth time.Time     // the real time, whatever the clock says
	off   time.Duration // how far the clock is behind it
	// bookAfter is the uptime up to which an unconfirmed clock is not trusted.
	bookAfter time.Duration
	silent    bool // the device does not answer
}

// sync sets the clock right, as NTP does.
func (w *waitEnv) sync() {
	w.e.clock.SetSynced(true)
	w.e.clock.Step(w.off)
	w.off = 0
}

// The clock starts back before the time it stopped at.
func newWaitEnv(t *testing.T, back time.Duration) *waitEnv {
	t.Helper()
	e := newEnv(t, moreStart)
	w := &waitEnv{e: e, s: oneDevice(t, profHead+dailyBlocks, site.DeviceSpec{Unit: 1}, "grid")}
	src := &fnSource{clock: e.clock, f: func(now time.Time) (map[int]uint16, error) {
		if w.silent {
			return nil, errors.New("timeout")
		}
		w.truth = now.Add(w.off)
		kwh := 1000 + w.truth.Sub(moreStart).Hours()*waitWatts/1000
		return gridWords(uint32(kwh*1000), 0, int(waitWatts)), nil
	}}
	w.srcs = map[string]collector.Source{"d1": src}
	w.run(t, moreStart.Add(10*time.Minute))
	// An hour passes with the power off.
	e.clock.Advance(behind)
	e.clock.Step(-behind - back)
	w.off = behind + back
	e.clock.Reboot()
	e.clock.SetSynced(false)
	w.bookAfter = e.clock.Uptime() + 5*time.Minute
	return w
}

// run runs a new collector until the clock shows end.
func (w *waitEnv) run(t *testing.T, end time.Time) {
	t.Helper()
	c, err := collector.New(collector.Settings{
		Site: w.s, Connection: onlyConnection(w.s), Sources: w.srcs, Location: berlin,
		BookAfter: w.bookAfter,
	}, w.e.deps(t, w.e.store.Collector(), quietReporter(t)))
	require.NoError(t, err)
	w.e.runStopped(t, c, end)
}

// energy sums the grid import between two real times.
func (w *waitEnv) energy(t *testing.T, from, to time.Time) float64 {
	t.Helper()
	return w.e.total(t, "grid", "energy_in", from, to).Wh
}

// The readings taken while the clock was behind are booked with their true times, also
// over restarts of pvmon.
func TestClockBehindIsBookedWithTrueTimes(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		back, wait time.Duration
		restarts   int
	}{
		"before the last reading": {back: 30 * time.Minute, wait: 20 * time.Minute},
		"restarted":               {back: 30 * time.Minute, wait: 20 * time.Minute, restarts: 2},
		"where it stopped":        {wait: 3 * time.Minute},
	} {
		w := newWaitEnv(t, tc.back)
		booted := w.e.clock.Now()
		for i := range tc.restarts {
			w.run(t, booted.Add(time.Duration(i+1)*5*time.Minute))
		}
		w.run(t, booted.Add(tc.wait))
		// Nothing is written into the time that was booked before.
		assert.InDelta(t, 600, w.energy(t, moreStart, moreStart.Add(15*time.Minute)), 20, name)
		w.sync()
		w.run(t, w.e.clock.Now().Add(25*time.Minute))
		now := w.e.clock.Now()
		got := w.energy(t, moreStart, now.Add(15*time.Minute))
		assert.InDelta(t, now.Sub(moreStart).Hours()*waitWatts, got, 20, name)
		quarter := moreStart.Add(75 * time.Minute) // measured right after the boot
		assert.InDelta(t, waitWatts/4, w.energy(t, quarter, quarter.Add(15*time.Minute)), 20,
			name)
	}
}

// A device that stops answering, as an inverter at night, does not hold its readings back.
func TestWaitingReadingsAreBookedWithoutAnAnswer(t *testing.T) {
	t.Parallel()
	w := newWaitEnv(t, 30*time.Minute)
	w.run(t, w.e.clock.Now().Add(20*time.Minute))
	w.silent = true
	w.sync()
	w.run(t, w.e.clock.Now().Add(time.Minute))
	quarter := moreStart.Add(75 * time.Minute) // measured right after the boot
	assert.InDelta(t, waitWatts/4, w.energy(t, quarter, quarter.Add(15*time.Minute)), 20)
}

// Without a synchronised clock a time that is not behind is trusted after the boot window:
// a machine without time sync still books.
func TestUnsyncedClockIsTrustedAfterTheBootWindow(t *testing.T) {
	t.Parallel()
	w := newWaitEnv(t, 0)
	w.run(t, w.e.clock.Now().Add(10*time.Minute))
	got := w.energy(t, moreStart, w.e.clock.Now().Add(15*time.Minute))
	assert.InDelta(t, w.truth.Sub(moreStart).Hours()*waitWatts, got, 20)
}

// A reboot loses the times of the waiting readings; the counter still has the energy.
func TestRebootDropsWaitingReadings(t *testing.T) {
	t.Parallel()
	w := newWaitEnv(t, 30*time.Minute)
	w.run(t, w.e.clock.Now().Add(10*time.Minute))
	w.e.clock.Reboot()
	w.sync()
	w.run(t, w.e.clock.Now().Add(time.Minute))
	now := w.e.clock.Now()
	got := w.energy(t, moreStart, now.Add(15*time.Minute))
	assert.InDelta(t, now.Sub(moreStart).Hours()*waitWatts, got, 20)
}

// A time sync during a device request does not vouch for the time the poll started with.
func TestSyncDuringRequest(t *testing.T) {
	t.Parallel()
	w := newWaitEnv(t, 30*time.Minute)
	w.run(t, w.e.clock.Now().Add(4*time.Minute))
	read := w.srcs["d1"].(*fnSource)
	inner, synced := read.f, false
	read.f = func(now time.Time) (map[int]uint16, error) {
		words, err := inner(now)
		if !synced {
			synced = true
			w.sync()
		}
		return words, err
	}
	w.run(t, w.e.clock.Now().Add(2*time.Hour))
	assert.InDelta(t, 600, w.energy(t, moreStart, moreStart.Add(15*time.Minute)), 20)
}

// Readings of another register are not decoded with the new settings.
func TestWaitingReadingsOfOtherSettingsAreDropped(t *testing.T) {
	t.Parallel()
	e := newEnv(t, moreStart)
	e.clock.SetSynced(false)
	value := uint32(9000)
	src := &fnSource{clock: e.clock, f: func(time.Time) (map[int]uint16, error) {
		return gridWords(value, 0, 0), nil
	}}
	run := func(unit int, bookAfter, d time.Duration) {
		s := oneDevice(t, profHead+dailyBlocks, site.DeviceSpec{Unit: unit}, "grid")
		c, err := collector.New(collector.Settings{
			Site: s, Connection: onlyConnection(s), Location: berlin,
			Sources:   map[string]collector.Source{"d1": src},
			BookAfter: e.clock.Uptime() + bookAfter,
		}, e.deps(t, e.store.Collector(), quietReporter(t)))
		require.NoError(t, err)
		e.runStopped(t, c, e.clock.Now().Add(d))
	}
	run(1, time.Hour, 2*time.Minute)
	value = 5000
	e.clock.SetSynced(true)
	run(2, 0, time.Hour)
	assert.Zero(t, e.total(t, "grid", "energy_in", moreStart, moreStart.Add(3*time.Hour)).Wh)
}

// A counter that stands still keeps the time of a clock that ran ahead; a later run on the
// right clock does not wait for that date.
func TestIdleCounterOfAClockAheadDoesNotWait(t *testing.T) {
	t.Parallel()
	e := newEnv(t, moreStart.AddDate(1, 0, 0))
	s := oneDevice(t, profHead+dailyBlocks, site.DeviceSpec{Unit: 1}, "grid")
	src := &fnSource{clock: e.clock, f: func(time.Time) (map[int]uint16, error) {
		return gridWords(9000, 0, 0), nil
	}}
	srcs := map[string]collector.Source{"d1": src}
	e.runStopped(t, e.build(t, s, srcs), e.clock.Now().Add(time.Minute))
	e.clock.Set(moreStart)
	e.runStopped(t, e.build(t, s, srcs), moreStart.Add(time.Minute)) // "as today": seen now
	e.clock.SetSynced(false)
	e.runStopped(t, e.build(t, s, srcs), moreStart.Add(5*time.Minute))
	var waiting int
	require.NoError(t, e.db.QueryRow(`SELECT count(*) FROM pending_poll`).Scan(&waiting))
	assert.Zero(t, waiting)
}

// Energy from power has no counter to keep it: also the readings that are not after the
// last booked one are booked.
func TestPowerOnlyKeepsEveryWaitingReading(t *testing.T) {
	t.Parallel()
	e := newEnv(t, moreStart)
	s := oneDevice(t, integProfile("pv"), site.DeviceSpec{Unit: 1}, "main", "grid")
	src := &fnSource{clock: e.clock, f: func(time.Time) (map[int]uint16, error) {
		return map[int]uint16{100: 1, 101: 2300}, nil // 1 kW
	}}
	srcs := map[string]collector.Source{"d1": src}
	e.runStopped(t, e.build(t, s, srcs), moreStart.Add(10*time.Minute))
	e.clock.Step(-30 * time.Minute)
	e.clock.SetSynced(false)
	e.runStopped(t, e.build(t, s, srcs), moreStart.Add(15*time.Minute)) // 35 min later
	got := e.total(t, "main", "energy_out", moreStart.Add(-time.Hour), moreStart.Add(time.Hour))
	assert.InDelta(t, 45.0/60*1000, got.Wh, 20)
}

// A long stop of pvmon does not lose readings that wait: the boot still times them.
func TestWaitingReadingsSurviveALongStop(t *testing.T) {
	t.Parallel()
	e := newEnv(t, moreStart)
	s := oneDevice(t, integProfile("pv"), site.DeviceSpec{Unit: 1}, "main", "grid")
	src := &fnSource{clock: e.clock, f: func(time.Time) (map[int]uint16, error) {
		return map[int]uint16{100: 1, 101: 2300}, nil // 1 kW
	}}
	srcs := map[string]collector.Source{"d1": src}
	e.clock.SetSynced(false)
	c, err := collector.New(collector.Settings{
		Site: s, Connection: onlyConnection(s), Location: berlin, Sources: srcs,
		BookAfter: time.Hour,
	}, e.deps(t, e.store.Collector(), quietReporter(t)))
	require.NoError(t, err)
	e.runStopped(t, c, moreStart.Add(30*time.Minute))
	e.clock.Advance(5 * time.Hour)
	e.clock.SetSynced(true)
	e.runStopped(t, e.build(t, s, srcs), e.clock.Now().Add(time.Minute))
	got := e.total(t, "main", "energy_out", moreStart.Add(-time.Hour), moreStart.Add(time.Hour))
	assert.InDelta(t, 500, got.Wh, 20, "the 30 min that waited")
}
