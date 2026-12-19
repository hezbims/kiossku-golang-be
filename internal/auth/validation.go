package auth

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
	"unicode/utf8"
)

var (
	emailPattern       = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)
	countryCodePattern = regexp.MustCompile(`^[1-9][0-9]{0,2}$`)
	digitsPattern      = regexp.MustCompile(`^[0-9]+$`)
)

func validateRegister(req RegisterRequest) (RegisterInput, []ErrorCode) {
	var out RegisterInput
	var codes []ErrorCode

	fullName := strings.TrimSpace(req.FullName)
	switch {
	case fullName == "":
		codes = append(codes, CodeFullNameEmpty)
	case utf8.RuneCountInString(fullName) > 100:
		codes = append(codes, CodeFullNameInvalid)
	}
	out.FullName = fullName

	email := strings.ToLower(strings.TrimSpace(req.Email))
	if email == "" || len(email) > 255 || !emailPattern.MatchString(email) {
		codes = append(codes, CodeEmailInvalid)
	}
	out.Email = email

	countryCode := strings.TrimSpace(req.PhoneCountryCode)
	countryCodeValid := countryCodePattern.MatchString(countryCode)
	if !countryCodeValid {
		codes = append(codes, CodePhoneCountryCodeInvalid)
	}

	phoneInput := strings.TrimSpace(req.PhoneNumber)
	phoneDigits, phoneValid := normalizePhoneNumber(phoneInput)
	if !phoneValid {
		codes = append(codes, CodePhoneNumberInvalid)
	}
	if countryCodeValid && phoneValid {
		combined := countryCode + phoneDigits
		if len(combined) > 15 {
			codes = append(codes, CodePhoneNumberInvalid)
		} else {
			out.PhoneE164 = "+" + combined
		}
	}

	passwordBytes := len([]byte(req.Password))
	switch {
	case passwordBytes < 6:
		codes = append(codes, CodePasswordInvalid)
	case passwordBytes > 72:
		codes = append(codes, CodePasswordInvalid)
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

func hashRegister(n RegisterInput) string {
	sum := sha256.Sum256([]byte(
		n.Email + "\x00" + n.FullName + "\x00" + n.PhoneE164 + "\x00" + n.Password,
	))
	return hex.EncodeToString(sum[:])
}
