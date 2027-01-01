package jobs

import (
	"context"
	"testing"
	"time"
)

type fakeSweeper struct {
	calls  int
	swept  []time.Time
	remove int
}

func (f *fakeSweeper) Sweep(now time.Time) int {
	f.calls++
	f.swept = append(f.swept, now)
	return f.remove
}

func TestCleanupRateLimiterMetadata(t *testing.T) {
	job := CleanupRateLimiter(&fakeSweeper{})
	if job.Name != "sweep rate limiter buckets" {
		t.Fatalf("unexpected job name %q", job.Name)
	}
	if job.Interval != 10*time.Minute {
		t.Fatalf("expected interval %v, got %v", 10*time.Minute, job.Interval)
	}
	if job.Timeout != 10*time.Second {
		t.Fatalf("expected timeout %v, got %v", 10*time.Second, job.Timeout)
	}
}

func TestCleanupRateLimiterRunSweepsEveryLimiter(t *testing.T) {
	api := &fakeSweeper{remove: 2}
	registerIP := &fakeSweeper{remove: 1}
	registerIdentifier := &fakeSweeper{}

	job := CleanupRateLimiter(api, registerIP, registerIdentifier)
	before := time.Now()
	if err := job.Run(context.Background()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	after := time.Now()

	for name, sweeper := range map[string]*fakeSweeper{
		"api":                 api,
		"register ip":         registerIP,
		"register identifier": registerIdentifier,
	} {
		if sweeper.calls != 1 {
			t.Fatalf("expected %s limiter to be swept once, got %d", name, sweeper.calls)
		}
		if got := sweeper.swept[0]; got.Before(before) || got.After(after) {
			t.Fatalf("expected %s sweep time between %v and %v, got %v", name, before, after, got)
		}
	}
}

func TestCleanupRateLimiterRunWithNoLimiters(t *testing.T) {
	job := CleanupRateLimiter()
	if err := job.Run(context.Background()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}
