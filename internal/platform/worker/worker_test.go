package worker

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestRunnerRunsJobImmediatelyAndPeriodically(t *testing.T) {
	started := make(chan struct{}, 1)
	var runs atomic.Int32
	runner := New(Job{
		Name:     "counter",
		Interval: 10 * time.Millisecond,
		Timeout:  time.Second,
		Run: func(context.Context) error {
			if runs.Add(1) == 1 {
				select {
				case started <- struct{}{}:
				default:
				}
			}
			return nil
		},
	})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		runner.Run(ctx)
	}()

	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("expected job to run immediately")
	}

	deadline := time.After(time.Second)
	for runs.Load() < 3 {
		select {
		case <-deadline:
			t.Fatalf("expected periodic runs, got %d", runs.Load())
		case <-time.After(time.Millisecond):
		}
	}

	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("expected runner to stop after context cancel")
	}
}

func TestRunnerStopsAfterContextCancelWithoutFurtherRuns(t *testing.T) {
	var runs atomic.Int32
	runner := New(Job{
		Name:     "fast",
		Interval: time.Millisecond,
		Run: func(context.Context) error {
			runs.Add(1)
			return nil
		},
	})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		runner.Run(ctx)
	}()

	deadline := time.After(time.Second)
	for runs.Load() < 1 {
		select {
		case <-deadline:
			t.Fatal("expected at least one run")
		case <-time.After(time.Millisecond):
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("expected runner to stop")
	}

	afterStop := runs.Load()
	time.Sleep(20 * time.Millisecond)
	if got := runs.Load(); got != afterStop {
		t.Fatalf("expected no runs after stop, got %d then %d", afterStop, got)
	}
}

func TestRunnerWaitsForInFlightJobOnShutdown(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	finished := make(chan struct{})
	runner := New(Job{
		Name:     "slow",
		Interval: time.Hour,
		Run: func(context.Context) error {
			close(started)
			<-release
			close(finished)
			return nil
		},
	})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		runner.Run(ctx)
	}()

	<-started
	cancel()

	select {
	case <-done:
		t.Fatal("runner returned before the in-flight job finished")
	case <-time.After(20 * time.Millisecond):
	}

	close(release)
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("runner did not return after the in-flight job finished")
	}
	select {
	case <-finished:
	default:
		t.Fatal("expected job to have finished")
	}
}

func TestRunnerAppliesPerRunTimeout(t *testing.T) {
	errCh := make(chan error, 1)
	runner := New(Job{
		Name:     "timeout",
		Interval: time.Hour,
		Timeout:  10 * time.Millisecond,
		Run: func(ctx context.Context) error {
			<-ctx.Done()
			select {
			case errCh <- ctx.Err():
			default:
			}
			return ctx.Err()
		},
	})
	var logged atomic.Int32
	runner.ErrorLog = func(string, ...any) { logged.Add(1) }

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		runner.Run(ctx)
	}()

	select {
	case err := <-errCh:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected deadline exceeded, got %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("expected job context to time out")
	}

	deadline := time.After(time.Second)
	for logged.Load() < 1 {
		select {
		case <-deadline:
			t.Fatal("expected timed-out run to be logged")
		case <-time.After(time.Millisecond):
		}
	}

	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("expected runner to stop")
	}
}

func TestRunnerLogsErrorAndKeepsRunning(t *testing.T) {
	var runs atomic.Int32
	logged := make(chan struct{}, 1)
	runner := New(Job{
		Name:     "flaky",
		Interval: 5 * time.Millisecond,
		Run: func(context.Context) error {
			if runs.Add(1) == 1 {
				return errors.New("boom")
			}
			return nil
		},
	})
	runner.ErrorLog = func(string, ...any) {
		select {
		case logged <- struct{}{}:
		default:
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		runner.Run(ctx)
	}()

	select {
	case <-logged:
	case <-time.After(time.Second):
		t.Fatal("expected error to be logged")
	}

	deadline := time.After(time.Second)
	for runs.Load() < 2 {
		select {
		case <-deadline:
			t.Fatal("expected job to keep running after an error")
		case <-time.After(time.Millisecond):
		}
	}

	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("expected runner to stop")
	}
}

func TestRunnerDoesNotLogErrorsAfterShutdownCancel(t *testing.T) {
	started := make(chan struct{})
	runner := New(Job{
		Name:     "blocked",
		Interval: time.Hour,
		Run: func(ctx context.Context) error {
			close(started)
			<-ctx.Done()
			return ctx.Err()
		},
	})
	var logged atomic.Int32
	runner.ErrorLog = func(string, ...any) { logged.Add(1) }

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		runner.Run(ctx)
	}()

	<-started
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("expected runner to stop")
	}
	if logged.Load() != 0 {
		t.Fatalf("expected shutdown cancellation not to be logged, got %d logs", logged.Load())
	}
}

func TestNewRejectsInvalidJob(t *testing.T) {
	noop := func(context.Context) error { return nil }
	cases := []struct {
		name string
		job  Job
	}{
		{name: "empty name", job: Job{Interval: time.Second, Run: noop}},
		{name: "zero interval", job: Job{Name: "job", Run: noop}},
		{name: "negative interval", job: Job{Name: "job", Interval: -time.Second, Run: noop}},
		{name: "nil run", job: Job{Name: "job", Interval: time.Second}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("expected panic for invalid job")
				}
			}()
			New(tc.job)
		})
	}
}

func TestRunnerWithNoJobsStopsOnCancel(t *testing.T) {
	runner := New()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		runner.Run(ctx)
	}()

	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("expected runner with no jobs to stop")
	}
}

func TestRunnerCanceledContextSkipsRun(t *testing.T) {
	var runs atomic.Int32
	runner := New(Job{
		Name:     "never",
		Interval: time.Millisecond,
		Run: func(context.Context) error {
			runs.Add(1)
			return nil
		},
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	runner.Run(ctx)
	if runs.Load() != 0 {
		t.Fatalf("expected no runs with canceled context, got %d", runs.Load())
	}
}
