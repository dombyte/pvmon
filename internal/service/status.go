package service

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/dombyte/pvmon/internal/profile"
	"github.com/dombyte/pvmon/internal/site"
	"github.com/dombyte/pvmon/internal/storage"
)

// Levels of the generic device status (spec 12): the profile levels plus the connection.
const (
	LevelOffline = "offline" // the device does not answer
	LevelNone    = "none"    // pvmon did not run: no data
)

// LevelChange is a change of the generic level of a device.
type LevelChange struct {
	At    time.Time `json:"at"`
	Level string    `json:"level"`
}

// DeviceStatus is one device of GET /api/v1/status: its generic level per day and the
// newest change of that level (nil when nothing is stored).
type DeviceStatus struct {
	ID   string       `json:"id"`
	Last *LevelChange `json:"last"`
	Days []StatusDay  `json:"days"`
}

// RegisterStatus is one register of GET /api/v1/devices/{id}/status/days.
type RegisterStatus struct {
	Register string            `json:"register"`
	Last     *StatusEventModel `json:"last"`
	Days     []StatusDay       `json:"days"`
}

func statusRegisters(p *profile.Profile) []StatusRegister {
	out := make([]StatusRegister, 0, len(p.Status))
	for _, name := range slices.Sorted(maps.Keys(p.Status)) {
		out = append(out, StatusRegister{Name: name, Label: p.Status[name].Label})
	}
	return out
}

// describe returns the level and texts of a stored change.
func describe(p *profile.Profile, e storage.StatusEvent) (string, []profile.Text) {
	if e.Register == storage.ConnectionRegister {
		return connectionLevel(e.Code), nil
	}
	sv := p.DescribeStatus(e.Register, uint64(e.Code))
	if !sv.Valid {
		return profile.LevelNotice, nil // a register the profile no longer has
	}
	return sv.Level, sv.Texts
}

func connectionLevel(code int64) string {
	switch code {
	case storage.ConnectionOnline:
		return profile.LevelOK
	case storage.ConnectionOffline:
		return LevelOffline
	case storage.ConnectionStale:
		return profile.LevelFault
	default:
		return LevelNone
	}
}

// Overview returns the generic level per day of every device for the local days from
// from up to to, sorted by ID.
func (s *Devices) Overview(ctx context.Context, from, to time.Time) ([]DeviceStatus, error) {
	bounds, err := s.dayBounds(from, to)
	if err != nil {
		return nil, err
	}
	out := make([]DeviceStatus, 0, len(s.site.Devices))
	for _, id := range slices.Sorted(maps.Keys(s.site.Devices)) {
		d, err := s.deviceStatus(ctx, s.site.Devices[id], bounds)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, nil
}

// deviceStatus replays the changes and keeps every change of the generic level: the
// connection when it is not online, else the worst register level.
func (s *Devices) deviceStatus(ctx context.Context, d *site.Device, bounds []time.Time,
) (DeviceStatus, error) {
	out := DeviceStatus{ID: d.ID}
	bars := newDayBars(bounds, s.clock.Now())
	levels := map[string]string{}
	var at int64
	decide := func() {
		level := deviceLevel(levels)
		if len(levels) == 0 || out.Last != nil && out.Last.Level == level {
			return
		}
		out.Last = &LevelChange{At: time.UnixMilli(at).In(s.loc), Level: level}
		bars.add(at, level, nil)
	}
	err := s.each(ctx, d, bounds, func(e storage.StatusEvent) {
		if e.At != at {
			decide() // one poll: decide after all its changes
		}
		at = e.At
		levels[e.Register], _ = describe(d.Profile.Profile, e)
	})
	decide()
	out.Days = bars.finish()
	return out, err
}

// StatusDays returns, per register of a device, its level and messages per local day.
func (s *Devices) StatusDays(ctx context.Context, id string, from, to time.Time,
) ([]RegisterStatus, error) {
	d, ok := s.site.Devices[id]
	if !ok {
		return nil, ErrNotFound
	}
	bounds, err := s.dayBounds(from, to)
	if err != nil {
		return nil, err
	}
	names := append([]string{storage.ConnectionRegister},
		slices.Sorted(maps.Keys(d.Profile.Status))...)
	bars := map[string]*dayBars{}
	last := map[string]*StatusEventModel{}
	for _, name := range names {
		bars[name] = newDayBars(bounds, s.clock.Now())
	}
	err = s.each(ctx, d, bounds, func(e storage.StatusEvent) {
		m := s.model(d.Profile.Profile, e)
		last[e.Register] = &m
		bars[e.Register].add(e.At, m.Level, m.Texts)
	})
	if err != nil {
		return nil, err
	}
	out := make([]RegisterStatus, len(names))
	for i, name := range names {
		out[i] = RegisterStatus{Register: name, Last: last[name], Days: bars[name].finish()}
	}
	return out, nil
}

// each reads the changes of the days, whole days also when the range ends within one, of
// the registers the profile still has: nothing would ever clear
// the level of another one.
func (s *Devices) each(ctx context.Context, d *site.Device, bounds []time.Time,
	f func(storage.StatusEvent),
) error {
	err := s.status.EachStatus(ctx, d.ID, bounds[0].UnixMilli(), bounds[len(bounds)-1].UnixMilli(),
		func(e storage.StatusEvent) {
			if _, ok := d.Profile.Status[e.Register]; ok ||
				e.Register == storage.ConnectionRegister {
				f(e)
			}
		})
	if err != nil {
		return fmt.Errorf("service: status: %w", err)
	}
	return nil
}

// deviceLevel is the generic level from the current level of every register.
func deviceLevel(levels map[string]string) string {
	conn := levels[storage.ConnectionRegister]
	if conn == LevelOffline || conn == LevelNone {
		return conn
	}
	worst := profile.LevelOK
	for _, l := range levels {
		if levelRank(l) > levelRank(worst) {
			worst = l
		}
	}
	return worst
}

func levelRank(l string) int {
	return slices.Index([]string{profile.LevelOK, profile.LevelNotice, profile.LevelFault}, l)
}
