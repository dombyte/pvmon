package derive

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/dombyte/pvmon/internal/site"
	"github.com/dombyte/pvmon/internal/storage"
	"github.com/dombyte/pvmon/internal/util"
)

// Reader is the part of the read store derive needs.
type Reader interface {
	SeriesID(ctx context.Context, key storage.SeriesKey) (int64, error)
	ClassedSeries(ctx context.Context) ([]storage.StoredSeries, error)
	ActiveFrom(ctx context.Context, ids []int64) (map[int64]int64, error)
	SumEnergyMany(ctx context.Context, ids []int64, from, to, closedBefore int64,
	) (map[int64]storage.EnergySum, error)
	EnergyBuckets(ctx context.Context, seriesID, from, to int64) ([]storage.EnergyBucket, error)
	GaugeBuckets(ctx context.Context, seriesID, from, to int64) ([]storage.GaugeBucket, error)
	Spans(ctx context.Context, ids []int64, from, to int64) ([]storage.Span, error)
	Carry(ctx context.Context, ids []int64) (map[int64]float64, error)
	CountSlots(ctx context.Context, ids []int64, from, to int64,
	) (map[int64]storage.SlotCount, error)
	FirstSlot(ctx context.Context) (int64, bool, error)
}

// Cache is the derived cache (derive write domain). A row is the sum of one stored series;
// formulas apply after the cache, so a configuration change keeps it valid.
type Cache interface {
	CacheGet(ctx context.Context, keys []string) (map[string]string, error)
	CacheGen() int64
	CachePut(ctx context.Context, gen int64, entries map[string]string) error
}

// UnknownSeriesError lists requested names that are not in the catalogue.
type UnknownSeriesError struct{ Names []string }

func (e *UnknownSeriesError) Error() string {
	return "derive: unknown series " + strings.Join(e.Names, ", ")
}

// Result is one requested series over the requested periods.
type Result struct {
	Name   string
	Ratio  bool // values are percent instead of Wh
	Values []PeriodValue
}

// PeriodValue is the value of one period.
type PeriodValue struct {
	Period string
	Value
}

const (
	// cacheBatchSize bounds one transaction, which holds the only database connection.
	cacheBatchSize = 1000
	flushTimeout   = 5 * time.Second
)

// cacheBatch collects the closed periods of one request: one transaction per day would
// sync the disk for every day of a long history.
type cacheBatch struct {
	gen     int64 // taken before the first read, so no entry predates a past write
	entries map[string]string
}

type batchKey struct{}

// Service answers energy requests from buckets and the derived cache.
type Service struct {
	site   *site.Site
	cat    map[string]Formula
	gauges map[string]GaugeFormula
	read   Reader
	cache  Cache
	clock  util.Clock
	loc    *time.Location
	first  atomic.Pointer[firstStored]
}

// firstStored is the cached first stored slot with the cache generation it was read under:
// an import or a purge moves it.
type firstStored struct{ slot, gen int64 }

// New builds the service for site s.
func New(s *site.Site, read Reader, cache Cache, clock util.Clock, loc *time.Location,
) (*Service, error) {
	if err := util.RequireAll("derive", util.D("site", s), util.D("reader", read),
		util.D("cache", cache), util.D("clock", clock), util.D("location", loc)); err != nil {
		return nil, err
	}
	return &Service{
		site: s, cat: Catalogue(s), gauges: GaugeCatalogue(s),
		read: read, cache: cache, clock: clock, loc: loc,
	}, nil
}

// Names returns every name Energy accepts, sorted.
func (s *Service) Names() []string {
	out := make([]string, 0, len(s.cat))
	for n := range s.cat {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// Energy returns names per period of level for the local days from..to.
func (s *Service) Energy(ctx context.Context, names []string, level Level, from, to time.Time,
) ([]Result, error) {
	formulas, past, err := s.requested(ctx, names)
	if err != nil {
		return nil, err
	}
	periods, err := Periods(level, from, to, s.loc)
	if err != nil {
		return nil, err
	}
	ids, err := s.resolve(ctx, formulas)
	if err != nil {
		return nil, err
	}
	perPeriod, err := s.periodAggs(ctx, ids, level, periods)
	if err != nil {
		return nil, err
	}
	starts, err := s.starts(ctx, formulas, ids, past)
	if err != nil {
		return nil, err
	}
	out := make([]Result, len(names))
	for i, n := range names {
		out[i] = result(n, formulas[i], starts, periods, perPeriod)
	}
	return out, nil
}

func result(name string, f Formula, starts map[string]start, periods []Period,
	perPeriod []map[string]Agg,
) Result {
	out := Result{Name: name, Ratio: f.Ratio()}
	for i, p := range periods {
		in, aggs := f.existing(starts, p, perPeriod[i])
		out.Values = append(out.Values, PeriodValue{Period: p.Key, Value: in.Evaluate(aggs)})
	}
	return out
}

func (s *Service) formulas(names []string, past []storage.StoredSeries) ([]Formula, error) {
	cat := s.cat
	if len(past) > 0 {
		cat = Catalogue(s.site, past...)
	}
	return lookup(cat, names)
}

// lookup returns the entries of names, or every name that has none.
func lookup[F any](all map[string]F, names []string) ([]F, error) {
	out := make([]F, len(names))
	var unknown []string
	for i, n := range names {
		f, ok := all[n]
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

// requested are the formulas of names, with the past series they were built with.
func (s *Service) requested(ctx context.Context, names []string,
) ([]Formula, []storage.StoredSeries, error) {
	past, err := s.past(ctx)
	if err != nil {
		return nil, nil, err
	}
	formulas, err := s.formulas(names, past)
	return formulas, past, err
}

// resolve maps every stored series the formulas use to its ID; series that were never
// stored are left out and count as "no data".
func (s *Service) resolve(ctx context.Context, fs []Formula) (map[string]int64, error) {
	names := map[string]bool{}
	for _, f := range fs {
		for _, t := range concat(f.Terms, f.Den) {
			names[t.Series] = true
		}
	}
	ids := map[string]int64{}
	for name := range names {
		id, err := s.seriesID(ctx, name)
		if err != nil {
			return nil, err
		}
		if id != 0 {
			ids[name] = id
		}
	}
	return ids, nil
}

// seriesID returns 0 for a series that was never stored.
func (s *Service) seriesID(ctx context.Context, name string) (int64, error) {
	if _, id, past := strings.Cut(name, "#"); past {
		n, err := strconv.ParseInt(id, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("derive: series %q: %w", name, err)
		}
		return n, nil
	}
	meter, channel, _ := strings.Cut(name, "/")
	id, err := s.read.SeriesID(ctx, storage.SeriesKey{Meter: meter, Channel: channel})
	if errors.Is(err, storage.ErrNotFound) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("derive: %w", err)
	}
	return id, nil
}

func (s *Service) periodAggs(ctx context.Context, ids map[string]int64, level Level,
	periods []Period,
) ([]map[string]Agg, error) {
	if level == LevelBucket {
		return s.bucketAggs(ctx, ids, periods)
	}
	b := &cacheBatch{gen: s.cache.CacheGen(), entries: map[string]string{}}
	out, err := s.cachedAggs(context.WithValue(ctx, batchKey{}, b), ids, level, periods)
	// Also after an error: a request that ran out of time keeps what it has computed.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), flushTimeout)
	defer cancel()
	if err := errors.Join(err, s.flush(ctx, b)); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Service) cachedAggs(ctx context.Context, ids map[string]int64, level Level,
	periods []Period,
) ([]map[string]Agg, error) {
	out := make([]map[string]Agg, len(periods))
	for i, p := range periods {
		var err error
		if level == LevelTotal {
			out[i], err = s.total(ctx, ids)
		} else {
			out[i], err = s.aggs(ctx, ids, level, p)
		}
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// firstSlot returns the first stored slot (cached once data exists); math.MaxInt64-like
// "now" when nothing is stored, so no day counts as missing.
func (s *Service) firstSlot(ctx context.Context) (int64, error) {
	gen := s.cache.CacheGen()
	if f := s.first.Load(); f != nil && f.gen == gen {
		return f.slot, nil
	}
	slot, ok, err := s.read.FirstSlot(ctx)
	if err != nil {
		return 0, fmt.Errorf("derive: %w", err)
	}
	if !ok {
		return Slot(s.clock.Now()) + 1, nil
	}
	s.first.Store(&firstStored{slot: slot, gen: gen})
	return slot, nil
}

// aggs returns the aggregates of a day, month or year; closed periods go through the cache.
// A period that ends before the first stored slot has no data and nothing missing; it is
// answered without SQL and never cached, so scrolling back through empty years leaves no
// cache rows behind.
func (s *Service) aggs(ctx context.Context, ids map[string]int64, level Level, p Period,
) (map[string]Agg, error) {
	if p.From > Slot(s.clock.Now()) {
		return map[string]Agg{}, nil // the future: nothing to read
	}
	if p.To > Slot(util.Midnight(s.clock.Now(), s.loc)) {
		return s.compute(ctx, ids, level, p)
	}
	first, err := s.firstSlot(ctx)
	if err != nil {
		return nil, err
	}
	if p.To <= first {
		return map[string]Agg{}, nil
	}
	return s.closedAggs(ctx, ids, level, p)
}

// closedAggs serves a closed period from the cache and computes and stores what is missing.
func (s *Service) closedAggs(ctx context.Context, ids map[string]int64, level Level, p Period,
) (map[string]Agg, error) {
	cached, err := s.cached(ctx, ids, level, p)
	if err != nil {
		return nil, err
	}
	todo := map[string]int64{}
	for name, id := range ids {
		if _, ok := cached[name]; !ok {
			todo[name] = id
		}
	}
	if len(todo) == 0 {
		return cached, nil
	}
	fresh, err := s.compute(ctx, todo, level, p)
	if err != nil {
		return nil, err
	}
	if err := s.store(ctx, level, p, fresh, todo); err != nil {
		return nil, err
	}
	maps.Copy(cached, fresh)
	return cached, nil
}

func (s *Service) cached(ctx context.Context, ids map[string]int64, level Level, p Period,
) (map[string]Agg, error) {
	keys := map[string]string{}
	list := make([]string, 0, len(ids))
	for name := range ids {
		k := s.cacheKey(name, ids[name], level, p)
		keys[k] = name
		list = append(list, k)
	}
	raw, err := s.cache.CacheGet(ctx, list)
	if err != nil {
		return nil, fmt.Errorf("derive: %w", err)
	}
	out := map[string]Agg{}
	for k, v := range raw {
		var a Agg
		if json.Unmarshal([]byte(v), &a) == nil {
			out[keys[k]] = a
		}
	}
	return out, nil
}

// store adds the aggregates to the batch of the request and writes a full batch.
func (s *Service) store(ctx context.Context, level Level, p Period, aggs map[string]Agg,
	ids map[string]int64,
) error {
	b, ok := ctx.Value(batchKey{}).(*cacheBatch)
	if !ok {
		return errors.New("derive: no cache batch")
	}
	for name, a := range aggs {
		v, err := json.Marshal(a)
		if err != nil {
			return fmt.Errorf("derive: encode %s: %w", name, err)
		}
		b.entries[s.cacheKey(name, ids[name], level, p)] = string(v)
	}
	if len(b.entries) < cacheBatchSize {
		return nil
	}
	return s.flush(ctx, b)
}

// flush writes the batch in one transaction and empties it.
func (s *Service) flush(ctx context.Context, b *cacheBatch) error {
	if len(b.entries) == 0 {
		return nil
	}
	if err := s.cache.CachePut(ctx, b.gen, b.entries); err != nil {
		return fmt.Errorf("derive: %w", err)
	}
	clear(b.entries)
	return nil
}

// compute builds a period from its parts: days from SQL, months from days, years from
// months.
func (s *Service) compute(ctx context.Context, ids map[string]int64, level Level, p Period,
) (map[string]Agg, error) {
	switch level {
	case LevelMonth:
		return s.sumPeriod(ctx, ids, p, LevelDay, Days(p, s.loc))
	case LevelYear:
		return s.sumPeriod(ctx, ids, p, LevelMonth, Months(p, s.loc))
	default:
		return s.day(ctx, ids, p)
	}
}

// sumPeriod is p as the sum of its parts plus the spans that only p holds.
func (s *Service) sumPeriod(ctx context.Context, ids map[string]int64, p Period,
	level Level, parts []Period,
) (map[string]Agg, error) {
	out, err := s.sumParts(ctx, ids, level, parts)
	if err != nil {
		return nil, err
	}
	// A year or lifetime keeps its balances: over that time nearly every site has a day that
	// one meter missed, and they would never show again.
	if level == LevelMonth {
		for name, a := range out {
			a.Void = nil
			out[name] = a
		}
	}
	// A part in the future is not summed, so p itself places a span inside it (the clock ran
	// ahead when it was stored).
	now := Slot(s.clock.Now())
	summed := slices.DeleteFunc(slices.Clone(parts), func(q Period) bool { return q.From > now })
	return out, s.addSpans(ctx, ids, out, p, summed)
}

func (s *Service) sumParts(ctx context.Context, ids map[string]int64, level Level,
	parts []Period,
) (map[string]Agg, error) {
	out := map[string]Agg{}
	for _, part := range parts {
		aggs, err := s.aggs(ctx, ids, level, part)
		if err != nil {
			return nil, err
		}
		for name := range ids {
			out[name] = out[name].Plus(aggs[name])
		}
	}
	return out, nil
}

// day sums one local day in one grouped query.
func (s *Service) day(ctx context.Context, ids map[string]int64, p Period,
) (map[string]Agg, error) {
	first, err := s.firstSlot(ctx)
	if err != nil {
		return nil, err
	}
	now := Slot(s.clock.Now())
	expected := int(max(0, min(p.To, now)-max(p.From, first)))
	list := make([]int64, 0, len(ids))
	for _, id := range ids {
		list = append(list, id)
	}
	sums, err := s.read.SumEnergyMany(ctx, list, p.From, p.To, now)
	if err != nil {
		return nil, fmt.Errorf("derive: %w", err)
	}
	out := map[string]Agg{}
	for name, id := range ids {
		out[name] = dayAgg(p.Key, sums[id], expected, p.To <= now)
	}
	return out, s.addSpans(ctx, ids, out, p, nil)
}

// cacheKey is "<time zone>|<series>@<id>|<level>|<period>" (spec 7.1), the form storage
// invalidates. Another TZ has other period bounds; a new series of a name is another ID.
func (s *Service) cacheKey(name string, id int64, level Level, p Period) string {
	return s.loc.String() + "|" + name + "@" + strconv.FormatInt(id, 10) + "|" +
		string(level) + "|" + p.Key
}
