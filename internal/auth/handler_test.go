package auth

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/hezbims/kiossku-golang-be/internal/platform/middleware"
	"github.com/hezbims/kiossku-golang-be/internal/platform/supabase"
)

func testRouter(svc *Service, limit int) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	handler := NewHandler(
		svc,
		middleware.NewLimiter(limit, time.Minute),
		middleware.NewLimiter(limit, time.Minute),
	)
	RegisterRoutes(router.Group("/api"), handler)
	return router
}

func performRegister(t *testing.T, router *gin.Engine, key string, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/auth/register", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func requestBody() map[string]any {
	return map[string]any{
		"email":              "budi@example.com",
		"full_name":          "Budi Santoso",
		"password":           "secret123",
		"phone_country_code": "62",
		"phone_number":       "81234567890",
	}
}

func TestHandlerRegisterAccepted(t *testing.T) {
	repo := newFakeRepository()
	userID := uuid.Must(uuid.NewV7())
	provider := &fakeProvider{result: supabase.SignUpResult{
		UserID:                    userID.String(),
		EmailVerificationRequired: true,
	}}
	router := testRouter(NewService(repo, newFakeIdempotencyStore(), provider), 100)

	rec := performRegister(t, router, "123e4567-e89b-42d3-a456-426614174000", requestBody())
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}

	var payload struct {
		Data struct {
			UserID                    string `json:"user_id"`
			EmailVerificationRequired bool   `json:"email_verification_required"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Data.UserID != userID.String() || !payload.Data.EmailVerificationRequired {
		t.Fatalf("unexpected response: %s", rec.Body.String())
	}
}

func TestHandlerRegisterInvalidEmail(t *testing.T) {
	router := testRouter(NewService(newFakeRepository(), newFakeIdempotencyStore(), &fakeProvider{}), 100)
	body := requestBody()
	body["email"] = "not-an-email"

	rec := performRegister(t, router, "123e4567-e89b-42d3-a456-426614174000", body)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422, got %d: %s", rec.Code, rec.Body.String())
	}

	var payload struct {
		Errors []struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Errors) == 0 || payload.Errors[0].Type != CodeEmailInvalid || payload.Errors[0].Message != "Email is invalid" {
		t.Fatalf("unexpected error payload: %s", rec.Body.String())
	}
}

func TestHandlerRegisterRejectsInvalidIdempotencyKey(t *testing.T) {
	router := testRouter(NewService(newFakeRepository(), newFakeIdempotencyStore(), &fakeProvider{}), 100)
	rec := performRegister(t, router, "not-a-uuid", requestBody())
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestHandlerRegisterRateLimited(t *testing.T) {
	router := testRouter(NewService(newFakeRepository(), newFakeIdempotencyStore(), &fakeProvider{}), 1)
	body := requestBody()
	body["email"] = "invalid"
	performRegister(t, router, "123e4567-e89b-42d3-a456-426614174000", body)
	rec := performRegister(t, router, "123e4567-e89b-42d3-a456-426614174000", body)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429, got %d: %s", rec.Code, rec.Body.String())
	}
}
