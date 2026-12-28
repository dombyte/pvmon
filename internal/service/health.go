// Package service holds the read services behind the HTTP handlers.
package service

import (
	"net/http"
	"time"

	"github.com/dombyte/pvmon/internal/health"
	"github.com/dombyte/pvmon/internal/util"
)

// SnapshotSource is the supervisor's health snapshot.
type SnapshotSource interface {
	Snapshot() health.Snapshot
}

// HealthSettings configures the /health semantics (spec 8.2).
type HealthSettings struct {
	Sweep        time.Duration
	OfflineAfter time.Duration   // status.offline_after
	Critical     map[string]bool // devices that provide a critical meter
}

// Health statuses.
const (
	StatusOK       = "ok"
	StatusDegraded = "degraded"
	StatusFailed   = "failed"
)

// staleSweeps: a snapshot older than this many sweeps is a failure.
const staleSweeps = 3

// HealthReport is the body of GET /health.
type HealthReport struct {
	Status     string                   `json:"status"`
	Components []health.ComponentStatus `json:"components"`
	Devices    map[string]string        `json:"devices"`
}

// Health evaluates the supervisor snapshot; it never blocks on a component.
type Health struct {
	src   SnapshotSource
	clock util.Clock
	s     HealthSettings
}

// NewHealth builds the service.
func NewHealth(src SnapshotSource, clock util.Clock, s HealthSettings) (*Health, error) {
	if err := util.RequireAll("health service", util.D("source", src),
		util.D("clock", clock)); err != nil {
		return nil, err
	}
	return &Health{src: src, clock: clock, s: s}, nil
}

// Report returns the health report and its HTTP status code.
func (h *Health) Report() (HealthReport, int) {
	snap := h.src.Snapshot()
	now := h.clock.Now()
	rep := HealthReport{Status: StatusOK, Components: snap.Components, Devices: snap.Devices}
	degraded := len(snap.OfflineSince) > 0
	for _, c := range snap.Components {
		degraded = degraded || c.State != health.Healthy.String()
	}
	if degraded {
		rep.Status = StatusDegraded
	}
	if snap.Fatal || h.criticalDown(snap.OfflineSince, now) ||
		now.Sub(snap.At) > staleSweeps*h.s.Sweep {
		rep.Status = StatusFailed
		return rep, http.StatusServiceUnavailable
	}
	return rep, http.StatusOK
}

func (h *Health) criticalDown(offline map[string]time.Time, now time.Time) bool {
	for id, since := range offline {
		if h.s.Critical[id] && now.Sub(since) > h.s.OfflineAfter {
			return true
		}
	}
	return false
}
