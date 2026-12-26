package presentation

import (
	"net/http"
	"testing"

	"github.com/hezbims/kiossku-golang-be/internal/auth/shared/domain"
)

func TestEveryErrorCodeHasTranslation(t *testing.T) {
	for _, code := range domain.AllErrorCodes() {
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
	translated := TranslateCode(domain.ErrorCode("UNKNOWN_CODE"))
	if translated.Status != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", translated.Status)
	}
	if len(translated.Items) != 1 || translated.Items[0].Type != string(domain.CodeInternalError) {
		t.Fatalf("unexpected items: %#v", translated.Items)
	}
}

func TestTranslateCodesPreservesOrder(t *testing.T) {
	translated := TranslateCodes([]domain.ErrorCode{domain.CodeEmailAlreadyUsed, domain.CodePhoneNumberAlreadyUsed})
	if translated.Status != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422, got %d", translated.Status)
	}
	if len(translated.Items) != 2 ||
		translated.Items[0].Type != string(domain.CodeEmailAlreadyUsed) ||
		translated.Items[1].Type != string(domain.CodePhoneNumberAlreadyUsed) {
		t.Fatalf("unexpected items: %#v", translated.Items)
	}
}

func TestTranslateCodesEmptyFallsBackToInternalError(t *testing.T) {
	translated := TranslateCodes(nil)
	if translated.Status != http.StatusInternalServerError ||
		len(translated.Items) != 1 ||
		translated.Items[0].Type != string(domain.CodeInternalError) {
		t.Fatalf("unexpected translation: %#v", translated)
	}
}
