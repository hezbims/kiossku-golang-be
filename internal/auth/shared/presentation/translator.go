package presentation

import (
	"net/http"

	"github.com/hezbims/kiossku-golang-be/internal/auth/shared/domain"
	"github.com/hezbims/kiossku-golang-be/internal/platform/response"
)

// TranslatedError is a domain error rendered as an HTTP status and error items.
type TranslatedError struct {
	Status int
	Items  []response.ErrorItem
}

type errorTranslation struct {
	Status  int
	Message string
}

var errorTranslations = map[domain.ErrorCode]errorTranslation{
	domain.CodeFullNameEmpty: {
		Status:  http.StatusUnprocessableEntity,
		Message: "Full name is required",
	},
	domain.CodeFullNameInvalid: {
		Status:  http.StatusUnprocessableEntity,
		Message: "Full name must be at most 100 characters",
	},
	domain.CodeEmailInvalid: {
		Status:  http.StatusUnprocessableEntity,
		Message: "Email is invalid",
	},
	domain.CodeEmailAlreadyUsed: {
		Status:  http.StatusUnprocessableEntity,
		Message: "Email is already used",
	},
	domain.CodePhoneCountryCodeInvalid: {
		Status:  http.StatusUnprocessableEntity,
		Message: "Phone country code is invalid",
	},
	domain.CodePhoneNumberInvalid: {
		Status:  http.StatusUnprocessableEntity,
		Message: "Phone number is invalid",
	},
	domain.CodePhoneNumberAlreadyUsed: {
		Status:  http.StatusUnprocessableEntity,
		Message: "Phone number is already used",
	},
	domain.CodePasswordInvalid: {
		Status:  http.StatusUnprocessableEntity,
		Message: "Password must be between 6 and 72 characters",
	},
	domain.CodeIdempotencyKeyInvalid: {
		Status:  http.StatusBadRequest,
		Message: "Idempotency-Key header is invalid",
	},
	domain.CodeIdempotencyKeyConflict: {
		Status:  http.StatusConflict,
		Message: "Idempotency-Key was already used with different request data",
	},
	domain.CodeIdempotencyInProgress: {
		Status:  http.StatusConflict,
		Message: "Registration with this Idempotency-Key is still in progress",
	},
	domain.CodeInvalidRequest: {
		Status:  http.StatusBadRequest,
		Message: "Request body is invalid",
	},
	domain.CodeRateLimited: {
		Status:  http.StatusTooManyRequests,
		Message: "Too many registration attempts. Please try again later.",
	},
	domain.CodeRegistrationPending: {
		Status:  http.StatusServiceUnavailable,
		Message: "Registration could not be confirmed. Retry with the same Idempotency-Key.",
	},
	domain.CodeRegistrationFailed: {
		Status:  http.StatusUnprocessableEntity,
		Message: "Registration failed",
	},
	domain.CodeInternalError: {
		Status:  http.StatusInternalServerError,
		Message: "Internal server error",
	},
}

// TranslateCode maps a domain error code to an HTTP status and error item.
// Unknown codes fall back to INTERNAL_ERROR/500.
func TranslateCode(code domain.ErrorCode) TranslatedError {
	translation, ok := errorTranslations[code]
	if !ok {
		code = domain.CodeInternalError
		translation = errorTranslations[domain.CodeInternalError]
	}
	return TranslatedError{
		Status: translation.Status,
		Items: []response.ErrorItem{{
			Type:    string(code),
			Message: translation.Message,
		}},
	}
}

// TranslateCodes maps multiple domain error codes, preserving their order.
func TranslateCodes(codes []domain.ErrorCode) TranslatedError {
	if len(codes) == 0 {
		return TranslateCode(domain.CodeInternalError)
	}

	items := make([]response.ErrorItem, 0, len(codes))
	status := http.StatusUnprocessableEntity
	for i, code := range codes {
		translated := TranslateCode(code)
		if i == 0 {
			status = translated.Status
		}
		items = append(items, translated.Items[0])
	}
	return TranslatedError{Status: status, Items: items}
}
