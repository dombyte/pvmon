package collector

import "time"

// catchUp moves every instant that was taken with a clock that was behind up to the true
// time of the previous poll, which the uptime tells. The correction of the clock is no time
// in which energy flowed or was missed (spec 5.2). The uptime stops during a suspend, which
// therefore looks the same: the counters keep its energy, and it is booked at this poll.
//
// shortcut: the times are only those of this run; a restart between the boot with a wrong
// clock and its correction still books over the recorded history.
func (r *deviceRun) catchUp(at time.Time, up time.Duration) {
	if r.heard == 0 {
		return
	}
	floor := at.Add(r.heard - up)
	if floor.Sub(r.lastOK) <= r.limit() {
		return
	}
	raise(floor, &r.lastOK, &r.netAt)
	r.netInt.Reset() // this poll nets from the counters, which have all the energy
	for _, i := range r.integ {
		i.raise(floor)
	}
	for _, c := range r.counters {
		c.raise(floor)
	}
	for _, gr := range r.groups {
		gr.g.raise(floor)
	}
}

// raise moves each set instant that is before floor up to it.
func raise(floor time.Time, instants ...*time.Time) {
	for _, t := range instants {
		if !t.IsZero() && t.Before(floor) {
			*t = floor
		}
	}
}

// raised returns a copy of x read no earlier than floor: a dry run of a tracker shares the
// readings, so one is replaced and never changed.
func raised(floor time.Time, x *reading) *reading {
	if x == nil {
		return nil
	}
	y := *x
	raise(floor, &y.at)
	return &y
}

func (i *Integrator) raise(floor time.Time) { i.prev = raised(floor, i.prev) }

func (g *guard) raise(floor time.Time) {
	g.base, g.held = raised(floor, g.base), raised(floor, g.held)
	g.recheck = raised(floor, g.recheck)
	raise(floor, &g.seen)
	g.restored = true // the time since the base is unknown, as after a restart
}

func (c *counter) raise(floor time.Time) {
	raise(floor, &c.gapFrom, &c.booked, &c.read)
	c.still = stillCounter{}
	if c.shape != nil {
		c.shape = NewShape(c.sign) // its slots are those of the wrong clock
	}
	if c.life != nil {
		c.life.raise(floor)
		c.life.drop = raised(floor, c.life.drop)
		return
	}
	c.daily.raise(floor)
	raise(floor, &c.daily.last.at, &c.daily.low.at)
}

func (g *Group) raise(floor time.Time) {
	raise(floor, &g.last, &g.start)
	if p := g.pending; p != nil {
		raise(floor, &p.at, &p.prev)
	}
}
