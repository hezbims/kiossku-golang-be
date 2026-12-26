package register

import (
	"testing"

	"github.com/hezbims/kiossku-golang-be/internal/auth/shared/domain"
)

func TestValidateRegisterValid(t *testing.T) {
	normalized, items := validateRegister(RegisterRequest{
		Email:            " Budi@Example.com ",
		FullName:         " Budi Santoso ",
		Password:         "secret123",
		PhoneCountryCode: "62",
		PhoneNumber:      "0812-3456-7890",
	})
	if len(items) != 0 {
		t.Fatalf("expected no validation errors, got %#v", items)
	}
	if normalized.Email != "budi@example.com" {
		t.Fatalf("unexpected email: %q", normalized.Email)
	}
	if normalized.FullName != "Budi Santoso" {
		t.Fatalf("unexpected full name: %q", normalized.FullName)
	}
	if normalized.PhoneE164 != "+6281234567890" {
		t.Fatalf("unexpected phone_e164: %q", normalized.PhoneE164)
	}
}

func TestValidateRegisterCollectsAllErrors(t *testing.T) {
	_, items := validateRegister(RegisterRequest{
		Email:            "not-an-email",
		FullName:         "   ",
		Password:         "123",
		PhoneCountryCode: "0",
		PhoneNumber:      "abc",
	})

	want := map[domain.ErrorCode]bool{
		domain.CodeEmailInvalid:            true,
		domain.CodeFullNameEmpty:           true,
		domain.CodePasswordInvalid:         true,
		domain.CodePhoneCountryCodeInvalid: true,
		domain.CodePhoneNumberInvalid:      true,
	}
	for _, code := range items {
		delete(want, code)
	}
	if len(want) != 0 {
		t.Fatalf("missing expected error codes: %#v; got %#v", want, items)
	}
}
