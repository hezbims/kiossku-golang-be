package auth

import (
	"github.com/gin-gonic/gin"

	"github.com/hezbims/kiossku-golang-be/internal/auth/register"
	"github.com/hezbims/kiossku-golang-be/internal/platform/idempotency"
	"github.com/hezbims/kiossku-golang-be/internal/platform/middleware"
)

// RegisterRoutes registers auth feature routes on the given router group.
func RegisterRoutes(
	group *gin.RouterGroup,
	handler *register.Handler,
	idem idempotency.Store,
	registerIPLimiter, identifierLimiter *middleware.Limiter,
) {
	group.POST(
		"/auth/register",
		middleware.RateLimitIP(registerIPLimiter),
		register.RateLimitIdentifier(identifierLimiter),
		register.RegisterIdempotency(idem, handler),
		handler.Register,
	)
}
