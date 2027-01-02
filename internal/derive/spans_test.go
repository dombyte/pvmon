package derive

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/derive/mocks"
	"github.com/dombyte/pvmon/internal/storage"
	"github.com/dombyte/pvmon/internal/util/clocktest"
)

// An outage over midnight: neither day knows its share, the month holds the energy and a
// slot of the span has no value.
func TestEnergyWithSpan(t *testing.T) {
	t.Parallel()
	loc := berlin(t)
	now := time.Date(2026, 11, 19, 12, 0, 0, 0, loc)
	night := time.Date(2026, 11, 11, 0, 0, 0, 0, loc)
	span := storage.Span{SeriesID: 1, First: Slot(night) - 4, Last: Slot(night) + 3, Wh: 500}
	rd, c := mocks.NewMockReader(t), mocks.NewMockCache(t)
	rd.EXPECT().ClassedSeries(mock.Anything).Return(nil, nil).Maybe()
	c.EXPECT().CacheGet(mock.Anything, mock.Anything).Return(nil, nil)
	c.EXPECT().CacheGen().Return(0)
	c.EXPECT().CachePut(mock.Anything, mock.Anything, mock.Anything).Return(nil)
	rd.EXPECT().SeriesID(mock.Anything, mock.Anything).Return(1, nil)
	rd.EXPECT().FirstSlot(mock.Anything).Return(0, true, nil)
	rd.EXPECT().SumEnergyMany(mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything).RunAndReturn(func(_ context.Context, _ []int64, from, to, _ int64,
	) (map[int64]storage.EnergySum, error) {
		n := int(to - from)
		return map[int64]storage.EnergySum{1: {Wh: 100, Buckets: n, Closed: n}}, nil
	})
	rd.EXPECT().Spans(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, _ []int64, from, to int64) ([]storage.Span, error) {
			if span.Last < from || span.First >= to {
				return nil, nil
			}
			return []storage.Span{span}, nil
		})
	rd.EXPECT().EnergyBuckets(mock.Anything, int64(1), mock.Anything, mock.Anything).
		Return([]storage.EnergyBucket{
			{Slot: Slot(night), Flags: storage.FlagUnplaced, Wh: 7},
			{Slot: Slot(night) + 4, Wh: 9},
			{Slot: Slot(night) + 8, Wh: 30_000, Flags: storage.FlagImported},
		}, nil)
	svc, err := New(buildSite(t, false, false), rd, c, clocktest.New(now), loc)
	require.NoError(t, err)
	get := func(level Level, from, to time.Time) []PeriodValue {
		res, err := svc.Energy(context.Background(), []string{"pv/energy_out"}, level, from, to)
		require.NoError(t, err)
		return res[0].Values
	}
	days := get(LevelDay, night.AddDate(0, 0, -1), night)
	for _, d := range days {
		assert.InDelta(t, 100, *d.Value.Value, 1e-9, "only what is placed")
		assert.False(t, d.Complete, d.Period)
	}
	month := get(LevelMonth, night, night)[0]
	assert.InDelta(t, 19*100+500, *month.Value.Value, 1e-9, "19 days so far and the span, once")
	assert.Subset(t, month.Missing, []string{"2026-11-10", "2026-11-11"})
	slots := get(LevelBucket, night, night)
	assert.Nil(t, slots[0].Value.Value, "no value, not the 7 Wh that were placed")
	assert.InDelta(t, 9, *slots[4].Value.Value, 1e-9)
	assert.Nil(t, slots[8].Value.Value, "a whole imported day is not a 15-minute power")
}

func TestSpanAgg(t *testing.T) {
	t.Parallel()
	// A "month" of two days of 96 slots.
	month := Period{Key: "m", From: 0, To: 192}
	days := []Period{{Key: "d1", From: 0, To: 96}, {Key: "d2", From: 96, To: 192}}
	sum := Agg{Wh: 10, Data: true}
	for name, c := range map[string]struct {
		first, last int64
		p           Period
		parts       []Period
		want        Agg
	}{
		"inside the day": {
			10, 20, days[0], nil, Agg{Wh: 15, Data: true, Estimated: true},
		},
		"over midnight: the day is incomplete": {
			90, 100, days[0], nil,
			Agg{Wh: 10, Data: true, Estimated: true, Missing: []string{"d1"}},
		},
		"day without anything known": {
			0, 191, days[1], nil, Agg{Wh: 10, Estimated: true, Missing: []string{"d2"}},
		},
		"over midnight: the month holds it": {
			90, 100, month, days, Agg{Wh: 15, Data: true, Estimated: true},
		},
		"already in a day of the month": {10, 20, month, days, sum},
		"over the month end":            {190, 200, month, days, sum},
	} {
		sp := storage.Span{First: c.first, Last: c.last, Wh: 5}
		assert.Equal(t, c.want, spanAgg(sum, sp, c.p, c.parts), name)
	}
}
