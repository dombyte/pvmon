package derive

import (
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"time"

	"github.com/dombyte/pvmon/internal/storage"
	"github.com/dombyte/pvmon/internal/util"
)

// totalTries bounds the repeats of a lifetime that a purge or a late write overtook.
const totalTries = 3

// total is the lifetime of each series. It reads buckets and carry in separate queries,
// so it starts again when stored data moved in between.
func (s *Service) total(ctx context.Context, ids map[string]int64) (map[string]Agg, error) {
	for try := 1; ; try++ {
		gen := s.cache.CacheGen()
		out, err := s.sumLifetime(ctx, ids)
		if err != nil || try == totalTries || gen == s.cache.CacheGen() {
			return out, err
		}
	}
}

// sumLifetime is carry + every year since the first stored slot.
func (s *Service) sumLifetime(ctx context.Context, ids map[string]int64) (map[string]Agg, error) {
	first, err := s.firstSlot(ctx)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	start := time.Unix(min(first, Slot(now))*storage.SlotSeconds, 0)
	years, err := Periods(LevelYear, start, now, s.loc)
	if err != nil {
		return nil, err
	}
	all := Period{From: 0, To: math.MaxInt64}
	out, err := s.sumParts(ctx, ids, LevelYear, years)
	if err == nil {
		err = s.addSpans(ctx, ids, out, all, years)
	}
	if err == nil {
		// A day after today counts in no period, so it is added here.
		y, m, d := now.In(s.loc).Date()
		tomorrow := util.Day(y, m, d+1, s.loc)
		err = s.addOutside(ctx, ids, out, years[0].From, Slot(tomorrow))
	}
	if err != nil {
		return nil, err
	}
	return s.addCarry(ctx, ids, out)
}

// addOutside adds the buckets before the first summed year and after today. Only a
// wrong clock puts data there (it wrote it, or it is unset now), and its energy stays part
// of the lifetime.
func (s *Service) addOutside(ctx context.Context, ids map[string]int64, aggs map[string]Agg,
	before, after int64,
) error {
	list := slices.Sorted(maps.Values(ids))
	for _, r := range [][2]int64{{0, before}, {after, math.MaxInt64}} {
		sums, err := s.read.SumEnergyMany(ctx, list, r[0], r[1], 0)
		if err != nil {
			return fmt.Errorf("derive: %w", err)
		}
		for name, id := range ids {
			if sum, ok := sums[id]; ok {
				aggs[name] = aggs[name].Plus(
					Agg{Wh: sum.Wh, Data: true, Estimated: sum.Estimated})
			}
		}
	}
	return nil
}

func (s *Service) addCarry(ctx context.Context, ids map[string]int64, aggs map[string]Agg,
) (map[string]Agg, error) {
	list := make([]int64, 0, len(ids))
	for _, id := range ids {
		list = append(list, id)
	}
	carry, err := s.read.Carry(ctx, list)
	if err != nil {
		return nil, fmt.Errorf("derive: %w", err)
	}
	for name, id := range ids {
		if wh, ok := carry[id]; ok {
			aggs[name] = aggs[name].Plus(Agg{Wh: wh, Data: true})
		}
	}
	return aggs, nil
}

// bucketAggs reads the buckets of every series over all slot periods (one query per
// series) and returns one aggregate map per slot.
func (s *Service) bucketAggs(ctx context.Context, ids map[string]int64, periods []Period,
) ([]map[string]Agg, error) {
	out := make([]map[string]Agg, len(periods))
	for i := range out {
		out[i] = map[string]Agg{}
	}
	from := periods[0].From
	for name, id := range ids {
		bs, err := s.read.EnergyBuckets(ctx, id, from, periods[len(periods)-1].To)
		if err != nil {
			return nil, fmt.Errorf("derive: %w", err)
		}
		for _, b := range bs {
			out[b.Slot-from][name] = bucketAgg(b, periods[b.Slot-from].Key)
		}
	}
	return out, nil
}

// bucketAgg is the aggregate of one slot.
func bucketAgg(b storage.EnergyBucket, key string) Agg {
	a := Agg{
		Wh: b.Wh, Data: true,
		Estimated: b.Flags&(storage.FlagEstimated|storage.FlagGap) != 0,
	}
	if b.Flags&(storage.FlagGap|storage.FlagUnplaced) != 0 {
		a.Missing = []string{key}
	}
	if b.Flags&(storage.FlagUnplaced|storage.FlagImported) != 0 {
		// Part of what flowed here is in a span, or it holds an imported day: neither is the
		// energy of this slot.
		a.Wh, a.Data = 0, false
	}
	return a
}
