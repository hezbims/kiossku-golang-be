package response

import (
	"encoding/json"

	"github.com/gin-gonic/gin"
)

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

// WriteStatus writes only a status code with an empty body. Use it for
// transport-level failures that carry no domain error envelope.
func WriteStatus(c *gin.Context, status int) {
	c.Status(status)
}

// WriteErrors writes the standard validation/domain error envelope.
func WriteErrors(c *gin.Context, status int, errors []ErrorItem) {
	c.JSON(status, errorResponse{Errors: errors})
}

// MarshalSuccess encodes the standard success envelope.
func MarshalSuccess(data any, message string) ([]byte, error) {
	return json.Marshal(successResponse{Data: data, Message: message})
}

// MarshalErrors encodes the standard error envelope.
func MarshalErrors(items []ErrorItem) ([]byte, error) {
	if items == nil {
		items = []ErrorItem{}
	}
	return json.Marshal(errorResponse{Errors: items})
}
