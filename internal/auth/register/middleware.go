package register

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/hezbims/kiossku-golang-be/internal/auth/shared/domain"
	"github.com/hezbims/kiossku-golang-be/internal/auth/shared/presentation"
	"github.com/hezbims/kiossku-golang-be/internal/platform/idempotency"
	"github.com/hezbims/kiossku-golang-be/internal/platform/middleware"
)

const (
	maxIdentifierBodyBytes = 1 << 20

	idempotencyScopeRegister    = "auth.register"
	idempotencySubjectAnonymous = "anonymous"
	registerPendingGrace        = 30 * time.Second
	registerIdempotencyTTL      = 24 * time.Hour
)

// RateLimitIdentifier limits registration requests per email and phone number.
func RateLimitIdentifier(limiter *middleware.Limiter) gin.HandlerFunc {
	return middleware.RateLimitKeys(limiter, identifierKeys)
}

// RegisterIdempotency deduplicates registration requests and reconciles
// pending attempts that may have succeeded without a confirmed response.
func RegisterIdempotency(store idempotency.Store, handler *Handler) gin.HandlerFunc {
	service := handler.service
	return middleware.Idempotency(store, middleware.IdempotencyConfig{
		Scope:        idempotencyScopeRegister,
		Subject:      func(*gin.Context) string { return idempotencySubjectAnonymous },
		TTL:          registerIdempotencyTTL,
		PendingGrace: registerPendingGrace,
		OnPending: func(c *gin.Context, record *idempotency.Record, body []byte) middleware.PendingAction {
			return handlePendingRegistration(c, service, record, body)
		},
	})
}

func handlePendingRegistration(
	c *gin.Context,
	service *Service,
	record *idempotency.Record,
	body []byte,
) middleware.PendingAction {
	var req RegisterRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeTranslated(c, presentation.TranslateCode(domain.CodeInvalidRequest))
		return middleware.PendingKeep
	}

	input, validationCodes := validateRegister(req)
	if len(validationCodes) > 0 {
		writeTranslated(c, presentation.TranslateCodes(validationCodes))
		return middleware.PendingKeep
	}

	result, found, err := service.Reconcile(c.Request.Context(), input.Email, record.ID)
	if err != nil {
		writeRegistrationPending(c)
		return middleware.PendingKeep
	}
	if found {
		writeRegistrationSuccess(c, result)
		return middleware.PendingPersist
	}

	if time.Since(record.UpdatedAt) < registerPendingGrace {
		writeTranslated(c, presentation.TranslateCode(domain.CodeIdempotencyInProgress))
		return middleware.PendingKeep
	}
	return middleware.PendingRetry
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
