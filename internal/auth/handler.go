package auth

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/hezbims/kiossku-golang-be/internal/platform/middleware"
	"github.com/hezbims/kiossku-golang-be/internal/platform/response"
)

var idempotencyKeyPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-4[0-9a-fA-F]{3}-[89abAB][0-9a-fA-F]{3}-[0-9a-fA-F]{12}$`)

// Handler is the HTTP boundary for auth endpoints.
type Handler struct {
	service           *Service
	ipLimiter         *middleware.Limiter
	identifierLimiter *middleware.Limiter
}

// NewHandler creates an auth HTTP handler.
func NewHandler(service *Service, ipLimiter, identifierLimiter *middleware.Limiter) *Handler {
	return &Handler{
		service:           service,
		ipLimiter:         ipLimiter,
		identifierLimiter: identifierLimiter,
	}
}

// Register handles POST /api/auth/register.
func (h *Handler) Register(c *gin.Context) {
	rawKey := strings.TrimSpace(c.GetHeader("Idempotency-Key"))
	if !idempotencyKeyPattern.MatchString(rawKey) {
		writeAuthErrors(c, singleError(http.StatusBadRequest, CodeIdempotencyKeyInvalid, "Idempotency-Key header is invalid"))
		return
	}
	key, err := uuid.Parse(rawKey)
	if err != nil {
		writeAuthErrors(c, singleError(http.StatusBadRequest, CodeIdempotencyKeyInvalid, "Idempotency-Key header is invalid"))
		return
	}

	var req RegisterRequest
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
	if err := json.NewDecoder(c.Request.Body).Decode(&req); err != nil {
		writeAuthErrors(c, singleError(http.StatusBadRequest, CodeInvalidRequest, "Request body is invalid"))
		return
	}

	if !h.allowRequest(c, req) {
		writeAuthErrors(c, singleError(http.StatusTooManyRequests, CodeRateLimited, "Too many registration attempts. Please try again later."))
		return
	}

	result, err := h.service.Register(c.Request.Context(), key, req)
	if err != nil {
		var authErr *Error
		if errors.As(err, &authErr) {
			writeAuthErrors(c, authErr)
			return
		}
		writeAuthErrors(c, singleError(http.StatusInternalServerError, CodeInternalError, "Internal server error"))
		return
	}

	response.WriteSuccess(c, http.StatusCreated, result, "Registration successful")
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

func writeAuthErrors(c *gin.Context, err *Error) {
	items := make([]response.ErrorItem, 0, len(err.Errors))
	for _, item := range err.Errors {
		items = append(items, response.ErrorItem{Type: item.Type, Message: item.Message})
	}
	response.WriteErrors(c, err.Status, items)
}
