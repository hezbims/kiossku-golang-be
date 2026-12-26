package register

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/hezbims/kiossku-golang-be/internal/auth/shared/domain"
)

var (
	emailPattern       = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)
	countryCodePattern = regexp.MustCompile(`^[1-9][0-9]{0,2}$`)
	digitsPattern      = regexp.MustCompile(`^[0-9]+$`)
)

func validateRegister(req RegisterRequest) (RegisterInput, []domain.ErrorCode) {
	var out RegisterInput
	var codes []domain.ErrorCode

	fullName := strings.TrimSpace(req.FullName)
	switch {
	case fullName == "":
		codes = append(codes, domain.CodeFullNameEmpty)
	case utf8.RuneCountInString(fullName) > 100:
		codes = append(codes, domain.CodeFullNameInvalid)
	}
	out.FullName = fullName

	email := strings.ToLower(strings.TrimSpace(req.Email))
	if email == "" || len(email) > 255 || !emailPattern.MatchString(email) {
		codes = append(codes, domain.CodeEmailInvalid)
	}
	out.Email = email

	countryCode := strings.TrimSpace(req.PhoneCountryCode)
	countryCodeValid := countryCodePattern.MatchString(countryCode)
	if !countryCodeValid {
		codes = append(codes, domain.CodePhoneCountryCodeInvalid)
	}

	phoneInput := strings.TrimSpace(req.PhoneNumber)
	phoneDigits, phoneValid := normalizePhoneNumber(phoneInput)
	if !phoneValid {
		codes = append(codes, domain.CodePhoneNumberInvalid)
	}
	if countryCodeValid && phoneValid {
		combined := countryCode + phoneDigits
		if len(combined) > 15 {
			codes = append(codes, domain.CodePhoneNumberInvalid)
		} else {
			out.PhoneE164 = "+" + combined
		}
	}

	passwordBytes := len([]byte(req.Password))
	switch {
	case passwordBytes < 6:
		codes = append(codes, domain.CodePasswordInvalid)
	case passwordBytes > 72:
		codes = append(codes, domain.CodePasswordInvalid)
	}
	out.Password = req.Password

	return out, codes
}

func normalizePhoneNumber(value string) (string, bool) {
	var builder strings.Builder
	for _, r := range value {
		switch r {
		case ' ', '-', '(', ')', '.':
			continue
		default:
			if r < '0' || r > '9' {
				return "", false
			}
			builder.WriteRune(r)
		}
	}
	digits := strings.TrimLeft(builder.String(), "0")
	if digits == "" || !digitsPattern.MatchString(digits) {
		return "", false
	}
	if len(digits) < 6 || len(digits) > 15 {
		return "", false
	}
	return digits, true
}
