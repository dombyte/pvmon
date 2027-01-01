package collector

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/dombyte/pvmon/internal/profile"
	"github.com/dombyte/pvmon/internal/storage"
	"github.com/dombyte/pvmon/internal/util"
)

// maxWait is the longest a reading waits for a confirmed clock.
const maxWait = 2 * time.Hour

// While the server clock may be wrong (no battery clock, time not yet set), the readings
// are stored as they are and booked later with their true times, which the time since the
// boot tells (spec 5.2).

// polled is one successful poll: the raw data, its decoded values and its time.
type polled struct {
	raw  profile.Raw
	vals decoded
	at   time.Time
}

// confirmed books the reading of this poll, after those that waited, or lets it wait.
func (c *Collector) confirmed(ctx context.Context, r *deviceRun, p polled, m util.Machine,
) pollResult {
	res, wait := c.release(ctx, r, p.at, m)
	if wait {
		c.park(ctx, r, p, m)
		r.failed = false
		return res
	}
	r.unstored = false
	res.add(c.process(r, p, m.Up))
	return res
}

// release books the waiting readings when the clock at at is trusted; wait: it is not, or
// they cannot be read.
func (c *Collector) release(ctx context.Context, r *deviceRun, at time.Time, m util.Machine,
) (res pollResult, wait bool) {
	wait, keepAll := c.waits(r, at, m)
	if !wait && r.waiting != nil {
		var err error
		if res, err = c.replay(ctx, r, at, m, keepAll); err != nil {
			c.d.Log.Warn().Str("device", r.dev.ID).Err(err).Msg("read waiting readings")
			wait = true // booking a new one first would lose them
		}
	}
	return res, wait
}

// waits reports whether the clock is still in doubt. keepAll: the waiting readings are
// booked even when their time is not after the last booked one.
func (c *Collector) waits(r *deviceRun, at time.Time, m util.Machine) (wait, keepAll bool) {
	doubt := !m.Synced && (at.Before(r.lastOK) || c.d.Clock.Uptime() < c.s.BookAfter)
	if r.waiting == nil {
		return doubt, false
	}
	return stillWaits(r, at, m, doubt)
}

// stillWaits decides for a device whose readings already wait.
func stillWaits(r *deviceRun, at time.Time, m util.Machine, doubt bool) (wait, keepAll bool) {
	first := time.UnixMilli(r.waiting.At)
	waited := m.Up - time.Duration(r.waiting.Up)*time.Millisecond
	switch {
	case m.Synced || waited >= maxWait:
		return false, true
	case at.Sub(first)-waited > GapAfter && at.Add(-waited).After(r.lastOK):
		return false, false // the clock was set forward, past everything stored
	}
	return doubt, false
}

// park stores a reading that waits. A reading that cannot be stored is lost; the counters
// keep its energy.
func (c *Collector) park(ctx context.Context, r *deviceRun, now polled, m util.Machine) {
	ctx, cancel := context.WithTimeout(ctx, flushTimeout)
	defer cancel()
	p := storage.PendingPoll{
		Device: r.dev.ID, Boot: m.Boot, Up: m.Up.Milliseconds(), At: now.at.UnixMilli(),
		Source: r.plan.reads,
	}
	var err error
	if p.Raw, err = json.Marshal(now.raw); err == nil {
		err = c.d.Store.AddPending(ctx, p)
	}
	r.unstored = err != nil
	if r.unstored {
		c.d.Log.Warn().Str("device", r.dev.ID).Err(err).Msg("store waiting reading")
		return
	}
	if r.waiting == nil {
		r.waiting = &p
		c.d.Log.Warn().Str("device", r.dev.ID).
			Msg("clock not confirmed: readings are booked later")
	}
}

// replay books the waiting readings with the times that the clock at at gives them.
func (c *Collector) replay(ctx context.Context, r *deviceRun, at time.Time, m util.Machine,
	keepAll bool,
) (pollResult, error) {
	polls, err := c.d.Store.Pending(ctx, r.dev.ID)
	if err != nil {
		return pollResult{}, fmt.Errorf("collector: %w", err)
	}
	res := c.bookAll(r, polls, at, m, keepAll)
	c.acc.Replayed(r.dev.ID, r.replayed)
	r.waiting, c.nextFlush = nil, c.d.Clock.Now() // store them before anything else waits
	return res, nil
}

// bookAll books the waiting readings that can still be used, oldest first.
func (c *Collector) bookAll(r *deviceRun, polls []storage.PendingPoll, at time.Time,
	m util.Machine, keepAll bool,
) pollResult {
	res, booked := pollResult{}, r.lastOK
	// Energy from power has no counter to keep it: book all of it, at worst in a slot
	// that has energy already.
	keepAll = keepAll || len(r.plan.integrates) > 0 || r.plan.netting != nil
	for _, p := range polls {
		up := time.Duration(p.Up) * time.Millisecond
		then := at.Add(up - m.Up)
		if r.usable(p, m) && (keepAll || then.After(booked)) {
			res.add(c.bookStored(r, p.Raw, then, up))
		}
		r.replayed = max(r.replayed, p.ID)
	}
	return res
}

// usable reports whether a waiting reading is not booked yet, can be timed and was read
// with the present settings.
func (r *deviceRun) usable(p storage.PendingPoll, m util.Machine) bool {
	return p.ID > r.replayed && p.Boot == m.Boot && p.Source == r.plan.reads
}

func (c *Collector) bookStored(r *deviceRun, stored []byte, at time.Time, up time.Duration,
) pollResult {
	var raw profile.Raw
	if err := json.Unmarshal(stored, &raw); err != nil {
		c.d.Log.Warn().Str("device", r.dev.ID).Err(err).Msg("waiting reading is damaged")
		return pollResult{}
	}
	vals := decodeAll(r.dev.Profile.Profile, r.plan.needs, raw)
	return c.process(r, polled{raw, vals, at}, up)
}

func (p *pollResult) add(next pollResult) {
	p.statusEvents = append(p.statusEvents, next.statusEvents...)
	p.logs = append(p.logs, next.logs...)
	p.warns = append(p.warns, next.warns...)
}

// resume takes over the readings that waited when pvmon stopped. Those of an earlier boot
// cannot be timed any more.
func (c *Collector) resume(ctx context.Context, r *deviceRun) error {
	polls, err := c.d.Store.Pending(ctx, r.dev.ID)
	if err != nil {
		return err
	}
	m := c.d.Clock.Machine()
	for _, p := range polls {
		if p.Boot == m.Boot {
			r.waiting = &p
			return nil
		}
		r.replayed = p.ID
	}
	if r.replayed > 0 {
		c.d.Log.Warn().Str("device", r.dev.ID).
			Msg("readings from before a reboot cannot be timed: the counters keep the energy")
		c.acc.Replayed(r.dev.ID, r.replayed)
	}
	return nil
}
