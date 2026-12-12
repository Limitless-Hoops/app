package middleware

import (
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/gofiber/fiber/v2"
)

const defaultMaxBuckets = 10000

// SlidingWindowLimiter tracks request timestamps per key within a rolling window.
type SlidingWindowLimiter struct {
	mu         sync.Mutex
	limit      int
	window     time.Duration
	maxBuckets int
	now        func() time.Time
	buckets    map[string][]time.Time
}

// NewSlidingWindowLimiter creates a thread-safe bounded sliding-window limiter.
func NewSlidingWindowLimiter(limit int, window time.Duration) *SlidingWindowLimiter {
	return &SlidingWindowLimiter{
		limit:      limit,
		window:     window,
		maxBuckets: defaultMaxBuckets,
		now:        time.Now,
		buckets:    make(map[string][]time.Time),
	}
}

// Allow records an event for key if within the window budget. If rejected,
// retryAfter indicates how long until the oldest active timestamp expires.
func (l *SlidingWindowLimiter) Allow(key string) (allowed bool, retryAfter time.Duration) {
	if l == nil || l.limit <= 0 || l.window <= 0 {
		return true, 0
	}
	k := strings.TrimSpace(key)
	if k == "" {
		k = "_anonymous"
	}

	now := l.now()
	cutoff := now.Add(-l.window)

	l.mu.Lock()
	defer l.mu.Unlock()

	if len(l.buckets) >= l.maxBuckets {
		l.pruneExpiredLocked(cutoff)
	}

	hits := l.buckets[k]
	active := hits[:0]
	for _, ts := range hits {
		if ts.After(cutoff) {
			active = append(active, ts)
		}
	}

	if len(active) >= l.limit {
		l.buckets[k] = active
		wait := active[0].Add(l.window).Sub(now)
		if wait < time.Second {
			wait = time.Second
		}
		return false, wait
	}

	active = append(active, now)
	l.buckets[k] = active
	return true, 0
}

// Reset clears all tracked buckets (intended for isolated test suites).
func (l *SlidingWindowLimiter) Reset() {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.buckets = make(map[string][]time.Time)
}

func (l *SlidingWindowLimiter) pruneExpiredLocked(cutoff time.Time) {
	for key, hits := range l.buckets {
		keep := false
		for _, ts := range hits {
			if ts.After(cutoff) {
				keep = true
				break
			}
		}
		if !keep {
			delete(l.buckets, key)
		}
	}
	// Hard cap guard if active distinct keys still exceed capacity.
	for len(l.buckets) >= l.maxBuckets {
		for k := range l.buckets {
			delete(l.buckets, k)
			break
		}
	}
}

// TooManyRequests writes a standard 429 JSON error with a Retry-After header.
func TooManyRequests(c *fiber.Ctx, retryAfter time.Duration, msg string) error {
	secs := int(math.Ceil(retryAfter.Seconds()))
	if secs < 1 {
		secs = 1
	}
	c.Set("Retry-After", fmt.Sprintf("%d", secs))
	return c.Status(fiber.StatusTooManyRequests).JSON(fiber.Map{
		"error":               msg,
		"retry_after_seconds": secs,
	})
}

// Package-level limiters for public authentication endpoints to prevent
// OTP flooding and SMS pumping abuse.
var (
	OTPRequestIPLimiter         = NewSlidingWindowLimiter(20, 15*time.Minute)
	OTPRequestIdentifierLimiter = NewSlidingWindowLimiter(5, 10*time.Minute)
	OTPVerifyIPLimiter          = NewSlidingWindowLimiter(25, 15*time.Minute)
)

// ClientIPKey resolves the caller IP for rate limiting.
func ClientIPKey(c *fiber.Ctx) string {
	ip := strings.TrimSpace(c.IP())
	if ip == "" {
		return "unknown"
	}
	return ip
}
