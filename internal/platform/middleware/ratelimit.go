package middleware

import (
	"sync"
	"time"
)

type rateBucket struct {
	count int
	reset time.Time
}

// Limiter is a small in-memory fixed-window rate limiter keyed by arbitrary
// identity strings such as IP addresses, emails, or phone numbers.
type Limiter struct {
	mu      sync.Mutex
	limit   int
	window  time.Duration
	buckets map[string]*rateBucket
}

// NewLimiter creates a limiter allowing limit requests per window for each key.
func NewLimiter(limit int, window time.Duration) *Limiter {
	return &Limiter{
		limit:   limit,
		window:  window,
		buckets: make(map[string]*rateBucket),
	}
}

// Allow reports whether a request for key is within the configured limit.
func (l *Limiter) Allow(key string) bool {
	return l.allowAt(key, time.Now())
}

// Reset clears all rate limit buckets.
func (l *Limiter) Reset() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.buckets = make(map[string]*rateBucket)
}

// Sweep removes buckets whose window has already ended at now and returns the
// number of removed buckets. It lets a background worker reclaim memory for
// keys that are never seen again.
func (l *Limiter) Sweep(now time.Time) int {
	l.mu.Lock()
	defer l.mu.Unlock()

	removed := 0
	for key, bucket := range l.buckets {
		if !now.Before(bucket.reset) {
			delete(l.buckets, key)
			removed++
		}
	}
	return removed
}

func (l *Limiter) bucketCount() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.buckets)
}

func (l *Limiter) allowAt(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	bucket, ok := l.buckets[key]
	if !ok || !now.Before(bucket.reset) {
		l.buckets[key] = &rateBucket{count: 1, reset: now.Add(l.window)}
		return true
	}
	if bucket.count >= l.limit {
		return false
	}
	bucket.count++
	return true
}
