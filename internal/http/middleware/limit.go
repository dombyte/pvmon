package middleware

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/rs/zerolog"

	"github.com/dombyte/pvmon/internal/auth"
)

// Slots of the expensive read routes: their answers are held in memory until the client has
// read them (spec 9.1).
const (
	heavySlots       = 6
	heavyClientSlots = 3
)

// Limiter bounds the requests that run at once, per client and in total. A request above the
// limit waits for a slot, but not so long that the server's write timeout ends first.
type Limiter struct {
	all     chan struct{}
	mu      sync.Mutex
	clients map[string]*clientSlots
	wait    time.Duration
	log     zerolog.Logger
}

type clientSlots struct {
	slots chan struct{}
	users int // running and waiting requests; 0 removes the entry
}

// NewLimiter builds a limiter whose requests wait at most wait for a slot; one instance
// serves all heavy routes.
func NewLimiter(wait time.Duration, log zerolog.Logger) *Limiter {
	return &Limiter{
		all: make(chan struct{}, heavySlots), clients: map[string]*clientSlots{}, wait: wait,
		log: log,
	}
}

// Wrap runs next inside a slot of the client's address.
func (l *Limiter) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := auth.IPKey(auth.ClientFrom(r.Context()).IP)
		c := l.join(ip)
		defer l.leave(ip, c)
		ctx, cancel := context.WithTimeout(r.Context(), l.wait)
		defer cancel()
		// The client's own slot first: its waiting requests must not hold a shared one.
		if !take(ctx, c.slots) {
			l.busy(w)
			return
		}
		defer func() { <-c.slots }()
		if !take(ctx, l.all) {
			l.busy(w)
			return
		}
		defer func() { <-l.all }()
		next.ServeHTTP(w, r)
	})
}

func (l *Limiter) busy(w http.ResponseWriter) {
	w.Header().Set("Retry-After", "1")
	deny(w, http.StatusTooManyRequests, "rate_limited", "too many requests at once", l.log)
}

func (l *Limiter) join(ip string) *clientSlots {
	l.mu.Lock()
	defer l.mu.Unlock()
	c := l.clients[ip]
	if c == nil {
		c = &clientSlots{slots: make(chan struct{}, heavyClientSlots)}
		l.clients[ip] = c
	}
	c.users++
	return c
}

func (l *Limiter) leave(ip string, c *clientSlots) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if c.users--; c.users == 0 {
		delete(l.clients, ip)
	}
}

func take(ctx context.Context, slots chan struct{}) bool {
	select {
	case slots <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
	}
}
