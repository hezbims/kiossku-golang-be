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

func validateRegister(req RegisterRequest) (normalizedRegister, []ErrorItem) {
	var out normalizedRegister
	var items []ErrorItem

	fullName := strings.TrimSpace(req.FullName)
	switch {
	case fullName == "":
		items = append(items, newItem(CodeFullNameEmpty, "Full name is required"))
	case utf8.RuneCountInString(fullName) > 100:
		items = append(items, newItem(CodeFullNameInvalid, "Full name must be at most 100 characters"))
	}
	out.FullName = fullName

	email := strings.ToLower(strings.TrimSpace(req.Email))
	if email == "" || len(email) > 255 || !emailPattern.MatchString(email) {
		items = append(items, newItem(CodeEmailInvalid, "Email is invalid"))
	}
	out.Email = email

	countryCode := strings.TrimSpace(req.PhoneCountryCode)
	countryCodeValid := countryCodePattern.MatchString(countryCode)
	if !countryCodeValid {
		items = append(items, newItem(CodePhoneCountryCodeInvalid, "Phone country code is invalid"))
	}

	phoneInput := strings.TrimSpace(req.PhoneNumber)
	phoneDigits, phoneValid := normalizePhoneNumber(phoneInput)
	if !phoneValid {
		items = append(items, newItem(CodePhoneNumberInvalid, "Phone number is invalid"))
	}
	if countryCodeValid && phoneValid {
		combined := countryCode + phoneDigits
		if len(combined) > 15 {
			items = append(items, newItem(CodePhoneNumberInvalid, "Phone number is invalid"))
		} else {
			out.PhoneE164 = "+" + combined
		}
	}

	passwordBytes := len([]byte(req.Password))
	switch {
	case passwordBytes < 6:
		items = append(items, newItem(CodePasswordInvalid, "Password must be at least 6 characters"))
	case passwordBytes > 72:
		items = append(items, newItem(CodePasswordInvalid, "Password must be at most 72 characters"))
	}
	out.Password = req.Password

	return out, items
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

func hashRegister(n normalizedRegister) string {
	sum := sha256.Sum256([]byte(
		n.Email + "\x00" + n.FullName + "\x00" + n.PhoneE164 + "\x00" + n.Password,
	))
	return hex.EncodeToString(sum[:])
}
