package auth

import (
	"github.com/gin-gonic/gin"

	"github.com/hezbims/kiossku-golang-be/internal/platform/idempotency"
	"github.com/hezbims/kiossku-golang-be/internal/platform/middleware"
)

// RegisterRoutes registers auth feature routes on the given router group.
func RegisterRoutes(
	group *gin.RouterGroup,
	handler *Handler,
	idem idempotency.Store,
	registerIPLimiter, identifierLimiter *middleware.Limiter,
) {
	group.POST(
		"/auth/register",
		middleware.RateLimitIP(registerIPLimiter),
		RateLimitIdentifier(identifierLimiter),
		RegisterIdempotency(idem, handler.service),
		handler.Register,
	)
}
