package auth

import "fmt"

const (
	CodeFullNameEmpty           = "FULL_NAME_EMPTY"
	CodeFullNameInvalid         = "FULL_NAME_INVALID"
	CodeEmailInvalid            = "EMAIL_INVALID"
	CodeEmailAlreadyUsed        = "EMAIL_ALREADY_USED"
	CodePhoneCountryCodeInvalid = "PHONE_COUNTRY_CODE_INVALID"
	CodePhoneNumberInvalid      = "PHONE_NUMBER_INVALID"
	CodePhoneNumberAlreadyUsed  = "PHONE_NUMBER_ALREADY_USED"
	CodePasswordInvalid         = "PASSWORD_INVALID"
	CodeIdempotencyKeyInvalid   = "IDEMPOTENCY_KEY_INVALID"
	CodeIdempotencyKeyConflict  = "IDEMPOTENCY_KEY_CONFLICT"
	CodeIdempotencyInProgress   = "IDEMPOTENCY_IN_PROGRESS"
	CodeInvalidRequest          = "INVALID_REQUEST"
	CodeRateLimited             = "RATE_LIMITED"
	CodeRegistrationPending     = "REGISTRATION_PENDING"
	CodeRegistrationFailed      = "REGISTRATION_FAILED"
	CodeInternalError           = "INTERNAL_ERROR"
)

// ErrorItem is a single contract validation/domain error.
type ErrorItem struct {
	Type    string
	Message string
}

// Error is a typed domain error carrying an HTTP status and contract items.
type Error struct {
	Status int
	Errors []ErrorItem
}

func (e *Error) Error() string {
	if len(e.Errors) == 0 {
		return fmt.Sprintf("auth error with status %d", e.Status)
	}
	return fmt.Sprintf("%s: %s", e.Errors[0].Type, e.Errors[0].Message)
}

func newItem(code, message string) ErrorItem {
	return ErrorItem{Type: code, Message: message}
}

func validationError(items ...ErrorItem) *Error {
	return &Error{Status: 422, Errors: items}
}

func singleError(status int, code, message string) *Error {
	return &Error{Status: status, Errors: []ErrorItem{newItem(code, message)}}
}
