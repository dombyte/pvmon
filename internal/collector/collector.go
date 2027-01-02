package collector

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog"

	"github.com/dombyte/pvmon/internal/eventbus"
	"github.com/dombyte/pvmon/internal/health"
	"github.com/dombyte/pvmon/internal/livecache"
	"github.com/dombyte/pvmon/internal/site"
	"github.com/dombyte/pvmon/internal/storage"
	"github.com/dombyte/pvmon/internal/transport/modbus"
	"github.com/dombyte/pvmon/internal/util"
)

// FlushInterval is the upsert interval of open buckets (spec 5.1).
const FlushInterval = time.Minute

// flushTimeout bounds one flush: below health.StopTimeout, which the final flush in Stop
// must not use up.
const flushTimeout = 5 * time.Second

// A batch of more than largeBatch buckets (after a long outage) gets longer in the loop:
// on a slow board it would fail every retry. It reports progress, so it stays alive.
const (
	largeBatch        = 10_000
	largeFlushTimeout = 2 * time.Minute
)

// LiveCache receives live values.
type LiveCache interface {
	Set(key string, v livecache.Value, interval time.Duration)
}

// Publisher receives status events.
type Publisher interface {
	Publish(e eventbus.Event)
}

// Transport is the connection lifecycle owned by the collector (Modbus connection; a
// no-op for HTTP devices, whose clients need none).
type Transport interface {
	Start()
	Stop()
}

// Settings selects the connection and its devices.
type Settings struct {
	Site       *site.Site
	Connection string            // connection address key
	Sources    map[string]Source // per device ID
	Location   *time.Location    // site time zone (TZ)
	// BookAfter is the process uptime before which readings wait, unless the kernel says
	// that its clock is synchronised.
	BookAfter time.Duration
}

// Deps are the collector's dependencies.
type Deps struct {
	Store     storage.CollectorStore
	Cache     LiveCache
	Bus       Publisher
	Reporter  health.Reporter
	Transport Transport
	Clock     util.Clock
	Log       zerolog.Logger
}

// Collector polls the devices of one connection (health.Component).
type Collector struct {
	unsaved []storage.StatusEvent // status changes not stored yet; loop-owned
	s       Settings
	d       Deps
	cache   LiveCache
	acc     *Accumulator
	devs    []*deviceRun

	cancel    context.CancelFunc
	startCtx  context.Context
	wg        sync.WaitGroup
	stopOnce  sync.Once
	beat      health.Beat
	state     atomic.Int32
	nextFlush time.Time
	unwritten bool // the last flush failed; loop-owned
}

// New builds a collector; nothing is read or written before Start.
func New(s Settings, d Deps) (*Collector, error) {
	err := util.RequireAll("collector", util.D("site", s.Site), util.D("location", s.Location),
		util.D("store", d.Store), util.D("cache", d.Cache), util.D("bus", d.Bus),
		util.D("reporter", d.Reporter), util.D("transport", d.Transport), util.D("clock", d.Clock))
	if err != nil {
		return nil, err
	}
	conn, ok := s.Site.Connections[s.Connection]
	if !ok {
		return nil, fmt.Errorf("collector: unknown connection %q", s.Connection)
	}
	for _, id := range conn.Devices {
		if s.Sources[id] == nil {
			return nil, fmt.Errorf("collector: no source for device %s", id)
		}
	}
	d.Log = d.Log.With().Str("component", "collector").Str("address", s.Connection).Logger()
	return &Collector{s: s, d: d, cache: d.Cache, acc: NewAccumulator()}, nil
}

// Start restores state and starts the polling loop.
func (c *Collector) Start(ctx context.Context) error {
	c.beat.Set(c.d.Clock.Now())
	if err := c.setup(ctx); err != nil {
		return err
	}
	c.d.Transport.Start()
	c.startCtx = ctx
	loopCtx, cancel := context.WithCancel(ctx)
	c.cancel = cancel
	c.wg.Add(1)
	go c.run(loopCtx)
	return nil
}

// setup ensures series and restores counter states of every device.
func (c *Collector) setup(ctx context.Context) error {
	now := c.d.Clock.Now()
	for _, id := range c.s.Site.Connections[c.s.Connection].Devices {
		dev := c.s.Site.Devices[id]
		pl := buildPlan(c.s.Site, dev)
		ids, err := c.d.Store.EnsureSeries(ctx, Slot(now), pl.defs)
		if err != nil {
			return fmt.Errorf("collector: %s: %w", id, err)
		}
		states, err := c.d.Store.CounterStates(ctx, seriesIDs(ids))
		if err != nil {
			return fmt.Errorf("collector: %s: %w", id, err)
		}
		if err := c.adoptTwins(ctx, pl, ids, states); err != nil {
			return fmt.Errorf("collector: %s: %w", id, err)
		}
		last, err := c.d.Store.LastStatus(ctx, id)
		if err != nil {
			return fmt.Errorf("collector: %s: %w", id, err)
		}
		r := newDeviceRun(runInput{
			dev: dev, plan: pl, src: c.s.Sources[id], ids: ids,
			states: states, loc: c.s.Location, rollover: rollover(dev),
		})
		r.seedStatus(last)
		if err := c.resume(ctx, r); err != nil {
			return fmt.Errorf("collector: %s: %w", id, err)
		}
		r.next, r.state = now, ""
		c.devs = append(c.devs, r)
	}
	c.nextFlush = flushTime(now)
	return nil
}

// adoptTwins replaces the state of a counter by the one of its twin series when that was
// read later: the netting setting changed, and the counter is the same register.
func (c *Collector) adoptTwins(ctx context.Context, pl *devicePlan,
	ids map[storage.SeriesKey]int64, states map[int64]storage.CounterState,
) error {
	for _, cp := range pl.counters {
		if cp.twin == nil {
			continue
		}
		twin, err := c.d.Store.SeriesID(ctx, *cp.twin)
		if errors.Is(err, storage.ErrNotFound) {
			continue // the setting never changed
		}
		if err != nil {
			return err
		}
		other, err := c.d.Store.CounterStates(ctx, []int64{twin})
		if err != nil {
			return err
		}
		own := states[ids[cp.input]]
		if st := other[twin]; max(st.Seen, st.At) > max(own.Seen, own.At) {
			states[ids[cp.input]] = st
		}
	}
	return nil
}

func seriesIDs(m map[storage.SeriesKey]int64) []int64 {
	out := make([]int64, 0, len(m))
	for _, id := range m {
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// rollover parses the device's HH:MM rollover (validated by config) into a duration.
func rollover(d *site.Device) time.Duration {
	t, err := time.Parse("15:04", d.Rollover)
	if err != nil {
		return 0
	}
	return time.Duration(t.Hour())*time.Hour + time.Duration(t.Minute())*time.Minute
}

// flushTime is the next flush: in FlushInterval or at the next slot end. It keeps the
// monotonic reading of now, so a backward clock step does not postpone it.
func flushTime(now time.Time) time.Time {
	return now.Add(min(FlushInterval, SlotStart(Slot(now)+1).Sub(now)))
}

// Stop ends the loop, flushes open buckets and stops the transport. It is idempotent.
func (c *Collector) Stop() error {
	var err error
	c.stopOnce.Do(func() {
		if c.cancel == nil {
			return
		}
		c.cancel()
		c.wg.Wait()
		ctx, cancel := context.WithTimeout(context.WithoutCancel(c.startCtx), flushTimeout)
		defer cancel()
		now := c.d.Clock.Now()
		err = c.flush(ctx, now, flushTimeout)
		c.storeStopped(ctx, now)
		c.d.Transport.Stop()
	})
	return err
}

// State implements health.Component.
func (c *Collector) State() health.State { return health.State(c.state.Load()) }

// LastBeat implements health.Component.
func (c *Collector) LastBeat() time.Time { return c.beat.Last() }

func (c *Collector) run(ctx context.Context) {
	defer c.wg.Done()
	var (
		last   time.Time
		lastUp time.Duration
	)
	for {
		now, up := c.d.Clock.Now(), c.d.Clock.Uptime()
		if !last.IsZero() {
			c.logClockStep(now.Round(0).Sub(last.Round(0)) - (up - lastUp))
		}
		last, lastUp = now, up
		c.beat.Set(now)
		r := c.nextDevice()
		wake := minTime(r.next, c.nextFlush)
		if err := util.Sleep(ctx, c.d.Clock, wake.Sub(now)); err != nil {
			return
		}
		c.step(ctx, r)
	}
}

// logClockStep reports a jump of the wall clock against the uptime (spec 5.2).
func (c *Collector) logClockStep(step time.Duration) {
	if step.Abs() > GapAfter {
		c.d.Log.Warn().Dur("step", step).Msg("system clock jumped")
	}
}

func (c *Collector) nextDevice() *deviceRun {
	next := c.devs[0]
	for _, r := range c.devs[1:] {
		if r.next.Before(next.next) {
			next = r
		}
	}
	return next
}

// step polls the due device and flushes when due.
func (c *Collector) step(ctx context.Context, r *deviceRun) {
	now := c.d.Clock.Now()
	if !now.Before(r.next) {
		start := now
		res, err := c.poll(ctx, r)
		c.afterPoll(ctx, r, res, err, now)
		r.next = maxTime(start.Add(r.dev.Interval), c.d.Clock.Now())
	}
	if now = c.d.Clock.Now(); !now.Before(c.nextFlush) {
		if err := c.flush(ctx, now, largeFlushTimeout); err != nil {
			c.d.Log.Warn().Err(err).Msg("flush failed, retrying")
		}
		c.saveStatus(ctx, nil)
		c.nextFlush = flushTime(now)
	}
	c.updateState()
}

func (c *Collector) afterPoll(ctx context.Context, r *deviceRun, res pollResult, err error,
	now time.Time,
) {
	log := c.d.Log.With().Str("device", r.dev.ID).Logger()
	if err != nil && !errors.Is(err, context.Canceled) {
		log.Debug().Err(err).Msg("poll failed")
	}
	for _, msg := range res.logs {
		log.Info().Msg(msg) // each is reported once per occurrence
	}
	for _, msg := range res.warns {
		log.Warn().Msg(msg)
	}
	events := res.statusEvents
	if e, ok := c.reportDevice(r, now, err); ok {
		events = append(events, e)
	}
	c.storeStatus(ctx, r, events)
}

// storeStatus stores status changes and publishes those of profile registers.
func (c *Collector) storeStatus(ctx context.Context, r *deviceRun,
	events []storage.StatusEvent,
) {
	c.saveStatus(ctx, events)
	for _, e := range events {
		if e.Register == storage.ConnectionRegister {
			continue // published as DeviceState
		}
		sv := r.dev.Profile.DescribeStatus(e.Register, uint64(e.Code))
		c.d.Bus.Publish(eventbus.StatusChanged{
			Device: e.Device, Register: e.Register, Level: sv.Level,
			Code: uint64(e.Code), At: time.UnixMilli(e.At),
		})
	}
}

// storeStopped marks every device as stopped, so the time pvmon does not run is no data
// instead of the last connection state.
func (c *Collector) storeStopped(ctx context.Context, now time.Time) {
	var events []storage.StatusEvent
	for _, r := range c.devs {
		if e, ok := r.connectionChange(r.stopCode(), now); ok {
			events = append(events, e)
		}
	}
	c.saveStatus(ctx, events)
}

// maxUnsaved bounds the status changes kept while the database refuses writes.
const maxUnsaved = 1000

// saveStatus stores events and those an earlier call could not store: a status is
// written only when it changes, so a lost one would stay wrong.
func (c *Collector) saveStatus(ctx context.Context, events []storage.StatusEvent) {
	c.unsaved = append(c.unsaved, events...)
	c.unsaved = c.unsaved[max(0, len(c.unsaved)-maxUnsaved):]
	if len(c.unsaved) == 0 {
		return
	}
	// A busy database must not stop polling.
	ctx, cancel := context.WithTimeout(ctx, flushTimeout)
	defer cancel()
	if err := c.d.Store.AddStatus(ctx, c.unsaved); err != nil {
		c.d.Log.Warn().Err(err).Msg("store status")
		return
	}
	c.unsaved = nil
}

// reportDevice reports online / offline (no success for 3 intervals) on change and
// returns the connection event to store when it differs from the stored one.
func (c *Collector) reportDevice(r *deviceRun, now time.Time, err error,
) (storage.StatusEvent, bool) {
	state, code := r.health(now)
	// A failed poll never tells that a device is online. A new run does not know that a
	// device was offline before, and the supervisor would restart its offline time.
	if state != r.state && (!r.failed || state != health.DeviceOnline) {
		r.state = state
		c.logState(r, err)
		c.d.Reporter.DeviceState(r.dev.ID, state)
		c.d.Bus.Publish(eventbus.DeviceState{Device: r.dev.ID, State: state})
	}
	if r.failed && code == storage.ConnectionOnline {
		return storage.StatusEvent{}, false
	}
	return r.connectionChange(code, now)
}

// logState reports a changed device state; the failed polls in between stay at debug.
func (c *Collector) logState(r *deviceRun, err error) {
	if r.state == health.DeviceOnline {
		c.d.Log.Info().Str("device", r.dev.ID).Msg("device online")
		return
	}
	if r.state == health.DeviceStale {
		c.d.Log.Warn().Str("device", r.dev.ID).Msg("device stale: a PV counter does not move")
		return
	}
	e := c.d.Log.Warn().Str("device", r.dev.ID).Err(err)
	if errors.Is(err, modbus.ErrIllegalAddress) {
		e = e.Str("hint", "the device refused a register; try read: direct for this device")
	}
	e.Msg("device offline")
}

// updateState is Recovering while a device does not answer or the database refuses the
// buckets (they are only in memory then) or a waiting reading: /health must not report ok.
func (c *Collector) updateState() {
	state := health.Healthy
	if c.unwritten {
		state = health.Recovering
	}
	for _, r := range c.devs {
		online := r.state == health.DeviceOnline || r.state == health.DeviceStale
		if !online || r.unstored {
			state = health.Recovering
		}
	}
	c.state.Store(int32(state))
}

// flush writes everything pending; a failed batch is restored for the next attempt.
func (c *Collector) flush(ctx context.Context, now time.Time, large time.Duration) error {
	if c.acc.Empty() {
		return nil
	}
	b := c.acc.Batch(Slot(util.Midnight(now, c.s.Location)))
	limit := flushTimeout
	if len(b.Energy)+len(b.Gauges) > largeBatch {
		limit = large
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	b.Progress = func() { c.beat.Set(c.d.Clock.Now()) }
	err := c.d.Store.Flush(ctx, b)
	c.unwritten = err != nil
	if err != nil {
		c.acc.Restore(b)
		return fmt.Errorf("collector: flush: %w", err)
	}
	return nil
}
