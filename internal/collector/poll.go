package collector

import (
	"context"
	"time"

	"github.com/dombyte/pvmon/internal/health"
	"github.com/dombyte/pvmon/internal/livecache"
	"github.com/dombyte/pvmon/internal/profile"
)

// pollBudgetMargin keeps a poll inside its interval (spec 4.3: interval − 100 ms).
const pollBudgetMargin = 100 * time.Millisecond

// poll fetches and books one device poll; it returns the error of a failed fetch.
func (c *Collector) poll(ctx context.Context, r *deviceRun) (pollResult, error) {
	budget := max(r.dev.Interval-pollBudgetMargin, pollBudgetMargin)
	pctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	start := c.d.Clock.Now()
	sample, err := r.src.Fetch(pctx)
	var raw profile.Raw
	if err == nil {
		raw, err = sample.Raw()
	}
	// The poll time runs from the first request to the decoded sample (no booking).
	c.d.Reporter.DevicePoll(r.dev.ID, health.Poll{
		At: start, Took: c.d.Clock.Now().Sub(start), OK: err == nil,
	})
	if err != nil {
		r.failed = true
		return pollResult{}, err
	}
	r.answered = sample.At
	if c.holding(r) {
		c.publishLive(r, decodeAll(r.dev.Profile.Profile, r.plan.needs, raw), sample.At)
		r.failed = false
		return pollResult{statusEvents: r.statusChanges(raw, sample.At)}, nil
	}
	return c.process(r, raw, sample.At), nil
}

// holding reports whether the energy readings of r are only shown, not booked. Right after
// a start the server clock can still be wrong (no battery clock, time not yet set). The
// counters keep the energy: the first booking is as after a longer stop. A device with
// energy from power (netting, integration, no counter) is booked at once, or that energy
// would be lost.
func (c *Collector) holding(r *deviceRun) bool {
	p := r.plan
	return len(p.counters) > 0 && len(p.integrates) == 0 && p.netting == nil &&
		c.d.Clock.Uptime() < c.s.BookAfter
}

// process books one successful poll.
func (c *Collector) process(r *deviceRun, raw profile.Raw, at time.Time) pollResult {
	res := pollResult{}
	vals := decodeAll(r.dev.Profile.Profile, r.plan.needs, raw)
	up := c.d.Clock.Uptime()
	r.catchUp(at, up)
	gap := r.isGap(at)
	r.hear(up)
	r.noteOutage(at)
	// from and gapFrom are what each counter had before this poll moves any base.
	from, gapFrom := map[ref]time.Time{}, map[ref]time.Time{}
	for _, cn := range r.counters {
		_, baseAt := cn.base()
		// Without a base (first poll ever) nothing is known about the day so far.
		if cn.resets != nil && !baseAt.IsZero() {
			baseAt = maxTime(baseAt, cn.resets.PeriodStart(at))
		}
		from[cn.ref], gapFrom[cn.ref] = baseAt, cn.gapFrom
	}
	r.watchStale(vals, at)
	c.logDrift(r, at)
	r.addPower(vals, at)
	b := &booking{
		acc: c.acc, at: at, gap: gap, vals: vals, from: from, res: &res,
		gapFrom: gapFrom,
	}
	b.deltas = r.deltas(vals, at, gap)
	r.pinResets(at)
	for x, d := range b.deltas {
		if !d.From.IsZero() {
			b.from[x] = d.From // a confirmed reset happened after the poll before the drop
		}
	}
	r.bookCounters(b)
	r.bookIntegrations(b)
	r.bookNetting(b)
	r.bookGauges(b)
	c.publishLive(r, vals, at)
	res.statusEvents = r.statusChanges(raw, at)
	r.lastOK, r.failed = at, false
	return res
}

func (c *Collector) publishLive(r *deviceRun, vals decoded, at time.Time) {
	for _, lp := range r.plan.live {
		blk := r.dev.Profile.Blocks[lp.block]
		for ch, v := range vals[lp.block] {
			if v.Valid {
				c.cache.Set(lp.meter+"/"+ch, livecache.Value{
					Num: v.Num, Text: v.Text,
					Unit: profile.NormalUnit(blk.Channels[ch].Unit), At: at,
				}, r.dev.Interval)
			}
		}
	}
}
