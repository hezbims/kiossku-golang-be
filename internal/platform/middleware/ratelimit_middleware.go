package middleware

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/hezbims/kiossku-golang-be/internal/platform/response"
)

// KeyFunc extracts rate limit keys from a request. Empty keys are ignored.
type KeyFunc func(*gin.Context) []string

// RateLimitKeys checks every key returned by keys against the same limiter.
// Paths listed in ignoredPaths are skipped using the matched route pattern.
func RateLimitKeys(limiter *Limiter, keys KeyFunc, ignoredPaths ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		fullPath := c.FullPath()
		for _, ignored := range ignoredPaths {
			if fullPath != "" && fullPath == ignored {
				c.Next()
				return
			}
		}

		for _, key := range keys(c) {
			if key == "" {
				continue
			}
			if !limiter.Allow(key) {
				abortRateLimited(c)
				return
			}
		}

		c.Next()
	}
}

// RateLimitIP limits requests per client IP.
func RateLimitIP(limiter *Limiter, ignoredPaths ...string) gin.HandlerFunc {
	return RateLimitKeys(limiter, func(c *gin.Context) []string {
		return []string{"ip:" + c.ClientIP()}
	}, ignoredPaths...)
}

func abortRateLimited(c *gin.Context) {
	response.WriteErrors(c, http.StatusTooManyRequests, []response.ErrorItem{{
		Type:    "RATE_LIMITED",
		Message: "Too many requests. Please try again later.",
	}})
	c.Abort()
}
