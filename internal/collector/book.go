package collector

import (
	"fmt"
	"math"
	"time"

	"github.com/dombyte/pvmon/internal/profile"
	"github.com/dombyte/pvmon/internal/storage"
)

// booking carries one poll's context to the booking steps.
type booking struct {
	acc    *Accumulator
	at     time.Time
	gap    bool
	vals   decoded
	deltas map[ref]Delta
	from   map[ref]time.Time
	res    *pollResult
	// gapFrom is the start of an outage that the delta of a counter covers, as before the
	// poll moved any base.
	gapFrom map[ref]time.Time
}

// bookCounters books direct counters and saves every counter state.
func (r *deviceRun) bookCounters(b *booking) {
	for _, c := range r.counters {
		d, read := b.deltas[c.ref]
		if d.Event != "" {
			b.res.logs = append(b.res.logs,
				fmt.Sprintf("%s %s: counter %s", r.dev.ID, c.ref, d.Event))
		}
		base, baseAt := c.base()
		if base == nil {
			continue
		}
		if to := r.targets(b, c.counterPlan); len(to) > 0 && bookable(d, read) {
			r.bookDelta(b, c, d, base, to)
		}
		c.settle(d, baseAt, b.at)
		b.acc.SetCounter(r.counterState(c, base, baseAt, c.seenAt(b.at)))
	}
}

// target is one series that a counter delta is booked into.
type target struct {
	series storage.SeriesKey
	part   float64 // of the delta
	share  bool    // split of a shared counter: estimated, without the raw counter
}

// targets returns the series of counter cp: its own and every share of it (spec 4.2).
func (r *deviceRun) targets(b *booking, cp counterPlan) []target {
	var out []target
	if cp.book != nil {
		out = append(out, target{series: *cp.book, part: 1})
	}
	var shares []sharePlan
	for _, sp := range r.plan.shares {
		if sp.of == cp.ref {
			shares = append(shares, sp)
		}
	}
	weights, total := shareWeights(b.vals, shares)
	for i, sp := range shares {
		part := 1.0 / float64(len(sp.peers)) // no power anywhere: split evenly
		if total > 0 {
			part = weights[i] / total
		}
		out = append(out, target{series: sp.series, part: part, share: true})
	}
	return out
}

// bookDelta books a counter delta, shaped by the meter's power where it covers the time.
func (r *deviceRun) bookDelta(b *booking, c *counter, d Delta, base *float64, to []target) {
	from := b.from[c.ref]
	if c.shape == nil || !c.shape.covers(from) {
		from = r.spreadFrom(b, c, d)
	}
	end := b.at
	if !d.To.IsZero() {
		end = d.To
	}
	e := Energy{Wh: d.Wh, From: from, To: end, Flags: flagsOf(d), Counter: base}
	if d.Wh == 0 {
		// The slots up to the last booking have their rows; write only what changed.
		e.From = maxTime(e.From, c.booked)
	}
	w, lost := r.place(c.shape, e)
	keys := make([]storage.SeriesKey, len(to))
	for i, t := range to {
		keys[i] = t.series
		b.book(r.ids[t.series], t.of(e), w, t.of(lost))
	}
	c.booked = b.at
	r.markEstimated(b, c.ref, e.From, keys...)
}

// of is the part of e that belongs to the target.
func (t target) of(e Energy) Energy {
	e.Wh *= t.part
	if t.share {
		e.Flags, e.Counter = e.Flags|storage.FlagEstimated, nil
	}
	return e
}

// place tells where the delta e of a counter with the power shape s flowed: the weight of
// each slot from the measured power, and what nothing measured as lost (zero when all of it
// is known). Energy is never spread over unmeasured time (spec 5.3).
func (r *deviceRun) place(s *Shape, e Energy) (map[int64]float64, Energy) {
	var (
		w    map[int64]float64
		lost Energy
	)
	if s != nil {
		w, lost = s.Weights(e.From, e.Wh)
	}
	if lost.From.IsZero() && !measured(w, e) {
		w, lost = r.noFlow(e)
	}
	// Up to the limit the time is bridged, as over failed polls.
	if e.Wh <= 0 || lost.To.Sub(lost.From) <= r.limit() {
		return w, Energy{}
	}
	// A poll interval before a slot boundary is the same uncertainty: a reset seen at the
	// first poll of a day must not make the span reach into the day before.
	if next := SlotStart(Slot(lost.From) + 1); next.Sub(lost.From) <= r.dev.Interval {
		lost.From = next
	}
	return w, lost
}

// noFlow places a delta that the power does not show at all: nothing places any of it,
// so it is lost. A small step goes into the slot of this poll instead: a span over all the
// time since the base would blank hours for a few Wh.
func (r *deviceRun) noFlow(e Energy) (map[int64]float64, Energy) {
	if e.Wh <= smallStepWh && e.To.Sub(r.lastOK) <= r.limit() {
		// The slot that the time ends in: a poll on a slot boundary ends the one before.
		return map[int64]float64{Slot(e.To.Add(-time.Nanosecond)): 1}, Energy{}
	}
	return nil, e
}

// measured reports whether the weights show any flow in the slots of e.
func measured(w map[int64]float64, e Energy) bool {
	for slot, x := range w {
		if x > 0 && slot >= Slot(e.From) && slot <= Slot(e.To) {
			return true
		}
	}
	return false
}

// book books e into the slots by weight w. The part of it that is lost, if any, becomes a
// span over its time.
func (b *booking) book(series int64, e Energy, w map[int64]float64, lost Energy) {
	if lost.From.IsZero() {
		b.acc.AddShaped(series, e, w)
		return
	}
	e.Wh -= lost.Wh
	b.acc.AddShaped(series, e, w)
	lost.Flags = e.Flags
	b.acc.AddSpan(series, lost)
}

// spreadFrom is where an even spread of delta d starts. Without power, nothing tells when
// the energy of an outage or an earlier run flowed since the base, but the counter stood
// still while it was read. A reset is placed by its group instead.
func (r *deviceRun) spreadFrom(b *booking, c *counter, d Delta) time.Time {
	from := b.from[c.ref]
	if d.ResetSeen {
		return from
	}
	if !b.gapFrom[c.ref].IsZero() {
		from = maxTime(from, b.gapFrom[c.ref])
	}
	return maxTime(from, c.read)
}

// markEstimated flags the slots from the outage start to this poll estimated: there the
// spread of a delta booked from from is a guess (spec 5.3). A delta in one slot is exact.
func (r *deviceRun) markEstimated(b *booking, x ref, from time.Time,
	series ...storage.SeriesKey,
) {
	g := b.gapFrom[x]
	if g.IsZero() || Slot(from) == Slot(b.at) {
		return
	}
	start := maxTime(g, from)
	if !b.at.After(start) {
		return
	}
	for _, s := range series {
		if id, stored := r.ids[s]; stored {
			b.acc.AddEnergy(id, Energy{From: start, To: b.at, Flags: storage.FlagEstimated})
		}
	}
}

// bookable reports whether a counter delta is booked. 0 Wh is booked too: a read counter
// makes its slots complete (spec 5.4). A held reading books nothing: the counter buffers
// the energy and the poll that releases it books the whole range, so until then the slots
// stay open instead of showing a measured 0.
func bookable(d Delta, read bool) bool { return read && !d.Held && d.Wh >= 0 }

// counterState is the persisted state of a counter input after this poll.
func (r *deviceRun) counterState(c *counter, base *float64, at, seen time.Time,
) storage.CounterState {
	st := storage.CounterState{
		SeriesID: r.ids[c.input], Raw: base, At: at.UnixMilli(), Seen: seen.UnixMilli(),
		Reversed: &c.reversed,
	}
	if c.resets != nil && !c.resets.LastReset().IsZero() {
		st.ResetAt = c.resets.LastReset().UnixMilli()
	}
	if !c.gapFrom.IsZero() {
		st.GapFrom = c.gapFrom.UnixMilli()
	}
	return st
}

// shareWeights returns the positive power of each share and the total over all its peers,
// so a configured string gets its own part even when the other strings have no meter.
func shareWeights(vals decoded, shares []sharePlan) ([]float64, float64) {
	pos := func(r ref) float64 {
		if v, ok := vals.get(r); ok && v.Num > 0 {
			return v.Num
		}
		return 0
	}
	weights := make([]float64, len(shares))
	for i, sp := range shares {
		weights[i] = pos(sp.by)
	}
	total := 0.0
	if len(shares) > 0 {
		for _, peer := range shares[0].peers {
			total += pos(peer)
		}
	}
	return weights, total
}

// bookIntegrations integrates power of meters without energy channels (marked estimated).
func (r *deviceRun) bookIntegrations(b *booking) {
	for _, ip := range r.plan.integrates {
		v, ok := b.vals.get(ip.power)
		polled := r.integ[ip.power].prev != nil // before this poll replaces it
		if !ok {
			r.integ[ip.power].Reset()
			r.markLost(b, ip, polled)
			continue
		}
		wh, ok := r.integ[ip.power].Update(v.Num, b.at, b.gap)
		if !ok {
			r.markLost(b, ip, polled)
			continue
		}
		key, other := ip.pos, ip.neg
		if wh < 0 {
			key, other, wh = ip.neg, ip.pos, -wh
		}
		for _, k := range []struct {
			series *storage.SeriesKey
			wh     float64
		}{{key, wh}, {other, 0}} {
			if k.series != nil {
				b.acc.AddEnergy(r.ids[*k.series], Energy{
					Wh: k.wh, From: r.lastOK, To: b.at, Flags: storage.FlagEstimated,
				})
			}
		}
	}
}

// markLost flags the span since the last successful poll as a gap: a power-only meter
// cannot tell its energy there, so those slots are missing, never complete (spec 5.3).
// The first poll of a run flags its own slot: after a crash nothing tells when the last one
// was. polled says that this run has read the power before: then a small backward step of the
// clock without a failed poll misses nothing (spec 5.2).
func (r *deviceRun) markLost(b *booking, ip integratePlan, polled bool) {
	if back := r.lastOK.Sub(b.at); polled && !r.failed && back > 0 && back <= r.limit() {
		return
	}
	for _, s := range []*storage.SeriesKey{ip.pos, ip.neg} {
		if s != nil {
			b.acc.AddEnergy(r.ids[*s], Energy{From: r.lastOK, To: b.at, Flags: storage.FlagGap})
		}
	}
}

// Netting methods (spec 6).
const (
	nettingCounters = "counters"
	nettingPower    = "power"
	// nettingDeadband is the smallest net that method 1 books. Its counters step by up to
	// 1 Wh, not in the same polls, so a difference below two steps can be their rounding.
	nettingDeadband = 2.0 // Wh
)

// bookNetting nets the grid meter per poll and books import or export.
func (r *deviceRun) bookNetting(b *booking) {
	np := r.plan.netting
	if np == nil {
		return
	}
	if !nettable(b, np) || r.doubted(b, np) {
		r.skipNetting(b, np)
		return
	}
	method := r.nettingMethod(b, np)
	net, ok := r.netAmount(b, np, method)
	if method == nettingCounters && !b.gap {
		r.bookCancelled(b, np, min(b.deltas[np.imp].Wh, b.deltas[np.exp].Wh))
	}
	r.drift.raw += b.deltas[np.imp].Wh - b.deltas[np.exp].Wh
	if ok {
		r.drift.booked += net
		from := r.bookNet(b, np, net)
		r.markEstimated(b, np.imp, from, np.in, np.out)
	}
	r.netAt = b.at
}

// skipNetting is a poll without both counters. Nothing is netted: the poll that has them
// again books the whole time from the counters, never from power.
func (r *deviceRun) skipNetting(b *booking, np *nettingPlan) {
	// A held counter says nothing against the power: method 2 keeps measuring and books
	// it with the next netted poll, unless the counters cover that time then.
	// shortcut: import and export within one hold (15 min for a replaced meter) net against
	// each other; keep both directions apart if holds become frequent.
	if !b.gap && r.netMode == nettingPower && r.doubted(b, np) {
		if net, ok := r.netPower(b, np); ok {
			r.netPend += net
			return
		}
	}
	r.netPend = 0
	r.netInt.Reset()
	if firstReading(b, np) {
		r.netPower(b, np) // the next poll integrates from this one
		r.netAt = b.at
	}
}

// netAmount is the net to book at this poll: import − export from the integrated signed
// power (method 2) or from the counters, plus what method 1 held back before.
func (r *deviceRun) netAmount(b *booking, np *nettingPlan, method string) (float64, bool) {
	if method == nettingPower {
		// Fed on every poll, so the next one has a power to integrate from.
		if net, ok := r.netPower(b, np); ok && !b.gap {
			net, r.netPend = net+r.netPend, 0
			return r.takeNet(net), true
		}
	} else {
		r.netInt.Reset()
	}
	// The counters: method 1, every gap poll and a poll without a previous power.
	r.netPend = 0 // the counters cover that time
	net := r.takeNet(b.deltas[np.imp].Wh - b.deltas[np.exp].Wh)
	if method == nettingCounters && !b.gap && math.Abs(net) < nettingDeadband {
		// shortcut: held in memory only, so a restart loses less than the deadband;
		// persist it in counter_state if that ever matters.
		r.netHeld, net = net, 0
	}
	return net, true
}

// takeNet adds the held net to net.
func (r *deviceRun) takeNet(net float64) float64 {
	net += r.netHeld
	r.netHeld = 0
	return net
}

// doubted reports whether a counter of the meter is held and netting has to wait for it: a
// suspicious lifetime counter, or a daily counter whose reset covers an outage, so netting
// would book 0 where the counters tell the energy later. At a normal reset netting goes on:
// waiting would leave a span over midnight.
func (r *deviceRun) doubted(b *booking, np *nettingPlan) bool {
	for _, x := range []ref{np.imp, np.exp} {
		c := r.byRef[x]
		if b.deltas[x].Held && (c != nil && c.life != nil || !b.gapFrom[x].IsZero()) {
			return true
		}
	}
	return false
}

// firstReading reports whether both counters were read for the first time ever.
func firstReading(b *booking, np *nettingPlan) bool {
	_, readImp := b.deltas[np.imp]
	_, readExp := b.deltas[np.exp]
	return readImp && readExp && b.from[np.imp].IsZero()
}

// nettable reports whether both counters were read and a base time exists.
func nettable(b *booking, np *nettingPlan) bool {
	_, readImp := b.deltas[np.imp]
	_, readExp := b.deltas[np.exp]
	return readImp && readExp && !b.from[np.imp].IsZero()
}

// bookCancelled stores import and export that cancelled out within one poll (method 1).
func (r *deviceRun) bookCancelled(b *booking, np *nettingPlan, wh float64) {
	if wh >= 0 {
		// Cancelling happens within this poll, not since the last change of the counter.
		from := maxTime(b.from[np.imp], r.netAt)
		b.acc.AddEnergy(r.ids[np.cancelled], Energy{Wh: wh, From: from, To: b.at})
	}
}

// netPower integrates the signed grid power (method 2).
func (r *deviceRun) netPower(b *booking, np *nettingPlan) (float64, bool) {
	p, valid := b.vals.get(np.power)
	if !valid {
		r.netInt.Reset()
		return 0, false
	}
	return r.netInt.Update(p.Num, b.at, false)
}

// bookNet books the net of this poll since the last netted poll and returns that start.
// Both counters were read there, so their deltas since their bases are the deltas since
// that poll, also when a counter has not moved for hours. When that poll is further
// back than the limit, the net is a span: nothing tells when it flowed.
func (r *deviceRun) bookNet(b *booking, np *nettingPlan, net float64) time.Time {
	from := r.netFrom(b, np)
	key, other := np.in, np.out
	if net < 0 {
		key, other, net = np.out, np.in, -net
	}
	// The other direction gets 0 Wh, so both series have complete slots.
	moved := b.deltas[np.imp].Wh > 0 || b.deltas[np.exp].Wh > 0
	unknown := moved && b.at.Sub(from) > r.limit()
	for _, k := range []struct {
		series storage.SeriesKey
		wh     float64
	}{{key, net}, {other, 0}} {
		e, lost := Energy{Wh: k.wh, From: from, To: b.at}, Energy{}
		e.Flags = flagsOf(b.deltas[np.imp]) | flagsOf(b.deltas[np.exp])
		if unknown {
			lost = e
		}
		// A direction with history: false has no series.
		if id, stored := r.ids[k.series]; stored {
			b.book(id, e, nil, lost)
		}
	}
	return from
}

// netFrom is where the net of this poll starts: the last netted poll. A counter that
// returned from zeros books energy of the polls netted since, so method 1 starts at its
// reading before the zeros.
func (r *deviceRun) netFrom(b *booking, np *nettingPlan) time.Time {
	from := maxTime(b.from[np.imp], r.netAt)
	if r.netMode != nettingCounters {
		return from
	}
	for _, x := range []ref{np.imp, np.exp} {
		if d := b.deltas[x]; d.Returned && d.Wh > 0 {
			from = minTime(from, d.From)
		}
	}
	return from
}

// nettingMethod picks method 1 while both counters resolve ≤ 1 Wh, else method 2, and
// logs a switch once.
func (r *deviceRun) nettingMethod(b *booking, np *nettingPlan) string {
	method := nettingCounters
	for _, x := range []ref{np.imp, np.exp} {
		if !r.fine(x) {
			method = nettingPower
		}
	}
	if method != r.netMode {
		b.res.logs = append(b.res.logs, fmt.Sprintf("%s: netting uses %s", r.dev.ID, method))
		r.netMode = method
	}
	return method
}

// fine reports whether the counter of x has a base and resolves 1 Wh there. x was read
// (nettable), so it has a tracker.
func (r *deviceRun) fine(x ref) bool {
	c := r.byRef[x]
	base, _ := c.base()
	return base != nil && c.cfg.EffectiveResolution(*base) <= 1
}

// bookGauges adds every historised gauge channel.
func (r *deviceRun) bookGauges(b *booking) {
	for _, gp := range r.plan.gauges {
		if v, ok := b.vals.get(gp.ref); ok {
			b.acc.AddGauge(r.ids[gp.series], v.Num, b.at, r.dev.Interval)
		}
	}
}

// statusChanges compares the status with the last one and returns the changes.
func (r *deviceRun) statusChanges(raw profile.Raw, at time.Time) []storage.StatusEvent {
	var out []storage.StatusEvent
	for name, sv := range r.dev.Profile.Statuses(raw) {
		code := int64(sv.Code)
		if last, seen := r.status[name]; !sv.Valid || (seen && last == code) {
			continue
		}
		r.status[name] = code
		out = append(out, storage.StatusEvent{
			Device: r.dev.ID, Register: name, At: at.UnixMilli(), Code: code,
		})
	}
	return out
}

// seedStatus restores the last stored codes, so a restart stores no unchanged state.
func (r *deviceRun) seedStatus(last map[string]storage.StatusEvent) {
	for name, e := range last {
		if name == storage.ConnectionRegister {
			r.conn = e.Code
			// Without counters only this tells how long pvmon did not run.
			if e.Code == storage.ConnectionStopped && r.lastOK.IsZero() {
				r.lastOK = time.UnixMilli(e.At)
			}
			continue
		}
		r.status[name] = e.Code
	}
}

// connectionChange is the event of a new connection code, or false when it is stored.
func (r *deviceRun) connectionChange(code int64, at time.Time) (storage.StatusEvent, bool) {
	if r.conn == code {
		return storage.StatusEvent{}, false
	}
	r.conn = code
	return storage.StatusEvent{
		Device: r.dev.ID, Register: storage.ConnectionRegister, At: at.UnixMilli(), Code: code,
	}, true
}
