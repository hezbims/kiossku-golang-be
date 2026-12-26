package idempotency

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// Store is the generic persistence contract for boundary-level idempotency
// records.
type Store interface {
	Find(ctx context.Context, scope, subject string, key uuid.UUID) (*Record, bool, error)
	Reserve(ctx context.Context, scope, subject string, key uuid.UUID, requestHash string, now, expiresAt time.Time) (*Record, bool, error)
	MarkSucceeded(ctx context.Context, id uuid.UUID, status int, body json.RawMessage) error
	MarkFailed(ctx context.Context, id uuid.UUID, status int, body json.RawMessage) error
	// Delete removes a pending record so the request does not consume its key.
	Delete(ctx context.Context, id uuid.UUID) error
}
