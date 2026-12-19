package auth

import (
	"errors"
	"net/http"

	"github.com/hezbims/kiossku-golang-be/internal/platform/response"
)

type translatedError struct {
	Status int
	Items  []response.ErrorItem
}

type errorTranslation struct {
	Status  int
	Message string
}

var errorTranslations = map[ErrorCode]errorTranslation{
	CodeFullNameEmpty: {
		Status:  http.StatusUnprocessableEntity,
		Message: "Full name is required",
	},
	CodeFullNameInvalid: {
		Status:  http.StatusUnprocessableEntity,
		Message: "Full name must be at most 100 characters",
	},
	CodeEmailInvalid: {
		Status:  http.StatusUnprocessableEntity,
		Message: "Email is invalid",
	},
	CodeEmailAlreadyUsed: {
		Status:  http.StatusUnprocessableEntity,
		Message: "Email is already used",
	},
	CodePhoneCountryCodeInvalid: {
		Status:  http.StatusUnprocessableEntity,
		Message: "Phone country code is invalid",
	},
	CodePhoneNumberInvalid: {
		Status:  http.StatusUnprocessableEntity,
		Message: "Phone number is invalid",
	},
	CodePhoneNumberAlreadyUsed: {
		Status:  http.StatusUnprocessableEntity,
		Message: "Phone number is already used",
	},
	CodePasswordInvalid: {
		Status:  http.StatusUnprocessableEntity,
		Message: "Password must be between 6 and 72 characters",
	},
	CodeIdempotencyKeyInvalid: {
		Status:  http.StatusBadRequest,
		Message: "Idempotency-Key header is invalid",
	},
	CodeIdempotencyKeyConflict: {
		Status:  http.StatusConflict,
		Message: "Idempotency-Key was already used with different request data",
	},
	CodeIdempotencyInProgress: {
		Status:  http.StatusConflict,
		Message: "Registration with this Idempotency-Key is still in progress",
	},
	CodeInvalidRequest: {
		Status:  http.StatusBadRequest,
		Message: "Request body is invalid",
	},
	CodeRateLimited: {
		Status:  http.StatusTooManyRequests,
		Message: "Too many registration attempts. Please try again later.",
	},
	CodeRegistrationPending: {
		Status:  http.StatusServiceUnavailable,
		Message: "Registration could not be confirmed. Retry with the same Idempotency-Key.",
	},
	CodeRegistrationFailed: {
		Status:  http.StatusUnprocessableEntity,
		Message: "Registration failed",
	},
	CodeInternalError: {
		Status:  http.StatusInternalServerError,
		Message: "Internal server error",
	},
}

func translateCode(code ErrorCode) translatedError {
	translation, ok := errorTranslations[code]
	if !ok {
		code = CodeInternalError
		translation = errorTranslations[CodeInternalError]
	}
	return translatedError{
		Status: translation.Status,
		Items: []response.ErrorItem{{
			Type:    string(code),
			Message: translation.Message,
		}},
	}
}

func translateCodes(codes []ErrorCode) translatedError {
	if len(codes) == 0 {
		return translateCode(CodeInternalError)
	}

	items := make([]response.ErrorItem, 0, len(codes))
	status := http.StatusUnprocessableEntity
	for i, code := range codes {
		translated := translateCode(code)
		if i == 0 {
			status = translated.Status
		}
		items = append(items, translated.Items[0])
	}
	return translatedError{Status: status, Items: items}
}

func translateRegisterError(err error) translatedError {
	var validationErr *ValidationError
	if errors.As(err, &validationErr) {
		return translateCodes(validationErr.Codes)
	}
	if errors.Is(err, ErrRateLimited) {
		return translateCode(CodeRateLimited)
	}
	if errors.Is(err, ErrRegistrationPending) {
		return translateCode(CodeRegistrationPending)
	}
	return translateCode(CodeInternalError)
}
