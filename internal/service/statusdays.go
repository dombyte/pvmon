package service

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"github.com/dombyte/pvmon/internal/profile"
	"github.com/dombyte/pvmon/internal/util"
)

// maxStatusDays bounds the day bars of one request: each day is one element of the answer.
const maxStatusDays = 366

// maxDaySpans bounds the distinct states of one day: a register with ever new codes would
// make the answer and the search for a state grow without end. Further states count by
// their level alone.
const maxDaySpans = 20

// StatusSpan is how long a level with its messages held on a day.
type StatusSpan struct {
	Level string         `json:"level"`
	Texts []profile.Text `json:"texts,omitempty"`
	MS    int64          `json:"ms"`
}

// StatusDay is one local day of a status history: its worst level (empty before the first
// known state and for days to come) and its states, longest first.
type StatusDay struct {
	Date  string       `json:"date"`
	Level string       `json:"level,omitempty"`
	Spans []StatusSpan `json:"spans"`
}

// dayBounds returns the local midnights of every day from from up to to, and the one that
// ends the last day.
func (s *Devices) dayBounds(from, to time.Time) ([]time.Time, error) {
	if to.Before(from) {
		return nil, ErrInvalidRange
	}
	y, m, d := from.In(s.loc).Date()
	bounds := []time.Time{util.Day(y, m, d, s.loc)}
	for bounds[len(bounds)-1].Before(to) {
		if len(bounds) > maxStatusDays {
			return nil, ErrInvalidRange
		}
		d++
		bounds = append(bounds, util.Day(y, m, d, s.loc))
	}
	return bounds, nil
}

// dayBars books changes, added oldest first, into days.
type dayBars struct {
	bounds []time.Time
	now    int64
	i      int   // open day
	cursor int64 // booked up to here
	state  StatusSpan
	key    string // of state, built once: a day books it again after each midnight
	level  string // worst level of the open day
	spans  []StatusSpan
	index  map[string]int // spans of the open day by level and texts
	days   []StatusDay
}

func newDayBars(bounds []time.Time, now time.Time) *dayBars {
	return &dayBars{
		bounds: bounds, now: now.UnixMilli(), cursor: bounds[0].UnixMilli(),
		days: []StatusDay{}, index: map[string]int{},
	}
}

// add starts a new state at at; one from before the first day replaces the state there.
func (b *dayBars) add(at int64, level string, texts []profile.Text) {
	b.advance(at)
	b.state = StatusSpan{Level: level, Texts: texts}
	b.key = stateKey(b.state)
	if b.i == 0 && at < b.bounds[0].UnixMilli() {
		b.level = level
		return
	}
	b.level = worseLevel(b.level, level)
}

// advance books the state up to at and closes the days passed.
func (b *dayBars) advance(at int64) {
	for b.i < len(b.bounds)-1 && at >= b.bounds[b.i+1].UnixMilli() {
		b.book(b.bounds[b.i+1].UnixMilli())
		b.close()
	}
	b.book(at)
}

func (b *dayBars) book(at int64) {
	ms := min(at, b.now) - b.cursor
	b.cursor = max(b.cursor, at)
	if ms <= 0 || b.state.Level == "" {
		return
	}
	b.spans[b.span(b.state, b.key)].MS += ms
}

func stateKey(s StatusSpan) string {
	return fmt.Sprint(s.Level, s.Texts) // fmt sorts the map keys
}

// span returns the index of the state in the open day, and adds it if it is new.
func (b *dayBars) span(state StatusSpan, key string) int {
	if i, ok := b.index[key]; ok {
		return i
	}
	if len(b.index) >= maxDaySpans && state.Texts != nil {
		rest := StatusSpan{Level: state.Level}
		return b.span(rest, stateKey(rest))
	}
	b.index[key] = len(b.spans)
	b.spans = append(b.spans, state)
	return b.index[key]
}

func (b *dayBars) close() {
	start := b.bounds[b.i]
	day := StatusDay{Date: start.Format(time.DateOnly), Spans: []StatusSpan{}}
	if start.UnixMilli() <= b.now {
		day.Level = b.level
		day.Spans = append(day.Spans, b.spans...)
		slices.SortStableFunc(day.Spans, func(x, y StatusSpan) int {
			return cmp.Compare(y.MS, x.MS)
		})
	}
	b.days = append(b.days, day)
	b.i++
	b.level, b.spans = b.state.Level, nil
	clear(b.index)
}

// finish closes the remaining days.
func (b *dayBars) finish() []StatusDay {
	b.advance(b.bounds[len(b.bounds)-1].UnixMilli())
	return b.days
}

// worseLevel ranks none (pvmon stopped) below everything seen and fault above offline.
func worseLevel(a, b string) string {
	order := []string{
		"", LevelNone, profile.LevelOK, profile.LevelNotice, LevelOffline, profile.LevelFault,
	}
	if slices.Index(order, b) > slices.Index(order, a) {
		return b
	}
	return a
}
