package register

import (
	"errors"
	"net/http"
	"testing"

	"github.com/hezbims/kiossku-golang-be/internal/auth/shared/domain"
)

func TestTranslateRegisterError(t *testing.T) {
	validation := translateRegisterError(domain.NewValidationError(domain.CodeEmailInvalid))
	if validation.Status != http.StatusUnprocessableEntity ||
		len(validation.Items) != 1 ||
		validation.Items[0].Type != string(domain.CodeEmailInvalid) ||
		validation.Items[0].Message != "Email is invalid" {
		t.Fatalf("unexpected validation translation: %#v", validation)
	}

	pending := translateRegisterError(ErrRegistrationPending)
	if pending.Status != http.StatusServiceUnavailable ||
		len(pending.Items) != 1 ||
		pending.Items[0].Type != string(domain.CodeRegistrationPending) {
		t.Fatalf("unexpected pending translation: %#v", pending)
	}

	internal := translateRegisterError(errors.New("database unavailable"))
	if internal.Status != http.StatusInternalServerError || len(internal.Items) != 0 {
		t.Fatalf("unexpected internal translation: %#v", internal)
	}
}
