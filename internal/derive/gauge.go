package derive

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sort"
	"time"

	"github.com/dombyte/pvmon/internal/storage"
)

// GaugeResult is one requested gauge series over the requested days.
type GaugeResult struct {
	Name   string
	Unit   string
	Points []GaugePoint // slots with data only, oldest first
}

// GaugeNames returns every name Gauge accepts, sorted.
func (s *Service) GaugeNames() []string {
	out := make([]string, 0, len(s.gauges))
	for n := range s.gauges {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// Gauge returns the 15-minute gauges of names for the local days from..to.
func (s *Service) Gauge(ctx context.Context, names []string, from, to time.Time,
) ([]GaugeResult, error) {
	formulas, err := s.gaugeFormulas(names)
	if err != nil {
		return nil, err
	}
	periods, err := Periods(LevelBucket, from, to, s.loc)
	if err != nil {
		return nil, err
	}
	first, end := periods[0].From, periods[len(periods)-1].To
	buckets, ids, err := s.gaugeBuckets(ctx, formulas, first, end)
	if err != nil {
		return nil, err
	}
	starts, err := s.gaugeStarts(ctx, ids, buckets)
	if err != nil {
		return nil, err
	}
	out := make([]GaugeResult, len(names))
	for i, n := range names {
		out[i] = GaugeResult{
			Name: n, Unit: formulas[i].Unit,
			Points: formulas[i].Combine(buckets, starts),
		}
	}
	return out, nil
}

func (s *Service) gaugeFormulas(names []string) ([]GaugeFormula, error) {
	out := make([]GaugeFormula, len(names))
	var unknown []string
	for i, n := range names {
		f, ok := s.gauges[n]
		if !ok {
			unknown = append(unknown, n)
		}
		out[i] = f
	}
	if len(unknown) > 0 {
		return nil, &UnknownSeriesError{Names: unknown}
	}
	return out, nil
}

// gaugeStarts is the first slot of each stored series: active_from, or an older bucket of
// buckets, written before the server clock went back.
func (s *Service) gaugeStarts(ctx context.Context, ids map[string]int64,
	buckets map[string][]storage.GaugeBucket,
) (map[string]int64, error) {
	from, err := s.read.ActiveFrom(ctx, slices.Collect(maps.Values(ids)))
	if err != nil {
		return nil, fmt.Errorf("derive: gauge: %w", err)
	}
	out := make(map[string]int64, len(ids))
	for name, id := range ids {
		out[name] = from[id]
		for _, b := range buckets[name] {
			out[name] = min(out[name], b.Slot)
		}
	}
	return out, nil
}

// gaugeBuckets reads every stored series the formulas use and returns their IDs too;
// never stored = no data.
func (s *Service) gaugeBuckets(ctx context.Context, fs []GaugeFormula, from, to int64,
) (map[string][]storage.GaugeBucket, map[string]int64, error) {
	out := map[string][]storage.GaugeBucket{}
	ids := map[string]int64{}
	for _, f := range fs {
		for _, t := range f.Terms {
			if _, done := out[t.Series]; done {
				continue
			}
			id, err := s.seriesID(ctx, t.Series)
			if err != nil {
				return nil, nil, err
			}
			out[t.Series] = nil
			if id == 0 {
				continue
			}
			b, err := s.read.GaugeBuckets(ctx, id, from, to)
			if err != nil {
				return nil, nil, fmt.Errorf("derive: gauge: %w", err)
			}
			out[t.Series], ids[t.Series] = b, id
		}
	}
	return out, ids, nil
}
