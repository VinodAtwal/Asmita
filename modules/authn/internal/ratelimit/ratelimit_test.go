package ratelimit

import (
	"strconv"
	"testing"
	"time"
)

// The rate limiter's table is bounded: an attacker-controlled key space must
// not grow the map without limit.
func TestRateLimiterTableIsBounded(t *testing.T) {
	l := NewRateLimiter(10, time.Minute)
	for i := 0; i < maxLimiterKeys*2; i++ {
		l.Allow("key-" + strconv.Itoa(i))
	}
	if got := len(l.seen); got > maxLimiterKeys {
		t.Fatalf("table holds %d keys, want at most %d", got, maxLimiterKeys)
	}
}
