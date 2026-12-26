package httpserver

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/hezbims/kiossku-golang-be/internal/platform/config"
	"github.com/hezbims/kiossku-golang-be/internal/platform/middleware"
)

// RateLimiters holds the limiter instances shared by the HTTP routes.
type RateLimiters struct {
	API                *middleware.Limiter
	RegisterIP         *middleware.Limiter
	RegisterIdentifier *middleware.Limiter
}

// NewRouter builds the base Gin engine. Feature routes are registered by the
// composition root under the configured API base path.
func NewRouter(cfg config.Config, limiters RateLimiters) *gin.Engine {
	router := gin.New()
	router.Use(gin.Logger(), gin.Recovery())
	_ = router.SetTrustedProxies(cfg.TrustedProxies)
	router.Use(middleware.RateLimitIP(limiters.API, cfg.RateLimitIgnoredPaths...))

	router.GET("/healthz", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	return router
}
