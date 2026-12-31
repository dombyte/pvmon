// Package util holds small dependency-free helpers shared by all packages: the injected
// Clock, dependency checks, the Slot container and numeric helpers.
package util

import (
	"context"
	"time"
)

// Midnight returns the start of the local day of t in loc.
func Midnight(t time.Time, loc *time.Location) time.Time {
	y, m, d := t.In(loc).Date()
	return Day(y, m, d, loc)
}

// Day returns the first instant of a local date; the fields may overflow (day 32). Where
// a DST change skips 00:00 (Azores, Santiago), time.Date answers 23:00 of the day before:
// the day then begins at the change.
func Day(year int, month time.Month, day int, loc *time.Location) time.Time {
	want := time.Date(year, month, day, 12, 0, 0, 0, loc).Day()
	t := time.Date(year, month, day, 0, 0, 0, 0, loc)
	if t.Day() != want {
		_, t = t.ZoneBounds()
	}
	return t
}

// ParseDay reads a YYYY-MM-DD date as the first instant of that day in loc.
func ParseDay(s string, loc *time.Location) (time.Time, error) {
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return time.Time{}, err //nolint:wrapcheck // the caller names the value
	}
	return Day(d.Year(), d.Month(), d.Day(), loc), nil
}

// Clock is the only source of time in the pipeline. Production code gets the real clock,
// tests a clocktest.Clock that they advance by hand.
type Clock interface {
	Now() time.Time
	// Uptime is the time the process has run, more than 0. A step of the wall clock does
	// not change it.
	Uptime() time.Duration
	// Machine tells what the machine knows about its time.
	Machine() Machine
	NewTimer(d time.Duration) Timer
	NewTicker(d time.Duration) Ticker
}

// Machine is the time knowledge of the machine.
type Machine struct {
	Boot string        // changes with every boot; "" when unknown
	Up   time.Duration // time since the boot, suspend included; not changed by clock steps
	// Synced reports that the kernel says its clock is synchronised.
	Synced bool
}

// Timer mirrors time.Timer behind an interface.
type Timer interface {
	C() <-chan time.Time
	Stop() bool
	Reset(d time.Duration) bool
}

// Ticker mirrors time.Ticker behind an interface.
type Ticker interface {
	C() <-chan time.Time
	Stop()
	Reset(d time.Duration)
}

type realClock struct {
	start time.Time
	boot  string // read once: it does not change while pvmon runs
}

// NewRealClock returns the Clock backed by the system time.
func NewRealClock() Clock { return realClock{start: time.Now(), boot: readBootID()} }

func (realClock) Now() time.Time { return time.Now() }

func (r realClock) Uptime() time.Duration { return time.Since(r.start) }

func (r realClock) Machine() Machine { return r.complete(readMachine()) }

// complete adds what the kernel did not tell.
func (r realClock) complete(m Machine) Machine {
	m.Boot = r.boot
	if m.Up == 0 {
		m.Up = r.Uptime()
	}
	return m
}

func (realClock) NewTimer(d time.Duration) Timer { return realTimer{time.NewTimer(d)} }

func (realClock) NewTicker(d time.Duration) Ticker { return realTicker{time.NewTicker(d)} }

type realTimer struct{ t *time.Timer }

func (r realTimer) C() <-chan time.Time        { return r.t.C }
func (r realTimer) Stop() bool                 { return r.t.Stop() }
func (r realTimer) Reset(d time.Duration) bool { return r.t.Reset(d) }

type realTicker struct{ t *time.Ticker }

func (r realTicker) C() <-chan time.Time   { return r.t.C }
func (r realTicker) Stop()                 { r.t.Stop() }
func (r realTicker) Reset(d time.Duration) { r.t.Reset(d) }

// Sleep waits for d on clock c or returns ctx's error when ctx ends first.
func Sleep(ctx context.Context, c Clock, d time.Duration) error {
	t := c.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C():
		return nil
	}
}
