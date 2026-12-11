// Package ratelimit provides one bounded request budget for one source. It is
// a token bucket with a per-source pause: a source's Retry-After moves the
// pause forward, and no request leaves before it expires.
package ratelimit

import (
	"context"
	"sync"
	"time"
)

// Limiter is safe for concurrent use. A zero or negative limit disables the
// token budget but still honors a pause.
type Limiter struct {
	mu     sync.Mutex
	limit  int
	window time.Duration
	tokens float64
	last   time.Time
	paused time.Time
	now    func() time.Time
	sleep  func(context.Context, time.Duration) error
}

// New returns a full bucket for limit requests per window.
func New(limit int, window time.Duration) *Limiter {
	if limit < 0 {
		limit = 0
	}
	if window <= 0 {
		window = time.Minute
	}
	l := &Limiter{
		limit: limit, window: window,
		tokens: float64(limit), now: time.Now, sleep: realSleep,
	}
	l.last = l.now()
	return l
}

// SetClock replaces the clock and sleeper. It is for deterministic tests.
func (l *Limiter) SetClock(now func() time.Time, sleep func(context.Context, time.Duration) error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if now != nil {
		l.now = now
	}
	if sleep != nil {
		l.sleep = sleep
	}
	l.last = l.now()
	l.tokens = float64(l.limit)
}

// Wait blocks until one request may leave, a pause expires, or ctx ends.
func (l *Limiter) Wait(ctx context.Context) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		l.mu.Lock()
		now := l.now()
		if now.Before(l.paused) {
			wait := l.paused.Sub(now)
			l.mu.Unlock()
			if err := l.sleep(ctx, wait); err != nil {
				return err
			}
			continue
		}
		if l.limit == 0 {
			l.mu.Unlock()
			return nil
		}
		elapsed := now.Sub(l.last)
		if elapsed > 0 {
			l.tokens += elapsed.Seconds() * float64(l.limit) / l.window.Seconds()
			if l.tokens > float64(l.limit) {
				l.tokens = float64(l.limit)
			}
			l.last = now
		}
		if l.tokens >= 1 {
			l.tokens--
			l.mu.Unlock()
			return nil
		}
		wait := time.Duration((1 - l.tokens) / float64(l.limit) * float64(l.window))
		if wait <= 0 {
			wait = time.Millisecond
		}
		l.mu.Unlock()
		if err := l.sleep(ctx, wait); err != nil {
			return err
		}
	}
}

// Pause refuses every request until at least d from now. A shorter pause
// never shortens an existing one.
func (l *Limiter) Pause(d time.Duration) {
	if d <= 0 {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	until := l.now().Add(d)
	if until.After(l.paused) {
		l.paused = until
	}
}

// PausedUntil returns the current pause end, or the zero time.
func (l *Limiter) PausedUntil() time.Time {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.paused
}

func realSleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
