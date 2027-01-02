package collector

import (
	"slices"
	"time"
)

// Reset detection (spec 5.3). A reset is a data event, never triggered by time: device
// clocks drift and often lack NTP and DST. A drop counts once it persisted for ResetConfirm;
// the counter itself buffers the energy meanwhile, so nothing is lost by waiting.
const (
	// ResetConfirm is how long a drop must persist before it is booked as a reset.
	ResetConfirm = 15 * time.Minute
	// ResetOverdue is how long after the last reset a missing reset is reported.
	ResetOverdue = 25 * time.Hour
	// resetSlack is how far a device clock can be from the expected reset time.
	resetSlack = time.Hour
)

// Reset events, logged once per occurrence.
const (
	EventResetPartial = "reset of only part of the reset group (register stuck?)"
	EventResetMissing = "no reset for more than 25 h"
)

// Daily is one daily_reset counter of a reset group.
type Daily struct {
	guard
	peak float64 // highest value held while waiting for the group
	fell bool    // dropped, and the drop has not turned out to be a glitch
	// stale: not read for ResetOverdue, so the register has reset since, also when it now
	// shows more than before. Cleared once that is booked or ruled out.
	stale bool
	due   bool    // books its whole value at this poll
	low   reading // lowest value since the drop, when it was last read
	last  reading // value since the drop, when it last changed
	rose  bool    // climbed from low, still below the base
}

// NewDaily returns a member; base restores the persisted raw value (nil = none).
func NewDaily(cfg CounterConfig, base *float64, at time.Time) *Daily {
	return &Daily{guard: newGuard(cfg, base, at)}
}

// Group is a reset group: all its counters reset together once per device day.
type Group struct {
	members   []*Daily
	rollover  time.Duration // configured local reset time (only before the first reset)
	loc       *time.Location
	last      time.Time // previous poll
	lastReset time.Time // last confirmed reset (zero = none seen yet)
	start     time.Time // poll before that reset's drop, if this run saw it without a gap
	pending   *pendingReset
	warned    time.Time // lastReset for which a missing reset was reported
	// silent is the uptime since the last poll of this run, so that a step of the wall
	// clock is no silence. 0 before the first poll of a run: the wall clock tells then.
	silent time.Duration
	polled bool // Update ran in this run
}

// pendingReset is a drop waiting for confirmation.
type pendingReset struct {
	at   time.Time // first poll showing the drop
	prev time.Time // poll before it: the reset happened in (prev, at]
	gap  bool
}

// NewGroup builds a group. last is the last poll and lastReset the last confirmed reset as
// persisted (zero if unknown); rollover is the configured local reset time.
func NewGroup(members []*Daily, rollover time.Duration, loc *time.Location,
	last, lastReset time.Time,
) *Group {
	return &Group{
		members: members, rollover: rollover, loc: loc, last: last, lastReset: lastReset,
	}
}

// LastReset returns the instant of the last confirmed reset (zero if none).
func (g *Group) LastReset() time.Time { return g.lastReset }

// Reading is one member value of a poll; Valid is false when the value is missing.
type Reading struct {
	Value float64
	Valid bool
}

// Update books one poll of all members (same order as members).
func (g *Group) Update(at time.Time, gap bool, readings []Reading) []Delta {
	g.markStale(at)
	stuck, dropped := g.drops(at, readings)
	confirmed := g.track(at, g.afterGap(gap), dropped)
	if confirmed != nil && g.anyStale() {
		g.unstick(stuck) // their registers reset, also ones that show no drop
	}
	if confirmed == nil && !dropped {
		g.markDue(at, readings)
	}
	out := g.book(at, gap, readings, stuck, confirmed)
	if confirmed != nil {
		g.report(out, slices.Contains(stuck, true), EventResetPartial)
	}
	g.report(out, g.overdue(at), EventResetMissing)
	g.last = at
	return out
}

// afterGap also counts the first poll of a restored group as after a gap: a drop that it
// shows can be one that the run before saw already.
func (g *Group) afterGap(gap bool) bool {
	first := !g.polled && !g.last.IsZero()
	g.polled = true
	return gap || first
}

// markStale flags the members of a group whose reset fell into a time without a reading:
// their registers can show more than before and still be new (spec 5.3).
func (g *Group) markStale(at time.Time) {
	silent := g.silent
	if silent == 0 && !g.last.IsZero() {
		silent = at.Sub(g.last)
	}
	if silent <= ResetOverdue && !g.resetMissed(at, silent) {
		return
	}
	for _, m := range g.members {
		m.stale = m.base != nil
	}
}

// resetMissed reports that an expected reset lies well inside the silence before at.
func (g *Group) resetMissed(at time.Time, silent time.Duration) bool {
	since := at.Sub(g.expectedReset(at.Add(-resetSlack)))
	return since < silent-resetSlack
}

func (g *Group) anyStale() bool {
	return slices.ContainsFunc(g.members, func(m *Daily) bool { return m.stale })
}

// unstick releases the stale members with the rest; one that already booked its reset
// stays as it is.
func (g *Group) unstick(stuck []bool) {
	for i, m := range g.members {
		stuck[i] = stuck[i] && !m.stale
	}
}

// markDue picks the stale members that book their whole value now, without a visible drop.
func (g *Group) markDue(at time.Time, readings []Reading) {
	unchanged := g.unchanged(readings)
	for i, m := range g.members {
		r := readings[i]
		// The first reading after the silence waits for the next one, as any other step.
		if !m.stale || !r.Valid || !unchanged && m.unconfirmed(r.Value, at) {
			continue
		}
		// More than a day can produce is a glitch, not a new day's value.
		m.due = !unchanged && m.cfg.plausible(r.Value, ResetOverdue, r.Value)
		m.stale = false
	}
}

// unchanged reports whether every stale counter that shows energy still reads exactly its base:
// the device itself was off and has not reset.
func (g *Group) unchanged(readings []Reading) bool {
	seen := false
	for i, m := range g.members {
		if !m.stale || !readings[i].Valid || m.base == nil ||
			m.base.v <= m.cfg.EffectiveResolution(m.base.v) {
			continue
		}
		if readings[i].Value != m.base.v {
			return false
		}
		seen = true
	}
	return seen
}

// confirm learns a confirmed reset and returns whether its booking spans a gap, and from
// when it books. A confirmation releases what was held since the drop: after a gap, every
// member's booking spans it. The start is taken before members get new bases.
func (g *Group) confirm(p *pendingReset, gap bool) (bool, time.Time) {
	from := g.resetFrom(p)
	g.start = time.Time{}
	g.learn(p, from)
	return gap || p.gap, from
}

// follow books a member that no confirmed reset releases.
func (g *Group) follow(m *Daily, v float64, at time.Time, gap bool) Delta {
	if m.cutOff(v) {
		return m.accept(at)
	}
	if m.due {
		return g.releaseDue(m, v, at)
	}
	if m.stale && m.recheck != nil {
		return Delta{Held: true} // its whole value is booked once confirmed
	}
	return m.update(v, at, gap, false, g.pending != nil)
}

// releaseDue books the reset of a due member from its expected instant.
func (g *Group) releaseDue(m *Daily, v float64, at time.Time) Delta {
	m.due = false
	from := maxTime(g.expectedReset(at), m.base.at)
	g.start, g.lastReset = time.Time{}, from
	return g.release(m, v, at, true, from)
}

// book updates every member; on a confirmed reset all but the stuck members reset.
func (g *Group) book(at time.Time, gap bool, readings []Reading, stuck []bool,
	confirmed *pendingReset,
) []Delta {
	out := make([]Delta, len(g.members))
	var from time.Time
	if confirmed != nil {
		gap, from = g.confirm(confirmed, gap)
	}
	for i, m := range g.members {
		switch v := readings[i].Value; {
		case !readings[i].Valid:
		case confirmed != nil && !stuck[i] && m.resets(v):
			out[i] = g.release(m, v, at, gap, from)
		default:
			out[i] = g.follow(m, v, at, gap)
		}
	}
	return out
}

// resets reports that a confirmed group reset books this member at this poll.
func (d *Daily) resets(v float64) bool { return !d.due && !d.cutOff(v) }

// cutOff reports that the reading that waits for confirmation is followed by the drop to v.
func (d *Daily) cutOff(v float64) bool {
	return d.recheck != nil && !d.stale && d.base != nil && d.dropped(v)
}

// learn keeps the instant of a confirmed reset. After a gap the first poll with the drop
// can be hours late: it keeps the placed instant, or a nightly outage would move the
// expected reset to the morning.
func (g *Group) learn(p *pendingReset, from time.Time) {
	g.lastReset = p.at
	if p.gap {
		g.lastReset = from
	}
}

// release books the confirmed reset of one member from from.
func (g *Group) release(m *Daily, v float64, at time.Time, gap bool, from time.Time) Delta {
	out := m.update(v, at, gap, true, false)
	out.From = from
	if !gap {
		g.keepBase(m, from)
	}
	return out
}

// keepBase dates the base of a just reset member back to its last change, so the next
// step covers all the time since then, not only since the confirmation: the reset itself
// for a member still at 0, else the poll that first read its value.
func (g *Group) keepBase(m *Daily, from time.Time) {
	switch {
	case m.base.v == 0:
		m.base.at, g.start = from, from
	case m.last.v == m.base.v:
		m.base.at = m.last.at
	}
}

// resetFrom is where a confirmed reset books its new energy from. Without a gap the reset
// happened between the poll before the drop and the drop. After a gap that window can span
// hours or a restart (the poll before the drop may already have shown it), so the reset is
// placed at its expected instant, but never before the last reading before the drop: the
// energy since the reset is not spread back into the previous day.
func (g *Group) resetFrom(p *pendingReset) time.Time {
	if !p.gap {
		return p.prev
	}
	floor := time.Time{}
	for _, m := range g.members {
		if m.base != nil {
			floor = maxTime(floor, m.base.at)
		}
	}
	if r := g.expectedReset(p.at); r.After(floor) {
		return r
	}
	return floor
}

// dropOpened reports whether the poll at at was the first to show the pending drop.
func (g *Group) dropOpened(at time.Time) bool {
	return g.pending != nil && g.pending.at.Equal(at)
}

// drops classifies the members: stuck = could show a reset (value above its resolution)
// but did not drop; dropped = at least one member shows a drop.
func (g *Group) drops(at time.Time, readings []Reading) ([]bool, bool) {
	stuck, dropped := make([]bool, len(g.members)), false
	for i, m := range g.members {
		if !readings[i].Valid || m.base == nil || m.due {
			continue // a due member's reset is confirmed already
		}
		if m.watch(readings[i].Value, at); m.fell {
			dropped = true
		} else if m.base.v > m.cfg.EffectiveResolution(m.base.v) {
			stuck[i] = true
		}
	}
	return stuck, dropped
}

// track follows a drop: the first poll showing one opens a pending reset, a drop that
// vanishes was a glitch, and one that persisted for ResetConfirm is returned as confirmed.
func (g *Group) track(at time.Time, gap, drop bool) *pendingReset {
	switch {
	case !drop:
		g.pending = nil
	case g.pending == nil || at.Before(g.pending.at): // also a clock that went back
		g.pending = &pendingReset{at: at, prev: minTime(g.last, at), gap: gap}
	case at.Sub(g.pending.at) >= ResetConfirm:
		p := g.pending
		g.pending = nil
		return p
	}
	return nil
}

// overdue reports, once per reset, that no reset followed within ResetOverdue.
func (g *Group) overdue(at time.Time) bool {
	if g.lastReset.IsZero() || g.pending != nil || g.warned.Equal(g.lastReset) ||
		at.Sub(g.lastReset) <= ResetOverdue {
		return false
	}
	g.warned = g.lastReset
	return true
}

// report attaches an event to the first member's delta.
func (g *Group) report(out []Delta, cond bool, event string) {
	if cond && len(out) > 0 {
		out[0].Event = event
	}
}

// resetTime returns the configured rollover instant on the local day of at. The rollover
// is a wall clock time, so it is built with time.Date (DST days have 23 or 25 hours).
func (g *Group) resetTime(at time.Time) time.Time {
	l := at.In(g.loc)
	h, m := int(g.rollover/time.Hour), int(g.rollover%time.Hour/time.Minute)
	return time.Date(l.Year(), l.Month(), l.Day(), h, m, 0, 0, g.loc)
}

// expectedReset returns the latest expected reset instant at or before at: the wall clock
// time of the last confirmed reset (learned, spec 5.3), or the configured rollover.
func (g *Group) expectedReset(at time.Time) time.Time {
	if g.lastReset.IsZero() {
		r := g.resetTime(at)
		if r.After(at) {
			r = g.resetTime(at.AddDate(0, 0, -1))
		}
		return r
	}
	h, m, s := g.lastReset.In(g.loc).Clock()
	l := at.In(g.loc)
	r := time.Date(l.Year(), l.Month(), l.Day(), h, m, s, 0, g.loc)
	if r.After(at) {
		r = r.AddDate(0, 0, -1)
	}
	return r
}

// PeriodStart returns the start of the device day containing at: the last confirmed reset
// (the poll before its drop where a member kept its base there), or before the first one
// the configured rollover. Energy shown by a daily register belongs to the period since
// then and is never booked before it.
func (g *Group) PeriodStart(at time.Time) time.Time {
	if !g.lastReset.IsZero() && !g.lastReset.After(at) {
		if !g.start.IsZero() {
			return g.start
		}
		return g.lastReset
	}
	r := g.resetTime(at)
	if r.After(at) {
		r = g.resetTime(at.AddDate(0, 0, -1))
	}
	return r
}

// accept books the reading that waits for confirmation: a drop follows it, so no later
// reading can confirm it, and its energy belongs to the period before the reset.
func (d *Daily) accept(at time.Time) Delta {
	w := d.recheck
	out := Delta{Wh: max(0, w.v-d.base.v), From: d.base.at, To: w.at}
	d.base, d.recheck, d.seen = &reading{w.v, w.at}, nil, at
	return out
}

func (d *Daily) dropped(v float64) bool {
	return d.base.v-v > d.cfg.EffectiveResolution(d.base.v)
}

// note remembers when the value last changed since a drop.
func (d *Daily) note(v float64, at time.Time) {
	if !d.fell || v != d.last.v {
		d.last = reading{v, at}
	}
}

// watch follows the drop of a member. A drop is a glitch when the value returns to its old
// level in one reading. After a reset the counter climbs from the low value instead, as
// fast as the max power allows: the drop stays, also when the climb reaches or passes the
// old value (spec 5.3).
func (d *Daily) watch(v float64, at time.Time) {
	d.note(v, at)
	switch {
	case !d.fell:
		d.fell, d.low, d.rose = d.dropped(v), reading{v, at}, false
	case v >= d.base.v && !d.rose:
		d.fell = false
	case v <= d.low.v:
		d.low = reading{v, at}
	case v < d.base.v && d.cfg.plausible(v-d.low.v, at.Sub(d.low.at), v):
		d.rose = true
	}
}

func (d *Daily) update(v float64, at time.Time, gap, reset, awaiting bool) Delta {
	if reset && d.base != nil {
		return d.seeing(d.afterReset(v, at), at)
	}
	return d.seeing(d.step(v, at, awaiting), at)
}

func (d *Daily) step(v float64, at time.Time, awaiting bool) Delta {
	if d.base == nil {
		d.base = &reading{v, at}
		return Delta{}
	}
	diff := v - d.base.v
	switch {
	case d.fell: // watch marked it
		return Delta{Held: true} // drop not confirmed by the group
	case diff <= 0:
		d.held, d.recheck = nil, nil // only the next reading confirms a held jump
		return Delta{}               // jitter; keep the base
	case !d.cfg.plausible(diff, at.Sub(d.seen), v): // since the last read, not the last step
		return d.jump(v, at)
	case awaiting:
		d.peak = max(d.peak, v)
		return Delta{Held: true}
	case d.unconfirmed(v, at):
		return Delta{Held: true}
	}
	d.base, d.peak, d.held = &reading{v, at}, 0, nil
	return Delta{Wh: diff}
}

// jump holds an implausible value; a confirmed one starts over without a peak.
func (d *Daily) jump(v float64, at time.Time) Delta {
	out := d.hold(v, at)
	if !out.Held {
		d.peak = 0
	}
	return out
}

// afterReset books a confirmed group reset: a member that dropped books its held
// pre-reset rise plus its new value; a member that could not show the reset books only
// its new value, so nothing is counted twice. More than a day can produce is a glitch.
func (d *Daily) afterReset(v float64, at time.Time) Delta {
	if !d.cfg.plausible(v, ResetOverdue, v) {
		// The reset is confirmed: this member books it at a later poll (due), or not at
		// all when the value persists and becomes the base.
		out := d.jump(v, at)
		d.due = out.Held
		d.fell = d.fell && d.due
		return out
	}
	wh := v
	if d.fell && d.peak > d.base.v {
		wh += d.peak - d.base.v
	}
	d.base, d.peak, d.held, d.fell, d.stale = &reading{v, at}, 0, nil, false, false
	d.recheck = nil
	return Delta{Wh: wh, ResetSeen: true}
}
