package handler

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/rs/zerolog"

	"github.com/dombyte/pvmon/internal/service"
	"github.com/dombyte/pvmon/internal/util"
)

// QualityService is what the quality handler needs.
type QualityService interface {
	Range(ctx context.Context, from, to time.Time) (service.QualityModel, error)
}

// Quality serves GET /api/v1/quality.
type Quality struct {
	svc   QualityService
	clock util.Clock
	loc   *time.Location
	log   zerolog.Logger
}

// NewQuality builds the handler; loc is the site's location for local dates.
func NewQuality(svc QualityService, clock util.Clock, loc *time.Location, log zerolog.Logger,
) (*Quality, error) {
	if err := util.RequireAll("handler", util.D("service", svc), util.D("clock", clock),
		util.D("location", loc)); err != nil {
		return nil, err
	}
	return &Quality{svc: svc, clock: clock, loc: loc, log: log}, nil
}

// ServeHTTP parses the range (default: today) and writes the slot counts.
func (h *Quality) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var details []errorDetail
	date := func(field string) time.Time {
		if q.Get(field) == "" {
			return h.clock.Now().In(h.loc)
		}
		t, err := parseLocalDate(q.Get(field), h.loc)
		if err != nil {
			details = append(details, errorDetail{field, err.Error()})
		}
		return t
	}
	from, to := date("from"), date("to")
	if len(details) > 0 {
		h.fail(w, http.StatusBadRequest, "invalid_param", "invalid query parameters", details)
		return
	}
	m, err := h.svc.Range(r.Context(), from, to)
	if err != nil {
		h.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, m, h.log)
}

func (h *Quality) writeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, service.ErrInvalidRange):
		h.fail(w, http.StatusBadRequest, "invalid_range", "to must not be before from", nil)
	case errors.Is(err, service.ErrRangeTooLong):
		h.fail(w, http.StatusBadRequest, "range_too_long", "the range is too long", nil)
	default:
		h.log.Error().Err(err).Msg("quality")
		h.fail(w, http.StatusInternalServerError, "internal", "the data quality is not available",
			nil)
	}
}

func (h *Quality) fail(w http.ResponseWriter, status int, code, msg string, d []errorDetail) {
	writeJSON(w, status, errorBody{
		Error: http.StatusText(status), Code: code, Message: msg, Details: d,
	}, h.log)
}
