package handler_test

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/http/handler"
	"github.com/dombyte/pvmon/internal/http/handler/mocks"
	"github.com/dombyte/pvmon/internal/service"
	"github.com/dombyte/pvmon/internal/util/clocktest"
)

func TestQuality(t *testing.T) {
	t.Parallel()
	_, err := handler.NewQuality(nil, nil, nil, zerolog.Nop())
	require.Error(t, err)
	svc := mocks.NewMockQualityService(t)
	clk := clocktest.New(time.Date(2026, 11, 19, 23, 30, 0, 0, time.UTC)) // the 20th in Berlin
	h, err := handler.NewQuality(svc, clk, berlin, zerolog.Nop())
	require.NoError(t, err)

	day := time.Date(2026, 11, 18, 0, 0, 0, 0, berlin)
	svc.EXPECT().Range(mock.Anything, day, day).
		Return(service.QualityModel{Slots: 96, Series: []service.QualitySeries{}}, nil).Once()
	rec := get(h, "/api/v1/quality?from=2026-11-18&to=2026-11-18")
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"slots":96,"series":[]}`, rec.Body.String())

	today := time.Date(2026, 11, 20, 0, 30, 0, 0, berlin)
	svc.EXPECT().Range(mock.Anything, mock.MatchedBy(today.Equal), mock.MatchedBy(today.Equal)).
		Return(service.QualityModel{}, nil).Once()
	assert.Equal(t, http.StatusOK, get(h, "/api/v1/quality").Code)

	rec = get(h, "/api/v1/quality?from=x&to=y")
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), `"from"`)
	assert.Contains(t, rec.Body.String(), `"to"`)

	for want, e := range map[string]error{
		"invalid_range":  service.ErrInvalidRange,
		"range_too_long": service.ErrRangeTooLong,
		"internal":       errors.New("boom"),
	} {
		svc.EXPECT().Range(mock.Anything, mock.Anything, mock.Anything).
			Return(service.QualityModel{}, e).Once()
		assert.Contains(t, get(h, "/api/v1/quality").Body.String(), want)
	}
}
