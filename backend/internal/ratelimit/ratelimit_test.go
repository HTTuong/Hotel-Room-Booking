package ratelimit

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeClock lets tests move time forward without sleeping.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func newTestLimiter(perMinute float64, burst int) (*Limiter, *fakeClock) {
	clock := &fakeClock{t: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)}
	l := New(perMinute, burst)
	l.now = clock.Now
	return l, clock
}

func TestAllow(t *testing.T) {
	// 60/min = 1 token per second, burst 3.
	type step struct {
		advance time.Duration
		key     string
		want    bool
	}
	tests := []struct {
		name  string
		steps []step
	}{
		{
			name:  "burst is allowed, then refused",
			steps: []step{{0, "a", true}, {0, "a", true}, {0, "a", true}, {0, "a", false}},
		},
		{
			name:  "one token comes back after one second",
			steps: []step{{0, "a", true}, {0, "a", true}, {0, "a", true}, {time.Second, "a", true}, {0, "a", false}},
		},
		{
			name:  "half a second is not enough",
			steps: []step{{0, "a", true}, {0, "a", true}, {0, "a", true}, {500 * time.Millisecond, "a", false}},
		},
		{
			name:  "the bucket never holds more than burst",
			steps: []step{{0, "a", true}, {time.Hour, "a", true}, {0, "a", true}, {0, "a", true}, {0, "a", false}},
		},
		{
			name:  "clients have separate buckets",
			steps: []step{{0, "a", true}, {0, "a", true}, {0, "a", true}, {0, "a", false}, {0, "b", true}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l, clock := newTestLimiter(60, 3)
			for i, s := range tt.steps {
				clock.Advance(s.advance)
				if got, _ := l.Allow(s.key); got != s.want {
					t.Fatalf("step %d (key %s): Allow = %v, want %v", i, s.key, got, s.want)
				}
			}
		})
	}
}

func TestAllow_RetryAfter(t *testing.T) {
	l, _ := newTestLimiter(30, 1) // one token every 2 s
	l.Allow("a")
	ok, wait := l.Allow("a")
	if ok || wait != 2*time.Second {
		t.Fatalf("got ok=%v wait=%v, want refused with 2s wait", ok, wait)
	}
}

func TestCleanup(t *testing.T) {
	l, clock := newTestLimiter(60, 3)
	l.Allow("old")
	clock.Advance(20 * time.Minute)
	l.Allow("recent")

	if removed := l.Cleanup(10 * time.Minute); removed != 1 {
		t.Fatalf("removed %d clients, want 1", removed)
	}
	if l.Len() != 1 {
		t.Fatalf("Len = %d, want 1", l.Len())
	}
}

func TestRunCleanup_StopsWhenContextIsCancelled(t *testing.T) {
	l := New(60, 3)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		l.RunCleanup(ctx, time.Millisecond, time.Hour)
		close(done)
	}()
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("RunCleanup did not return after the context was cancelled (goroutine leak)")
	}
}

// TestAllow_Concurrent: 100 goroutines hit the same key at once. Exactly
// `burst` must get through. Run with -race to check the mutex is correct.
func TestAllow_Concurrent(t *testing.T) {
	l, _ := newTestLimiter(60, 10)
	var (
		wg      sync.WaitGroup
		allowed atomic.Int32
		start   = make(chan struct{})
	)
	for range 100 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if ok, _ := l.Allow("same-client"); ok {
				allowed.Add(1)
			}
		}()
	}
	close(start)
	wg.Wait()
	if allowed.Load() != 10 {
		t.Fatalf("allowed %d requests, want exactly 10", allowed.Load())
	}
}
