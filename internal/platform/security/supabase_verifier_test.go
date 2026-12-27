package security

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

const (
	testIssuer  = "http://issuer.test/auth/v1"
	testSubject = "0195f6a0-0000-7000-8000-000000000001"
)

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

type jwksServer struct {
	server *httptest.Server

	mu      sync.Mutex
	keys    []map[string]any
	status  int
	rawBody string
	fetches int
}

func newJWKSServer(t *testing.T, keys ...map[string]any) *jwksServer {
	t.Helper()
	s := &jwksServer{keys: keys, status: http.StatusOK}
	s.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.fetches++
		status := s.status
		rawBody := s.rawBody
		keys := append([]map[string]any(nil), s.keys...)
		s.mu.Unlock()

		if status != http.StatusOK {
			http.Error(w, "jwks unavailable", status)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if rawBody != "" {
			_, _ = w.Write([]byte(rawBody))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": keys})
	}))
	t.Cleanup(s.server.Close)
	return s
}

func (s *jwksServer) setKeys(keys ...map[string]any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keys = keys
}

func (s *jwksServer) setStatus(status int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status = status
}

func (s *jwksServer) setRawBody(body string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rawBody = body
}

func (s *jwksServer) fetchCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.fetches
}

func newECKey(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate EC key: %v", err)
	}
	return key
}

func newRSAKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate RSA key: %v", err)
	}
	return key
}

func ecJWK(kid string, pub *ecdsa.PublicKey) map[string]any {
	size := (pub.Curve.Params().BitSize + 7) / 8
	return map[string]any{
		"kty": "EC",
		"crv": "P-256",
		"kid": kid,
		"alg": "ES256",
		"use": "sig",
		"x":   base64.RawURLEncoding.EncodeToString(pub.X.FillBytes(make([]byte, size))),
		"y":   base64.RawURLEncoding.EncodeToString(pub.Y.FillBytes(make([]byte, size))),
	}
}

func rsaJWK(kid string, pub *rsa.PublicKey) map[string]any {
	eBytes := big.NewInt(int64(pub.E)).Bytes()
	return map[string]any{
		"kty": "RSA",
		"kid": kid,
		"alg": "RS256",
		"use": "sig",
		"n":   base64.RawURLEncoding.EncodeToString(pub.N.Bytes()),
		"e":   base64.RawURLEncoding.EncodeToString(eBytes),
	}
}

func baseMapClaims(now time.Time) jwt.MapClaims {
	return jwt.MapClaims{
		"iss":        testIssuer,
		"sub":        testSubject,
		"aud":        "authenticated",
		"role":       "authenticated",
		"email":      "user@example.com",
		"session_id": "session-123",
		"exp":        jwt.NewNumericDate(now.Add(time.Hour)),
		"iat":        jwt.NewNumericDate(now),
	}
}

func signMapClaims(t *testing.T, method jwt.SigningMethod, key any, kid string, claims jwt.MapClaims) string {
	t.Helper()
	token := jwt.NewWithClaims(method, claims)
	if kid != "" {
		token.Header["kid"] = kid
	}
	signed, err := token.SignedString(key)
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}
	return signed
}

func newTestVerifier(t *testing.T, jwksURL string, clock *fakeClock) *SupabaseJWTVerifier {
	t.Helper()
	verifier, err := NewSupabaseJWTVerifier(VerifierConfig{
		JWKSURL: jwksURL,
		Issuer:  testIssuer,
		Now:     clock.Now,
	})
	if err != nil {
		t.Fatalf("NewSupabaseJWTVerifier() error = %v", err)
	}
	return verifier
}

func TestNewSupabaseJWTVerifierValidation(t *testing.T) {
	tests := []struct {
		name   string
		cfg    VerifierConfig
		wantOK bool
	}{
		{name: "missing jwks url", cfg: VerifierConfig{Issuer: testIssuer}},
		{name: "relative jwks url", cfg: VerifierConfig{JWKSURL: "/jwks.json", Issuer: testIssuer}},
		{name: "ftp jwks url", cfg: VerifierConfig{JWKSURL: "ftp://example.com/jwks.json", Issuer: testIssuer}},
		{name: "missing issuer", cfg: VerifierConfig{JWKSURL: "https://example.com/jwks.json"}},
		{name: "valid http", cfg: VerifierConfig{JWKSURL: "http://127.0.0.1:54321/auth/v1/.well-known/jwks.json", Issuer: testIssuer}, wantOK: true},
		{name: "valid https", cfg: VerifierConfig{JWKSURL: "https://example.supabase.co/auth/v1/.well-known/jwks.json", Issuer: testIssuer}, wantOK: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			verifier, err := NewSupabaseJWTVerifier(tt.cfg)
			if tt.wantOK {
				if err != nil || verifier == nil {
					t.Fatalf("NewSupabaseJWTVerifier() error = %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("expected error, got nil")
			}
		})
	}
}

func TestSupabaseJWTVerifierValidTokens(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	clock := &fakeClock{now: now}
	ecKey := newECKey(t)
	rsaKey := newRSAKey(t)
	server := newJWKSServer(t, ecJWK("ec-1", &ecKey.PublicKey), rsaJWK("rsa-1", &rsaKey.PublicKey))
	verifier := newTestVerifier(t, server.server.URL, clock)

	subject := uuid.MustParse(testSubject)

	t.Run("ES256 registered", func(t *testing.T) {
		claims := baseMapClaims(now)
		claims["is_anonymous"] = false
		token := signMapClaims(t, jwt.SigningMethodES256, ecKey, "ec-1", claims)

		got, err := verifier.Verify(context.Background(), token)
		if err != nil {
			t.Fatalf("Verify() error = %v", err)
		}
		if got.Subject != subject {
			t.Errorf("Subject = %v, want %v", got.Subject, subject)
		}
		if got.IsAnonymous {
			t.Error("IsAnonymous = true, want false")
		}
		if got.Email != "user@example.com" || got.SessionID != "session-123" {
			t.Errorf("unexpected claims: %+v", got)
		}
		if !got.ExpiresAt.Equal(now.Add(time.Hour)) {
			t.Errorf("ExpiresAt = %v, want %v", got.ExpiresAt, now.Add(time.Hour))
		}
	})

	t.Run("ES256 anonymous claim", func(t *testing.T) {
		claims := baseMapClaims(now)
		claims["is_anonymous"] = true
		token := signMapClaims(t, jwt.SigningMethodES256, ecKey, "ec-1", claims)

		got, err := verifier.Verify(context.Background(), token)
		if err != nil {
			t.Fatalf("Verify() error = %v", err)
		}
		if !got.IsAnonymous {
			t.Error("IsAnonymous = false, want true")
		}
	})

	t.Run("anonymous provider fallback", func(t *testing.T) {
		claims := baseMapClaims(now)
		claims["app_metadata"] = map[string]any{"provider": "anonymous"}
		token := signMapClaims(t, jwt.SigningMethodES256, ecKey, "ec-1", claims)

		got, err := verifier.Verify(context.Background(), token)
		if err != nil {
			t.Fatalf("Verify() error = %v", err)
		}
		if !got.IsAnonymous {
			t.Error("IsAnonymous = false, want true")
		}
	})

	t.Run("explicit is_anonymous false wins over provider", func(t *testing.T) {
		claims := baseMapClaims(now)
		claims["is_anonymous"] = false
		claims["app_metadata"] = map[string]any{"provider": "anonymous"}
		token := signMapClaims(t, jwt.SigningMethodES256, ecKey, "ec-1", claims)

		got, err := verifier.Verify(context.Background(), token)
		if err != nil {
			t.Fatalf("Verify() error = %v", err)
		}
		if got.IsAnonymous {
			t.Error("IsAnonymous = true, want false")
		}
	})

	t.Run("RS256 registered", func(t *testing.T) {
		token := signMapClaims(t, jwt.SigningMethodRS256, rsaKey, "rsa-1", baseMapClaims(now))

		if _, err := verifier.Verify(context.Background(), token); err != nil {
			t.Fatalf("Verify() error = %v", err)
		}
	})

	t.Run("cache avoids refetch", func(t *testing.T) {
		before := server.fetchCount()
		token := signMapClaims(t, jwt.SigningMethodES256, ecKey, "ec-1", baseMapClaims(now))
		for range 3 {
			if _, err := verifier.Verify(context.Background(), token); err != nil {
				t.Fatalf("Verify() error = %v", err)
			}
		}
		if got := server.fetchCount(); got != before {
			t.Fatalf("JWKS fetched %d extra times, want 0", got-before)
		}
	})

	if got := server.fetchCount(); got != 1 {
		t.Errorf("JWKS fetched %d times, want 1", got)
	}
}

func TestSupabaseJWTVerifierRejectsInvalidTokens(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	clock := &fakeClock{now: now}
	ecKey := newECKey(t)
	attackerKey := newECKey(t)
	server := newJWKSServer(t, ecJWK("ec-1", &ecKey.PublicKey))
	verifier := newTestVerifier(t, server.server.URL, clock)

	tests := []struct {
		name    string
		token   func(t *testing.T) string
		wantErr error
	}{
		{
			name: "expired",
			token: func(t *testing.T) string {
				claims := baseMapClaims(now)
				claims["exp"] = jwt.NewNumericDate(now.Add(-time.Minute))
				return signMapClaims(t, jwt.SigningMethodES256, ecKey, "ec-1", claims)
			},
			wantErr: ErrTokenExpired,
		},
		{
			name: "not yet valid",
			token: func(t *testing.T) string {
				claims := baseMapClaims(now)
				claims["nbf"] = jwt.NewNumericDate(now.Add(2 * time.Minute))
				return signMapClaims(t, jwt.SigningMethodES256, ecKey, "ec-1", claims)
			},
			wantErr: ErrInvalidToken,
		},
		{
			name: "wrong issuer",
			token: func(t *testing.T) string {
				claims := baseMapClaims(now)
				claims["iss"] = "https://other.supabase.co/auth/v1"
				return signMapClaims(t, jwt.SigningMethodES256, ecKey, "ec-1", claims)
			},
			wantErr: ErrInvalidToken,
		},
		{
			name: "wrong audience",
			token: func(t *testing.T) string {
				claims := baseMapClaims(now)
				claims["aud"] = "anon"
				return signMapClaims(t, jwt.SigningMethodES256, ecKey, "ec-1", claims)
			},
			wantErr: ErrInvalidToken,
		},
		{
			name: "wrong signing key",
			token: func(t *testing.T) string {
				return signMapClaims(t, jwt.SigningMethodES256, attackerKey, "ec-1", baseMapClaims(now))
			},
			wantErr: ErrInvalidToken,
		},
		{
			name: "missing expiry",
			token: func(t *testing.T) string {
				claims := baseMapClaims(now)
				delete(claims, "exp")
				return signMapClaims(t, jwt.SigningMethodES256, ecKey, "ec-1", claims)
			},
			wantErr: ErrInvalidToken,
		},
		{
			name: "missing kid",
			token: func(t *testing.T) string {
				return signMapClaims(t, jwt.SigningMethodES256, ecKey, "", baseMapClaims(now))
			},
			wantErr: ErrInvalidToken,
		},
		{
			name: "alg none",
			token: func(t *testing.T) string {
				return signMapClaims(t, jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, "ec-1", baseMapClaims(now))
			},
			wantErr: ErrInvalidToken,
		},
		{
			name: "HS256",
			token: func(t *testing.T) string {
				return signMapClaims(t, jwt.SigningMethodHS256, []byte("secret"), "ec-1", baseMapClaims(now))
			},
			wantErr: ErrInvalidToken,
		},
		{
			name: "subject not uuid",
			token: func(t *testing.T) string {
				claims := baseMapClaims(now)
				claims["sub"] = "not-a-uuid"
				return signMapClaims(t, jwt.SigningMethodES256, ecKey, "ec-1", claims)
			},
			wantErr: ErrInvalidClaims,
		},
		{
			name: "unexpected role",
			token: func(t *testing.T) string {
				claims := baseMapClaims(now)
				claims["role"] = "service_role"
				return signMapClaims(t, jwt.SigningMethodES256, ecKey, "ec-1", claims)
			},
			wantErr: ErrInvalidClaims,
		},
		{
			name: "tampered token",
			token: func(t *testing.T) string {
				token := signMapClaims(t, jwt.SigningMethodES256, ecKey, "ec-1", baseMapClaims(now))
				parts := strings.Split(token, ".")
				sig := []byte(parts[2])
				if sig[0] == 'A' {
					sig[0] = 'B'
				} else {
					sig[0] = 'A'
				}
				parts[2] = string(sig)
				return strings.Join(parts, ".")
			},
			wantErr: ErrInvalidToken,
		},
		{
			name: "garbage",
			token: func(t *testing.T) string {
				return "not-a-jwt"
			},
			wantErr: ErrInvalidToken,
		},
		{
			name: "empty",
			token: func(t *testing.T) string {
				return "   "
			},
			wantErr: ErrInvalidToken,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := verifier.Verify(context.Background(), tt.token(t))
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Verify() error = %v, want %v", err, tt.wantErr)
			}
		})
	}
}

func TestSupabaseJWTVerifierLeeway(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	clock := &fakeClock{now: now}
	ecKey := newECKey(t)
	server := newJWKSServer(t, ecJWK("ec-1", &ecKey.PublicKey))
	verifier := newTestVerifier(t, server.server.URL, clock)

	claims := baseMapClaims(now)
	claims["exp"] = jwt.NewNumericDate(now.Add(-10 * time.Second))
	token := signMapClaims(t, jwt.SigningMethodES256, ecKey, "ec-1", claims)

	if _, err := verifier.Verify(context.Background(), token); err != nil {
		t.Fatalf("Verify() within leeway error = %v", err)
	}
}

func TestSupabaseJWTVerifierKeyRotationAndCooldown(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	clock := &fakeClock{now: now}
	firstKey := newECKey(t)
	secondKey := newECKey(t)
	server := newJWKSServer(t, ecJWK("ec-1", &firstKey.PublicKey))
	verifier := newTestVerifier(t, server.server.URL, clock)

	firstToken := signMapClaims(t, jwt.SigningMethodES256, firstKey, "ec-1", baseMapClaims(now))
	if _, err := verifier.Verify(context.Background(), firstToken); err != nil {
		t.Fatalf("Verify(first) error = %v", err)
	}

	server.setKeys(ecJWK("ec-2", &secondKey.PublicKey))
	secondToken := signMapClaims(t, jwt.SigningMethodES256, secondKey, "ec-2", baseMapClaims(now))

	// Within the cooldown window an unknown kid is rejected without refetching.
	if _, err := verifier.Verify(context.Background(), secondToken); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("Verify(second within cooldown) error = %v, want ErrInvalidToken", err)
	}
	if got := server.fetchCount(); got != 1 {
		t.Fatalf("JWKS fetched %d times within cooldown, want 1", got)
	}

	// After the cooldown, the unknown kid triggers a refresh and succeeds.
	clock.Advance(31 * time.Second)
	got, err := verifier.Verify(context.Background(), secondToken)
	if err != nil {
		t.Fatalf("Verify(second after cooldown) error = %v", err)
	}
	if got.Subject != uuid.MustParse(testSubject) {
		t.Fatalf("Subject = %v", got.Subject)
	}
	if got := server.fetchCount(); got != 2 {
		t.Fatalf("JWKS fetched %d times, want 2", got)
	}
}

func TestSupabaseJWTVerifierFallsBackToStaleKeyWhenRefreshFails(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	clock := &fakeClock{now: now}
	ecKey := newECKey(t)
	server := newJWKSServer(t, ecJWK("ec-1", &ecKey.PublicKey))
	verifier := newTestVerifier(t, server.server.URL, clock)

	token := signMapClaims(t, jwt.SigningMethodES256, ecKey, "ec-1", baseMapClaims(now))
	if _, err := verifier.Verify(context.Background(), token); err != nil {
		t.Fatalf("Verify() error = %v", err)
	}

	// Expire the cache, then make the JWKS endpoint fail.
	clock.Advance(11 * time.Minute)
	server.setStatus(http.StatusInternalServerError)

	if _, err := verifier.Verify(context.Background(), token); err != nil {
		t.Fatalf("Verify() with stale cached key error = %v", err)
	}
	if got := server.fetchCount(); got != 2 {
		t.Fatalf("JWKS fetched %d times, want 2", got)
	}

	unknownKey := newECKey(t)
	unknownToken := signMapClaims(t, jwt.SigningMethodES256, unknownKey, "unknown-kid", baseMapClaims(now))
	clock.Advance(31 * time.Second)
	if _, err := verifier.Verify(context.Background(), unknownToken); !errors.Is(err, ErrVerifierUnavailable) {
		t.Fatalf("Verify(unknown kid while jwks down) error = %v, want ErrVerifierUnavailable", err)
	}
}

func TestSupabaseJWTVerifierUnavailableJWKS(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	ecKey := newECKey(t)
	token := signMapClaims(t, jwt.SigningMethodES256, ecKey, "ec-1", baseMapClaims(now))

	tests := []struct {
		name  string
		setup func(t *testing.T) string
	}{
		{
			name: "endpoint 500",
			setup: func(t *testing.T) string {
				server := newJWKSServer(t, ecJWK("ec-1", &ecKey.PublicKey))
				server.setStatus(http.StatusInternalServerError)
				return server.server.URL
			},
		},
		{
			name: "malformed json",
			setup: func(t *testing.T) string {
				server := newJWKSServer(t)
				server.setRawBody("{not json")
				return server.server.URL
			},
		},
		{
			name: "no usable keys",
			setup: func(t *testing.T) string {
				server := newJWKSServer(t, map[string]any{"kty": "oct", "kid": "secret"})
				return server.server.URL
			},
		},
		{
			name: "unreachable",
			setup: func(t *testing.T) string {
				server := httptest.NewServer(http.NotFoundHandler())
				url := server.URL
				server.Close()
				return url
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clock := &fakeClock{now: now}
			verifier := newTestVerifier(t, tt.setup(t), clock)
			if _, err := verifier.Verify(context.Background(), token); !errors.Is(err, ErrVerifierUnavailable) {
				t.Fatalf("Verify() error = %v, want ErrVerifierUnavailable", err)
			}
		})
	}
}

func TestParseJWK(t *testing.T) {
	ecKey := newECKey(t)
	validEC := ecJWK("ec-1", &ecKey.PublicKey)

	tests := []struct {
		name    string
		entry   map[string]any
		wantOK  bool
		wantErr bool
	}{
		{name: "valid EC", entry: validEC, wantOK: true},
		{
			name: "EC wrong curve",
			entry: func() map[string]any {
				jwk := ecJWK("ec-2", &ecKey.PublicKey)
				jwk["crv"] = "P-384"
				return jwk
			}(),
		},
		{
			name: "encryption key skipped",
			entry: func() map[string]any {
				jwk := ecJWK("ec-3", &ecKey.PublicKey)
				jwk["use"] = "enc"
				return jwk
			}(),
		},
		{
			name: "missing kid skipped",
			entry: func() map[string]any {
				jwk := ecJWK("", &ecKey.PublicKey)
				return jwk
			}(),
		},
		{
			name: "oct key skipped",
			entry: map[string]any{
				"kty": "oct",
				"kid": "sym",
				"k":   "c2VjcmV0",
			},
		},
		{
			name: "invalid EC point",
			entry: func() map[string]any {
				jwk := ecJWK("ec-4", &ecKey.PublicKey)
				jwk["x"] = base64.RawURLEncoding.EncodeToString(make([]byte, 32))
				jwk["y"] = base64.RawURLEncoding.EncodeToString(make([]byte, 32))
				return jwk
			}(),
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			raw, err := json.Marshal(tt.entry)
			if err != nil {
				t.Fatalf("marshal jwk: %v", err)
			}
			var entry jwk
			if err := json.Unmarshal(raw, &entry); err != nil {
				t.Fatalf("unmarshal jwk: %v", err)
			}
			_, ok, err := parseJWK(entry)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("parseJWK() error = nil, want error")
				}
				return
			}
			if err != nil {
				t.Fatalf("parseJWK() error = %v", err)
			}
			if ok != tt.wantOK {
				t.Fatalf("parseJWK() ok = %v, want %v", ok, tt.wantOK)
			}
		})
	}
}

func TestSupabaseJWTVerifierRejectsAlgorithmMismatch(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	clock := &fakeClock{now: now}
	ecKey := newECKey(t)
	rsaKey := newRSAKey(t)
	server := newJWKSServer(t, ecJWK("shared-kid", &ecKey.PublicKey))
	verifier := newTestVerifier(t, server.server.URL, clock)

	// JWK says ES256, token header says RS256 with the shared kid.
	token := signMapClaims(t, jwt.SigningMethodRS256, rsaKey, "shared-kid", baseMapClaims(now))
	if _, err := verifier.Verify(context.Background(), token); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("Verify() error = %v, want ErrInvalidToken", err)
	}
}
