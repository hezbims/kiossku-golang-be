package auth

import (
	"errors"
	"net/http"
	"testing"
)

func TestEveryErrorCodeHasTranslation(t *testing.T) {
	for _, code := range allErrorCodes {
		translation, ok := errorTranslations[code]
		if !ok {
			t.Errorf("missing translation for error code %s", code)
			continue
		}
		if translation.Status < 400 || translation.Status > 599 {
			t.Errorf("error code %s has invalid status %d", code, translation.Status)
		}
		if translation.Message == "" {
			t.Errorf("error code %s has empty message", code)
		}
	}
}

func TestTranslateCodeUnknownFallsBackToInternalError(t *testing.T) {
	translated := translateCode(ErrorCode("UNKNOWN_CODE"))
	if translated.Status != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", translated.Status)
	}
	if len(translated.Items) != 1 || translated.Items[0].Type != string(CodeInternalError) {
		t.Fatalf("unexpected items: %#v", translated.Items)
	}
}

func TestTranslateCodesPreservesOrder(t *testing.T) {
	translated := translateCodes([]ErrorCode{CodeEmailAlreadyUsed, CodePhoneNumberAlreadyUsed})
	if translated.Status != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422, got %d", translated.Status)
	}
	if len(translated.Items) != 2 ||
		translated.Items[0].Type != string(CodeEmailAlreadyUsed) ||
		translated.Items[1].Type != string(CodePhoneNumberAlreadyUsed) {
		t.Fatalf("unexpected items: %#v", translated.Items)
	}
}

func TestTranslateRegisterError(t *testing.T) {
	validation := translateRegisterError(validationError(CodeEmailInvalid))
	if validation.Status != http.StatusUnprocessableEntity ||
		len(validation.Items) != 1 ||
		validation.Items[0].Type != string(CodeEmailInvalid) ||
		validation.Items[0].Message != "Email is invalid" {
		t.Fatalf("unexpected validation translation: %#v", validation)
	}

	rateLimited := translateRegisterError(ErrRateLimited)
	if rateLimited.Status != http.StatusTooManyRequests ||
		len(rateLimited.Items) != 1 ||
		rateLimited.Items[0].Type != string(CodeRateLimited) {
		t.Fatalf("unexpected rate limited translation: %#v", rateLimited)
	}

	pending := translateRegisterError(ErrRegistrationPending)
	if pending.Status != http.StatusServiceUnavailable ||
		len(pending.Items) != 1 ||
		pending.Items[0].Type != string(CodeRegistrationPending) {
		t.Fatalf("unexpected pending translation: %#v", pending)
	}

	internal := translateRegisterError(errors.New("database unavailable"))
	if internal.Status != http.StatusInternalServerError ||
		len(internal.Items) != 1 ||
		internal.Items[0].Type != string(CodeInternalError) {
		t.Fatalf("unexpected internal translation: %#v", internal)
	}
}

func TestTranslateCodesEmptyFallsBackToInternalError(t *testing.T) {
	translated := translateCodes(nil)
	if translated.Status != http.StatusInternalServerError ||
		len(translated.Items) != 1 ||
		translated.Items[0].Type != string(CodeInternalError) {
		t.Fatalf("unexpected translation: %#v", translated)
	}
}
