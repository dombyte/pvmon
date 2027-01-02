package collector

import (
	"math"
	"time"
)

// Delta is the energy a counter or integrator books for one poll.
type Delta struct {
	Wh        float64
	ResetSeen bool      // a daily reset was booked
	Held      bool      // the reading was held (glitch guard or waiting for the reset group)
	Lost      bool      // a confirmed jump was dropped: its energy is not booked
	Event     string    // one-time events for the log: replaced, jump, overflow
	From      time.Time // a confirmed reset: book from the poll before the drop
	To        time.Time // the reading that is booked, when it is not this poll's
	Returned  bool      // counted while its counter read 0; From is the reading before
}

// Counter events.
const (
	EventReplaced = "replaced" // persisted decrease: meter replaced, new base
	EventJump     = "jump"     // implausible jump confirmed by the next reading: new base
	EventOverflow = "overflow" // u32 wrap-around
)

// CounterConfig describes one counter input.
type CounterConfig struct {
	Resolution float64 // profile resolution in Wh (0 = none)
	Step       float64 // Wh of one raw count of an integer register (0 = none)
	MaxPower   float64 // W; 0 disables the glitch guard
	Wrap       float64 // Wh value at which the raw counter wraps (u32); 0 = never
	Float32    bool    // raw value is an f32 in Unit; precision limits the resolution
	UnitFactor float64 // Wh per raw unit (kWh: 1000)
	// Refresh is how often a slowly fetched counter is read from the device (0: every poll).
	Refresh time.Duration
	// Outage is the time without a reading after which the next step is booked only when
	// the reading after it confirms it (0: never).
	Outage time.Duration
}

// EffectiveResolution = max(profile resolution, type precision at v) (spec 5.3). The
// precision of an integer register is one raw count, of an f32 its step at v.
func (c CounterConfig) EffectiveResolution(v float64) float64 {
	res := math.Max(c.Resolution, c.Step)
	if c.Float32 {
		f := c.UnitFactor
		if f == 0 {
			f = 1
		}
		x := float32(math.Abs(v) / f)
		ulp := float64(math.Nextafter32(x, math.MaxFloat32)-x) * f
		res = math.Max(res, ulp)
	}
	return res
}

// plausible reports whether d Wh can have been produced within elapsed at max power. A
// counter counts in steps: the energy below one step at the previous reading shows up
// later, so a delta may exceed max power × elapsed by one effective resolution. A negative
// elapsed means the server clock went back: the time is unknown, a day is allowed, or the
// counter's energy since the last reading would be dropped as a jump.
func (c CounterConfig) plausible(d float64, elapsed time.Duration, v float64) bool {
	if elapsed < 0 {
		elapsed = ResetOverdue
	}
	return c.MaxPower == 0 ||
		d <= c.MaxPower*elapsed.Hours()+c.EffectiveResolution(v)
}

// reading is one accepted or held raw value.
type reading struct {
	v  float64
	at time.Time
}

// guard is what both counter trackers keep: the accepted value and the glitch guard.
type guard struct {
	cfg  CounterConfig
	base *reading
	held *reading  // implausible jump waiting for confirmation
	seen time.Time // last reading that was not held: the glitch guard counts from there
	// recheck is the reading after an outage that waits for the next one to confirm it.
	recheck *reading
	// restored: base is from before a restart and no reading was accepted since.
	restored bool
}

func newGuard(cfg CounterConfig, base *float64, at time.Time) guard {
	g := guard{cfg: cfg, seen: at}
	if base != nil {
		g.base, g.restored = &reading{v: *base, at: at}, true
	}
	return g
}

// Base returns the current base value and its time (nil before the first reading).
func (g *guard) Base() (*float64, time.Time) {
	if g.base == nil {
		return nil, time.Time{}
	}
	v := g.base.v
	return &v, g.base.at
}

// seeing remembers when the counter was last read without holding the value.
func (g *guard) seeing(d Delta, at time.Time) Delta {
	if !d.Held {
		g.seen, g.restored = at, false
	}
	return d
}

// since is the time that a confirmed step of the counter had: the time since the last read,
// or since the value last changed (a device may refresh it less often than pvmon polls), at
// most GapAfter beyond the time between two reads from the device.
func (g *guard) since(at time.Time) time.Duration {
	return max(at.Sub(g.seen), min(at.Sub(g.base.at), GapAfter+g.cfg.Refresh))
}

// unconfirmed reports that the step to v has to wait: it is the first after an outage, or
// does not fit the reading that waits. An outage allows a large step, so one bad reading
// would pass the glitch guard.
func (g *guard) unconfirmed(v float64, at time.Time) bool {
	switch w := g.recheck; {
	case w != nil:
		// A cached answer repeats itself: only a new read of the device can confirm it.
		if g.cached(w.at, at) {
			return true
		}
		fits := v >= w.v-g.cfg.EffectiveResolution(w.v) && g.cfg.plausible(v-w.v, at.Sub(w.at), v)
		if fits {
			g.recheck = nil
			return false
		}
	case g.cfg.Outage == 0 || at.Sub(g.seen) <= g.cfg.Outage:
		return false
	}
	g.recheck = &reading{v, at}
	return true
}

// cached reports that a reading at at can be the same answer of the device as the one at
// since. After the clock went back it counts as a new one, or it would wait for the clock.
func (g *guard) cached(since, at time.Time) bool {
	d := at.Sub(since)
	return d >= 0 && d < g.cfg.Refresh
}

// hold keeps an implausible jump out of the books. When the next reading is consistent
// with the held one, the jump is real: it becomes the new base without energy (e.g. after
// a transient all-zero read). After a restart the server clock can be wrong (no battery
// clock), so the time since the base is unknown: what a day can produce is booked.
func (g *guard) hold(v float64, at time.Time) Delta {
	h := g.held
	if h != nil && v == h.v && g.cached(h.at, at) {
		return Delta{Held: true} // the same cached answer cannot confirm itself
	}
	if h == nil || v < h.v || !g.cfg.plausible(v-h.v, at.Sub(h.at), v) {
		g.held = &reading{v, at}
		return Delta{Held: true}
	}
	return g.confirmJump(v, at)
}

// confirmJump makes a confirmed jump the base and books what explains it.
func (g *guard) confirmJump(v float64, at time.Time) Delta {
	out := Delta{Event: EventJump, Lost: true}
	switch wh := v - g.base.v; {
	// From a stored 0 this is a counter that read 0 and is back, not a day's energy.
	case g.restored && g.base.v > 0 && g.cfg.plausible(wh, ResetOverdue, v):
		out = Delta{Wh: wh}
	// A step of a slowly refreshed counter stays; a bad reading does not.
	case g.cfg.plausible(wh, g.since(at), v):
		out = Delta{Wh: wh}
	}
	g.base, g.held, g.recheck = &reading{v, at}, nil, nil
	return out
}

// Lifetime tracks a monotonic counter (spec 5.3).
type Lifetime struct {
	guard
	drop *reading // first low reading, until it has persisted for ResetConfirm
	rose bool     // the counter counted on from drop, still below the base
	// old is the base before a "replaced" meter, and booked what was booked since. A device
	// that read low for a long time returns to old: nothing was replaced then.
	// shortcut: held in memory, so a restart during such a reading loses its energy. A
	// reading of 0 is safe: it replaces nothing for ResetOverdue.
	old    *reading
	booked float64
	// swapped: the other counter of a netted meter was replaced, so a 0 is the new meter.
	swapped bool
}

// NewLifetime returns a tracker; base restores the persisted raw value (nil = none).
func NewLifetime(cfg CounterConfig, base *float64, at time.Time) *Lifetime {
	return &Lifetime{guard: newGuard(cfg, base, at)}
}

// Update books the reading v at at.
func (l *Lifetime) Update(v float64, at time.Time) Delta {
	d := l.update(v, at)
	if l.old != nil {
		l.booked += d.Wh
	}
	return l.seeing(d, at)
}

func (l *Lifetime) update(v float64, at time.Time) Delta {
	if l.base == nil {
		l.base = &reading{v, at}
		return Delta{}
	}
	// Since the last read, not the last change: an idle counter keeps its base for days.
	elapsed := at.Sub(l.seen)
	d := v - l.base.v
	event := ""
	if d < 0 && l.cfg.Wrap > 0 && l.cfg.plausible(d+l.cfg.Wrap, elapsed, v) {
		d += l.cfg.Wrap
		event = EventOverflow
	}
	if d <= 0 {
		return l.decrease(v, at, d)
	}
	if out, ok := l.countedOn(v, at); ok {
		return out
	}
	l.drop, l.rose = nil, false
	return l.rise(v, at, d, elapsed, event)
}

// rise books the step d up to v, unless the glitch guard holds it.
func (l *Lifetime) rise(v float64, at time.Time, d float64, elapsed time.Duration,
	event string,
) Delta {
	if !l.cfg.plausible(d, elapsed, v) {
		return l.returned(l.hold(v, at), v, at)
	}
	if l.unconfirmed(v, at) {
		return Delta{Held: true}
	}
	l.base, l.held = &reading{v, at}, nil
	out := l.returned(Delta{Wh: d, Event: event}, v, at)
	if l.old != nil && v >= l.old.v {
		l.old = nil // the counter passed it in normal steps: it cannot return to it
	}
	return out
}

// countedOn books a counter that fell back (a device that restarted from a saved value),
// counted on from there and passed its old value: everything since the fall is real.
func (l *Lifetime) countedOn(v float64, at time.Time) (Delta, bool) {
	first := l.drop
	if first == nil || !l.rose || !l.cfg.plausible(v-first.v, at.Sub(first.at), v) {
		return Delta{}, false
	}
	l.base, l.held, l.drop, l.rose = &reading{v, at}, nil, nil, false
	return Delta{Wh: v - first.v, From: first.at}, true
}

// returned takes back a replacement: a confirmed jump back to the old counter books what it
// counted in the meantime. After a long outage such a jump is also a plausible step; it is a
// return when the new counter never counted (a device that read 0). A booked step of a
// counting meter is explained already.
func (l *Lifetime) returned(out Delta, v float64, at time.Time) Delta {
	old := l.old
	explained := out.Held || !out.Lost && l.booked != 0
	if explained || old == nil || v < old.v || !l.cfg.plausible(v-old.v, at.Sub(old.at), v) {
		return out
	}
	wh := max(0, v-old.v-l.booked)
	l.old, l.booked = nil, 0
	return Delta{Wh: wh, From: old.at, Returned: true}
}

// decrease handles an unchanged or lower reading. Jitter within the resolution keeps the
// base, so the next step is spread from the last change, as for daily counters (spec 5.3),
// and drops a held glitch. A clear decrease means the meter was replaced only when it
// persisted for ResetConfirm: a single bad low reading must not move the base.
func (l *Lifetime) decrease(v float64, at time.Time, d float64) Delta {
	// While the counter climbs back from a fall, the old value is not jitter.
	if -d <= l.cfg.EffectiveResolution(l.base.v) && !l.rose {
		l.held, l.drop, l.recheck, l.rose = nil, nil, nil, false
		return Delta{}
	}
	l.held = nil // only the next reading confirms a held jump
	// A further fall, or a climb that no meter can make, starts the wait again.
	first := l.firstDrop(at)
	if l.restartsWait(first, v, at) {
		l.drop, l.rose = &reading{v, at}, false
		return Delta{Held: true}
	}
	l.rose = l.rose || v > first.v
	if at.Sub(first.at) < l.confirmAfter(v) {
		return Delta{Held: true}
	}
	// The new meter's energy since its first reading is real and is booked.
	if l.old == nil {
		l.old, l.booked = &reading{l.base.v, l.seen}, 0
	}
	l.base, l.held, l.drop, l.rose, l.swapped = &reading{v, at}, nil, nil, false, false
	return Delta{Wh: max(0, v-first.v), Event: EventReplaced, From: first.at}
}

func (l *Lifetime) restartsWait(first *reading, v float64, at time.Time) bool {
	return first == nil || first.v-v > l.cfg.EffectiveResolution(first.v) ||
		!l.cfg.plausible(v-first.v, at.Sub(first.at), v)
}

// confirmAfter is how long a low reading v must persist before it is a new meter. A device
// can read 0 for hours: as long as the old value stays the base, its return is a plain
// step, also after a restart.
func (l *Lifetime) confirmAfter(v float64) time.Duration {
	if v == 0 && !l.swapped {
		return ResetOverdue
	}
	return ResetConfirm
}

// firstDrop is the low reading that waits for confirmation. After the clock went back, the
// wait starts at at.
func (l *Lifetime) firstDrop(at time.Time) *reading {
	if l.drop != nil && at.Before(l.drop.at) {
		l.drop = &reading{l.drop.v, at}
	}
	return l.drop
}

// Integrator integrates power between two consecutive successful polls (trapezoid).
type Integrator struct {
	prev *reading
	read bool // it had a reading once
}

// Update returns the signed energy in Wh since the previous poll; ok is false when there
// is no previous poll or the poll followed a gap (the gap stays a gap).
func (i *Integrator) Update(p float64, at time.Time, gap bool) (wh float64, ok bool) {
	prev := i.prev
	i.prev, i.read = &reading{p, at}, true
	if prev == nil || gap || !at.After(prev.at) {
		return 0, false
	}
	return (prev.v + p) / 2 * at.Sub(prev.at).Hours(), true
}

func (i *Integrator) polled() bool { return i.prev != nil }

// older reports that the previous reading is more than limit back.
func (i *Integrator) older(at time.Time, limit time.Duration) bool {
	return i.polled() && at.Sub(i.prev.at) > limit
}

// Reset forgets the previous poll (after an invalid value).
func (i *Integrator) Reset() { i.prev = nil }
