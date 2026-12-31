package api

import (
	"sync"
	"time"
)

// limiter slows password guessing down. After `free` failures, each new
// attempt must wait, from 30 seconds up to 5 minutes. The state is in memory.
type limiter struct {
	free int
	now  func() time.Time // monotonic

	mu   sync.Mutex
	keys map[string]*attempts
}

type attempts struct {
	failed int
	until  time.Time // no attempt before
	seen   time.Time
}

const forgetAfter = 15 * time.Minute

func newLimiter(free int, now func() time.Time) *limiter {
	return &limiter{free: free, now: now, keys: map[string]*attempts{}}
}

// begin counts an attempt as failed until success is called, so that parallel
// requests cannot exceed the limit. It returns how long to wait when refused.
func (l *limiter) begin(key string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if len(l.keys) > 1000 {
		for k, a := range l.keys {
			if now.Sub(a.seen) > forgetAfter {
				delete(l.keys, k)
			}
		}
	}
	a := l.keys[key]
	if a == nil || now.Sub(a.seen) > forgetAfter {
		a = &attempts{}
		l.keys[key] = a
	}
	if wait := a.until.Sub(now); wait > 0 {
		return wait
	}
	a.failed++
	a.seen = now
	if over := a.failed - l.free; over >= 0 {
		a.until = now.Add(min(30*time.Second<<min(over, 5), 5*time.Minute))
	}
	return 0
}

func (l *limiter) success(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.keys, key)
}

// forgive removes one attempt that turned out to be legitimate, without
// clearing the other failures.
func (l *limiter) forgive(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if a := l.keys[key]; a != nil && a.failed > 0 {
		a.failed--
		if a.failed < l.free {
			a.until = time.Time{}
		}
	}
}
