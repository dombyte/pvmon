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

// A clock that ran ahead stored a span: it stays part of the lifetime.
func TestFutureSpanCountsInLifetime(t *testing.T) {
	t.Parallel()
	loc := berlin(t)
	now := time.Date(2026, 11, 19, 12, 0, 0, 0, loc)
	for name, day := range map[string]time.Time{
		"past": time.Date(2026, 11, 11, 3, 0, 0, 0, loc), "this month": time.Date(2026, 11, 25, 3, 0, 0, 0, loc),
		"this year": time.Date(2026, 12, 5, 3, 0, 0, 0, loc), "next year": time.Date(2027, 2, 5, 3, 0, 0, 0, loc),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			span := storage.Span{SeriesID: 1, First: Slot(day), Last: Slot(day) + 7, Wh: 500}
			rd, c := mocks.NewMockReader(t), mocks.NewMockCache(t)
			rd.EXPECT().ClassedSeries(mock.Anything).Return(nil, nil).Maybe()
			c.EXPECT().CacheGet(mock.Anything, mock.Anything).Return(nil, nil).Maybe()
			c.EXPECT().CacheGen().Return(0)
			c.EXPECT().CachePut(mock.Anything, mock.Anything, mock.Anything).Return(nil).Maybe()
			rd.EXPECT().SeriesID(mock.Anything, mock.Anything).Return(1, nil)
			rd.EXPECT().Carry(mock.Anything, mock.Anything).Return(nil, nil)
			rd.EXPECT().FirstSlot(mock.Anything).Return(Slot(now)-3000, true, nil)
			rd.EXPECT().SumEnergyMany(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil, nil)
			rd.EXPECT().Spans(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
				RunAndReturn(func(_ context.Context, _ []int64, from, to int64) ([]storage.Span, error) {
					if span.Last < from || span.First >= to {
						return nil, nil
					}
					return []storage.Span{span}, nil
				})
			svc, err := New(buildSite(t, false, false), rd, c, clocktest.New(now), loc)
			require.NoError(t, err)
			res, err := svc.Energy(context.Background(), []string{"pv/energy_out"}, LevelTotal, now, now)
			require.NoError(t, err)
			require.NotNil(t, res[0].Values[0].Value.Value)
			assert.InDelta(t, 500, *res[0].Values[0].Value.Value, 1e-9)
		})
	}
}
