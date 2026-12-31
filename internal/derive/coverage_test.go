package derive

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/derive/mocks"
	"github.com/dombyte/pvmon/internal/storage"
	"github.com/dombyte/pvmon/internal/util/clocktest"
)

// Regression: a DST change made a range of exactly MaxDays days one hour too long.
func TestRangeLimitCountsCalendarDays(t *testing.T) {
	t.Parallel()
	loc := berlin(t)
	from := time.Date(2016, 10, 1, 0, 0, 0, 0, loc) // summer time; the end is winter time
	last := from.AddDate(0, 0, MaxDays-1)
	ps, err := Periods(LevelDay, from, last, loc)
	require.NoError(t, err)
	assert.Len(t, ps, MaxDays)
	_, err = Periods(LevelDay, from, last.AddDate(0, 0, 1), loc)
	require.ErrorIs(t, err, ErrRangeTooLong)

	e := newEnv(t, time.Date(2026, 11, 19, 12, 0, 0, 0, loc))
	_, err = e.svc.Quality(context.Background(), from, last)
	require.NoError(t, err)
	_, err = e.svc.Quality(context.Background(), from, last.AddDate(0, 0, 1))
	require.ErrorIs(t, err, ErrRangeTooLong)
}

func TestEnergyReadFailures(t *testing.T) {
	t.Parallel()
	loc := berlin(t)
	now := time.Date(2026, 11, 19, 12, 0, 0, 0, loc)
	boom := errors.New("boom")
	const combined = QuantityGridNet // two series, so their starts are read
	// Each step is reached when everything before it succeeds.
	for _, tc := range []struct {
		name  string
		level Level
		fail  string
	}{
		{"spans of a day", LevelDay, "Spans"},
		{"series starts", LevelDay, "ActiveFrom"},
		{"buckets", LevelBucket, "EnergyBuckets"},
		{"carry", LevelTotal, "Carry"},
		{"spans of the lifetime", LevelTotal, "lifetime spans"},
		{"first slot of the lifetime", LevelTotal, "FirstSlot"},
		{"buckets before the first day", LevelTotal, "unset clock"},
		{"cache get", LevelDay, "CacheGet"},
		{"cache put", LevelDay, "CachePut"},
		{"sum of a month", LevelMonth, "Sum"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rd, cache := mocks.NewMockReader(t), mocks.NewMockCache(t)
			rd.EXPECT().ClassedSeries(mock.Anything).Return(nil, nil).Maybe()
			or := func(step string) error {
				if tc.fail == step {
					return boom
				}
				return nil
			}
			rd.EXPECT().SeriesID(mock.Anything, mock.Anything).Return(1, nil).Maybe()
			rd.EXPECT().FirstSlot(mock.Anything).Return(0, true, or("FirstSlot")).Maybe()
			cache.EXPECT().CacheGen().Return(0).Maybe()
			cache.EXPECT().CacheGet(mock.Anything, mock.Anything).Return(nil, or("CacheGet")).Maybe()
			cache.EXPECT().CachePut(mock.Anything, mock.Anything, mock.Anything).
				Return(or("CachePut")).Maybe()
			rd.EXPECT().SumEnergyMany(mock.Anything, mock.Anything, mock.Anything, mock.Anything,
				mock.Anything).RunAndReturn(
				func(_ context.Context, _ []int64, from, _, _ int64,
				) (map[int64]storage.EnergySum, error) {
					if from == 0 {
						return nil, or("unset clock")
					}
					return nil, or("Sum")
				}).Maybe()
			rd.EXPECT().Spans(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
				RunAndReturn(func(_ context.Context, _ []int64, from, _ int64,
				) ([]storage.Span, error) {
					if from == 0 {
						return nil, or("lifetime spans")
					}
					return nil, or("Spans")
				}).Maybe()
			rd.EXPECT().ActiveFrom(mock.Anything, mock.Anything).Return(nil, or("ActiveFrom")).Maybe()
			rd.EXPECT().EnergyBuckets(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
				Return(nil, or("EnergyBuckets")).Maybe()
			rd.EXPECT().Carry(mock.Anything, mock.Anything).Return(nil, or("Carry")).Maybe()
			if tc.level == LevelTotal {
				// Start the lifetime this year: fewer periods, the same calls.
				rd.ExpectedCalls = withoutFirstSlot(rd.ExpectedCalls)
				rd.EXPECT().FirstSlot(mock.Anything).Return(Slot(now)-96, true, or("FirstSlot")).Maybe()
			}
			svc, err := New(buildSite(t, false, false), rd, cache, clocktest.New(now), loc)
			require.NoError(t, err)
			day := now.AddDate(0, 0, -1)
			_, err = svc.Energy(context.Background(), []string{combined}, tc.level, day, day)
			require.ErrorIs(t, err, boom)
		})
	}
}

func withoutFirstSlot(calls []*mock.Call) []*mock.Call {
	var out []*mock.Call
	for _, c := range calls {
		if c.Method != "FirstSlot" {
			out = append(out, c)
		}
	}
	return out
}

func TestStoreNeedsABatch(t *testing.T) {
	t.Parallel()
	loc := berlin(t)
	s, err := New(buildSite(t, false, false), mocks.NewMockReader(t), mocks.NewMockCache(t),
		clocktest.New(time.Now()), loc)
	require.NoError(t, err)
	err = s.store(context.Background(), LevelDay, Period{}, nil, nil)
	require.ErrorContains(t, err, "no cache batch")
	b := &cacheBatch{entries: map[string]string{}}
	ctx := context.WithValue(context.Background(), batchKey{}, b)
	err = s.store(ctx, LevelDay, Period{}, map[string]Agg{"x": {Wh: nan()}}, nil)
	require.ErrorContains(t, err, "encode x")
}

func nan() float64 { return math.NaN() }

func TestEnergyFailuresOfLongAndOpenRanges(t *testing.T) {
	t.Parallel()
	loc := berlin(t)
	now := time.Date(2026, 11, 19, 12, 0, 0, 0, loc)
	boom := errors.New("boom")
	service := func(t *testing.T) (*Service, *mocks.MockReader, *mocks.MockCache) {
		t.Helper()
		rd, cache := mocks.NewMockReader(t), mocks.NewMockCache(t)
		rd.EXPECT().ClassedSeries(mock.Anything).Return(nil, nil).Maybe()
		rd.EXPECT().SeriesID(mock.Anything, mock.Anything).Return(1, nil).Maybe()
		rd.EXPECT().ActiveFrom(mock.Anything, mock.Anything).Return(nil, nil).Maybe()
		cache.EXPECT().CacheGen().Return(0).Maybe()
		svc, err := New(buildSite(t, false, false), rd, cache, clocktest.New(now), loc)
		require.NoError(t, err)
		return svc, rd, cache
	}
	energy := func(svc *Service, level Level, from, to time.Time) error {
		_, err := svc.Energy(context.Background(), []string{"pv/energy_out"}, level, from, to)
		return err
	}
	t.Run("first slot of today", func(t *testing.T) {
		t.Parallel()
		svc, rd, _ := service(t)
		rd.EXPECT().FirstSlot(mock.Anything).Return(0, false, boom)
		require.ErrorIs(t, energy(svc, LevelDay, now, now), boom)
	})
	t.Run("a full cache batch that cannot be written", func(t *testing.T) {
		t.Parallel()
		svc, rd, cache := service(t)
		rd.EXPECT().FirstSlot(mock.Anything).Return(0, true, nil)
		rd.EXPECT().SumEnergyMany(mock.Anything, mock.Anything, mock.Anything, mock.Anything,
			mock.Anything).Return(nil, nil)
		rd.EXPECT().Spans(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(nil, nil)
		cache.EXPECT().CacheGet(mock.Anything, mock.Anything).Return(nil, nil)
		cache.EXPECT().CachePut(mock.Anything, mock.Anything, mock.Anything).Return(boom)
		from := now.AddDate(0, 0, -cacheBatchSize-10)
		require.ErrorIs(t, energy(svc, LevelDay, from, now.AddDate(0, 0, -1)), boom)
	})
	t.Run("data older than the year limit", func(t *testing.T) {
		t.Parallel()
		svc, rd, _ := service(t)
		old := time.Date(now.Year()-MaxYears-1, 1, 1, 0, 0, 0, 0, loc)
		rd.EXPECT().FirstSlot(mock.Anything).Return(Slot(old), true, nil)
		require.ErrorIs(t, energy(svc, LevelTotal, now, now), ErrRangeTooLong)
	})
}
