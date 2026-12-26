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

	rateLimited := translateRegisterError(ErrRateLimited)
	if rateLimited.Status != http.StatusTooManyRequests ||
		len(rateLimited.Items) != 1 ||
		rateLimited.Items[0].Type != string(domain.CodeRateLimited) {
		t.Fatalf("unexpected rate limited translation: %#v", rateLimited)
	}

	pending := translateRegisterError(ErrRegistrationPending)
	if pending.Status != http.StatusServiceUnavailable ||
		len(pending.Items) != 1 ||
		pending.Items[0].Type != string(domain.CodeRegistrationPending) {
		t.Fatalf("unexpected pending translation: %#v", pending)
	}

	internal := translateRegisterError(errors.New("database unavailable"))
	if internal.Status != http.StatusInternalServerError ||
		len(internal.Items) != 1 ||
		internal.Items[0].Type != string(domain.CodeInternalError) {
		t.Fatalf("unexpected internal translation: %#v", internal)
	}
}
