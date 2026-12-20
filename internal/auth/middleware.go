package auth

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/hezbims/kiossku-golang-be/internal/platform/middleware"
)

const maxIdentifierBodyBytes = 1 << 20

// RateLimitIdentifier limits registration requests per email and phone number.
func RateLimitIdentifier(limiter *middleware.Limiter) gin.HandlerFunc {
	return middleware.RateLimitKeys(limiter, identifierKeys)
}

func identifierKeys(c *gin.Context) []string {
	if c.Request.Body == nil {
		return nil
	}

	body, err := io.ReadAll(io.LimitReader(c.Request.Body, maxIdentifierBodyBytes+1))
	c.Request.Body = io.NopCloser(bytes.NewReader(body))
	if err != nil || len(body) > maxIdentifierBodyBytes {
		return nil
	}

	var payload struct {
		Email            string `json:"email"`
		PhoneCountryCode string `json:"phone_country_code"`
		PhoneNumber      string `json:"phone_number"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil
	}

	keys := make([]string, 0, 2)
	email := strings.ToLower(strings.TrimSpace(payload.Email))
	if email != "" {
		keys = append(keys, "email:"+email)
	}
	phone := strings.TrimSpace(payload.PhoneCountryCode) + strings.TrimSpace(payload.PhoneNumber)
	if phone != "" {
		keys = append(keys, "phone:"+phone)
	}
	return keys
}
