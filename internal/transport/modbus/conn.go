package modbus

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	gridx "github.com/grid-x/modbus"
	"github.com/rs/zerolog"

	"github.com/dombyte/pvmon/internal/util"
)

// Conn is the shared connection of one address. Requests from all devices on it go through
// one FIFO queue served by a single worker goroutine, which alone owns the Client.
type Conn struct {
	settings Settings
	clock    util.Clock
	opener   Opener
	log      zerolog.Logger

	queue chan *request // never closed; worker exits on done
	done  chan struct{}
	wg    sync.WaitGroup
	once  sync.Once
	start sync.Once

	// owned by the worker goroutine
	client  Client
	backoff util.Backoff // the address cannot be opened
	// units back off alone after a failed read on a fresh connection: a dead unit must
	// not block its neighbours on the bus.
	units map[uint8]*util.Backoff
	// expired marks a unit whose caller gave up on a reused connection, so no retry on a
	// fresh one could tell the connection from the unit.
	expired map[uint8]bool
}

type request struct {
	ctx   context.Context
	unit  uint8
	fn    Function
	start uint16
	count uint16
	reply chan result // buffered 1; written once by the worker
}

type result struct {
	words []uint16
	err   error
}

// queueSize bounds pending requests; a full queue blocks the caller until its ctx ends.
const (
	queueSize        = 16
	bytesPerRegister = 2
)

// New builds a connection; it never dials, so an unreachable device does not fail startup.
func New(s Settings, clock util.Clock, opener Opener, log zerolog.Logger) (*Conn, error) {
	err := util.RequireAll("modbus", util.D("clock", clock), util.D("opener", opener))
	if err != nil {
		return nil, err
	}
	log = log.With().Str("component", "modbus").Str("address", s.Address).Logger()
	if limit := maxTimeout(s.Address); s.Timeout > limit {
		log.Warn().Dur("timeout", s.Timeout).Dur("used", limit).Msg("timeout too long")
		s.Timeout = limit
	}
	return &Conn{
		settings: s, clock: clock, opener: opener,
		log: log, queue: make(chan *request, queueSize), done: make(chan struct{}),
		backoff: util.Backoff{Min: BackoffMin, Max: BackoffMax},
		units:   map[uint8]*util.Backoff{},
		expired: map[uint8]bool{},
	}, nil
}

func maxTimeout(address string) time.Duration {
	if serial(address) {
		return MaxSerialTimeout
	}
	return MaxTimeout
}

func serial(address string) bool { return strings.HasPrefix(address, "rtu://") }

// Start runs the worker until Stop. Calling it again has no effect.
func (c *Conn) Start() {
	c.start.Do(func() {
		c.wg.Add(1)
		go c.run()
	})
}

// Stop ends the worker, waits for it and closes the client. It is idempotent.
func (c *Conn) Stop() {
	c.once.Do(func() { close(c.done) })
	c.wg.Wait()
}

// Read queues a request and waits for its result or ctx.
func (c *Conn) Read(ctx context.Context, unit uint8, fn Function, start, count uint16,
) ([]uint16, error) {
	req := &request{
		ctx: ctx, unit: unit, fn: fn, start: start, count: count,
		reply: make(chan result, 1),
	}
	select {
	case c.queue <- req:
	case <-c.done:
		return nil, ErrStopped
	case <-ctx.Done():
		return nil, fmt.Errorf("modbus: queue: %w", ctx.Err())
	}
	select {
	case r := <-req.reply:
		return r.words, r.err
	case <-c.done:
		return nil, ErrStopped
	case <-ctx.Done():
		return nil, fmt.Errorf("modbus: wait: %w", ctx.Err())
	}
}

func (c *Conn) run() {
	defer c.wg.Done()
	defer c.closeClient()
	for {
		select {
		case <-c.done:
			return
		case req := <-c.queue:
			if req.ctx.Err() != nil {
				continue // caller gave up while queued
			}
			words, err := c.serve(req)
			req.reply <- result{words: words, err: err}
		}
	}
}

// serve answers one request. A transport error on a connection that was already open
// (a gateway dropping one request, a half-open socket after a quiet period) gets one
// immediate retry on a fresh connection: most hiccups recover inside the same poll instead
// of failing it and waiting out a backoff. Only a fresh connection that fails backs off:
// the address when it cannot be opened, else the unit that did not answer. When the caller's
// time ends before the retry, the unit backs off from the second such failure without a
// success in between: else a dead unit on a shared connection never would.
func (c *Conn) serve(req *request) ([]uint16, error) {
	if next, waiting := c.inBackoff(req.unit); waiting {
		return nil, fmt.Errorf("%w: backoff until %s", ErrUnavailable,
			next.Format(time.TimeOnly))
	}
	words, retry, err := c.attempt(req)
	switch {
	case !retry:
	case req.ctx.Err() == nil:
		c.log.Debug().Err(err).Msg("request failed on an open connection, reconnecting")
		words, _, err = c.attempt(req)
	default:
		c.expire(req.unit)
	}
	return words, err
}

// expire records that unit used up its caller's time on a reused connection.
func (c *Conn) expire(unit uint8) {
	if c.expired[unit] {
		c.failUnit(unit)
	}
	c.expired[unit] = true
}

// attempt runs the request once; retry reports a transport error on a reused connection.
func (c *Conn) attempt(req *request) ([]uint16, bool, error) {
	ctx, cancel := context.WithTimeout(req.ctx, c.settings.Timeout)
	defer cancel()
	reused := c.client != nil
	if !reused {
		if err := c.open(ctx); err != nil {
			return nil, false, err
		}
	}
	b, err := c.client.ReadRegisters(ctx, req.unit, req.fn, req.start, req.count)
	if err != nil {
		return nil, c.lost(req.unit, err, reused), c.classify(err)
	}
	if len(b) != bytesPerRegister*int(req.count) {
		return nil, false, fmt.Errorf("%w: got %d bytes for %d registers", ErrException, len(b),
			req.count)
	}
	delete(c.units, req.unit)
	delete(c.expired, req.unit)
	return toWords(b), false, nil
}

// inBackoff reports whether unit must wait, and until when.
func (c *Conn) inBackoff(unit uint8) (time.Time, bool) {
	now := c.clock.Now()
	if c.client == nil && !c.backoff.Ready(now) {
		return c.backoff.Next(), true
	}
	if b := c.units[unit]; b != nil && !b.Ready(now) {
		return b.Next(), true
	}
	return time.Time{}, false
}

func (c *Conn) open(ctx context.Context) error {
	cl, err := c.opener.Open(ctx, c.settings)
	if err != nil {
		c.fail()
		return fmt.Errorf("%w: open: %w", ErrUnavailable, err)
	}
	c.client = cl
	c.backoff.Reset()
	return nil
}

// lost records a transport error (no Modbus exception): a fresh connection backs the unit
// off, a reused one is worth a retry. A serial line never retries at once: an RTU reply
// names no register, so a late one would answer the retry and shift every later reply.
func (c *Conn) lost(unit uint8, err error, reused bool) bool {
	var mbErr *gridx.Error
	if errors.As(err, &mbErr) {
		return false
	}
	retry := reused && !serial(c.settings.Address)
	if !retry {
		c.failUnit(unit)
	}
	return retry
}

// classify maps an error: exceptions keep the connection, everything else drops it.
func (c *Conn) classify(err error) error {
	var mbErr *gridx.Error
	if errors.As(err, &mbErr) {
		if mbErr.ExceptionCode == gridx.ExceptionCodeIllegalDataAddress {
			return fmt.Errorf("%w: %w", ErrIllegalAddress, err)
		}
		return fmt.Errorf("%w: %w", ErrException, err)
	}
	c.closeClient()
	return fmt.Errorf("%w: %w", ErrUnavailable, err)
}

// fail schedules the next attempt with exponential backoff 1 s → 30 s.
func (c *Conn) fail() {
	d := c.backoff.Fail(c.clock.Now())
	c.log.Debug().Dur("backoff", d).Msg("connection failed, backing off")
}

func (c *Conn) failUnit(unit uint8) {
	b := c.units[unit]
	if b == nil {
		b = &util.Backoff{Min: BackoffMin, Max: BackoffMax}
		c.units[unit] = b
	}
	d := b.Fail(c.clock.Now())
	c.log.Debug().Uint8("unit", unit).Dur("backoff", d).Msg("read failed, backing off")
}

func (c *Conn) closeClient() {
	if c.client == nil {
		return
	}
	if err := c.client.Close(); err != nil {
		c.log.Debug().Err(err).Msg("close client")
	}
	c.client = nil
}

func toWords(b []byte) []uint16 {
	out := make([]uint16, len(b)/bytesPerRegister)
	for i := range out {
		out[i] = binary.BigEndian.Uint16(b[2*i:])
	}
	return out
}
