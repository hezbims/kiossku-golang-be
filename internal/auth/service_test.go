package auth

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hezbims/kiossku-golang-be/internal/platform/idempotency"
	"github.com/hezbims/kiossku-golang-be/internal/platform/supabase"
)

func validRegisterRequest() RegisterRequest {
	return RegisterRequest{
		Email:            "budi@example.com",
		FullName:         "Budi Santoso",
		Password:         "secret123",
		PhoneCountryCode: "62",
		PhoneNumber:      "81234567890",
	}
}

func TestRegisterSuccessAndIdempotentRetry(t *testing.T) {
	repo := newFakeRepository()
	idem := newFakeIdempotencyStore()
	userID := uuid.Must(uuid.NewV7())
	provider := &fakeProvider{result: supabase.SignUpResult{
		UserID:                    userID.String(),
		EmailVerificationRequired: true,
	}}
	svc := NewService(repo, idem, provider)
	key := uuid.New()

	result, err := svc.Register(context.Background(), key, validRegisterRequest())
	if err != nil {
		t.Fatalf("register failed: %v", err)
	}
	if result.UserID != userID.String() || !result.EmailVerificationRequired {
		t.Fatalf("unexpected result: %#v", result)
	}
	if provider.calls != 1 {
		t.Fatalf("expected one signup call, got %d", provider.calls)
	}
	if provider.lastInput.PhoneE164 != "+6281234567890" {
		t.Fatalf("unexpected phone passed to supabase: %q", provider.lastInput.PhoneE164)
	}
	if idem.records[key].Status != idempotency.StatusSucceeded {
		t.Fatalf("expected succeeded record, got %#v", idem.records[key])
	}

	retryResult, err := svc.Register(context.Background(), key, validRegisterRequest())
	if err != nil {
		t.Fatalf("idempotent retry failed: %v", err)
	}
	if retryResult.UserID != userID.String() {
		t.Fatalf("unexpected retry result: %#v", retryResult)
	}
	if provider.calls != 1 {
		t.Fatalf("expected no second signup call, got %d", provider.calls)
	}
}

func TestRegisterIdempotencyKeyConflict(t *testing.T) {
	repo := newFakeRepository()
	idem := newFakeIdempotencyStore()
	provider := &fakeProvider{result: supabase.SignUpResult{
		UserID:                    uuid.Must(uuid.NewV7()).String(),
		EmailVerificationRequired: true,
	}}
	svc := NewService(repo, idem, provider)
	key := uuid.New()

	if _, err := svc.Register(context.Background(), key, validRegisterRequest()); err != nil {
		t.Fatalf("register failed: %v", err)
	}

	req := validRegisterRequest()
	req.FullName = "Different Name"
	_, err := svc.Register(context.Background(), key, req)
	var authErr *Error
	if !errors.As(err, &authErr) || authErr.Status != 409 || authErr.Errors[0].Type != CodeIdempotencyKeyConflict {
		t.Fatalf("expected conflict error, got %#v", err)
	}
}

func TestRegisterValidationFailureDoesNotCallProvider(t *testing.T) {
	repo := newFakeRepository()
	idem := newFakeIdempotencyStore()
	provider := &fakeProvider{}
	svc := NewService(repo, idem, provider)
	req := validRegisterRequest()
	req.Email = "invalid"

	_, err := svc.Register(context.Background(), uuid.New(), req)
	var authErr *Error
	if !errors.As(err, &authErr) || authErr.Status != 422 || authErr.Errors[0].Type != CodeEmailInvalid {
		t.Fatalf("expected email validation error, got %#v", err)
	}
	if provider.calls != 0 {
		t.Fatalf("provider should not be called, got %d calls", provider.calls)
	}
}

func TestRegisterAmbiguousErrorReconcilesExistingUser(t *testing.T) {
	repo := newFakeRepository()
	idem := newFakeIdempotencyStore()
	userID := uuid.Must(uuid.NewV7())
	provider := &fakeProvider{err: errors.New("timeout")}
	svc := NewService(repo, idem, provider)
	key := uuid.New()

	if _, err := svc.Register(context.Background(), key, validRegisterRequest()); err == nil {
		t.Fatal("expected pending error")
	}
	record := idem.records[key]
	repo.markerUsers["budi@example.com:"+record.ID.String()] = fakeMarkerUser{
		userID:         userID,
		emailConfirmed: false,
	}

	result, err := svc.Register(context.Background(), key, validRegisterRequest())
	if err != nil {
		t.Fatalf("reconciliation retry failed: %v", err)
	}
	if result.UserID != userID.String() || !result.EmailVerificationRequired {
		t.Fatalf("unexpected reconciled result: %#v", result)
	}
	if provider.calls != 1 {
		t.Fatalf("expected no retry signup when user already exists, got %d", provider.calls)
	}
}

func TestRegisterMapsSupabaseDuplicateEmail(t *testing.T) {
	repo := newFakeRepository()
	idem := newFakeIdempotencyStore()
	provider := &fakeProvider{err: &supabase.APIError{
		StatusCode: 422,
		ErrorCode:  "user_already_exists",
		Message:    "User already exists",
	}}
	svc := NewService(repo, idem, provider)

	_, err := svc.Register(context.Background(), uuid.New(), validRegisterRequest())
	var authErr *Error
	if !errors.As(err, &authErr) || authErr.Status != 422 || authErr.Errors[0].Type != CodeEmailAlreadyUsed {
		t.Fatalf("expected EMAIL_ALREADY_USED, got %#v", err)
	}
}

func TestStalePendingRecordRetriesSignup(t *testing.T) {
	repo := newFakeRepository()
	idem := newFakeIdempotencyStore()
	provider := &fakeProvider{result: supabase.SignUpResult{
		UserID:                    uuid.Must(uuid.NewV7()).String(),
		EmailVerificationRequired: true,
	}}
	svc := NewService(repo, idem, provider)
	svc.pendingGrace = time.Second
	key := uuid.New()
	normalized, _ := validateRegister(validRegisterRequest())
	now := time.Now()
	if _, _, err := idem.Reserve(context.Background(), idempotencyScopeRegister, idempotencySubjectAnonymous, key, hashRegister(normalized), now, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	idem.records[key].UpdatedAt = time.Now().Add(-time.Minute)

	if _, err := svc.Register(context.Background(), key, validRegisterRequest()); err != nil {
		t.Fatalf("stale pending retry failed: %v", err)
	}
	if provider.calls != 1 {
		t.Fatalf("expected retry call, got %d", provider.calls)
	}
}
