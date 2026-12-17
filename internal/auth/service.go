package auth

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/hezbims/kiossku-golang-be/internal/platform/idempotency"
	"github.com/hezbims/kiossku-golang-be/internal/platform/supabase"
)

const (
	idempotencyScopeRegister    = "auth.register"
	idempotencySubjectAnonymous = "anonymous"
)

// IdentityRepository is the persistence boundary for email/phone lookups and
// reconciliation against Supabase Auth.
type IdentityRepository interface {
	EmailExists(ctx context.Context, email string) (bool, error)
	PhoneExists(ctx context.Context, phoneE164 string) (bool, error)
	FindUserByMarker(ctx context.Context, email, marker string) (uuid.UUID, bool, bool, error)
}

// IdempotencyStore is the generic idempotency persistence boundary.
type IdempotencyStore interface {
	Find(ctx context.Context, scope, subject string, key uuid.UUID) (*idempotency.Record, bool, error)
	Reserve(ctx context.Context, scope, subject string, key uuid.UUID, requestHash string, now, expiresAt time.Time) (*idempotency.Record, bool, error)
	MarkSucceeded(ctx context.Context, id uuid.UUID, status int, body json.RawMessage) error
	MarkFailed(ctx context.Context, id uuid.UUID, status int, body json.RawMessage) error
}

// AuthProvider is the Supabase Auth boundary required by the service.
type AuthProvider interface {
	SignUp(ctx context.Context, input supabase.SignUpInput) (supabase.SignUpResult, error)
}

// Service implements authentication use cases.
type Service struct {
	repo           IdentityRepository
	idempotency    IdempotencyStore
	provider       AuthProvider
	pendingGrace   time.Duration
	idempotencyTTL time.Duration
	now            func() time.Time
}

// NewService creates an auth service.
func NewService(repo IdentityRepository, idem IdempotencyStore, provider AuthProvider) *Service {
	return &Service{
		repo:           repo,
		idempotency:    idem,
		provider:       provider,
		pendingGrace:   30 * time.Second,
		idempotencyTTL: 24 * time.Hour,
		now:            time.Now,
	}
}

// Register validates and registers a new user with idempotency protection.
func (s *Service) Register(ctx context.Context, key uuid.UUID, req RegisterRequest) (RegisterResult, error) {
	normalized, validationItems := validateRegister(req)
	if len(validationItems) > 0 {
		return RegisterResult{}, validationError(validationItems...)
	}

	requestHash := hashRegister(normalized)
	now := s.now()

	existing, found, err := s.idempotency.Find(ctx, idempotencyScopeRegister, idempotencySubjectAnonymous, key)
	if err != nil {
		return RegisterResult{}, singleError(500, CodeInternalError, "Internal server error")
	}
	if found && !existing.ExpiresAt.Before(now) {
		return s.handleExistingRecord(ctx, existing, requestHash, normalized)
	}

	conflictItems, err := s.checkUniqueness(ctx, normalized)
	if err != nil {
		return RegisterResult{}, singleError(500, CodeInternalError, "Internal server error")
	}
	if len(conflictItems) > 0 {
		return RegisterResult{}, validationError(conflictItems...)
	}

	record, created, err := s.idempotency.Reserve(
		ctx,
		idempotencyScopeRegister,
		idempotencySubjectAnonymous,
		key,
		requestHash,
		now,
		now.Add(s.idempotencyTTL),
	)
	if err != nil {
		return RegisterResult{}, singleError(500, CodeInternalError, "Internal server error")
	}
	if !created {
		return s.handleExistingRecord(ctx, record, requestHash, normalized)
	}

	return s.executeSignup(ctx, record, normalized)
}

func (s *Service) checkUniqueness(ctx context.Context, normalized normalizedRegister) ([]ErrorItem, error) {
	var items []ErrorItem

	emailExists, err := s.repo.EmailExists(ctx, normalized.Email)
	if err != nil {
		return nil, err
	}
	if emailExists {
		items = append(items, newItem(CodeEmailAlreadyUsed, "Email is already used"))
	}

	phoneExists, err := s.repo.PhoneExists(ctx, normalized.PhoneE164)
	if err != nil {
		return nil, err
	}
	if phoneExists {
		items = append(items, newItem(CodePhoneNumberAlreadyUsed, "Phone number is already used"))
	}

	return items, nil
}

func (s *Service) handleExistingRecord(ctx context.Context, record *idempotency.Record, requestHash string, normalized normalizedRegister) (RegisterResult, error) {
	if record.RequestHash != requestHash {
		return RegisterResult{}, singleError(409, CodeIdempotencyKeyConflict, "Idempotency-Key was already used with different request data")
	}

	switch record.Status {
	case idempotency.StatusSucceeded:
		return resultFromStoredResponse(record)
	case idempotency.StatusFailed:
		return RegisterResult{}, errorFromStoredResponse(record)
	case idempotency.StatusPending:
		if result, found, err := s.reconcile(ctx, record, normalized); err != nil {
			return RegisterResult{}, singleError(503, CodeRegistrationPending, "Registration could not be confirmed. Retry with the same Idempotency-Key.")
		} else if found {
			return result, nil
		}

		if s.now().Sub(record.UpdatedAt) < s.pendingGrace {
			return RegisterResult{}, singleError(409, CodeIdempotencyInProgress, "Registration with this Idempotency-Key is still in progress")
		}
		return s.executeSignup(ctx, record, normalized)
	default:
		return RegisterResult{}, singleError(500, CodeInternalError, "Internal server error")
	}
}

func (s *Service) executeSignup(ctx context.Context, record *idempotency.Record, normalized normalizedRegister) (RegisterResult, error) {
	result, err := s.provider.SignUp(ctx, supabase.SignUpInput{
		Email:     normalized.Email,
		Password:  normalized.Password,
		FullName:  normalized.FullName,
		PhoneE164: normalized.PhoneE164,
		AttemptID: record.ID.String(),
	})
	if err != nil {
		return s.handleSignupError(ctx, record, normalized, err)
	}

	userID, parseErr := uuid.Parse(result.UserID)
	if parseErr != nil {
		return s.handleAmbiguousSignup(ctx, record, normalized)
	}

	registerResult := RegisterResult{
		UserID:                    userID.String(),
		EmailVerificationRequired: result.EmailVerificationRequired,
	}
	body, marshalErr := marshalSuccessResponse(registerResult)
	if marshalErr != nil {
		return RegisterResult{}, singleError(500, CodeInternalError, "Internal server error")
	}
	if markErr := s.idempotency.MarkSucceeded(ctx, record.ID, 201, body); markErr != nil {
		return RegisterResult{}, singleError(503, CodeRegistrationPending, "Registration could not be confirmed. Retry with the same Idempotency-Key.")
	}

	return registerResult, nil
}

func (s *Service) handleSignupError(ctx context.Context, record *idempotency.Record, normalized normalizedRegister, signupErr error) (RegisterResult, error) {
	var apiErr *supabase.APIError
	isAPIError := errors.As(signupErr, &apiErr)

	// Deterministic duplicate email, including Supabase's obfuscated response.
	if errors.Is(signupErr, supabase.ErrEmailAlreadyUsed) ||
		(isAPIError && (apiErr.ErrorCode == "user_already_exists" || apiErr.ErrorCode == "email_exists")) {
		return s.fail(ctx, record, 422, CodeEmailAlreadyUsed, "Email is already used")
	}

	if isAPIError {
		all := strings.ToLower(apiErr.ErrorCode + " " + apiErr.Message + " " + apiErr.RawBody)
		if strings.Contains(all, CodePhoneNumberAlreadyUsed) || strings.Contains(all, "users_phone_e164_unique_idx") {
			return s.fail(ctx, record, 422, CodePhoneNumberAlreadyUsed, "Phone number is already used")
		}
		if strings.Contains(all, "phone_number_invalid") || strings.Contains(all, "unable to validate phone") {
			return s.fail(ctx, record, 422, CodePhoneNumberInvalid, "Phone number is invalid")
		}
	}

	if isAPIError && apiErr.StatusCode == 429 {
		return s.fail(ctx, record, 429, CodeRateLimited, "Too many registration attempts. Please try again later.")
	}

	if isAPIError && apiErr.StatusCode >= 400 && apiErr.StatusCode < 500 {
		code, message := mapSupabaseValidationError(apiErr)
		return s.fail(ctx, record, 422, code, message)
	}

	// Network errors and 5xx responses are ambiguous: Supabase might have
	// created the user before the response was lost. Reconcile before retrying.
	return s.handleAmbiguousSignup(ctx, record, normalized)
}

func (s *Service) fail(ctx context.Context, record *idempotency.Record, status int, code, message string) (RegisterResult, error) {
	authErr := singleError(status, code, message)
	body, err := marshalErrorResponse(authErr)
	if err == nil {
		_ = s.idempotency.MarkFailed(ctx, record.ID, status, body)
	}
	return RegisterResult{}, authErr
}

func (s *Service) handleAmbiguousSignup(ctx context.Context, record *idempotency.Record, normalized normalizedRegister) (RegisterResult, error) {
	if result, found, err := s.reconcile(ctx, record, normalized); err != nil {
		return RegisterResult{}, singleError(503, CodeRegistrationPending, "Registration could not be confirmed. Retry with the same Idempotency-Key.")
	} else if found {
		return result, nil
	}
	return RegisterResult{}, singleError(503, CodeRegistrationPending, "Registration could not be confirmed. Retry with the same Idempotency-Key.")
}

func (s *Service) reconcile(ctx context.Context, record *idempotency.Record, normalized normalizedRegister) (RegisterResult, bool, error) {
	userID, emailConfirmed, found, err := s.repo.FindUserByMarker(ctx, normalized.Email, record.ID.String())
	if err != nil {
		return RegisterResult{}, false, err
	}
	if !found {
		return RegisterResult{}, false, nil
	}
	result := RegisterResult{
		UserID:                    userID.String(),
		EmailVerificationRequired: !emailConfirmed,
	}
	body, marshalErr := marshalSuccessResponse(result)
	if marshalErr != nil {
		return RegisterResult{}, false, marshalErr
	}
	if markErr := s.idempotency.MarkSucceeded(ctx, record.ID, 201, body); markErr != nil {
		return RegisterResult{}, false, markErr
	}
	return result, true, nil
}

func mapSupabaseValidationError(apiErr *supabase.APIError) (string, string) {
	code := strings.ToLower(apiErr.ErrorCode)
	all := strings.ToLower(apiErr.ErrorCode + " " + apiErr.Message + " " + apiErr.RawBody)

	switch {
	case code == "email_address_invalid" || strings.Contains(all, "unable to validate email"):
		return CodeEmailInvalid, "Email is invalid"
	case code == "phone_number_invalid" || code == "sms_phone_invalid" || strings.Contains(all, "unable to validate phone"):
		return CodePhoneNumberInvalid, "Phone number is invalid"
	case code == "weak_password" || strings.Contains(all, "password"):
		return CodePasswordInvalid, "Password is invalid"
	case strings.Contains(all, CodePhoneNumberAlreadyUsed) || strings.Contains(all, "users_phone_e164_unique_idx"):
		return CodePhoneNumberAlreadyUsed, "Phone number is already used"
	case strings.Contains(all, "email_exists") || strings.Contains(all, "user_already_exists") || strings.Contains(all, "already been registered"):
		return CodeEmailAlreadyUsed, "Email is already used"
	default:
		return CodeRegistrationFailed, "Registration failed"
	}
}

type successResponseBody struct {
	Data    RegisterResult `json:"data"`
	Message string         `json:"message"`
}

type errorBodyItem struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

type errorResponseBody struct {
	Errors []errorBodyItem `json:"errors"`
}

func marshalSuccessResponse(result RegisterResult) (json.RawMessage, error) {
	body, err := json.Marshal(successResponseBody{
		Data:    result,
		Message: "Registration successful",
	})
	if err != nil {
		return nil, err
	}
	return body, nil
}

func marshalErrorResponse(authErr *Error) (json.RawMessage, error) {
	items := make([]errorBodyItem, 0, len(authErr.Errors))
	for _, item := range authErr.Errors {
		items = append(items, errorBodyItem{Type: item.Type, Message: item.Message})
	}
	body, err := json.Marshal(errorResponseBody{Errors: items})
	if err != nil {
		return nil, err
	}
	return body, nil
}

func resultFromStoredResponse(record *idempotency.Record) (RegisterResult, error) {
	if len(record.ResponseBody) == 0 {
		return RegisterResult{}, singleError(500, CodeInternalError, "Internal server error")
	}
	var body successResponseBody
	if err := json.Unmarshal(record.ResponseBody, &body); err != nil {
		return RegisterResult{}, singleError(500, CodeInternalError, "Internal server error")
	}
	if body.Data.UserID == "" {
		return RegisterResult{}, singleError(500, CodeInternalError, "Internal server error")
	}
	return body.Data, nil
}

func errorFromStoredResponse(record *idempotency.Record) *Error {
	status := 422
	if record.ResponseStatus != nil {
		status = *record.ResponseStatus
	}
	var body errorResponseBody
	if len(record.ResponseBody) > 0 && json.Unmarshal(record.ResponseBody, &body) == nil && len(body.Errors) > 0 {
		items := make([]ErrorItem, 0, len(body.Errors))
		for _, item := range body.Errors {
			items = append(items, newItem(item.Type, item.Message))
		}
		return &Error{Status: status, Errors: items}
	}
	return singleError(status, CodeRegistrationFailed, "Registration failed")
}
