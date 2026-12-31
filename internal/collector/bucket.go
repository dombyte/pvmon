package collector

import (
	"cmp"
	"math"
	"slices"
	"time"

	"github.com/dombyte/pvmon/internal/storage"
)

const slotLen = storage.SlotSeconds * time.Second

// Slot returns the 15-minute UTC slot of t (spec 5.2).
func Slot(t time.Time) int64 { return t.Unix() / storage.SlotSeconds }

// SlotStart returns the start time of a slot.
func SlotStart(slot int64) time.Time { return time.Unix(slot*storage.SlotSeconds, 0) }

type gaugeAcc struct {
	sum, min, max float64
	cover         time.Duration
}

type slotKey struct {
	series int64
	slot   int64
}

// Accumulator collects the open buckets of one collector between flushes. Gauges are
// partial aggregates, energy is the Wh added since the last flush; storage merges both.
// It is owned by the collector goroutine.
type Accumulator struct {
	gauges   map[slotKey]*gaugeAcc
	energy   map[slotKey]*storage.EnergyBucket
	counters map[int64]storage.CounterState
	spans    map[spanKey]float64
	replayed map[string]int64 // per device: waiting readings booked up to this ID
}

type spanKey struct{ series, first, last int64 }

// NewAccumulator returns an empty accumulator.
func NewAccumulator() *Accumulator {
	return &Accumulator{
		gauges:   map[slotKey]*gaugeAcc{},
		energy:   map[slotKey]*storage.EnergyBucket{},
		counters: map[int64]storage.CounterState{},
		spans:    map[spanKey]float64{},
		replayed: map[string]int64{},
	}
}

// AddGauge adds a sample valid for weight (the device interval) to the slot of at.
func (a *Accumulator) AddGauge(series int64, v float64, at time.Time, weight time.Duration) {
	k := slotKey{series, Slot(at)}
	g, ok := a.gauges[k]
	if !ok {
		g = &gaugeAcc{min: v, max: v}
		a.gauges[k] = g
	}
	g.sum += v * weight.Seconds()
	g.cover += weight
	g.min, g.max = math.Min(g.min, v), math.Max(g.max, v)
}

// Energy is energy produced in (From, To] with its bucket flags and the raw counter at To.
type Energy struct {
	Wh       float64
	From, To time.Time
	Flags    int
	Counter  *float64
}

// unsetClock reports a time of a clock that was never set (before pvmon existed), also the
// zero time. Spreading from there would write decades of slots and exhaust memory.
func unsetClock(t time.Time) bool {
	const firstRealYear = 2020
	return t.UTC().Year() < firstRealYear
}

// AddEnergy books e proportionally to the time each slot overlaps (From, To]; From == To
// books everything into the slot of To.
func (a *Accumulator) AddEnergy(series int64, e Energy) {
	if unsetClock(e.From) || !e.To.After(e.From) {
		a.add(slotKey{series, Slot(e.To)}, e.Wh, e.Flags, e.Counter)
		return
	}
	total := e.To.Sub(e.From).Seconds()
	eachSlot(e.From, e.To, func(slot int64, part time.Duration) {
		a.add(slotKey{series, slot}, e.Wh*part.Seconds()/total, e.Flags, e.counterAt(slot))
	})
}

// AddSpan books e.Wh as energy of unknown time in (From, To] and flags those slots. The
// caller books their rows. A span of one slot is exact and goes into its bucket.
func (a *Accumulator) AddSpan(series int64, e Energy) {
	first, last := Slot(e.From), Slot(e.To.Add(-time.Nanosecond))
	if unsetClock(e.From) || first >= last {
		a.add(slotKey{series, last}, e.Wh, e.Flags, nil)
		return
	}
	for slot := first; slot <= last; slot++ {
		a.add(slotKey{series, slot}, 0, storage.FlagUnplaced, nil)
	}
	a.spans[spanKey{series, first, last}] += e.Wh
}

// AddShaped books e over the slots of (From, To] in proportion to their weight w (energy
// integrated from power). Without weight in the span it books like AddEnergy. Every slot of
// the span gets a row, also with 0 Wh, so the slots are complete as with AddEnergy.
func (a *Accumulator) AddShaped(series int64, e Energy, w map[int64]float64) {
	total := 0.0
	for slot, x := range w {
		if slot >= Slot(e.From) && slot <= Slot(e.To) {
			total += x
		}
	}
	if total <= 0 || unsetClock(e.From) || !e.To.After(e.From) {
		a.AddEnergy(series, e)
		return
	}
	eachSlot(e.From, e.To, func(slot int64, _ time.Duration) {
		a.add(slotKey{series, slot}, e.Wh*w[slot]/total, e.Flags, e.counterAt(slot))
	})
}

// counterAt is the raw counter for slot: only the slot of To ends with it.
func (e Energy) counterAt(slot int64) *float64 {
	if slot == Slot(e.To) {
		return e.Counter
	}
	return nil
}

// eachSlot calls f for every slot that overlaps (from, to] with the length of the overlap.
func eachSlot(from, to time.Time, f func(slot int64, part time.Duration)) {
	for slot := Slot(from); slot <= Slot(to); slot++ {
		start, end := maxTime(from, SlotStart(slot)), minTime(to, SlotStart(slot).Add(slotLen))
		if end.After(start) {
			f(slot, end.Sub(start))
		}
	}
}

func (a *Accumulator) add(k slotKey, wh float64, flags int, counter *float64) {
	e, ok := a.energy[k]
	if !ok {
		e = &storage.EnergyBucket{SeriesID: k.series, Slot: k.slot}
		a.energy[k] = e
	}
	e.Wh += wh
	e.Flags |= flags
	if counter != nil {
		e.Counter = counter
	}
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

// SetCounter records the counter state to persist with the next flush.
func (a *Accumulator) SetCounter(st storage.CounterState) { a.counters[st.SeriesID] = st }

// Empty reports whether nothing is pending.
func (a *Accumulator) Empty() bool {
	return len(a.gauges) == 0 && len(a.energy) == 0 && len(a.counters) == 0 &&
		len(a.spans) == 0 && len(a.replayed) == 0
}

// Replayed marks the waiting readings of a device up to id as booked.
func (a *Accumulator) Replayed(device string, id int64) {
	a.replayed[device] = max(a.replayed[device], id)
}

// Batch drains everything pending into one storage batch, sorted for stable writes.
func (a *Accumulator) Batch(todayStart int64) storage.Batch {
	b := storage.Batch{TodayStart: todayStart}
	for device, id := range a.replayed {
		b.Replayed = append(b.Replayed, storage.Replayed{Device: device, UpTo: id})
	}
	for k, g := range a.gauges {
		cover := int(g.cover.Seconds())
		b.Gauges = append(b.Gauges, storage.GaugeBucket{
			SeriesID: k.series, Slot: k.slot, Avg: g.sum / g.cover.Seconds(),
			Min: g.min, Max: g.max, Cover: min(cover, storage.SlotSeconds),
		})
	}
	for _, e := range a.energy {
		b.Energy = append(b.Energy, *e)
	}
	for _, c := range a.counters {
		b.Counters = append(b.Counters, c)
	}
	for k, wh := range a.spans {
		b.Spans = append(b.Spans, storage.Span{
			SeriesID: k.series, First: k.first, Last: k.last, Wh: wh,
		})
	}
	slices.SortFunc(b.Spans, func(x, y storage.Span) int {
		return cmp.Or(cmp.Compare(x.SeriesID, y.SeriesID), cmp.Compare(x.First, y.First))
	})
	slices.SortFunc(b.Gauges, func(x, y storage.GaugeBucket) int {
		return cmp.Or(cmp.Compare(x.SeriesID, y.SeriesID), cmp.Compare(x.Slot, y.Slot))
	})
	slices.SortFunc(b.Energy, func(x, y storage.EnergyBucket) int {
		return cmp.Or(cmp.Compare(x.SeriesID, y.SeriesID), cmp.Compare(x.Slot, y.Slot))
	})
	slices.SortFunc(b.Counters, func(x, y storage.CounterState) int {
		return cmp.Compare(x.SeriesID, y.SeriesID)
	})
	clear(a.gauges)
	clear(a.energy)
	clear(a.counters)
	clear(a.spans)
	clear(a.replayed)
	return b
}

// Restore puts a batch that failed to write back, so no energy is lost; newer pending
// values are kept on top of it.
func (a *Accumulator) Restore(b storage.Batch) {
	for _, e := range b.Energy {
		a.add(slotKey{e.SeriesID, e.Slot}, e.Wh, e.Flags, e.Counter)
	}
	for _, s := range b.Spans {
		a.spans[spanKey{s.SeriesID, s.First, s.Last}] += s.Wh
	}
	for _, g := range b.Gauges {
		k := slotKey{g.SeriesID, g.Slot}
		w := time.Duration(g.Cover) * time.Second
		cur, ok := a.gauges[k]
		if !ok {
			a.gauges[k] = &gaugeAcc{sum: g.Avg * w.Seconds(), min: g.Min, max: g.Max, cover: w}
			continue
		}
		cur.sum += g.Avg * w.Seconds()
		cur.cover += w
		cur.min, cur.max = math.Min(cur.min, g.Min), math.Max(cur.max, g.Max)
	}
	a.restoreReplayed(b.Replayed)
	for _, c := range b.Counters {
		if _, newer := a.counters[c.SeriesID]; !newer {
			a.counters[c.SeriesID] = c
		}
	}
}

func (a *Accumulator) restoreReplayed(done []storage.Replayed) {
	for _, r := range done {
		a.Replayed(r.Device, r.UpTo)
	}
}
