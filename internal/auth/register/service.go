package register

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"

	"github.com/hezbims/kiossku-golang-be/internal/auth/shared/domain"
	"github.com/hezbims/kiossku-golang-be/internal/platform/supabase"
)

// IdentityRepository is the persistence boundary for email/phone lookups and
// reconciliation against Supabase Auth.
type IdentityRepository interface {
	EmailExists(ctx context.Context, email string) (bool, error)
	PhoneExists(ctx context.Context, phoneE164 string) (bool, error)
	FindUserByMarker(ctx context.Context, email, marker string) (uuid.UUID, bool, bool, error)
}

// AuthProvider is the Supabase Auth boundary required by the service.
type AuthProvider interface {
	SignUp(ctx context.Context, input supabase.SignUpInput) (supabase.SignUpResult, error)
}

// Service implements authentication domain operations.
type Service struct {
	repo     IdentityRepository
	provider AuthProvider
}

// NewService creates an auth service.
func NewService(repo IdentityRepository, provider AuthProvider) *Service {
	return &Service{
		repo:     repo,
		provider: provider,
	}
}

// CheckUniqueness checks whether the email or phone is already in use.
func (s *Service) CheckUniqueness(ctx context.Context, input RegisterInput) ([]domain.ErrorCode, error) {
	var codes []domain.ErrorCode

	emailExists, err := s.repo.EmailExists(ctx, input.Email)
	if err != nil {
		return nil, err
	}
	if emailExists {
		codes = append(codes, domain.CodeEmailAlreadyUsed)
	}

	phoneExists, err := s.repo.PhoneExists(ctx, input.PhoneE164)
	if err != nil {
		return nil, err
	}
	if phoneExists {
		codes = append(codes, domain.CodePhoneNumberAlreadyUsed)
	}

	return codes, nil
}

// SignUp registers a user with the auth provider. attemptID is attached to the
// provider metadata so an ambiguous outcome can be reconciled later.
func (s *Service) SignUp(ctx context.Context, input RegisterInput, attemptID uuid.UUID) (RegisterResult, error) {
	result, err := s.provider.SignUp(ctx, supabase.SignUpInput{
		Email:     input.Email,
		Password:  input.Password,
		FullName:  input.FullName,
		PhoneE164: input.PhoneE164,
		AttemptID: attemptID.String(),
	})
	if err != nil {
		return RegisterResult{}, mapSignupError(err)
	}

	userID, parseErr := uuid.Parse(result.UserID)
	if parseErr != nil {
		return RegisterResult{}, ErrRegistrationPending
	}

	return RegisterResult{
		UserID:                    userID.String(),
		EmailVerificationRequired: result.EmailVerificationRequired,
	}, nil
}

// Reconcile looks up a user created by a specific signup attempt.
func (s *Service) Reconcile(ctx context.Context, email string, attemptID uuid.UUID) (RegisterResult, bool, error) {
	userID, emailConfirmed, found, err := s.repo.FindUserByMarker(ctx, email, attemptID.String())
	if err != nil {
		return RegisterResult{}, false, err
	}
	if !found {
		return RegisterResult{}, false, nil
	}
	return RegisterResult{
		UserID:                    userID.String(),
		EmailVerificationRequired: !emailConfirmed,
	}, true, nil
}

func mapSignupError(signupErr error) error {
	var apiErr *supabase.APIError
	isAPIError := errors.As(signupErr, &apiErr)

	// Deterministic duplicate email, including Supabase's obfuscated response.
	if errors.Is(signupErr, supabase.ErrEmailAlreadyUsed) ||
		(isAPIError && (apiErr.ErrorCode == "user_already_exists" || apiErr.ErrorCode == "email_exists")) {
		return domain.NewValidationError(domain.CodeEmailAlreadyUsed)
	}

	if isAPIError {
		all := strings.ToLower(apiErr.ErrorCode + " " + apiErr.Message + " " + apiErr.RawBody)
		if strings.Contains(all, string(domain.CodePhoneNumberAlreadyUsed)) || strings.Contains(all, "users_phone_e164_unique_idx") {
			return domain.NewValidationError(domain.CodePhoneNumberAlreadyUsed)
		}
		if strings.Contains(all, "phone_number_invalid") || strings.Contains(all, "unable to validate phone") {
			return domain.NewValidationError(domain.CodePhoneNumberInvalid)
		}
	}

	if isAPIError && apiErr.StatusCode == 429 {
		return ErrRateLimited
	}

	if isAPIError && apiErr.StatusCode >= 400 && apiErr.StatusCode < 500 {
		return domain.NewValidationError(mapSupabaseValidationError(apiErr))
	}

	// Network errors and 5xx responses are ambiguous: Supabase might have
	// created the user before the response was lost.
	return ErrRegistrationPending
}

func mapSupabaseValidationError(apiErr *supabase.APIError) domain.ErrorCode {
	code := strings.ToLower(apiErr.ErrorCode)
	all := strings.ToLower(apiErr.ErrorCode + " " + apiErr.Message + " " + apiErr.RawBody)

	switch {
	case code == "email_address_invalid" || strings.Contains(all, "unable to validate email"):
		return domain.CodeEmailInvalid
	case code == "phone_number_invalid" || code == "sms_phone_invalid" || strings.Contains(all, "unable to validate phone"):
		return domain.CodePhoneNumberInvalid
	case code == "weak_password" || strings.Contains(all, "password"):
		return domain.CodePasswordInvalid
	case strings.Contains(all, string(domain.CodePhoneNumberAlreadyUsed)) || strings.Contains(all, "users_phone_e164_unique_idx"):
		return domain.CodePhoneNumberAlreadyUsed
	case strings.Contains(all, "email_exists") || strings.Contains(all, "user_already_exists") || strings.Contains(all, "already been registered"):
		return domain.CodeEmailAlreadyUsed
	default:
		return domain.CodeRegistrationFailed
	}
}
