package security

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

const (
	supabaseJWTAudience    = "authenticated"
	supabaseJWTAuthRole    = "authenticated"
	defaultVerifierLeeway  = 30 * time.Second
	supabaseAlgorithmES256 = "ES256"
	supabaseAlgorithmRS256 = "RS256"
)

// VerifierConfig configures SupabaseJWTVerifier.
type VerifierConfig struct {
	JWKSURL            string
	Issuer             string
	HTTPClient         *http.Client
	Now                func() time.Time
	CacheTTL           time.Duration
	MinRefreshInterval time.Duration
	Leeway             time.Duration
}

// SupabaseJWTVerifier verifies Supabase Auth access tokens locally using the
// project's JWKS endpoint.
type SupabaseJWTVerifier struct {
	parser *jwt.Parser
	jwks   *jwksCache
}

var _ TokenVerifier = (*SupabaseJWTVerifier)(nil)

// NewSupabaseJWTVerifier builds a verifier for Supabase access tokens. Tokens
// must be signed with ES256 or RS256, carry the configured issuer, and have
// audience and role "authenticated".
func NewSupabaseJWTVerifier(cfg VerifierConfig) (*SupabaseJWTVerifier, error) {
	jwksURL := strings.TrimSpace(cfg.JWKSURL)
	if jwksURL == "" {
		return nil, errors.New("jwks url is required")
	}
	parsedURL, err := url.Parse(jwksURL)
	if err != nil || (parsedURL.Scheme != "https" && parsedURL.Scheme != "http") || parsedURL.Host == "" {
		return nil, fmt.Errorf("jwks url %q must be an absolute http(s) url", jwksURL)
	}

	issuer := strings.TrimSpace(cfg.Issuer)
	if issuer == "" {
		return nil, errors.New("issuer is required")
	}

	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	leeway := cfg.Leeway
	if leeway <= 0 {
		leeway = defaultVerifierLeeway
	}

	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: defaultJWKSRequestTimeout}
	}

	parser := jwt.NewParser(
		jwt.WithValidMethods([]string{supabaseAlgorithmES256, supabaseAlgorithmRS256}),
		jwt.WithIssuer(issuer),
		jwt.WithAudience(supabaseJWTAudience),
		jwt.WithExpirationRequired(),
		jwt.WithLeeway(leeway),
		jwt.WithTimeFunc(now),
	)

	return &SupabaseJWTVerifier{
		parser: parser,
		jwks: newJWKSCache(
			jwksURL,
			client,
			now,
			cfg.CacheTTL,
			cfg.MinRefreshInterval,
		),
	}, nil
}

type supabaseClaims struct {
	jwt.RegisteredClaims
	Email       string `json:"email"`
	Role        string `json:"role"`
	SessionID   string `json:"session_id"`
	IsAnonymous *bool  `json:"is_anonymous"`
	AppMetadata struct {
		Provider string `json:"provider"`
	} `json:"app_metadata"`
}

// Verify validates rawToken and returns its identity claims.
func (v *SupabaseJWTVerifier) Verify(ctx context.Context, rawToken string) (Claims, error) {
	tokenString := strings.TrimSpace(rawToken)
	if tokenString == "" {
		return Claims{}, fmt.Errorf("%w: empty token", ErrInvalidToken)
	}
	if ctx == nil {
		ctx = context.Background()
	}

	parsedClaims := &supabaseClaims{}
	token, err := v.parser.ParseWithClaims(tokenString, parsedClaims, func(t *jwt.Token) (any, error) {
		kid, _ := t.Header["kid"].(string)
		if kid == "" {
			return nil, fmt.Errorf("%w: missing key id", ErrInvalidToken)
		}
		key, err := v.jwks.getKey(ctx, kid)
		if err != nil {
			return nil, err
		}
		if key.alg != "" && t.Method.Alg() != key.alg {
			return nil, fmt.Errorf("%w: token algorithm does not match key", ErrInvalidToken)
		}
		return key.key, nil
	})
	if err != nil {
		return Claims{}, classifyVerifyError(err)
	}
	if token == nil || !token.Valid {
		return Claims{}, ErrInvalidToken
	}

	subject, err := uuid.Parse(parsedClaims.Subject)
	if err != nil {
		return Claims{}, fmt.Errorf("%w: subject is not a uuid", ErrInvalidClaims)
	}
	if parsedClaims.Role != supabaseJWTAuthRole {
		return Claims{}, fmt.Errorf("%w: unexpected role %q", ErrInvalidClaims, parsedClaims.Role)
	}
	if parsedClaims.ExpiresAt == nil {
		return Claims{}, fmt.Errorf("%w: missing expiration", ErrInvalidClaims)
	}

	return Claims{
		Subject:     subject,
		IsAnonymous: isAnonymousClaims(parsedClaims),
		Email:       parsedClaims.Email,
		SessionID:   parsedClaims.SessionID,
		ExpiresAt:   parsedClaims.ExpiresAt.Time,
	}, nil
}

func classifyVerifyError(err error) error {
	switch {
	case errors.Is(err, ErrVerifierUnavailable):
		return fmt.Errorf("%w: %v", ErrVerifierUnavailable, err)
	case errors.Is(err, jwt.ErrTokenExpired):
		return fmt.Errorf("%w: %v", ErrTokenExpired, err)
	case errors.Is(err, ErrInvalidToken):
		return err
	default:
		return fmt.Errorf("%w: %v", ErrInvalidToken, err)
	}
}

// isAnonymousClaims treats a user as anonymous when Supabase's is_anonymous
// claim is true, or, for older tokens without that claim, when the provider is
// "anonymous". The role claim cannot be used for this: anonymous users also have
// role "authenticated".
func isAnonymousClaims(claims *supabaseClaims) bool {
	if claims.IsAnonymous != nil {
		return *claims.IsAnonymous
	}
	return claims.AppMetadata.Provider == "anonymous"
}
