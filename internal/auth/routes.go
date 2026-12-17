package auth

import "github.com/gin-gonic/gin"

// RegisterRoutes registers auth feature routes on the given router group.
func RegisterRoutes(group *gin.RouterGroup, handler *Handler) {
	group.POST("/auth/register", handler.Register)
}
