// Package ratelimit is a small per-client token-bucket rate limiter.
//
// Each client (usually an IP address) has a bucket that holds up to `burst`
// tokens and refills at `rate` tokens per second. A request spends one token;
// with an empty bucket it is refused. This allows short bursts but caps the
// long-run rate, which is what we want for booking and for reference lookups
// (it makes guessing booking references by brute force impractical).
//
// It is written by hand, instead of using golang.org/x/time/rate, to show the
// pieces: a map guarded by a mutex, a clock that tests can control, and a
// background goroutine that stops when its context is cancelled.
package ratelimit

import (
	"context"
	"math"
	"sync"
	"time"
)

type bucket struct {
	tokens float64
	last   time.Time
}

// Limiter is safe for concurrent use by many goroutines.
type Limiter struct {
	rate  float64 // tokens added per second
	burst float64 // bucket size

	mu      sync.Mutex // guards buckets
	buckets map[string]*bucket
	now     func() time.Time
}

// New returns a limiter allowing `burst` requests at once per key and
// `perMinute` requests per minute on average.
func New(perMinute float64, burst int) *Limiter {
	return &Limiter{
		rate:    perMinute / 60,
		burst:   float64(burst),
		buckets: make(map[string]*bucket),
		now:     time.Now,
	}
}

// Allow reports whether a request from key may proceed now. If not, it also
// returns how long the client should wait before the next token is available.
func (l *Limiter) Allow(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	b, ok := l.buckets[key]
	if !ok {
		b = &bucket{tokens: l.burst, last: now}
		l.buckets[key] = b
	}

	// Refill for the time since the last request, up to the bucket size.
	elapsed := now.Sub(b.last).Seconds()
	b.tokens = math.Min(l.burst, b.tokens+elapsed*l.rate)
	b.last = now

	if b.tokens >= 1 {
		b.tokens--
		return true, 0
	}
	wait := time.Duration((1 - b.tokens) / l.rate * float64(time.Second))
	return false, wait
}

// Cleanup forgets clients that have been idle for at least `idle`, so the map
// does not grow forever. A forgotten client starts again with a full bucket,
// which is fine: after that long its bucket would be full anyway.
func (l *Limiter) Cleanup(idle time.Duration) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	removed := 0
	cutoff := l.now().Add(-idle)
	for key, b := range l.buckets {
		if b.last.Before(cutoff) {
			delete(l.buckets, key)
			removed++
		}
	}
	return removed
}

// Len returns how many clients are currently tracked.
func (l *Limiter) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.buckets)
}

// RunCleanup calls Cleanup every `every` until ctx is cancelled. Run it in its
// own goroutine: `go limiter.RunCleanup(ctx, time.Minute, 10*time.Minute)`.
func (l *Limiter) RunCleanup(ctx context.Context, every, idle time.Duration) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			l.Cleanup(idle)
		}
	}
}
