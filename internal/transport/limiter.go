package transport

import (
	"context"
	"errors"
	"sync"
	"time"
)

// ErrRateLimited is returned by Limiter.Take when the caller's deadline
// arrives before a token does.
var ErrRateLimited = errors.New("transport: rate limited")

// Priority orders callers waiting on one limit key (D27).
type Priority int

const (
	// PriorityLow is for shopping.
	PriorityLow Priority = iota
	// PriorityHigh is for writes and order reads. Waiting high callers are
	// always served before waiting low ones.
	PriorityHigh
)

// Limiter spends the request budget of a limit key (D26). Odin plugs in a
// shared implementation.
type Limiter interface {
	// Take waits for one request on limitKey, at most until ctx's deadline,
	// then returns ErrRateLimited. maxTPS <= 0 means no limit.
	Take(ctx context.Context, limitKey string, maxTPS float64, p Priority) error
}

// MemoryLimiter is the default in-process Limiter. Each key spaces requests
// 1/maxTPS apart with no burst.
type MemoryLimiter struct {
	mu        sync.Mutex
	keys      map[string]*bucket
	lastSweep time.Time
}

type bucket struct {
	next     time.Time // earliest time of the next grant
	interval time.Duration
	high     []*waiter
	low      []*waiter
	running  bool // a dispatcher goroutine is serving the queues
}

type waiter struct {
	ch      chan struct{}
	granted bool // guarded by MemoryLimiter.mu
}

// NewMemoryLimiter returns an empty in-memory Limiter.
func NewMemoryLimiter() *MemoryLimiter {
	return &MemoryLimiter{keys: map[string]*bucket{}}
}

// Take implements Limiter.
func (l *MemoryLimiter) Take(ctx context.Context, key string, maxTPS float64, p Priority) error {
	if maxTPS <= 0 {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return limitErr(err)
	}
	l.mu.Lock()
	now := time.Now()
	l.sweep(now)
	b := l.keys[key]
	if b == nil {
		b = &bucket{}
		l.keys[key] = b
	}
	b.interval = time.Duration(float64(time.Second) / maxTPS)
	if len(b.high)+len(b.low) == 0 && !now.Before(b.next) {
		b.next = now.Add(b.interval)
		l.mu.Unlock()
		return nil
	}
	w := &waiter{ch: make(chan struct{})}
	if p == PriorityHigh {
		b.high = append(b.high, w)
	} else {
		b.low = append(b.low, w)
	}
	if !b.running {
		b.running = true
		go l.dispatch(b)
	}
	l.mu.Unlock()

	select {
	case <-w.ch:
		return nil
	case <-ctx.Done():
		l.mu.Lock()
		defer l.mu.Unlock()
		if w.granted { // the token arrived as the deadline did: keep it
			return nil
		}
		b.high, b.low = remove(b.high, w), remove(b.low, w)
		return limitErr(ctx.Err())
	}
}

// dispatch grants tokens one interval apart, picking the next waiter only at
// grant time so a high caller that arrived during the sleep goes first.
func (l *MemoryLimiter) dispatch(b *bucket) {
	for {
		l.mu.Lock()
		if len(b.high)+len(b.low) == 0 {
			b.running = false
			l.mu.Unlock()
			return
		}
		d := time.Until(b.next)
		l.mu.Unlock()
		if d > 0 {
			time.Sleep(d)
		}
		l.mu.Lock()
		var w *waiter
		switch {
		case len(b.high) > 0:
			w, b.high = b.high[0], b.high[1:]
		case len(b.low) > 0:
			w, b.low = b.low[0], b.low[1:]
		}
		if w != nil {
			w.granted = true
			close(w.ch)
			b.next = time.Now().Add(b.interval)
		}
		l.mu.Unlock()
	}
}

// sweep drops idle keys (D25). It runs inside Take at most once a second, so a
// limiter nobody calls holds no goroutine or timer. Caller holds l.mu.
func (l *MemoryLimiter) sweep(now time.Time) {
	if now.Sub(l.lastSweep) < time.Second {
		return
	}
	l.lastSweep = now
	for k, b := range l.keys {
		if !b.running && len(b.high)+len(b.low) == 0 && !now.Before(b.next) {
			delete(l.keys, k)
		}
	}
}

func remove(q []*waiter, w *waiter) []*waiter {
	for i, x := range q {
		if x == w {
			return append(q[:i:i], q[i+1:]...)
		}
	}
	return q
}

func limitErr(err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return ErrRateLimited
	}
	return err
}
