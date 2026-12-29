package derive

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/dombyte/pvmon/internal/util"
)

// SeriesQuality counts the closed slots of one stored series; the three counts add up to
// the expected slots of the range.
type SeriesQuality struct {
	Name      string // "<meter>/<channel>"
	Measured  int
	Estimated int
	Missing   int
}

// Quality is the data quality of a range of local days (spec 5.4).
type Quality struct {
	Slots  int // closed slots each series is expected to hold
	Series []SeriesQuality
}

// Quality counts, for every stored energy series, the measured, estimated and missing
// slots of the local days from..to. Only closed slots since the first stored slot are
// expected, so neither the future nor the time before pvmon started counts as missing.
func (s *Service) Quality(ctx context.Context, from, to time.Time) (Quality, error) {
	if util.Midnight(to, s.loc).Before(util.Midnight(from, s.loc)) {
		return Quality{}, ErrInvalidRange
	}
	y, m, d := to.In(s.loc).Date()
	span := Period{
		From: Slot(util.Midnight(from, s.loc)),
		To:   Slot(util.Day(y, m, d+1, s.loc)),
	}
	fy, fm, fd := from.In(s.loc).Date()
	if span.To > Slot(util.Day(fy, fm, fd+MaxDays, s.loc)) {
		return Quality{}, ErrRangeTooLong
	}
	first, err := s.firstSlot(ctx)
	if err != nil {
		return Quality{}, err
	}
	span.From, span.To = max(span.From, first), min(span.To, Slot(s.clock.Now()))
	return s.count(ctx, span)
}

func (s *Service) count(ctx context.Context, span Period) (Quality, error) {
	names := s.storedNames()
	ids := map[string]int64{}
	for _, n := range names {
		id, err := s.seriesID(ctx, n)
		if err != nil {
			return Quality{}, err
		}
		ids[n] = id // 0 = never stored: every expected slot is missing
	}
	counts, err := s.read.CountSlots(ctx, slices.Sorted(maps.Values(ids)), span.From, span.To)
	if err != nil {
		return Quality{}, fmt.Errorf("derive: %w", err)
	}
	out := Quality{Slots: int(max(0, span.To-span.From)), Series: []SeriesQuality{}}
	for _, n := range names {
		c := counts[ids[n]]
		out.Series = append(out.Series, SeriesQuality{
			Name: n, Measured: c.Measured, Estimated: c.Estimated,
			Missing: max(0, out.Slots-c.Measured-c.Estimated),
		})
	}
	return out, nil
}

// storedNames returns the stored series of the catalogue, sorted: the single-term
// formulas that name themselves.
func (s *Service) storedNames() []string {
	var out []string
	for name, f := range s.cat {
		if !f.Ratio() && len(f.Terms) == 1 && f.Terms[0].Series == name {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}
