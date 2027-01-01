package jobs

import (
	"context"
	"time"

	"github.com/hezbims/kiossku-golang-be/internal/platform/worker"
)

// RateLimiterSweeper removes expired rate limit buckets.
// *middleware.Limiter satisfies this interface.
type RateLimiterSweeper interface {
	Sweep(now time.Time) int
}

// CleanupRateLimiter builds the job that periodically sweeps expired buckets
// from the given rate limiters.
func CleanupRateLimiter(limiters ...RateLimiterSweeper) worker.Job {
	return worker.Job{
		Name:     "sweep rate limiter buckets",
		Interval: 10 * time.Minute,
		Timeout:  10 * time.Second,
		Run: func(context.Context) error {
			now := time.Now()
			for _, limiter := range limiters {
				limiter.Sweep(now)
			}
			return nil
		},
	}
}
