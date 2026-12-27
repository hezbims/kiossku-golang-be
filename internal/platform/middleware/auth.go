package middleware

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/hezbims/kiossku-golang-be/internal/platform/requestctx"
	"github.com/hezbims/kiossku-golang-be/internal/platform/security"
)

// OptionalAuth verifies the bearer token when present and attaches the
// identity to the request context. Requests without an Authorization header
// continue unauthenticated; a present but invalid token is rejected with 401.
func OptionalAuth(verifier security.TokenVerifier) gin.HandlerFunc {
	return authMiddleware(verifier, false, false)
}

// RequireAuth requires a valid bearer token of any type (anonymous or
// registered) and attaches the identity to the request context.
func RequireAuth(verifier security.TokenVerifier) gin.HandlerFunc {
	return authMiddleware(verifier, true, false)
}

// RequireRegistered requires a valid bearer token belonging to a non-anonymous
// user. Anonymous users receive 403.
func RequireRegistered(verifier security.TokenVerifier) gin.HandlerFunc {
	return authMiddleware(verifier, true, true)
}

func authMiddleware(verifier security.TokenVerifier, required, registeredOnly bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		header := strings.TrimSpace(c.GetHeader("Authorization"))
		if header == "" {
			if required {
				abortWithStatus(c, http.StatusUnauthorized)
				return
			}
			c.Next()
			return
		}

		token, ok := parseBearerToken(header)
		if !ok {
			abortWithStatus(c, http.StatusUnauthorized)
			return
		}
		if verifier == nil {
			abortWithStatus(c, http.StatusServiceUnavailable)
			return
		}

		claims, err := verifier.Verify(c.Request.Context(), token)
		if err != nil {
			if errors.Is(err, security.ErrVerifierUnavailable) {
				abortWithStatus(c, http.StatusServiceUnavailable)
			} else {
				abortWithStatus(c, http.StatusUnauthorized)
			}
			return
		}

		identity := requestctx.Identity{
			UserID: claims.Subject,
			Type:   requestctx.UserTypeRegistered,
		}
		if claims.IsAnonymous {
			identity.Type = requestctx.UserTypeAnonymous
		}
		if registeredOnly && identity.IsAnonymous() {
			abortWithStatus(c, http.StatusForbidden)
			return
		}

		ctx := requestctx.WithIdentity(c.Request.Context(), identity)
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	}
}

func parseBearerToken(header string) (string, bool) {
	parts := strings.Fields(header)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || parts[1] == "" {
		return "", false
	}
	return parts[1], true
}
