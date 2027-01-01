package collector

import (
	"context"
	"fmt"
	"maps"
	"time"

	"github.com/dombyte/pvmon/internal/profile"
	"github.com/dombyte/pvmon/internal/site"
	"github.com/dombyte/pvmon/internal/storage"
)

// Source reads one raw poll of a device (Fetcher).
type Source interface {
	Fetch(ctx context.Context) (profile.Sample, error)
}

// GapAfter is the one limit of what pvmon bridges: a longer time without a reading,
// between two polls or over a restart, is unmeasured (spec 5.3).
const GapAfter = 5 * time.Minute

// smallStepWh is the largest counter step that is not worth a span: pvmon books it in the
// slot of its poll, so no slot is off by more (spec 5.3).
const smallStepWh = 10

// gapIntervals is the limit of a slow device in intervals: one failed poll is below it.
const gapIntervals = 2

// deviceRun is the runtime state of one device, owned by the collector goroutine.
type deviceRun struct {
	dev  *site.Device
	plan *devicePlan
	src  Source
	ids  map[storage.SeriesKey]int64
	// counters are the counter inputs in plan order, byRef the same by channel.
	counters []*counter
	byRef    map[ref]*counter
	groups   map[string]*groupRun // reset groups of the daily counters
	integ    map[ref]*Integrator  // per integrated power channel
	netInt   Integrator
	netHeld  float64   // Wh of method 1 net below nettingDeadband, not booked yet
	netPend  netSum    // power measured while a counter was held
	netAt    time.Time // last netted poll; restored from the last read of the import counter
	netMode  string
	stale    bool             // a PV counter is frozen
	status   map[string]int64 // last stored code per status register
	conn     int64            // last stored connection code, -1 none
	lastOK   time.Time
	downStop time.Time     // a stop of an earlier run that followed no answer
	answered time.Time     // last successful fetch of this run, booked or not (lastOK: booked)
	heard    time.Duration // uptime of the last successful poll of this run, 0 = none
	failed   bool
	spiking  bool // the last poll had an impossible power, which was logged
	// waiting is the oldest reading that waits for a confirmed clock; nil: none does.
	waiting  *storage.PendingPoll
	replayed int64 // ID up to which waiting readings are booked
	unstored bool  // the last waiting reading could not be stored: it is lost
	next     time.Time
	state    string
}

// counter is one counter input with everything that is kept for it.
type counter struct {
	counterPlan
	life    *Lifetime // lifetime counters, else daily
	daily   *Daily
	resets  *Group    // reset group of a daily counter
	shape   *Shape    // power shape, nil without a power channel
	gapFrom time.Time // start of the first outage since the base
	booked  time.Time // last poll that booked a delta
	read    time.Time // last poll of the run before that read the counter
	still   stillCounter
}

// base returns the base value and time before this poll (nil before the first reading).
func (c *counter) base() (*float64, time.Time) {
	if c.life != nil {
		return c.life.Base()
	}
	return c.daily.Base()
}

// seenAt is the last reading to persist. A lifetime tracker does not count a held reading:
// after a restart the glitch guard must count from the same point.
func (c *counter) seenAt(at time.Time) time.Time {
	if c.life != nil {
		return c.life.seen
	}
	if c.daily.stale && c.daily.recheck != nil {
		return c.daily.seen // a restart must still know of the silence
	}
	return at
}

// settle ends the spans that the booking of d at at closed.
func (c *counter) settle(d Delta, baseAt, at time.Time) {
	if !d.To.IsZero() {
		c.rebase(d.To) // the base moved to an earlier reading
		return
	}
	if d.ResetSeen {
		// The booking covered any outage, also when the base stays before this poll.
		c.gapFrom = time.Time{}
	}
	if baseAt.Equal(at) {
		c.rebase(at)
	}
}

// rebase starts a new span after the base moved at at.
func (c *counter) rebase(at time.Time) {
	c.gapFrom = time.Time{}
	if c.shape != nil {
		c.shape.Cut(at)
	}
}

type groupRun struct {
	g        *Group
	counters []*counter
}

// pollResult is what a poll produced besides the accumulator.
type pollResult struct {
	statusEvents []storage.StatusEvent
	logs         []string
	warns        []string // something may be wrong: a lost or replaced counter, a bad reading
}

// runInput is what a device run is restored from.
type runInput struct {
	dev      *site.Device
	plan     *devicePlan
	src      Source
	ids      map[storage.SeriesKey]int64
	states   map[int64]storage.CounterState
	loc      *time.Location
	rollover time.Duration
}

// newDeviceRun restores trackers from persisted counter states.
func newDeviceRun(in runInput) *deviceRun {
	d, pl, ids, states := in.dev, in.plan, in.ids, in.states
	loc, rollover, src := in.loc, in.rollover, in.src
	r := &deviceRun{
		dev: d, plan: pl, src: src, ids: ids, byRef: map[ref]*counter{},
		groups: map[string]*groupRun{}, integ: map[ref]*Integrator{},
		status: map[string]int64{}, conn: -1,
	}
	for _, cp := range pl.counters {
		r.restoreCounter(cp, states[ids[cp.input]], loc, rollover)
	}
	for _, ip := range pl.integrates {
		r.integ[ip.power] = &Integrator{}
	}
	return r
}

// ofRegister drops a state that was read from another register: after reverse, the meter's
// source or the profile's register or scale changed. The reset time is that of the device
// and stays. A state of an older release does not name its register and is used.
func ofRegister(st storage.CounterState, reversed bool, source string) storage.CounterState {
	if (st.Reversed != nil && *st.Reversed != reversed) ||
		(st.Source != "" && st.Source != source) {
		return storage.CounterState{ResetAt: st.ResetAt}
	}
	return st
}

// restoreCounter restores the tracker, outage start and shape of one counter input. A
// missing state is the zero value.
func (r *deviceRun) restoreCounter(cp counterPlan, st storage.CounterState,
	loc *time.Location, rollover time.Duration,
) {
	c := &counter{counterPlan: cp}
	st = ofRegister(st, cp.reversed, cp.source)
	rs := counterRestore{}
	if st.Raw != nil {
		rs.base, rs.at, rs.seen = st.Raw, time.UnixMilli(st.At), time.UnixMilli(st.Seen)
		// The last read, not the last change: a coarse counter may not move for hours.
		r.lastOK = maxTime(r.lastOK, lastRead(st))
		c.read = rs.seen
		if np := r.plan.netting; np != nil && np.imp == cp.ref {
			r.netAt = rs.seen // a daily base is older: it dates from its last change
		}
	}
	if st.ResetAt > 0 {
		rs.resetAt = time.UnixMilli(st.ResetAt)
	}
	if st.GapFrom > 0 {
		c.gapFrom = time.UnixMilli(st.GapFrom)
	}
	if cp.sign != 0 {
		c.shape = NewShape(cp.sign)
	}
	r.addTracker(c, rs, loc, rollover)
	r.counters = append(r.counters, c)
	r.byRef[cp.ref] = c
}

// counterRestore is the persisted state of one counter input.
type counterRestore struct {
	base    *float64
	at      time.Time // when base was read
	seen    time.Time // last poll that read the counter
	resetAt time.Time // last confirmed reset of its group (daily_reset only)
}

func (r *deviceRun) addTracker(c *counter, st counterRestore,
	loc *time.Location, rollover time.Duration,
) {
	if c.kind == profile.CounterLifetime {
		// From the last read: the power that would place a step since the last change is
		// not restored, and up to the last read the counter stood still. A daily counter
		// keeps its last change: it limits where a reset is placed (spec 5.3).
		c.life = NewLifetime(c.cfg, st.base, maxTime(st.at, st.seen))
		return
	}
	gr, ok := r.groups[c.group]
	if !ok {
		gr = &groupRun{g: NewGroup(nil, rollover, loc, time.Time{}, time.Time{})}
		r.groups[c.group] = gr
	}
	c.daily, c.resets = NewDaily(c.cfg, st.base, st.at), gr.g
	gr.g.members = append(gr.g.members, c.daily)
	gr.counters = append(gr.counters, c)
	gr.g.last = maxTime(gr.g.last, maxTime(st.at, st.seen))
	gr.g.lastReset = maxTime(gr.g.lastReset, st.resetAt)
}

// hear tells the reset groups how long they were not read, up being the uptime now.
func (r *deviceRun) hear(up time.Duration) {
	for _, gr := range r.groups {
		if r.heard > 0 {
			gr.g.silent = up - r.heard
		}
	}
	r.heard = up
}

// isGap reports whether a poll at at does not follow the previous poll directly: a poll
// failed in between or the device was not read for a long time.
func (r *deviceRun) isGap(at time.Time) bool {
	return r.failed || r.isOutage(at)
}

// limit is the longest time without a reading that is still bridged. A slow device gets
// two intervals, so one failed poll never counts.
func (r *deviceRun) limit() time.Duration { return max(GapAfter, gapIntervals*r.dev.Interval) }

// isOutage reports whether the device was not read for longer than the limit (spec 5.2,
// 5.3).
func (r *deviceRun) isOutage(at time.Time) bool {
	return r.lastOK.IsZero() || at.Before(r.lastOK) ||
		at.Sub(r.lastOK) > r.limit()
}

// noteOutage remembers where an outage began for every counter: the delta that later moves
// its base covers the outage, also when that happens in a later run.
func (r *deviceRun) noteOutage(at time.Time) {
	if r.lastOK.IsZero() || !r.isOutage(at) {
		return
	}
	for _, c := range r.counters {
		if c.gapFrom.IsZero() {
			c.gapFrom = r.lastOK
		}
	}
}

// addPower feeds the power of this poll into the shapes; a poll without a valid power is
// bridged by the next one.
func (r *deviceRun) addPower(vals decoded, at time.Time) {
	for _, c := range r.counters {
		if p, valid := vals.get(c.power); c.shape != nil && valid {
			if r.isOutage(at) {
				c.shape.Lose(at)
			}
			c.shape.Add(p.Num, at)
		}
	}
}

// pinResets pins the shapes of every reset group that saw a drop at this poll first.
func (r *deviceRun) pinResets(at time.Time) {
	for _, gr := range r.groups {
		if !gr.g.dropOpened(at) {
			continue
		}
		for _, c := range gr.counters {
			if c.shape != nil {
				c.shape.Pin()
			}
		}
	}
}

// deltas runs every counter tracker for one poll.
func (r *deviceRun) deltas(vals decoded, at time.Time, gap bool) map[ref]Delta {
	out := map[ref]Delta{}
	vals = r.pairNetted(vals, at)
	for _, c := range r.counters {
		if v, ok := vals.get(c.ref); ok && c.life != nil {
			out[c.ref] = c.life.Update(v.Num, at)
		}
	}
	for _, gr := range r.groups {
		readings := make([]Reading, len(gr.counters))
		for i, c := range gr.counters {
			v, ok := vals.get(c.ref)
			readings[i] = Reading{Value: v.Num, Valid: ok}
		}
		for i, d := range gr.g.Update(at, gap, readings) {
			out[gr.counters[i].ref] = d
		}
	}
	return out
}

// pairNetted hides grid counters of a netted meter from their trackers, so that neither
// moves its base alone and loses that energy.
func (r *deviceRun) pairNetted(vals decoded, at time.Time) decoded {
	np := r.plan.netting
	if np == nil {
		return vals
	}
	hide := r.unpaired(np, vals, at)
	if len(hide) == 0 {
		return vals
	}
	return vals.without(np.imp.block, hide)
}

// unpaired returns the counters to hide: both when one is invalid, and the sound one while
// the other would be held as suspicious.
func (r *deviceRun) unpaired(np *nettingPlan, vals decoded, at time.Time) []ref {
	iv, imp := vals.get(np.imp)
	ev, exp := vals.get(np.exp)
	if imp != exp {
		return []ref{np.imp, np.exp}
	}
	impHeld := imp && r.holds(np.imp, iv.Num, at)
	expHeld := exp && r.holds(np.exp, ev.Num, at)
	switch {
	case impHeld == expHeld:
		return nil
	case impHeld:
		return r.hidden(np.imp, iv.Num, np.exp, ev.Num, at)
	}
	return r.hidden(np.exp, ev.Num, np.imp, iv.Num, at)
}

// hidden is what to hide while the counter x is held and other is not: other, unless both
// are a replaced meter now.
func (r *deviceRun) hidden(x ref, v float64, other ref, ov float64, at time.Time) []ref {
	if r.swap(x, v, other, ov, at) {
		return nil
	}
	return []ref{other}
}

// swap lets the counter x, which waits at 0, be replaced now when the other counter of the
// meter is confirmed as replaced: a meter that never counts one direction stays at 0, and
// netting would wait for it.
func (r *deviceRun) swap(x ref, v float64, other ref, ov float64, at time.Time) bool {
	if v != 0 || !r.replaces(other, ov, at) {
		return false
	}
	c := r.byRef[x].life // x is held, so it is a lifetime counter
	c.swapped = true
	if !r.holds(x, v, at) {
		return true
	}
	c.swapped = false // it has read 0 for less than ResetConfirm
	return false
}

// replaces reports whether the reading v confirms x as a replaced meter (a dry run). A
// daily counter never does.
func (r *deviceRun) replaces(x ref, v float64, at time.Time) bool {
	var dry Lifetime
	if c := r.byRef[x]; c.life != nil {
		dry = *c.life
	}
	return dry.Update(v, at).Event == EventReplaced
}

// holds reports whether the lifetime tracker of x would hold the reading v: a dry run on
// a copy, which the tracker allows as it replaces its readings and never changes one.
func (r *deviceRun) holds(x ref, v float64, at time.Time) bool {
	c := r.byRef[x]
	if c == nil || c.life == nil {
		return false
	}
	dry := *c.life
	return dry.Update(v, at).Held
}

// decoded holds the channel values of every block of a poll.
type decoded map[string]map[string]profile.Value

func (d decoded) get(x ref) (profile.Value, bool) {
	v, ok := d[x.block][x.channel]
	return v, ok && v.Valid
}

// decodeAll decodes the needed blocks of one poll; others were not read.
func decodeAll(p *profile.Profile, n profile.Needs, raw profile.Raw) decoded {
	out := decoded{}
	for _, b := range n.Blocks() {
		out[b] = p.Channels(b, raw)
	}
	return out
}

// without returns a copy that lacks the channels refs of block.
func (d decoded) without(block string, refs []ref) decoded {
	out, channels := maps.Clone(d), maps.Clone(d[block])
	for _, x := range refs {
		delete(channels, x.channel)
	}
	out[block] = channels
	return out
}

// checkSpikes warns once when a power becomes impossible: it is treated as missing.
func (r *deviceRun) checkSpikes(vals decoded, res *pollResult) {
	spike := ""
	for block, channels := range vals {
		for name, v := range channels {
			if v.Spike {
				spike = block + "." + name
			}
		}
	}
	if spike != "" && !r.spiking {
		res.warns = append(res.warns, fmt.Sprintf(
			"%s %s: power above 10 × max_power ignored", r.dev.ID, spike))
	}
	r.spiking = spike != ""
}

// flagsOf maps a counter delta to bucket flags. The estimated flag of an outage is set by
// markEstimated on the slots of the outage only.
func flagsOf(d Delta) int {
	f := 0
	if d.ResetSeen {
		f |= storage.FlagResetSeen
	}
	if d.Lost {
		f |= storage.FlagGap
	}
	return f
}

// lastRead is when a stored counter was read last. Its base can be newer: it keeps the time
// of a clock that ran ahead for as long as the counter does not move.
func lastRead(st storage.CounterState) time.Time {
	if st.Seen == 0 {
		return time.UnixMilli(st.At)
	}
	return time.UnixMilli(st.Seen)
}
