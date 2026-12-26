package register

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/hezbims/kiossku-golang-be/internal/platform/middleware"
)

func identifierTestRouter(limit int) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/register", RateLimitIdentifier(middleware.NewLimiter(limit, time.Minute)), func(c *gin.Context) {
		body, err := io.ReadAll(c.Request.Body)
		if err != nil {
			c.Status(http.StatusInternalServerError)
			return
		}
		c.Data(http.StatusOK, "application/json", body)
	})
	return router
}

func postIdentifier(t *testing.T, router *gin.Engine, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/register", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestRateLimitIdentifierNormalizesAndRestoresBody(t *testing.T) {
	router := identifierTestRouter(1)
	firstBody := []byte(`{"email":" Budi@Example.com ","phone_country_code":"62","phone_number":"8123"}`)
	first := postIdentifier(t, router, firstBody)
	if first.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", first.Code, first.Body.String())
	}
	if !bytes.Equal(first.Body.Bytes(), firstBody) {
		t.Fatalf("expected handler to receive full body, got %s", first.Body.String())
	}

	secondBody := []byte(`{"email":"budi@example.com","phone_country_code":"62","phone_number":"9999"}`)
	second := postIdentifier(t, router, secondBody)
	if second.Code != http.StatusTooManyRequests {
		t.Fatalf("expected normalized email to be rate limited, got %d: %s", second.Code, second.Body.String())
	}

	thirdBody := []byte(`{"email":"siti@example.com","phone_country_code":"62","phone_number":"7777"}`)
	third := postIdentifier(t, router, thirdBody)
	if third.Code != http.StatusOK {
		t.Fatalf("expected different identifier to pass, got %d: %s", third.Code, third.Body.String())
	}
}

func TestRateLimitIdentifierSkipsInvalidAndOversizedBody(t *testing.T) {
	router := identifierTestRouter(1)

	invalid := postIdentifier(t, router, []byte(`{"email":`))
	if invalid.Code != http.StatusOK {
		t.Fatalf("expected handler to receive invalid JSON, got %d", invalid.Code)
	}

	valid := []byte(`{"email":"budi@example.com"}`)
	if rec := postIdentifier(t, router, valid); rec.Code != http.StatusOK {
		t.Fatalf("expected valid request to pass after invalid JSON, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec := postIdentifier(t, router, valid); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected second valid request to be limited, got %d: %s", rec.Code, rec.Body.String())
	}

	oversized := bytes.Repeat([]byte("a"), maxIdentifierBodyBytes+1)
	router2 := identifierTestRouter(1)
	rec := postIdentifier(t, router2, oversized)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected oversized body to bypass identifier limiter, got %d", rec.Code)
	}
	if rec.Body.Len() != len(oversized) {
		t.Fatalf("expected oversized body to be restored, got %d bytes", rec.Body.Len())
	}
}
