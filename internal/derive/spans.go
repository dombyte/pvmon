package derive

import (
	"context"
	"fmt"
	"maps"
	"slices"
)

// addSpans adds to aggs, the sum of the parts of p, the energy of unknown time that p can
// place but none of its parts (spec 5.4). A day has no parts.
func (s *Service) addSpans(ctx context.Context, ids map[string]int64, aggs map[string]Agg,
	p Period, parts []Period,
) error {
	names := map[int64]string{}
	for name, id := range ids {
		names[id] = name
	}
	spans, err := s.read.Spans(ctx, slices.Sorted(maps.Values(ids)), p.From, p.To)
	if err != nil {
		return fmt.Errorf("derive: %w", err)
	}
	for _, sp := range spans {
		name := names[sp.SeriesID]
		aggs[name] = spanAgg(aggs[name], sp, p, parts)
	}
	return nil
}
