package service_test

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/derive"
	"github.com/dombyte/pvmon/internal/service"
	"github.com/dombyte/pvmon/internal/service/mocks"
)

func TestQuality(t *testing.T) {
	t.Parallel()
	_, err := service.NewQuality(nil)
	require.Error(t, err)
	d := mocks.NewMockQualityDeriver(t)
	s, err := service.NewQuality(d)
	require.NoError(t, err)

	day := time.Date(2026, 11, 19, 0, 0, 0, 0, time.UTC)
	d.EXPECT().Quality(mock.Anything, day, day).Return(derive.Quality{
		Slots: 4, Series: []derive.SeriesQuality{
			{Name: "grid/energy_in", Measured: 2, Estimated: 1, Missing: 1},
		},
	}, nil).Once()
	m, err := s.Range(t.Context(), day, day)
	require.NoError(t, err)
	assert.Equal(t, service.QualityModel{
		Slots: 4, Series: []service.QualitySeries{
			{Meter: "grid", Channel: "energy_in", Measured: 2, Estimated: 1, Missing: 1},
		},
	}, m)

	boom := errors.New("boom")
	d.EXPECT().Quality(mock.Anything, day, day).Return(derive.Quality{}, boom)
	_, err = s.Range(t.Context(), day, day)
	require.ErrorIs(t, err, boom)
}
