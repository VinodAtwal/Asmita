// Package ratelimit holds the fixed-window limiter shared by the SAML ACS and the
// sign-in identifier step (032c §5.2). It is deliberately dependency-free: the repo
// has no rate-limit library and both callers need one counter, not a framework.
package ratelimit

import (
	"sync"
	"time"
)

// RateLimiter is a small fixed-window counter, used by the ACS to bound
// unauthenticated work per tenant and per source. It is deliberately
// dependency-free: the repo has no rate-limit library and SAML needs one
// counter, not a framework.
type RateLimiter struct {
	mu     sync.Mutex
	limit  int
	window time.Duration
	now    func() time.Time
	seen   map[string]*window
}

type window struct {
	start time.Time
	count int
}

// NewRateLimiter returns a limiter allowing limit events per window per key.
func NewRateLimiter(limit int, w time.Duration) *RateLimiter {
	return &RateLimiter{limit: limit, window: w, now: time.Now, seen: make(map[string]*window)}
}

const maxLimiterKeys = 8192

// Allow reports whether an event for key may proceed now.
func (l *RateLimiter) Allow(key string) bool {
	if l == nil || l.limit <= 0 {
		return true
	}
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	w, ok := l.seen[key]
	if !ok || now.Sub(w.start) >= l.window {
		if !ok {
			l.reserve(now)
		}
		l.seen[key] = &window{start: now, count: 1}
		return true
	}
	w.count++
	return w.count <= l.limit
}

// reserve makes room for one more key. The table is bounded: the key space is
// attacker-controlled (a distinct source address per request), so an unbounded
// map would be a memory-growth vector. Expired windows are dropped first; if
// every window is still live, the oldest one is evicted.
func (l *RateLimiter) reserve(now time.Time) {
	if len(l.seen) < maxLimiterKeys {
		return
	}
	l.prune(now)
	if len(l.seen) < maxLimiterKeys {
		return
	}
	oldestKey := ""
	var oldest time.Time
	for k, w := range l.seen {
		if oldestKey == "" || w.start.Before(oldest) {
			oldestKey, oldest = k, w.start
		}
	}
	delete(l.seen, oldestKey)
}

func (l *RateLimiter) prune(now time.Time) {
	for k, w := range l.seen {
		if now.Sub(w.start) >= l.window {
			delete(l.seen, k)
		}
	}
}
