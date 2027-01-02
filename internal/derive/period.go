// Package derive turns 15-minute buckets into periods (day, month, year, total) and site
// quantities, caching closed periods in derived_cache (spec 5.1 step 8, 7.3). The period
// and aggregate math in period.go, agg.go and formula.go is pure: no I/O, clock or logging.
package derive

import (
	"errors"
	"math"
	"time"

	"github.com/dombyte/pvmon/internal/storage"
	"github.com/dombyte/pvmon/internal/util"
)

// Level is the granularity of a request.
type Level string

// Levels (spec 9.1 /api/v1/energy).
const (
	LevelBucket Level = "bucket"
	LevelDay    Level = "day"
	LevelMonth  Level = "month"
	LevelYear   Level = "year"
	LevelTotal  Level = "total"
)

// Range limits (spec 9.1).
const (
	MaxDays    = 3660
	MaxBuckets = 10000
	MaxYears   = 100 // month and year levels
)

// Errors of a request; the HTTP layer maps them to error codes.
var (
	ErrInvalidLevel = errors.New("derive: invalid level")
	ErrInvalidRange = errors.New("derive: to must not be before from")
	ErrRangeTooLong = errors.New("derive: range too long")
)

// Period is a named slot range [From, To).
type Period struct {
	Key  string
	From int64
	To   int64
}

// Slot returns the bucket slot of t.
func Slot(t time.Time) int64 { return t.Unix() / storage.SlotSeconds }

// Periods returns the periods of level covering the local days from..to (inclusive).
// Months and years are whole even when from/to fall inside them. Bucket periods are
// the slots of [from, to+1 day).
func Periods(level Level, from, to time.Time, loc *time.Location) ([]Period, error) {
	start, end := util.Midnight(from, loc), util.Midnight(to, loc)
	if end.Before(start) {
		return nil, ErrInvalidRange
	}
	end = util.Day(end.Year(), end.Month(), end.Day()+1, loc)
	switch level {
	case LevelDay:
		return days(start, end)
	case LevelMonth:
		return longPeriods(util.Day(start.Year(), start.Month(), 1, loc), end, 0, 1, "2006-01")
	case LevelYear:
		return longPeriods(util.Day(start.Year(), 1, 1, loc), end, 1, 0, "2006")
	case LevelTotal:
		// The lifetime ignores to: no meter is "added later" than it.
		return []Period{{Key: "total", From: Slot(start), To: math.MaxInt64}}, nil
	case LevelBucket:
		return buckets(start, end, loc)
	}
	return nil, ErrInvalidLevel
}

// longPeriods are the months or years of [start, end), limited so that one request cannot
// cost millions of queries.
func longPeriods(start, end time.Time, years, months int, layout string) ([]Period, error) {
	if end.Year()-start.Year() > MaxYears {
		return nil, ErrRangeTooLong
	}
	return calendar(start, end, years, months, layout), nil
}

func days(start, end time.Time) ([]Period, error) {
	// Calendar days: a DST change makes a range of MaxDays days an hour longer.
	if end.After(util.Day(start.Year(), start.Month(), start.Day()+MaxDays, start.Location())) {
		return nil, ErrRangeTooLong
	}
	return calendar(start, end, 0, 0, time.DateOnly), nil
}

// calendar steps from start by years/months (or one day when both are 0) until end.
func calendar(start, end time.Time, years, months int, layout string) []Period {
	day := 0
	if years == 0 && months == 0 {
		day = 1
	}
	var out []Period
	for t := start; t.Before(end); {
		// From the date, not from t: t is not 00:00 where DST skips midnight.
		next := util.Day(t.Year()+years, t.Month()+time.Month(months), t.Day()+day, t.Location())
		out = append(out, Period{Key: t.Format(layout), From: Slot(t), To: Slot(next)})
		t = next
	}
	return out
}

func buckets(start, end time.Time, loc *time.Location) ([]Period, error) {
	from, to := Slot(start), Slot(end)
	if to-from > MaxBuckets {
		return nil, ErrRangeTooLong
	}
	out := make([]Period, 0, to-from)
	for s := from; s < to; s++ {
		key := time.Unix(s*storage.SlotSeconds, 0).In(loc).Format(time.RFC3339)
		out = append(out, Period{Key: key, From: s, To: s + 1})
	}
	return out, nil
}

// Days returns the day periods inside p (a day, month or year period).
func Days(p Period, loc *time.Location) []Period {
	start := time.Unix(p.From*storage.SlotSeconds, 0).In(loc)
	end := time.Unix(p.To*storage.SlotSeconds, 0).In(loc)
	return calendar(start, end, 0, 0, time.DateOnly)
}

// Months returns the month periods inside a year period.
func Months(p Period, loc *time.Location) []Period {
	start := time.Unix(p.From*storage.SlotSeconds, 0).In(loc)
	end := time.Unix(p.To*storage.SlotSeconds, 0).In(loc)
	return calendar(start, end, 0, 1, "2006-01")
}
