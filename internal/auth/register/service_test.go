package register

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/hezbims/kiossku-golang-be/internal/auth/shared/domain"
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

func validRegisterInput() RegisterInput {
	return RegisterInput{
		Email:     "budi@example.com",
		FullName:  "Budi Santoso",
		Password:  "secret123",
		PhoneE164: "+6281234567890",
	}
}

func TestCheckUniquenessReportsConflicts(t *testing.T) {
	repo := newFakeRepository()
	repo.emailExists = true
	repo.phoneExists = true
	svc := NewService(repo, &fakeProvider{})

	items, err := svc.CheckUniqueness(context.Background(), validRegisterInput())
	if err != nil {
		t.Fatalf("check uniqueness failed: %v", err)
	}
	if len(items) != 2 || items[0] != domain.CodeEmailAlreadyUsed || items[1] != domain.CodePhoneNumberAlreadyUsed {
		t.Fatalf("unexpected codes: %#v", items)
	}
}

func TestSignUpSuccess(t *testing.T) {
	repo := newFakeRepository()
	userID := uuid.Must(uuid.NewV7())
	provider := &fakeProvider{result: supabase.SignUpResult{
		UserID:                    userID.String(),
		EmailVerificationRequired: true,
	}}
	svc := NewService(repo, provider)
	attemptID := uuid.Must(uuid.NewV7())

	result, err := svc.SignUp(context.Background(), validRegisterInput(), attemptID)
	if err != nil {
		t.Fatalf("signup failed: %v", err)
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
	if provider.lastInput.AttemptID != attemptID.String() {
		t.Fatalf("unexpected attempt id: %q", provider.lastInput.AttemptID)
	}
}

func TestSignUpMapsProviderErrors(t *testing.T) {
	userID := uuid.Must(uuid.NewV7()).String()
	tests := []struct {
		name        string
		providerErr error
		wantCode    domain.ErrorCode
		wantErr     error
	}{
		{
			name:        "obfuscated duplicate email",
			providerErr: supabase.ErrEmailAlreadyUsed,
			wantCode:    domain.CodeEmailAlreadyUsed,
		},
		{
			name: "api duplicate email",
			providerErr: &supabase.APIError{
				StatusCode: 422,
				ErrorCode:  "user_already_exists",
				Message:    "User already exists",
			},
			wantCode: domain.CodeEmailAlreadyUsed,
		},
		{
			name: "api invalid email",
			providerErr: &supabase.APIError{
				StatusCode: 400,
				ErrorCode:  "email_address_invalid",
				Message:    "Invalid email",
			},
			wantCode: domain.CodeEmailInvalid,
		},
		{
			name: "provider rate limited",
			providerErr: &supabase.APIError{
				StatusCode: 429,
				Message:    "Too many requests",
			},
			wantErr: ErrRateLimited,
		},
		{
			name:        "network error is ambiguous",
			providerErr: errors.New("timeout"),
			wantErr:     ErrRegistrationPending,
		},
		{
			name: "server error is ambiguous",
			providerErr: &supabase.APIError{
				StatusCode: 502,
				Message:    "Bad gateway",
			},
			wantErr: ErrRegistrationPending,
		},
		{
			name:        "unparseable user id is ambiguous",
			providerErr: nil,
			wantErr:     ErrRegistrationPending,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := newFakeRepository()
			provider := &fakeProvider{
				err: tc.providerErr,
				result: supabase.SignUpResult{
					UserID: userID,
				},
			}
			if tc.name == "unparseable user id is ambiguous" {
				provider.result.UserID = "not-a-uuid"
			}
			svc := NewService(repo, provider)

			_, err := svc.SignUp(context.Background(), validRegisterInput(), uuid.New())
			if err == nil {
				t.Fatal("expected error")
			}
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("expected %v, got %v", tc.wantErr, err)
				}
				return
			}
			var validationErr *domain.ValidationError
			if !errors.As(err, &validationErr) {
				t.Fatalf("expected validation error, got %v", err)
			}
			if len(validationErr.Codes) == 0 || validationErr.Codes[0] != tc.wantCode {
				t.Fatalf("expected code %s, got %#v", tc.wantCode, validationErr.Codes)
			}
		})
	}
}

func TestReconcileFindsAttemptUser(t *testing.T) {
	repo := newFakeRepository()
	userID := uuid.Must(uuid.NewV7())
	attemptID := uuid.Must(uuid.NewV7())
	repo.markerUsers["budi@example.com:"+attemptID.String()] = fakeMarkerUser{
		userID:         userID,
		emailConfirmed: false,
	}
	svc := NewService(repo, &fakeProvider{})

	result, found, err := svc.Reconcile(context.Background(), "budi@example.com", attemptID)
	if err != nil {
		t.Fatalf("reconcile failed: %v", err)
	}
	if !found {
		t.Fatal("expected user to be found")
	}
	if result.UserID != userID.String() || !result.EmailVerificationRequired {
		t.Fatalf("unexpected result: %#v", result)
	}
}

func TestReconcileReturnsNotFound(t *testing.T) {
	svc := NewService(newFakeRepository(), &fakeProvider{})

	_, found, err := svc.Reconcile(context.Background(), "budi@example.com", uuid.New())
	if err != nil {
		t.Fatalf("reconcile failed: %v", err)
	}
	if found {
		t.Fatal("expected no user")
	}
}
