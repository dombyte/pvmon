package collector

import (
	"context"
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
	dev     *site.Device
	plan    *devicePlan
	src     Source
	ids     map[storage.SeriesKey]int64
	life    map[ref]*Lifetime
	groups  map[string]*groupRun
	integ   map[ref]*Integrator
	shapes  map[ref]*Shape    // power shape per counter with a power channel
	gapFrom map[ref]time.Time // start of the first outage since the counter's base
	booked  map[ref]time.Time // last poll that booked a delta of the counter
	read    map[ref]time.Time // last poll of the run before that read the counter
	netInt  Integrator
	netHeld float64   // Wh of method 1 net below nettingDeadband, not booked yet
	netAt   time.Time // last netted poll; restored from the last read of the import counter
	netMode string
	drift   drift
	still   map[ref]*stillCounter
	stale   bool             // a PV counter is frozen
	status  map[string]int64 // last stored code per status register
	conn    int64            // last stored connection code, -1 none
	lastOK  time.Time
	failed  bool
	next    time.Time
	state   string
}

type groupRun struct {
	g    *Group
	refs []ref
}

// pollResult is what a poll produced besides the accumulator.
type pollResult struct {
	statusEvents []storage.StatusEvent
	logs         []string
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
		dev: d, plan: pl, src: src, ids: ids, life: map[ref]*Lifetime{},
		groups: map[string]*groupRun{}, integ: map[ref]*Integrator{},
		shapes: map[ref]*Shape{}, gapFrom: map[ref]time.Time{}, booked: map[ref]time.Time{},
		status: map[string]int64{}, conn: -1,
		read: map[ref]time.Time{}, still: map[ref]*stillCounter{},
	}
	for _, cp := range pl.counters {
		r.restoreCounter(cp, states[ids[cp.input]], loc, rollover)
	}
	for _, ip := range pl.integrates {
		r.integ[ip.power] = &Integrator{}
	}
	return r
}

// restoreCounter restores the tracker, outage start and shape of one counter input. A
// missing state is the zero value.
func (r *deviceRun) restoreCounter(cp counterPlan, st storage.CounterState,
	loc *time.Location, rollover time.Duration,
) {
	rs := counterRestore{}
	if st.Raw != nil {
		rs.base, rs.at, rs.seen = st.Raw, time.UnixMilli(st.At), time.UnixMilli(st.Seen)
		// The last read, not the last change: a coarse counter may not move for hours.
		r.lastOK = maxTime(r.lastOK, maxTime(rs.at, rs.seen))
		r.read[cp.ref] = rs.seen
		if np := r.plan.netting; np != nil && np.imp == cp.ref {
			r.netAt = rs.seen // a daily base is older: it dates from its last change
		}
	}
	if st.ResetAt > 0 {
		rs.resetAt = time.UnixMilli(st.ResetAt)
	}
	if st.GapFrom > 0 {
		r.gapFrom[cp.ref] = time.UnixMilli(st.GapFrom)
	}
	if cp.sign != 0 {
		r.shapes[cp.ref] = NewShape(cp.sign)
	}
	r.addCounter(cp, rs, loc, rollover)
}

// counterRestore is the persisted state of one counter input.
type counterRestore struct {
	base    *float64
	at      time.Time // when base was read
	seen    time.Time // last poll that read the counter
	resetAt time.Time // last confirmed reset of its group (daily_reset only)
}

func (r *deviceRun) addCounter(cp counterPlan, st counterRestore,
	loc *time.Location, rollover time.Duration,
) {
	if cp.kind == profile.CounterLifetime {
		// From the last read: the power that would place a step since the last change is
		// not restored, and up to the last read the counter stood still. A daily counter
		// keeps its last change: it limits where a reset is placed (spec 5.3).
		r.life[cp.ref] = NewLifetime(cp.cfg, st.base, maxTime(st.at, st.seen))
		return
	}
	gr, ok := r.groups[cp.group]
	if !ok {
		gr = &groupRun{g: NewGroup(nil, rollover, loc, time.Time{}, time.Time{})}
		r.groups[cp.group] = gr
	}
	gr.g.members = append(gr.g.members, NewDaily(cp.cfg, st.base, st.at))
	gr.refs = append(gr.refs, cp.ref)
	gr.g.last = maxTime(gr.g.last, maxTime(st.at, st.seen))
	gr.g.lastReset = maxTime(gr.g.lastReset, st.resetAt)
}

// groupOf returns the reset group of a daily_reset counter (nil otherwise).
func (r *deviceRun) groupOf(x ref) *Group {
	for _, gr := range r.groups {
		for _, gx := range gr.refs {
			if gx == x {
				return gr.g
			}
		}
	}
	return nil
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
	for _, cp := range r.plan.counters {
		if r.gapFrom[cp.ref].IsZero() {
			r.gapFrom[cp.ref] = r.lastOK
		}
	}
}

// addPower feeds the power of this poll into the shapes; a poll without a valid power is
// bridged by the next one.
func (r *deviceRun) addPower(vals decoded, at time.Time) {
	for _, cp := range r.plan.counters {
		s, ok := r.shapes[cp.ref]
		if p, valid := vals.get(cp.power); ok && valid {
			if r.isOutage(at) {
				s.Lose(at)
			}
			s.Add(p.Num, at)
		}
	}
}

// settle ends the spans that the booking of d at at closed for counter x.
func (r *deviceRun) settle(x ref, d Delta, baseAt, at time.Time) {
	if d.ResetSeen {
		// The booking covered any outage, also when the base stays before this poll.
		delete(r.gapFrom, x)
	}
	if baseAt.Equal(at) {
		r.rebase(x, at)
	}
}

// rebase starts a new span for counter x after its base moved at at.
func (r *deviceRun) rebase(x ref, at time.Time) {
	delete(r.gapFrom, x)
	if s, ok := r.shapes[x]; ok {
		s.Cut(at)
	}
}

// counterBase returns the base value and time of a counter before this poll.
func (r *deviceRun) counterBase(x ref) (*float64, time.Time) {
	if l, ok := r.life[x]; ok {
		return l.Base()
	}
	for _, gr := range r.groups {
		for i, gx := range gr.refs {
			if gx == x {
				return gr.g.members[i].Base()
			}
		}
	}
	return nil, time.Time{}
}

// pinResets pins the shapes of every reset group that saw a drop at this poll first.
func (r *deviceRun) pinResets(at time.Time) {
	for _, gr := range r.groups {
		if !gr.g.dropOpened(at) {
			continue
		}
		for _, x := range gr.refs {
			if s, ok := r.shapes[x]; ok {
				s.Pin()
			}
		}
	}
}

// deltas runs every counter tracker for one poll.
func (r *deviceRun) deltas(vals decoded, at time.Time, gap bool) map[ref]Delta {
	out := map[ref]Delta{}
	vals = r.pairNetted(vals, at)
	for x, l := range r.life {
		if v, ok := vals.get(x); ok {
			out[x] = l.Update(v.Num, at, gap)
		}
	}
	for _, gr := range r.groups {
		readings := make([]Reading, len(gr.refs))
		for i, x := range gr.refs {
			v, ok := vals.get(x)
			readings[i] = Reading{Value: v.Num, Valid: ok}
		}
		for i, d := range gr.g.Update(at, gap, readings) {
			out[gr.refs[i]] = d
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
		return []ref{np.exp}
	}
	return []ref{np.imp}
}

// holds reports whether the lifetime tracker of x would hold the reading v: a dry run on
// a copy, which the tracker allows as it replaces its readings and never changes one.
func (r *deviceRun) holds(x ref, v float64, at time.Time) bool {
	l, ok := r.life[x]
	if !ok {
		return false
	}
	dry := *l
	return dry.Update(v, at, false).Held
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

// flagsOf maps a counter delta to bucket flags. The estimated flag of an outage is set by
// markEstimated on the slots of the outage only.
func flagsOf(d Delta) int {
	f := 0
	if d.ResetSeen {
		f |= storage.FlagResetSeen
	}
	return f
}
