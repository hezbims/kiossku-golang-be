package auth

import (
	"errors"
	"fmt"
)

// ErrorCode is a stable, typed API error code produced by the domain.
type ErrorCode string

const (
	CodeFullNameEmpty           ErrorCode = "FULL_NAME_EMPTY"
	CodeFullNameInvalid         ErrorCode = "FULL_NAME_INVALID"
	CodeEmailInvalid            ErrorCode = "EMAIL_INVALID"
	CodeEmailAlreadyUsed        ErrorCode = "EMAIL_ALREADY_USED"
	CodePhoneCountryCodeInvalid ErrorCode = "PHONE_COUNTRY_CODE_INVALID"
	CodePhoneNumberInvalid      ErrorCode = "PHONE_NUMBER_INVALID"
	CodePhoneNumberAlreadyUsed  ErrorCode = "PHONE_NUMBER_ALREADY_USED"
	CodePasswordInvalid         ErrorCode = "PASSWORD_INVALID"
	CodeIdempotencyKeyInvalid   ErrorCode = "IDEMPOTENCY_KEY_INVALID"
	CodeIdempotencyKeyConflict  ErrorCode = "IDEMPOTENCY_KEY_CONFLICT"
	CodeIdempotencyInProgress   ErrorCode = "IDEMPOTENCY_IN_PROGRESS"
	CodeInvalidRequest          ErrorCode = "INVALID_REQUEST"
	CodeRateLimited             ErrorCode = "RATE_LIMITED"
	CodeRegistrationPending     ErrorCode = "REGISTRATION_PENDING"
	CodeRegistrationFailed      ErrorCode = "REGISTRATION_FAILED"
	CodeInternalError           ErrorCode = "INTERNAL_ERROR"
)

var allErrorCodes = []ErrorCode{
	CodeFullNameEmpty,
	CodeFullNameInvalid,
	CodeEmailInvalid,
	CodeEmailAlreadyUsed,
	CodePhoneCountryCodeInvalid,
	CodePhoneNumberInvalid,
	CodePhoneNumberAlreadyUsed,
	CodePasswordInvalid,
	CodeIdempotencyKeyInvalid,
	CodeIdempotencyKeyConflict,
	CodeIdempotencyInProgress,
	CodeInvalidRequest,
	CodeRateLimited,
	CodeRegistrationPending,
	CodeRegistrationFailed,
	CodeInternalError,
}

// ValidationError represents one or more deterministic domain validation
// failures. It carries codes only, with no transport or presentation concerns.
type ValidationError struct {
	Codes []ErrorCode
}

func (e *ValidationError) Error() string {
	if len(e.Codes) == 0 {
		return "validation error"
	}
	return fmt.Sprintf("validation error: %s", e.Codes[0])
}

var (
	// ErrRateLimited indicates the auth provider throttled the registration attempt.
	ErrRateLimited = errors.New("registration rate limited")
	// ErrRegistrationPending indicates the signup outcome could not be confirmed.
	ErrRegistrationPending = errors.New("registration pending")
)

func validationError(codes ...ErrorCode) *ValidationError {
	return &ValidationError{Codes: codes}
}
