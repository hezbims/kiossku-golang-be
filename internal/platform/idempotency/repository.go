package idempotency

import (
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/hezbims/kiossku-golang-be/ent"
	"github.com/hezbims/kiossku-golang-be/ent/idempotencyrecord"
)

var _ Store = (*Repository)(nil)

// Repository persists generic idempotency records using ent.
type Repository struct {
	client *ent.Client
}

// NewRepository creates an idempotency repository.
func NewRepository(client *ent.Client) *Repository {
	return &Repository{client: client}
}

// Find loads a record by scope, subject, and idempotency key.
func (r *Repository) Find(ctx context.Context, scope, subject string, key uuid.UUID) (*Record, bool, error) {
	record, err := r.client.IdempotencyRecord.Query().
		Where(
			idempotencyrecord.ScopeEQ(scope),
			idempotencyrecord.SubjectEQ(subject),
			idempotencyrecord.IdempotencyKeyEQ(key),
		).
		Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("find idempotency record: %w", err)
	}
	return recordFromEnt(record), true, nil
}

// Reserve atomically creates a pending record. If an unexpired record already
// exists for the same scope, subject, and key, it returns that record with
// created=false. Expired records are replaced.
func (r *Repository) Reserve(ctx context.Context, scope, subject string, key uuid.UUID, requestHash string, now, expiresAt time.Time) (*Record, bool, error) {
	for attempt := 0; attempt < 2; attempt++ {
		record, err := r.client.IdempotencyRecord.Create().
			SetScope(scope).
			SetSubject(subject).
			SetIdempotencyKey(key).
			SetRequestHash(requestHash).
			SetStatus(idempotencyrecord.StatusPending).
			SetExpiresAt(expiresAt).
			Save(ctx)
		if err == nil {
			return recordFromEnt(record), true, nil
		}
		if !ent.IsConstraintError(err) {
			return nil, false, fmt.Errorf("reserve idempotency record: %w", err)
		}

		existing, found, findErr := r.Find(ctx, scope, subject, key)
		if findErr != nil {
			return nil, false, findErr
		}
		if !found {
			return nil, false, fmt.Errorf("reserve idempotency record: %w", err)
		}
		if !existing.ExpiresAt.Before(now) {
			return existing, false, nil
		}
		if deleteErr := r.client.IdempotencyRecord.DeleteOneID(existing.ID).Exec(ctx); deleteErr != nil && !ent.IsNotFound(deleteErr) {
			return nil, false, fmt.Errorf("replace expired idempotency record: %w", deleteErr)
		}
	}
	return nil, false, fmt.Errorf("reserve idempotency record: could not replace expired record")
}

// MarkSucceeded stores a successful response for replay. An empty body is
// stored as no body.
func (r *Repository) MarkSucceeded(ctx context.Context, id uuid.UUID, status int, body json.RawMessage) error {
	return r.markResponse(ctx, id, idempotencyrecord.StatusSucceeded, status, body)
}

// MarkFailed stores a deterministic failure response for replay. An empty body
// is stored as no body.
func (r *Repository) MarkFailed(ctx context.Context, id uuid.UUID, status int, body json.RawMessage) error {
	return r.markResponse(ctx, id, idempotencyrecord.StatusFailed, status, body)
}

func (r *Repository) markResponse(ctx context.Context, id uuid.UUID, status idempotencyrecord.Status, responseStatus int, body json.RawMessage) error {
	update := r.client.IdempotencyRecord.UpdateOneID(id).
		SetStatus(status).
		SetResponseStatus(int16(responseStatus))
	if len(body) > 0 {
		update.SetResponseBody(jsontext.Value(body))
	}
	if err := update.Exec(ctx); err != nil {
		if status == idempotencyrecord.StatusSucceeded {
			return fmt.Errorf("mark idempotency record succeeded: %w", err)
		}
		return fmt.Errorf("mark idempotency record failed: %w", err)
	}
	return nil
}

// Delete removes a record by ID. Missing records are ignored.
func (r *Repository) Delete(ctx context.Context, id uuid.UUID) error {
	err := r.client.IdempotencyRecord.DeleteOneID(id).Exec(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return fmt.Errorf("delete idempotency record: %w", err)
	}
	return nil
}

// DeleteExpired removes records whose expires_at is before the cutoff.
func (r *Repository) DeleteExpired(ctx context.Context, before time.Time) (int, error) {
	count, err := r.client.IdempotencyRecord.Delete().
		Where(idempotencyrecord.ExpiresAtLT(before)).
		Exec(ctx)
	if err != nil {
		return 0, fmt.Errorf("delete expired idempotency records: %w", err)
	}
	return count, nil
}

func recordFromEnt(record *ent.IdempotencyRecord) *Record {
	if record == nil {
		return nil
	}
	var responseStatus *int
	if record.ResponseStatus != nil {
		value := int(*record.ResponseStatus)
		responseStatus = &value
	}
	var responseBody json.RawMessage
	if len(record.ResponseBody) > 0 {
		responseBody = append(json.RawMessage(nil), record.ResponseBody...)
	}
	return &Record{
		ID:             record.ID,
		Scope:          record.Scope,
		Subject:        record.Subject,
		Key:            record.IdempotencyKey,
		RequestHash:    record.RequestHash,
		Status:         string(record.Status),
		ResponseStatus: responseStatus,
		ResponseBody:   responseBody,
		ExpiresAt:      record.ExpiresAt,
		CreatedAt:      record.CreatedAt,
		UpdatedAt:      record.UpdatedAt,
	}
}
