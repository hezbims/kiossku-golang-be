package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/hezbims/kiossku-golang-be/internal/platform/requestctx"
	"github.com/hezbims/kiossku-golang-be/internal/platform/security"
)

type fakeTokenVerifier struct {
	claims security.Claims
	err    error

	calls     int
	lastToken string
}

func (f *fakeTokenVerifier) Verify(_ context.Context, rawToken string) (security.Claims, error) {
	f.calls++
	f.lastToken = rawToken
	if f.err != nil {
		return security.Claims{}, f.err
	}
	return f.claims, nil
}

func TestAuthMiddlewareMatrix(t *testing.T) {
	gin.SetMode(gin.TestMode)
	subject := uuid.MustParse("0195f6a0-0000-7000-8000-000000000001")

	registeredClaims := security.Claims{Subject: subject}
	anonymousClaims := security.Claims{Subject: subject, IsAnonymous: true}

	middlewares := []struct {
		name string
		new  func(security.TokenVerifier) gin.HandlerFunc
	}{
		{name: "OptionalAuth", new: OptionalAuth},
		{name: "RequireAuth", new: RequireAuth},
		{name: "RequireRegistered", new: RequireRegistered},
	}

	tests := []struct {
		name         string
		header       string
		claims       security.Claims
		verifierErr  error
		wantStatus   int
		wantCalled   bool
		wantIdentity bool
		wantAnon     bool
		wantVerify   bool
	}{
		// No header.
		{name: "no header", header: "", wantStatus: http.StatusUnauthorized, wantCalled: false},
		{name: "no header optional", header: "", wantStatus: http.StatusOK, wantCalled: true},

		// Invalid / verifier failures.
		{name: "invalid token", header: "Bearer bad", verifierErr: security.ErrInvalidToken, wantStatus: http.StatusUnauthorized, wantCalled: false, wantVerify: true},
		{name: "expired token", header: "Bearer bad", verifierErr: security.ErrTokenExpired, wantStatus: http.StatusUnauthorized, wantCalled: false, wantVerify: true},
		{name: "unknown verifier error", header: "Bearer bad", verifierErr: errors.New("boom"), wantStatus: http.StatusUnauthorized, wantCalled: false, wantVerify: true},
		{name: "verifier unavailable", header: "Bearer bad", verifierErr: security.ErrVerifierUnavailable, wantStatus: http.StatusServiceUnavailable, wantCalled: false, wantVerify: true},
		{name: "wrapped unavailable", header: "Bearer bad", verifierErr: errors.Join(security.ErrVerifierUnavailable, errors.New("jwks down")), wantStatus: http.StatusServiceUnavailable, wantCalled: false, wantVerify: true},

		// Method-specific expectations are filled in below.
		{name: "registered token", header: "Bearer good", claims: registeredClaims, wantStatus: http.StatusOK, wantCalled: true, wantIdentity: true, wantVerify: true},
		{name: "anonymous token", header: "Bearer good", claims: anonymousClaims, wantStatus: http.StatusOK, wantCalled: true, wantIdentity: true, wantAnon: true, wantVerify: true},
	}

	for _, mw := range middlewares {
		for _, tt := range tests {
			name := mw.name + "/" + tt.name
			t.Run(name, func(t *testing.T) {
				verifier := &fakeTokenVerifier{claims: tt.claims, err: tt.verifierErr}
				router := gin.New()
				router.Use(func(c *gin.Context) {
					c.Header("X-Before", "1")
				})

				var called bool
				var gotIdentity requestctx.Identity
				var hasIdentity bool
				router.GET("/test", mw.new(verifier), func(c *gin.Context) {
					called = true
					gotIdentity, hasIdentity = requestctx.IdentityFromContext(c.Request.Context())
					c.Status(http.StatusOK)
				})

				req := httptest.NewRequest(http.MethodGet, "/test", nil)
				if tt.header != "" {
					req.Header.Set("Authorization", tt.header)
				}
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)

				wantStatus := tt.wantStatus
				wantCalled := tt.wantCalled
				wantIdentity := tt.wantIdentity
				wantAnon := tt.wantAnon
				wantVerify := tt.wantVerify

				switch mw.name {
				case "OptionalAuth":
					if tt.name == "no header" {
						wantStatus = http.StatusOK
						wantCalled = true
						wantVerify = false
					}
				case "RequireAuth":
					if tt.name == "no header optional" {
						wantStatus = http.StatusUnauthorized
						wantCalled = false
					}
				case "RequireRegistered":
					switch tt.name {
					case "no header optional":
						wantStatus = http.StatusUnauthorized
						wantCalled = false
					case "anonymous token":
						wantStatus = http.StatusForbidden
						wantCalled = false
						wantIdentity = false
						wantAnon = false
					}
				}

				if rec.Code != wantStatus {
					t.Fatalf("status = %d, want %d (body=%q)", rec.Code, wantStatus, rec.Body.String())
				}
				if called != wantCalled {
					t.Fatalf("downstream called = %v, want %v", called, wantCalled)
				}
				if !wantCalled {
					if rec.Body.Len() != 0 {
						t.Fatalf("expected empty body for status %d, got %q", rec.Code, rec.Body.String())
					}
					if ct := rec.Header().Get("Content-Type"); ct != "" {
						t.Fatalf("expected no Content-Type for status %d, got %q", rec.Code, ct)
					}
				}
				if wantVerify != (verifier.calls > 0) {
					t.Fatalf("verifier calls = %d, wantVerify = %v", verifier.calls, wantVerify)
				}
				if wantIdentity {
					if !hasIdentity {
						t.Fatal("expected identity in request context")
					}
					if gotIdentity.UserID != subject {
						t.Fatalf("identity UserID = %v, want %v", gotIdentity.UserID, subject)
					}
					if gotIdentity.IsAnonymous() != wantAnon {
						t.Fatalf("identity anonymous = %v, want %v", gotIdentity.IsAnonymous(), wantAnon)
					}
					wantType := requestctx.UserTypeRegistered
					if wantAnon {
						wantType = requestctx.UserTypeAnonymous
					}
					if gotIdentity.Type != wantType {
						t.Fatalf("identity Type = %q, want %q", gotIdentity.Type, wantType)
					}
				} else if hasIdentity {
					t.Fatalf("unexpected identity in context: %+v", gotIdentity)
				}
			})
		}
	}
}

func TestAuthMiddlewareHeaderParsing(t *testing.T) {
	gin.SetMode(gin.TestMode)
	subject := uuid.New()

	tests := []struct {
		name       string
		header     string
		wantStatus int
		wantToken  string
		wantVerify bool
	}{
		{name: "standard", header: "Bearer token-123", wantStatus: http.StatusOK, wantToken: "token-123", wantVerify: true},
		{name: "lowercase scheme", header: "bearer token-123", wantStatus: http.StatusOK, wantToken: "token-123", wantVerify: true},
		{name: "uppercase scheme", header: "BEARER token-123", wantStatus: http.StatusOK, wantToken: "token-123", wantVerify: true},
		{name: "extra spaces", header: "  Bearer   token-123  ", wantStatus: http.StatusOK, wantToken: "token-123", wantVerify: true},
		{name: "wrong scheme", header: "Basic token-123", wantStatus: http.StatusUnauthorized},
		{name: "missing token", header: "Bearer", wantStatus: http.StatusUnauthorized},
		{name: "missing token with space", header: "Bearer   ", wantStatus: http.StatusUnauthorized},
		{name: "too many parts", header: "Bearer token-123 extra", wantStatus: http.StatusUnauthorized},
		{name: "raw token without scheme", header: "token-123", wantStatus: http.StatusUnauthorized},
		{name: "comma separated", header: "Bearer token-1, Bearer token-2", wantStatus: http.StatusUnauthorized},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			verifier := &fakeTokenVerifier{claims: security.Claims{Subject: subject}}
			router := gin.New()
			called := false
			router.GET("/test", RequireRegistered(verifier), func(c *gin.Context) {
				called = true
				c.Status(http.StatusOK)
			})

			req := httptest.NewRequest(http.MethodGet, "/test", nil)
			req.Header.Set("Authorization", tt.header)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if called != (tt.wantStatus == http.StatusOK) {
				t.Fatalf("downstream called = %v", called)
			}
			if tt.wantVerify {
				if verifier.calls != 1 || verifier.lastToken != tt.wantToken {
					t.Fatalf("verifier calls = %d token = %q, want token %q", verifier.calls, verifier.lastToken, tt.wantToken)
				}
			} else if verifier.calls != 0 {
				t.Fatalf("verifier calls = %d, want 0", verifier.calls)
			}
		})
	}
}

func TestAuthMiddlewareNilVerifier(t *testing.T) {
	gin.SetMode(gin.TestMode)

	tests := []struct {
		name       string
		middleware func(security.TokenVerifier) gin.HandlerFunc
		header     string
		wantStatus int
		wantCalled bool
	}{
		{name: "optional no header", middleware: OptionalAuth, wantStatus: http.StatusOK, wantCalled: true},
		{name: "optional with token", middleware: OptionalAuth, header: "Bearer token", wantStatus: http.StatusServiceUnavailable},
		{name: "required no header", middleware: RequireAuth, wantStatus: http.StatusUnauthorized},
		{name: "required with token", middleware: RequireAuth, header: "Bearer token", wantStatus: http.StatusServiceUnavailable},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router := gin.New()
			called := false
			router.GET("/test", tt.middleware(nil), func(c *gin.Context) {
				called = true
				c.Status(http.StatusOK)
			})
			req := httptest.NewRequest(http.MethodGet, "/test", nil)
			if tt.header != "" {
				req.Header.Set("Authorization", tt.header)
			}
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if called != tt.wantCalled {
				t.Fatalf("downstream called = %v, want %v", called, tt.wantCalled)
			}
		})
	}
}
