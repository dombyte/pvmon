package collector_test

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/dombyte/pvmon/internal/collector"
	"github.com/dombyte/pvmon/internal/site"
	"github.com/dombyte/pvmon/internal/storage"
)

// nettedRun runs an app-netting grid meter with counters in steps of res Wh until end,
// restarted at restart (0: never).
func nettedRun(t *testing.T, res int, f func(time.Time) (map[int]uint16, error),
	restart, end time.Time,
) (e *env, in, out float64) {
	t.Helper()
	e = newEnv(t, moreStart)
	s := oneDevice(t, nettingProfile(res), site.DeviceSpec{Unit: 1, Netting: "app"}, "grid")
	m := map[string]collector.Source{"d1": &fnSource{clock: e.clock, f: f}}
	if !restart.IsZero() {
		e.runStopped(t, e.build(t, s, m), restart)
	}
	e.runStopped(t, e.build(t, s, m), end)
	from, to := moreStart, end.Add(time.Hour)
	return e, e.total(t, "grid", "energy_in", from, to).Wh,
		e.total(t, "grid", "energy_out", from, to).Wh
}

// A new meter counts 1.2 kW in and nothing out: its export counter stays at 0, which is
// no meter for 25 h on its own. Its import says that the meter is new.
func TestReplacedMeterWithoutExportKeepsImport(t *testing.T) {
	t.Parallel()
	swap, zero := minutes(20), minutes(20)
	src := func(now time.Time) (map[int]uint16, error) {
		if now.Before(swap) {
			wh := uint32(now.Sub(moreStart).Hours() * 1200)
			return gridWords(500_000+wh, 300_000, 1200), nil
		}
		export := uint32(300_000)
		if !now.Before(zero) {
			export = 0
		}
		return gridWords(uint32(now.Sub(swap).Hours()*1200), export, 1200), nil
	}
	// The export counter can show its 0 later than the import counter its new value.
	for _, c := range []struct{ res, late int }{{1, 0}, {10, 0}, {1, 8}} {
		res := c.res
		zero = swap.Add(time.Duration(c.late) * time.Minute)
		e, in, out := nettedRun(t, res, src, minutes(20*60), minutes(30*60))
		assert.InDelta(t, 36_000, in, 30, "resolution %d", res)
		assert.Zero(t, out)
		for _, sp := range e.spans(t, "grid", "energy_in", moreStart, minutes(31*60)) {
			assert.Less(t, sp.Wh, 500.0, "no long span: resolution %d", res)
		}
	}
}

// Counters read 0 for 30 h while the power is right, then the device returns after
// a failed poll: the power booked that time already. A failed poll while they read 0 loses
// nothing.
func TestReturnAfterZerosIsNotBookedTwiceFromPower(t *testing.T) {
	t.Parallel()
	back := minutes(31 * 60)
	cases := []struct {
		res  uint32 // 1: netting from counters, 10: from power
		fail time.Time
	}{
		{res: 1},
		{res: 10},
		{res: 10, fail: minutes(5 * 60)},
	}
	for _, c := range cases {
		src := func(now time.Time) (map[int]uint16, error) {
			switch {
			case now.Equal(back), now.Equal(c.fail):
				return nil, errors.New("reboot")
			case !now.Before(minutes(60)) && now.Before(back):
				return gridWords(0, 0, 2000), nil
			}
			wh := uint32(now.Sub(moreStart).Hours()*2000) / c.res * c.res
			return gridWords(500_000+wh, 300_000, 2000), nil
		}
		_, in, out := nettedRun(t, int(c.res), src, time.Time{}, minutes(33*60))
		assert.InDelta(t, 66_000, in, 100, "%+v", c)
		assert.Zero(t, out, "%+v", c)
	}
}

// The device does not answer for 2 h before it returns: nothing is booked twice. The
// 4 kWh of the outage are not netted (a known limit); the raw counters hold them.
func TestReturnAfterZerosAndOutageIsNotBookedTwice(t *testing.T) {
	t.Parallel()
	src := func(now time.Time) (map[int]uint16, error) {
		switch {
		case !now.Before(minutes(29*60)) && now.Before(minutes(31*60)):
			return nil, errors.New("offline")
		case !now.Before(minutes(60)) && now.Before(minutes(31*60)):
			return gridWords(0, 0, 2000), nil
		}
		wh := uint32(now.Sub(moreStart).Hours()*200) * 10
		return gridWords(500_000+wh, 300_000, 2000), nil
	}
	_, in, out := nettedRun(t, 10, src, time.Time{}, minutes(33*60))
	assert.InDelta(t, 62_000, in, 100)
	assert.Zero(t, out)
}

// Both counters read 0 for 12 h: 6 h in, then 6 h out. The two do not cancel.
func TestPowerNettingKeepsDirectionsWhileCountersAreHeld(t *testing.T) {
	t.Parallel()
	src := func(now time.Time) (map[int]uint16, error) {
		h := now.Sub(minutes(60)).Hours()
		switch {
		case h < 0:
			return gridWords(500_000, 300_000, 0), nil
		case h < 6:
			return gridWords(0, 0, 2000), nil
		case h < 12:
			return gridWords(0, 0, -2000), nil
		}
		return gridWords(512_000, 312_000, 0), nil
	}
	for _, fail := range []time.Time{{}, minutes(6 * 60)} {
		failing := func(now time.Time) (map[int]uint16, error) {
			if now.Equal(fail) {
				return nil, errors.New("one failure")
			}
			return src(now)
		}
		_, in, out := nettedRun(t, 10, failing, time.Time{}, minutes(14*60))
		assert.InDelta(t, 12_000, in, 50, "failed poll %s", fail)
		assert.InDelta(t, 12_000, out, 50, "failed poll %s", fail)
	}
}

// The device answers, but its power value is missing when pvmon stops: the time until
// the restart is a gap, not bridged.
func TestStopAfterMissingPowerLeavesAGap(t *testing.T) {
	t.Parallel()
	e := newEnv(t, moreStart)
	s := oneDevice(t, integProfile("pv"), site.DeviceSpec{Unit: 1}, "main", "grid")
	src := &fnSource{clock: e.clock, f: func(now time.Time) (map[int]uint16, error) {
		if !now.Before(minutes(31)) && now.Before(minutes(76)) {
			return map[int]uint16{}, nil
		}
		return map[int]uint16{100: 5}, nil
	}}
	m := map[string]collector.Source{"d1": src}
	e.runStopped(t, e.build(t, s, m), minutes(74))
	e.clock.Advance(4 * time.Minute)
	e.runStopped(t, e.build(t, s, m), minutes(95))
	b := e.buckets(t, "main", "energy_out", minutes(75), minutes(90))
	if assert.Len(t, b, 1) {
		assert.NotZero(t, b[0].Flags&storage.FlagGap)
		assert.Less(t, b[0].Wh, 1000.0, "nothing bridged from the stop")
	}
}

// pvmon restarts after the 0 was confirmed, and the device is back: the old counters are
// not new energy. Only the base 0 survives a restart.
func TestReturnAfterRestartFromZeroBooksNoOldCounter(t *testing.T) {
	t.Parallel()
	back := minutes(28 * 60)
	for _, res := range []uint32{1, 10} {
		src := func(now time.Time) (map[int]uint16, error) {
			if !now.Before(minutes(60)) && now.Before(back) {
				return gridWords(0, 0, 2000), nil
			}
			wh := uint32(now.Sub(moreStart).Hours()*2000) / res * res
			return gridWords(200_000+wh, 100_000, 2000), nil
		}
		e, _, _ := nettedRun(t, int(res), src, back, minutes(30*60))
		raw := e.total(t, "grid", "grid_import_raw", moreStart, minutes(31*60)).Wh
		assert.Less(t, raw, 11_000.0, "resolution %d", res)
	}
}
