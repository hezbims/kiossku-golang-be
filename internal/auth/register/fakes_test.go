package register

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/hezbims/kiossku-golang-be/internal/platform/idempotency"
	"github.com/hezbims/kiossku-golang-be/internal/platform/supabase"
)

type fakeRepository struct {
	mu            sync.Mutex
	emailExists   bool
	phoneExists   bool
	markerUsers   map[string]fakeMarkerUser
	markerMisses  int
	findMarkerErr error
}

type fakeMarkerUser struct {
	userID         uuid.UUID
	emailConfirmed bool
}

func newFakeRepository() *fakeRepository {
	return &fakeRepository{markerUsers: make(map[string]fakeMarkerUser)}
}

func (r *fakeRepository) EmailExists(context.Context, string) (bool, error) {
	return r.emailExists, nil
}

func (r *fakeRepository) PhoneExists(context.Context, string) (bool, error) {
	return r.phoneExists, nil
}

func (r *fakeRepository) FindUserByMarker(_ context.Context, email, marker string) (uuid.UUID, bool, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.findMarkerErr != nil {
		return uuid.Nil, false, false, r.findMarkerErr
	}
	if r.markerMisses > 0 {
		r.markerMisses--
		return uuid.Nil, false, false, nil
	}
	user, ok := r.markerUsers[email+":"+marker]
	if !ok {
		return uuid.Nil, false, false, nil
	}
	return user.userID, user.emailConfirmed, true, nil
}

type fakeIdempotencyStore struct {
	mu      sync.Mutex
	records map[uuid.UUID]*idempotency.Record
}

func newFakeIdempotencyStore() *fakeIdempotencyStore {
	return &fakeIdempotencyStore{records: make(map[uuid.UUID]*idempotency.Record)}
}

func (s *fakeIdempotencyStore) Find(_ context.Context, scope, subject string, key uuid.UUID) (*idempotency.Record, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.records[key]
	if !ok || record.Scope != scope || record.Subject != subject {
		return nil, false, nil
	}
	copyRecord := *record
	return &copyRecord, true, nil
}

func (s *fakeIdempotencyStore) Reserve(_ context.Context, scope, subject string, key uuid.UUID, requestHash string, now, expiresAt time.Time) (*idempotency.Record, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if existing, ok := s.records[key]; ok && !existing.ExpiresAt.Before(now) {
		copyRecord := *existing
		return &copyRecord, false, nil
	}
	record := &idempotency.Record{
		ID:          uuid.Must(uuid.NewV7()),
		Scope:       scope,
		Subject:     subject,
		Key:         key,
		RequestHash: requestHash,
		Status:      idempotency.StatusPending,
		ExpiresAt:   expiresAt,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	s.records[key] = record
	copyRecord := *record
	return &copyRecord, true, nil
}

func (s *fakeIdempotencyStore) MarkSucceeded(_ context.Context, id uuid.UUID, status int, body json.RawMessage) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, record := range s.records {
		if record.ID == id {
			record.Status = idempotency.StatusSucceeded
			record.ResponseStatus = &status
			record.ResponseBody = append(json.RawMessage(nil), body...)
			record.UpdatedAt = time.Now()
		}
	}
	return nil
}

func (s *fakeIdempotencyStore) MarkFailed(_ context.Context, id uuid.UUID, status int, body json.RawMessage) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, record := range s.records {
		if record.ID == id {
			record.Status = idempotency.StatusFailed
			record.ResponseStatus = &status
			record.ResponseBody = append(json.RawMessage(nil), body...)
			record.UpdatedAt = time.Now()
		}
	}
	return nil
}

func (s *fakeIdempotencyStore) Delete(_ context.Context, id uuid.UUID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for key, record := range s.records {
		if record.ID == id {
			delete(s.records, key)
		}
	}
	return nil
}

type fakeProvider struct {
	mu        sync.Mutex
	calls     int
	result    supabase.SignUpResult
	err       error
	lastInput supabase.SignUpInput
}

func (p *fakeProvider) SignUp(_ context.Context, input supabase.SignUpInput) (supabase.SignUpResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls++
	p.lastInput = input
	return p.result, p.err
}
