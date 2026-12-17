package supabase

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAuthClientSignUpSuccess(t *testing.T) {
	var got map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/auth/v1/signup" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if r.Header.Get("apikey") != "publishable-key" {
			t.Errorf("unexpected apikey header: %q", r.Header.Get("apikey"))
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"user":{"id":"0190c1d2-3456-7abc-8def-0123456789ab","identities":[{"id":"1"}],"email_confirmed_at":null}}`))
	}))
	defer server.Close()

	client := NewAuthClient(server.URL, "publishable-key", server.Client())
	result, err := client.SignUp(context.Background(), SignUpInput{
		Email:     "budi@example.com",
		Password:  "secret123",
		FullName:  "Budi Santoso",
		PhoneE164: "+6281234567890",
		AttemptID: "attempt-123",
	})
	if err != nil {
		t.Fatalf("signup failed: %v", err)
	}
	if result.UserID != "0190c1d2-3456-7abc-8def-0123456789ab" {
		t.Fatalf("unexpected user id: %q", result.UserID)
	}
	if !result.EmailVerificationRequired {
		t.Fatal("expected email verification required")
	}
	if _, ok := got["phone"]; ok {
		t.Fatal("phone must not be sent as a Supabase Auth phone identity")
	}
	data, ok := got["data"].(map[string]any)
	if !ok {
		t.Fatalf("missing signup data: %#v", got)
	}
	if data["full_name"] != "Budi Santoso" || data["phone_e164"] != "+6281234567890" || data["registration_attempt_id"] != "attempt-123" {
		t.Fatalf("unexpected signup metadata: %#v", data)
	}
}

func TestAuthClientSignUpObfuscatedDuplicateEmail(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"user":{"id":"0190c1d2-3456-7abc-8def-0123456789ab","identities":[]}}`))
	}))
	defer server.Close()

	client := NewAuthClient(server.URL, "publishable-key", server.Client())
	_, err := client.SignUp(context.Background(), SignUpInput{
		Email:    "budi@example.com",
		Password: "secret123",
	})
	if !errors.Is(err, ErrEmailAlreadyUsed) {
		t.Fatalf("expected ErrEmailAlreadyUsed, got %v", err)
	}
}

func TestAuthClientSignUpReturnsAPIError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"error_code":"email_address_invalid","msg":"Unable to validate email address: invalid format"}`))
	}))
	defer server.Close()

	client := NewAuthClient(server.URL, "publishable-key", server.Client())
	_, err := client.SignUp(context.Background(), SignUpInput{})
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != 422 || apiErr.ErrorCode != "email_address_invalid" {
		t.Fatalf("expected API error, got %#v", err)
	}
}
