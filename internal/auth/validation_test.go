package auth

import "testing"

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

	want := map[string]bool{
		CodeEmailInvalid:            true,
		CodeFullNameEmpty:           true,
		CodePasswordInvalid:         true,
		CodePhoneCountryCodeInvalid: true,
		CodePhoneNumberInvalid:      true,
	}
	for _, item := range items {
		delete(want, item.Type)
	}
	if len(want) != 0 {
		t.Fatalf("missing expected error codes: %#v; got %#v", want, items)
	}
}
