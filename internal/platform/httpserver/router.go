package httpserver

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/hezbims/kiossku-golang-be/internal/auth"
	"github.com/hezbims/kiossku-golang-be/internal/platform/config"
)

// NewRouter builds the Gin engine with feature routes mounted under the
// configured API base path.
func NewRouter(cfg config.Config, registerHandler *auth.Handler) *gin.Engine {
	router := gin.New()
	router.Use(gin.Logger(), gin.Recovery())
	router.GET("/healthz", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	api := router.Group(cfg.APIBasePath)
	auth.RegisterRoutes(api, registerHandler)
	return router
}
