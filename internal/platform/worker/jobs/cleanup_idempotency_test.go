package jobs

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fakeCleaner struct {
	called bool
	before time.Time
	err    error
}

func (f *fakeCleaner) DeleteExpired(_ context.Context, before time.Time) (int, error) {
	f.called = true
	f.before = before
	return 0, f.err
}

func TestCleanupIdempotencyMetadata(t *testing.T) {
	job := CleanupIdempotency(&fakeCleaner{})
	if job.Name != "cleanup idempotency records" {
		t.Fatalf("unexpected job name %q", job.Name)
	}
	if job.Interval != time.Hour {
		t.Fatalf("expected interval %v, got %v", time.Hour, job.Interval)
	}
	if job.Timeout != 30*time.Second {
		t.Fatalf("expected timeout %v, got %v", 30*time.Second, job.Timeout)
	}
}

func TestCleanupIdempotencyRunDeletesExpiredRecords(t *testing.T) {
	cleaner := &fakeCleaner{}
	job := CleanupIdempotency(cleaner)

	before := time.Now()
	if err := job.Run(context.Background()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !cleaner.called {
		t.Fatal("expected DeleteExpired to be called")
	}
	after := time.Now()
	if cleaner.before.Before(before) || cleaner.before.After(after) {
		t.Fatalf("expected cutoff between %v and %v, got %v", before, after, cleaner.before)
	}
}

func TestCleanupIdempotencyRunPropagatesError(t *testing.T) {
	boom := errors.New("boom")
	job := CleanupIdempotency(&fakeCleaner{err: boom})
	if err := job.Run(context.Background()); !errors.Is(err, boom) {
		t.Fatalf("expected %v, got %v", boom, err)
	}
}
