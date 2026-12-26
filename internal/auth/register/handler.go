package register

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/hezbims/kiossku-golang-be/internal/auth/shared/domain"
	"github.com/hezbims/kiossku-golang-be/internal/auth/shared/presentation"
	"github.com/hezbims/kiossku-golang-be/internal/platform/middleware"
	"github.com/hezbims/kiossku-golang-be/internal/platform/response"
)

// Handler is the HTTP boundary for the registration use case.
type Handler struct {
	service *Service
}

// NewHandler creates a registration HTTP handler.
func NewHandler(service *Service) *Handler {
	return &Handler{
		service: service,
	}
}

// Register handles POST /api/auth/register.
func (h *Handler) Register(c *gin.Context) {
	var req RegisterRequest
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
	if err := json.NewDecoder(c.Request.Body).Decode(&req); err != nil {
		middleware.SkipIdempotencyPersistence(c)
		response.WriteStatus(c, http.StatusBadRequest)
		return
	}

	input, validationCodes := validateRegister(req)
	if len(validationCodes) > 0 {
		middleware.SkipIdempotencyPersistence(c)
		writeTranslated(c, presentation.TranslateCodes(validationCodes))
		return
	}

	record := middleware.IdempotencyRecord(c)
	if record == nil {
		writeInternalError(c)
		return
	}

	checkUniqueness := !middleware.IsIdempotencyRetry(c)
	h.executeSignup(c, record.ID, input, checkUniqueness)
}

func (h *Handler) executeSignup(c *gin.Context, attemptID uuid.UUID, input RegisterInput, checkUniqueness bool) {
	ctx := c.Request.Context()

	if checkUniqueness {
		codes, err := h.service.CheckUniqueness(ctx, input)
		if err != nil {
			writeInternalError(c)
			return
		}
		if len(codes) > 0 {
			writeTranslated(c, presentation.TranslateCodes(codes))
			return
		}
	}

	result, err := h.service.SignUp(ctx, input, attemptID)
	if err == nil {
		writeRegistrationSuccess(c, result)
		return
	}

	var validationErr *domain.ValidationError
	switch {
	case errors.As(err, &validationErr):
		// A resumed attempt may be told the email already exists even though the
		// earlier attempt actually created it. Reconcile once more before failing.
		if !checkUniqueness && hasErrorCode(validationErr.Codes, domain.CodeEmailAlreadyUsed) {
			reconciled, found, reconcileErr := h.service.Reconcile(ctx, input.Email, attemptID)
			if reconcileErr != nil {
				writeRegistrationPending(c)
				return
			}
			if found {
				writeRegistrationSuccess(c, reconciled)
				return
			}
		}
		writeTranslated(c, translateRegisterError(err))
	case errors.Is(err, ErrRateLimited):
		response.WriteStatus(c, http.StatusTooManyRequests)
	case errors.Is(err, ErrRegistrationPending):
		reconciled, found, reconcileErr := h.service.Reconcile(ctx, input.Email, attemptID)
		if reconcileErr != nil || !found {
			writeRegistrationPending(c)
			return
		}
		writeRegistrationSuccess(c, reconciled)
	default:
		writeInternalError(c)
	}
}

func writeRegistrationSuccess(c *gin.Context, result RegisterResult) {
	response.WriteSuccess(c, http.StatusCreated, result, "Registration successful")
}

func hasErrorCode(codes []domain.ErrorCode, want domain.ErrorCode) bool {
	for _, code := range codes {
		if code == want {
			return true
		}
	}
	return false
}

func writeTranslated(c *gin.Context, translated presentation.TranslatedError) {
	if len(translated.Items) == 0 {
		response.WriteStatus(c, translated.Status)
		return
	}
	response.WriteErrors(c, translated.Status, translated.Items)
}

func writeInternalError(c *gin.Context) {
	response.WriteStatus(c, http.StatusInternalServerError)
}

func writeRegistrationPending(c *gin.Context) {
	writeTranslated(c, presentation.TranslateCode(domain.CodeRegistrationPending))
}
