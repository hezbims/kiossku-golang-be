package idempotency

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

const (
	StatusPending   = "pending"
	StatusSucceeded = "succeeded"
	StatusFailed    = "failed"
)

// Record is the generic idempotency state for an operation request.
type Record struct {
	ID             uuid.UUID
	Scope          string
	Subject        string
	Key            uuid.UUID
	RequestHash    string
	Status         string
	ResponseStatus *int
	ResponseBody   json.RawMessage
	ExpiresAt      time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}
