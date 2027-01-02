package derive

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/derive/mocks"
	"github.com/dombyte/pvmon/internal/storage"
	"github.com/dombyte/pvmon/internal/util/clocktest"
)

func qualityService(t *testing.T, now time.Time) (*Service, *mocks.MockReader) {
	t.Helper()
	rd, c := mocks.NewMockReader(t), mocks.NewMockCache(t)
	rd.EXPECT().ClassedSeries(mock.Anything).Return(nil, nil).Maybe()
	c.EXPECT().CacheGen().Return(0).Maybe()
	s, err := New(buildSite(t, false, false), rd, c, clocktest.New(now), berlin(t))
	require.NoError(t, err)
	return s, rd
}

func TestQuality(t *testing.T) {
	t.Parallel()
	loc := berlin(t)
	today := time.Date(2026, 11, 19, 0, 0, 0, 0, loc)
	s, rd := qualityService(t, today.Add(2*time.Hour))
	// Data starts one hour into the day: four closed slots are expected.
	rd.EXPECT().FirstSlot(mock.Anything).Return(Slot(today)+4, true, nil)
	rd.EXPECT().SeriesID(mock.Anything, storage.SeriesKey{Meter: "grid", Channel: "energy_in"}).
		Return(1, nil)
	rd.EXPECT().SeriesID(mock.Anything, mock.Anything).Return(0, storage.ErrNotFound)
	rd.EXPECT().CountSlots(mock.Anything, mock.Anything, Slot(today)+4, Slot(today)+8).
		Return(map[int64]storage.SlotCount{1: {Measured: 2, Estimated: 1}}, nil)

	q, err := s.Quality(t.Context(), today, today)
	require.NoError(t, err)
	assert.Equal(t, 4, q.Slots)
	byName := map[string]SeriesQuality{}
	for _, v := range q.Series {
		byName[v.Name] = v
		assert.NotContains(t, v.Name, "site/", "only stored series")
	}
	assert.Equal(t, SeriesQuality{
		Name: "grid/energy_in", Measured: 2, Estimated: 1, Missing: 1,
	}, byName["grid/energy_in"])
	assert.Equal(t, SeriesQuality{Name: "pv/energy_out", Missing: 4}, byName["pv/energy_out"])
}

func TestQualityRangeAndErrors(t *testing.T) {
	t.Parallel()
	loc := berlin(t)
	day := time.Date(2026, 11, 19, 0, 0, 0, 0, loc)
	boom := errors.New("boom")
	s, rd := qualityService(t, day)
	_, err := s.Quality(t.Context(), day, day.AddDate(0, 0, -1))
	require.ErrorIs(t, err, ErrInvalidRange)
	_, err = s.Quality(t.Context(), day.AddDate(-20, 0, 0), day)
	require.ErrorIs(t, err, ErrRangeTooLong)

	rd.EXPECT().FirstSlot(mock.Anything).Return(0, false, boom).Once()
	_, err = s.Quality(t.Context(), day, day)
	require.ErrorIs(t, err, boom)

	rd.EXPECT().FirstSlot(mock.Anything).Return(0, true, nil)
	rd.EXPECT().SeriesID(mock.Anything, mock.Anything).Return(0, boom).Once()
	_, err = s.Quality(t.Context(), day, day)
	require.ErrorIs(t, err, boom)

	rd.EXPECT().SeriesID(mock.Anything, mock.Anything).Return(1, nil)
	rd.EXPECT().CountSlots(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(nil, boom)
	_, err = s.Quality(t.Context(), day, day)
	require.ErrorIs(t, err, boom)
}

// A range in the future expects nothing.
func TestQualityFuture(t *testing.T) {
	t.Parallel()
	day := time.Date(2026, 11, 19, 12, 0, 0, 0, berlin(t))
	s, rd := qualityService(t, day)
	rd.EXPECT().FirstSlot(mock.Anything).Return(0, true, nil)
	rd.EXPECT().SeriesID(mock.Anything, mock.Anything).Return(1, nil)
	rd.EXPECT().CountSlots(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(nil, nil)
	q, err := s.Quality(t.Context(), day.AddDate(0, 0, 2), day.AddDate(0, 0, 3))
	require.NoError(t, err)
	assert.Zero(t, q.Slots)
}
