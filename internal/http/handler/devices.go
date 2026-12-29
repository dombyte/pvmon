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

// defaultStatusDays is the status range when start is omitted.
const defaultStatusDays = 90

// DevicesService is what the device handlers need.
type DevicesService interface {
	List() []service.DeviceInfo
	Get(id string) (service.DeviceDetail, error)
	Status(ctx context.Context, id string, from, to time.Time,
	) ([]service.StatusEventModel, bool, error)
	StatusDays(ctx context.Context, id string, from, to time.Time,
	) ([]service.RegisterStatus, error)
	Overview(ctx context.Context, from, to time.Time) ([]service.DeviceStatus, error)
}

// Devices serves GET /api/v1/devices, /api/v1/devices/{id} and its /status.
type Devices struct {
	svc   DevicesService
	clock util.Clock
	loc   *time.Location
	log   zerolog.Logger
}

// NewDevices builds the handlers.
func NewDevices(svc DevicesService, clock util.Clock, loc *time.Location, log zerolog.Logger,
) (*Devices, error) {
	if err := util.RequireAll("handler", util.D("service", svc), util.D("clock", clock),
		util.D("location", loc)); err != nil {
		return nil, err
	}
	return &Devices{svc: svc, clock: clock, loc: loc, log: log}, nil
}

// List writes every device.
func (h *Devices) List(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"devices": h.svc.List()}, h.log)
}

// Get writes one device.
func (h *Devices) Get(w http.ResponseWriter, r *http.Request) {
	d, err := h.svc.Get(r.PathValue("id"))
	if err != nil {
		h.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, d, h.log)
}

// Status writes the status changes of a device; start/end are RFC 3339 times or local
// dates (end inclusive), by default the last 90 days up to now.
func (h *Devices) Status(w http.ResponseWriter, r *http.Request) {
	from, to, ok := h.queryRange(w, r)
	if !ok {
		return
	}
	ev, truncated, err := h.svc.Status(r.Context(), r.PathValue("id"), from, to)
	if err != nil {
		h.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": ev, "truncated": truncated}, h.log)
}

// StatusDays writes the day bars of every register of a device; start/end as for Status.
func (h *Devices) StatusDays(w http.ResponseWriter, r *http.Request) {
	from, to, ok := h.queryRange(w, r)
	if !ok {
		return
	}
	regs, err := h.svc.StatusDays(r.Context(), r.PathValue("id"), from, to)
	if err != nil {
		h.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"registers": regs}, h.log)
}

// Overview writes the generic level per day of every device (GET /api/v1/status);
// start/end as for Status.
func (h *Devices) Overview(w http.ResponseWriter, r *http.Request) {
	from, to, ok := h.queryRange(w, r)
	if !ok {
		return
	}
	devs, err := h.svc.Overview(r.Context(), from, to)
	if err != nil {
		h.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"devices": devs}, h.log)
}

// queryRange reads start and end, or answers 400.
func (h *Devices) queryRange(w http.ResponseWriter, r *http.Request) (from, to time.Time, ok bool) {
	from, to, details := h.statusRange(r.URL.Query().Get("start"), r.URL.Query().Get("end"))
	if len(details) > 0 {
		fail(w, apiError{
			http.StatusBadRequest, "invalid_param", "invalid query parameters", details,
		}, h.log)
		return from, to, false
	}
	return from, to, true
}

func (h *Devices) statusRange(startS, endS string) (from, to time.Time, d []errorDetail) {
	return timeRange(h.clock.Now().In(h.loc), defaultStatusDays,
		queryParam{"start", startS}, queryParam{"end", endS})
}

type queryParam struct{ name, value string }

// timeRange reads the bounds of a range in the location of now: end is now by default,
// start the given number of days before end.
func timeRange(now time.Time, days int, start, end queryParam,
) (from, to time.Time, d []errorDetail) {
	read := func(p queryParam, isEnd bool, def time.Time) time.Time {
		if p.value == "" {
			return def
		}
		t, err := instant(p.value, isEnd, now.Location())
		if err != nil {
			d = append(d, errorDetail{p.name, err.Error()})
		}
		return t
	}
	to = read(end, true, now)
	from = read(start, false, to.AddDate(0, 0, -days))
	return from, to, d
}

// instant reads an RFC 3339 time or a local date (its midnight; the next one for an end).
func instant(s string, end bool, loc *time.Location) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	t, err := util.ParseDay(s, loc)
	if err != nil {
		return time.Time{}, errors.New("want YYYY-MM-DD or RFC 3339")
	}
	if end {
		t = util.Day(t.Year(), t.Month(), t.Day()+1, loc)
	}
	return t, nil
}

func (h *Devices) writeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, service.ErrNotFound):
		fail(w, apiError{http.StatusNotFound, "not_found", "unknown device", nil}, h.log)
	case errors.Is(err, service.ErrInvalidRange):
		fail(w, apiError{
			http.StatusBadRequest, "invalid_range",
			"end must not be before start; at most 366 days",
			nil,
		}, h.log)
	default:
		logError(h.log, err).Err(err).Msg("devices")
		fail(w, apiError{
			http.StatusInternalServerError, "internal",
			"the device data is not available", nil,
		}, h.log)
	}
}
