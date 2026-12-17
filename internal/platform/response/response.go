package response

import "github.com/gin-gonic/gin"

// ErrorItem is a single field/domain validation error in the API contract.
type ErrorItem struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

type errorResponse struct {
	Errors []ErrorItem `json:"errors"`
}

type successResponse struct {
	Data    any    `json:"data"`
	Message string `json:"message"`
}

// WriteSuccess writes the standard success envelope.
func WriteSuccess(c *gin.Context, status int, data any, message string) {
	c.JSON(status, successResponse{Data: data, Message: message})
}

// WriteErrors writes the standard validation/domain error envelope.
func WriteErrors(c *gin.Context, status int, errors []ErrorItem) {
	c.JSON(status, errorResponse{Errors: errors})
}
