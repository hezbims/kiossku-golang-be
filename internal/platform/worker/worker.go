package worker

import (
	"context"
	"log"
	"sync"
	"time"
)

// Job is a periodic background task. Run is invoked once immediately when the
// runner starts and then once per Interval until the runner context is
// cancelled. Timeout bounds each individual invocation; a non-positive Timeout
// disables the extra timeout.
type Job struct {
	Name     string
	Interval time.Duration
	Timeout  time.Duration
	Run      func(ctx context.Context) error
}

// Runner executes a fixed set of jobs, each in its own goroutine.
type Runner struct {
	jobs []Job
	// ErrorLog receives job failures; it defaults to log.Printf.
	ErrorLog func(format string, args ...any)
}

// New creates a Runner for the given jobs. It panics when a job has an empty
// name, a non-positive interval, or a nil Run function.
func New(jobs ...Job) *Runner {
	for _, job := range jobs {
		if job.Name == "" {
			panic("worker: job name must not be empty")
		}
		if job.Interval <= 0 {
			panic("worker: job " + job.Name + " interval must be positive")
		}
		if job.Run == nil {
			panic("worker: job " + job.Name + " run function must not be nil")
		}
	}
	return &Runner{
		jobs:     append([]Job(nil), jobs...),
		ErrorLog: log.Printf,
	}
}

// Run blocks until ctx is cancelled and every in-flight job invocation has
// returned. Calling Run with no jobs blocks until ctx is cancelled.
func (r *Runner) Run(ctx context.Context) {
	var wg sync.WaitGroup
	for _, job := range r.jobs {
		wg.Add(1)
		go func(job Job) {
			defer wg.Done()
			r.runJob(ctx, job)
		}(job)
	}
	wg.Wait()
}

func (r *Runner) runJob(ctx context.Context, job Job) {
	r.runOnce(ctx, job)

	ticker := time.NewTicker(job.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.runOnce(ctx, job)
		}
	}
}

func (r *Runner) runOnce(ctx context.Context, job Job) {
	if ctx.Err() != nil {
		return
	}

	runCtx := ctx
	if job.Timeout > 0 {
		var cancel context.CancelFunc
		runCtx, cancel = context.WithTimeout(ctx, job.Timeout)
		defer cancel()
	}

	err := job.Run(runCtx)
	if err == nil || ctx.Err() != nil {
		// Errors from an in-flight run during shutdown are expected.
		return
	}
	if r.ErrorLog != nil {
		r.ErrorLog("worker %s: %v", job.Name, err)
	}
}
