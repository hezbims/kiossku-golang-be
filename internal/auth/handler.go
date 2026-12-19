package auth

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/hezbims/kiossku-golang-be/internal/platform/idempotency"
	"github.com/hezbims/kiossku-golang-be/internal/platform/middleware"
	"github.com/hezbims/kiossku-golang-be/internal/platform/response"
)

const (
	idempotencyScopeRegister    = "auth.register"
	idempotencySubjectAnonymous = "anonymous"
	registerPendingGrace        = 30 * time.Second
	registerIdempotencyTTL      = 24 * time.Hour
)

var idempotencyKeyPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-4[0-9a-fA-F]{3}-[89abAB][0-9a-fA-F]{3}-[0-9a-fA-F]{12}$`)

// Handler is the HTTP boundary for auth endpoints.
type Handler struct {
	service           *Service
	idempotencyStore  idempotency.Store
	ipLimiter         *middleware.Limiter
	identifierLimiter *middleware.Limiter
	now               func() time.Time
}

// NewHandler creates an auth HTTP handler.
func NewHandler(service *Service, idem idempotency.Store, ipLimiter, identifierLimiter *middleware.Limiter) *Handler {
	return &Handler{
		service:           service,
		idempotencyStore:  idem,
		ipLimiter:         ipLimiter,
		identifierLimiter: identifierLimiter,
		now:               time.Now,
	}
}

// Register handles POST /api/auth/register.
func (h *Handler) Register(c *gin.Context) {
	rawKey := strings.TrimSpace(c.GetHeader("Idempotency-Key"))
	if !idempotencyKeyPattern.MatchString(rawKey) {
		writeTranslated(c, translateCode(CodeIdempotencyKeyInvalid))
		return
	}
	key, err := uuid.Parse(rawKey)
	if err != nil {
		writeTranslated(c, translateCode(CodeIdempotencyKeyInvalid))
		return
	}

	var req RegisterRequest
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
	if err := json.NewDecoder(c.Request.Body).Decode(&req); err != nil {
		writeTranslated(c, translateCode(CodeInvalidRequest))
		return
	}

	if !h.allowRequest(c, req) {
		writeTranslated(c, translateCode(CodeRateLimited))
		return
	}

	input, validationCodes := validateRegister(req)
	if len(validationCodes) > 0 {
		writeTranslated(c, translateCodes(validationCodes))
		return
	}

	ctx := c.Request.Context()
	requestHash := hashRegister(input)
	now := h.now()

	existing, found, err := h.idempotencyStore.Find(ctx, idempotencyScopeRegister, idempotencySubjectAnonymous, key)
	if err != nil {
		writeInternalError(c)
		return
	}
	if found && !existing.ExpiresAt.Before(now) {
		h.handleExistingRecord(c, existing, requestHash, input, now)
		return
	}

	record, created, err := h.idempotencyStore.Reserve(
		ctx,
		idempotencyScopeRegister,
		idempotencySubjectAnonymous,
		key,
		requestHash,
		now,
		now.Add(registerIdempotencyTTL),
	)
	if err != nil {
		writeInternalError(c)
		return
	}
	if !created {
		h.handleExistingRecord(c, record, requestHash, input, now)
		return
	}

	h.executeSignup(c, record, input, true)
}

func (h *Handler) handleExistingRecord(c *gin.Context, record *idempotency.Record, requestHash string, input RegisterInput, now time.Time) {
	if record.RequestHash != requestHash {
		writeTranslated(c, translateCode(CodeIdempotencyKeyConflict))
		return
	}

	switch record.Status {
	case idempotency.StatusSucceeded, idempotency.StatusFailed:
		writeStoredResponse(c, record)
	case idempotency.StatusPending:
		result, found, err := h.service.Reconcile(c.Request.Context(), input.Email, record.ID)
		if err != nil {
			writeRegistrationPending(c)
			return
		}
		if found {
			h.completeSuccess(c, record.ID, result)
			return
		}

		if now.Sub(record.UpdatedAt) < registerPendingGrace {
			writeTranslated(c, translateCode(CodeIdempotencyInProgress))
			return
		}
		h.executeSignup(c, record, input, false)
	default:
		writeInternalError(c)
	}
}

func (h *Handler) executeSignup(c *gin.Context, record *idempotency.Record, input RegisterInput, checkUniqueness bool) {
	ctx := c.Request.Context()

	if checkUniqueness {
		codes, err := h.service.CheckUniqueness(ctx, input)
		if err != nil {
			writeInternalError(c)
			return
		}
		if len(codes) > 0 {
			h.fail(c, record.ID, translateCodes(codes))
			return
		}
	}

	result, err := h.service.SignUp(ctx, input, record.ID)
	if err == nil {
		h.completeSuccess(c, record.ID, result)
		return
	}

	var validationErr *ValidationError
	switch {
	case errors.As(err, &validationErr):
		// A resumed attempt may be told the email already exists even though the
		// earlier attempt actually created it. Reconcile once more before failing.
		if !checkUniqueness && hasErrorCode(validationErr.Codes, CodeEmailAlreadyUsed) {
			reconciled, found, reconcileErr := h.service.Reconcile(ctx, input.Email, record.ID)
			if reconcileErr != nil {
				writeRegistrationPending(c)
				return
			}
			if found {
				h.completeSuccess(c, record.ID, reconciled)
				return
			}
		}
		h.fail(c, record.ID, translateRegisterError(err))
	case errors.Is(err, ErrRateLimited):
		h.fail(c, record.ID, translateCode(CodeRateLimited))
	case errors.Is(err, ErrRegistrationPending):
		reconciled, found, reconcileErr := h.service.Reconcile(ctx, input.Email, record.ID)
		if reconcileErr != nil || !found {
			writeRegistrationPending(c)
			return
		}
		h.completeSuccess(c, record.ID, reconciled)
	default:
		writeInternalError(c)
	}
}

func (h *Handler) completeSuccess(c *gin.Context, recordID uuid.UUID, result RegisterResult) {
	body, err := response.MarshalSuccess(result, "Registration successful")
	if err != nil {
		writeInternalError(c)
		return
	}
	if err := h.idempotencyStore.MarkSucceeded(c.Request.Context(), recordID, http.StatusCreated, body); err != nil {
		writeRegistrationPending(c)
		return
	}
	c.Data(http.StatusCreated, "application/json; charset=utf-8", body)
}

func (h *Handler) fail(c *gin.Context, recordID uuid.UUID, translated translatedError) {
	body, err := response.MarshalErrors(translated.Items)
	if err != nil {
		writeInternalError(c)
		return
	}
	_ = h.idempotencyStore.MarkFailed(c.Request.Context(), recordID, translated.Status, body)
	c.Data(translated.Status, "application/json; charset=utf-8", body)
}

func writeStoredResponse(c *gin.Context, record *idempotency.Record) {
	if record.ResponseStatus == nil || len(record.ResponseBody) == 0 {
		writeInternalError(c)
		return
	}
	c.Data(*record.ResponseStatus, "application/json; charset=utf-8", record.ResponseBody)
}

func (h *Handler) allowRequest(c *gin.Context, req RegisterRequest) bool {
	if !h.ipLimiter.Allow("ip:" + c.ClientIP()) {
		return false
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	if email != "" && !h.identifierLimiter.Allow("email:"+email) {
		return false
	}
	phone := strings.TrimSpace(req.PhoneCountryCode) + strings.TrimSpace(req.PhoneNumber)
	if phone != "" && !h.identifierLimiter.Allow("phone:"+phone) {
		return false
	}
	return true
}

func hasErrorCode(codes []ErrorCode, want ErrorCode) bool {
	for _, code := range codes {
		if code == want {
			return true
		}
	}
	return false
}

func writeTranslated(c *gin.Context, translated translatedError) {
	response.WriteErrors(c, translated.Status, translated.Items)
}

func writeInternalError(c *gin.Context) {
	writeTranslated(c, translateCode(CodeInternalError))
}

func writeRegistrationPending(c *gin.Context) {
	writeTranslated(c, translateCode(CodeRegistrationPending))
}
