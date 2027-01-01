package jobs

import (
	"context"
	"time"

	"github.com/hezbims/kiossku-golang-be/internal/platform/worker"
)

// ExpiredRecordCleaner removes idempotency records that expired before the
// given cutoff. *idempotency.Repository satisfies this interface.
type ExpiredRecordCleaner interface {
	DeleteExpired(ctx context.Context, before time.Time) (int, error)
}

// CleanupIdempotency builds the job that periodically deletes expired
// idempotency records.
func CleanupIdempotency(repo ExpiredRecordCleaner) worker.Job {
	return worker.Job{
		Name:     "cleanup idempotency records",
		Interval: time.Hour,
		Timeout:  30 * time.Second,
		Run: func(ctx context.Context) error {
			_, err := repo.DeleteExpired(ctx, time.Now())
			return err
		},
	}
}
