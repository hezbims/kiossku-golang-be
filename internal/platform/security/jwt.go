package security

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
)

var (
	// ErrInvalidToken is returned when a token is malformed, has an invalid
	// signature, or fails standard claim validation.
	ErrInvalidToken = errors.New("invalid token")
	// ErrTokenExpired is returned when a token has passed its expiration time.
	ErrTokenExpired = errors.New("token expired")
	// ErrInvalidClaims is returned when a token is structurally verified but
	// its application claims are not acceptable.
	ErrInvalidClaims = errors.New("invalid token claims")
	// ErrVerifierUnavailable is returned when the verification keys cannot be
	// retrieved and no cached key can satisfy the token.
	ErrVerifierUnavailable = errors.New("token verifier unavailable")
)

// Claims is the verified, provider-neutral identity extracted from a token.
type Claims struct {
	Subject     uuid.UUID
	IsAnonymous bool
	Email       string
	SessionID   string
	ExpiresAt   time.Time
}

// TokenVerifier verifies a raw bearer token and returns its claims.
type TokenVerifier interface {
	Verify(ctx context.Context, rawToken string) (Claims, error)
}
