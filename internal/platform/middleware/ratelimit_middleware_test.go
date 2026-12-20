package middleware

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestLimiterReset(t *testing.T) {
	limiter := NewLimiter(1, time.Minute)
	if !limiter.Allow("key") {
		t.Fatal("expected first request to be allowed")
	}
	if limiter.Allow("key") {
		t.Fatal("expected second request to be rejected")
	}
	limiter.Reset()
	if !limiter.Allow("key") {
		t.Fatal("expected request to be allowed after reset")
	}
}

func TestRateLimitIPRejectsAndWritesEnvelope(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	limiter := NewLimiter(1, time.Minute)
	router.Use(RateLimitIP(limiter, "/healthz"))
	router.GET("/healthz", func(c *gin.Context) { c.Status(http.StatusOK) })
	router.GET("/limited", func(c *gin.Context) { c.Status(http.StatusOK) })

	healthReq := func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
		return rec
	}
	if rec := healthReq(); rec.Code != http.StatusOK {
		t.Fatalf("expected ignored path 200, got %d", rec.Code)
	}
	if rec := healthReq(); rec.Code != http.StatusOK {
		t.Fatalf("expected ignored path 200 twice, got %d", rec.Code)
	}

	first := httptest.NewRecorder()
	router.ServeHTTP(first, httptest.NewRequest(http.MethodGet, "/limited", nil))
	if first.Code != http.StatusOK {
		t.Fatalf("expected first limited request 200, got %d", first.Code)
	}

	second := httptest.NewRecorder()
	router.ServeHTTP(second, httptest.NewRequest(http.MethodGet, "/limited", nil))
	if second.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429, got %d: %s", second.Code, second.Body.String())
	}

	var payload struct {
		Errors []struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(second.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Errors) == 0 || payload.Errors[0].Type != "RATE_LIMITED" {
		t.Fatalf("unexpected error payload: %s", second.Body.String())
	}
}

func TestRateLimitKeysChecksAllKeys(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	limiter := NewLimiter(1, time.Minute)
	router.GET("/multi", RateLimitKeys(limiter, func(*gin.Context) []string {
		return []string{"email:budi@example.com", "phone:628123"}
	}), func(c *gin.Context) { c.Status(http.StatusOK) })

	first := httptest.NewRecorder()
	router.ServeHTTP(first, httptest.NewRequest(http.MethodGet, "/multi", nil))
	if first.Code != http.StatusOK {
		t.Fatalf("expected first request 200, got %d", first.Code)
	}

	second := httptest.NewRecorder()
	router.ServeHTTP(second, httptest.NewRequest(http.MethodGet, "/multi", nil))
	if second.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429, got %d", second.Code)
	}
	if limiter.Allow("phone:628123") {
		t.Fatal("expected phone key to be exhausted by second request")
	}
}
