package middleware

import (
	"testing"
	"time"
)

func TestSlidingWindowLimiter(t *testing.T) {
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	lim := NewSlidingWindowLimiter(3, 10*time.Minute)
	lim.now = func() time.Time { return now }

	for i := 0; i < 3; i++ {
		ok, wait := lim.Allow("user:+13035550199")
		if !ok || wait != 0 {
			t.Fatalf("attempt %d: got (%v, %v), want (true, 0)", i+1, ok, wait)
		}
		now = now.Add(30 * time.Second)
	}

	// 4th attempt inside window must be rejected with a positive Retry-After.
	ok, wait := lim.Allow("user:+13035550199")
	if ok || wait <= 0 {
		t.Fatalf("4th attempt: got (%v, %v), want (false, >0)", ok, wait)
	}

	// Independent key still has full quota.
	if okOther, _ := lim.Allow("user:+13035550100"); !okOther {
		t.Fatal("independent key should not share quota")
	}

	// Advance past the earliest entry's window expiration (10m from t=0).
	now = time.Date(2026, 12, 12, 12, 10, 1, 0, time.UTC)
	if okAfter, _ := lim.Allow("user:+13035550199"); !okAfter {
		t.Fatal("expected oldest entry to expire and allow request")
	}
}

func TestSlidingWindowLimiterPrunesAtCapacity(t *testing.T) {
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	lim := NewSlidingWindowLimiter(1, time.Minute)
	lim.maxBuckets = 3
	lim.now = func() time.Time { return now }

	_, _ = lim.Allow("k1")
	_, _ = lim.Allow("k2")
	_, _ = lim.Allow("k3")

	now = now.Add(2 * time.Minute)
	_, _ = lim.Allow("k4")

	if len(lim.buckets) > 3 {
		t.Fatalf("buckets size %d exceeded maxBuckets 3", len(lim.buckets))
	}
	if _, exists := lim.buckets["k4"]; !exists {
		t.Fatal("expected k4 bucket to exist after pruning expired entries")
	}
}
