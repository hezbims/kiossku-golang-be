//go:build pact

package pact_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/pact-foundation/pact-go/v2/models"
	pactprovider "github.com/pact-foundation/pact-go/v2/provider"

	"github.com/hezbims/kiossku-golang-be/internal/auth"
	"github.com/hezbims/kiossku-golang-be/internal/auth/register"
	"github.com/hezbims/kiossku-golang-be/internal/platform/config"
	"github.com/hezbims/kiossku-golang-be/internal/platform/httpserver"
	"github.com/hezbims/kiossku-golang-be/internal/platform/idempotency"
	"github.com/hezbims/kiossku-golang-be/internal/platform/middleware"
	"github.com/hezbims/kiossku-golang-be/internal/platform/supabase"
)

type pactState struct {
	mu      sync.Mutex
	mode    string
	records map[uuid.UUID]*idempotency.Record
}

func (s *pactState) reset(mode string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.mode = mode
	s.records = make(map[uuid.UUID]*idempotency.Record)
}

func (s *pactState) currentMode() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mode
}

type pactRepo struct {
	state *pactState
}

func (r *pactRepo) EmailExists(context.Context, string) (bool, error) {
	if r.state.currentMode() == "internal" {
		return false, errors.New("database unavailable")
	}
	return false, nil
}

func (r *pactRepo) PhoneExists(context.Context, string) (bool, error) { return false, nil }
func (r *pactRepo) FindUserByMarker(context.Context, string, string) (uuid.UUID, bool, bool, error) {
	return uuid.Nil, false, false, nil
}

type pactIdempotencyStore struct {
	state *pactState
}

func (s *pactIdempotencyStore) Find(_ context.Context, scope, subject string, key uuid.UUID) (*idempotency.Record, bool, error) {
	s.state.mu.Lock()
	defer s.state.mu.Unlock()
	record, ok := s.state.records[key]
	if !ok || record.Scope != scope || record.Subject != subject {
		return nil, false, nil
	}
	copyRecord := *record
	return &copyRecord, true, nil
}

func (s *pactIdempotencyStore) Reserve(_ context.Context, scope, subject string, key uuid.UUID, hash string, now, expiresAt time.Time) (*idempotency.Record, bool, error) {
	s.state.mu.Lock()
	defer s.state.mu.Unlock()
	if existing, ok := s.state.records[key]; ok && !existing.ExpiresAt.Before(now) {
		copyRecord := *existing
		return &copyRecord, false, nil
	}
	record := &idempotency.Record{
		ID:          uuid.New(),
		Scope:       scope,
		Subject:     subject,
		Key:         key,
		RequestHash: hash,
		Status:      idempotency.StatusPending,
		ExpiresAt:   expiresAt,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	s.state.records[key] = record
	copyRecord := *record
	return &copyRecord, true, nil
}

func (s *pactIdempotencyStore) MarkSucceeded(_ context.Context, id uuid.UUID, status int, body json.RawMessage) error {
	s.state.mu.Lock()
	defer s.state.mu.Unlock()
	for _, record := range s.state.records {
		if record.ID == id {
			record.Status = idempotency.StatusSucceeded
			record.ResponseStatus = &status
			record.ResponseBody = append(json.RawMessage(nil), body...)
		}
	}
	return nil
}

func (s *pactIdempotencyStore) MarkFailed(_ context.Context, id uuid.UUID, status int, body json.RawMessage) error {
	s.state.mu.Lock()
	defer s.state.mu.Unlock()
	for _, record := range s.state.records {
		if record.ID == id {
			record.Status = idempotency.StatusFailed
			record.ResponseStatus = &status
			record.ResponseBody = append(json.RawMessage(nil), body...)
		}
	}
	return nil
}

func (s *pactIdempotencyStore) Delete(_ context.Context, id uuid.UUID) error {
	s.state.mu.Lock()
	defer s.state.mu.Unlock()
	for key, record := range s.state.records {
		if record.ID == id {
			delete(s.state.records, key)
		}
	}
	return nil
}

type pactProvider struct {
	state *pactState
}

func (p *pactProvider) SignUp(context.Context, supabase.SignUpInput) (supabase.SignUpResult, error) {
	if p.state.currentMode() == "invalid" {
		return supabase.SignUpResult{}, &supabase.APIError{
			StatusCode: 400,
			ErrorCode:  "email_address_invalid",
			Message:    "Unable to validate email address: invalid format",
		}
	}
	return supabase.SignUpResult{
		UserID:                    uuid.New().String(),
		EmailVerificationRequired: true,
	}, nil
}

func TestProviderContractRegister(t *testing.T) {
	gin.SetMode(gin.TestMode)
	state := &pactState{records: make(map[uuid.UUID]*idempotency.Record)}
	idempotencyStore := &pactIdempotencyStore{state: state}
	service := register.NewService(&pactRepo{state: state}, &pactProvider{state: state})
	handler := register.NewHandler(service)

	apiLimiter := middleware.NewLimiter(1000, time.Minute)
	registerIPLimiter := middleware.NewLimiter(1000, time.Minute)
	identifierLimiter := middleware.NewLimiter(1, time.Minute)
	resetLimiters := func() {
		apiLimiter.Reset()
		registerIPLimiter.Reset()
		identifierLimiter.Reset()
	}

	cfg := config.Config{
		APIBasePath:           "/api",
		RateLimitIgnoredPaths: []string{"/healthz"},
		TrustedProxies:        []string{"127.0.0.1", "::1"},
	}
	router := httpserver.NewRouter(cfg, httpserver.RateLimiters{
		API:                apiLimiter,
		RegisterIP:         registerIPLimiter,
		RegisterIdentifier: identifierLimiter,
	})
	auth.RegisterRoutes(
		router.Group(cfg.APIBasePath),
		handler,
		idempotencyStore,
		registerIPLimiter,
		identifierLimiter,
	)
	server := httptest.NewServer(router)
	defer server.Close()

	pactFile, err := filepath.Abs(filepath.Join("..", "..", "..", "pact", "Kiossku-Android-Kiossku-Backend.json"))
	if err != nil {
		t.Fatal(err)
	}

	verifier := pactprovider.NewVerifier()
	err = verifier.VerifyProvider(t, pactprovider.VerifyRequest{
		ProviderBaseURL:   server.URL,
		Provider:          "Kiossku-Backend",
		PactFiles:         []string{pactFile},
		FilterDescription: "registration",
		StateHandlers: models.StateHandlers{
			"a new user can be registered": func(setup bool, _ models.ProviderState) (models.ProviderStateResponse, error) {
				if setup {
					state.reset("valid")
					resetLimiters()
				}
				return nil, nil
			},
			"the registration data is invalid": func(setup bool, _ models.ProviderState) (models.ProviderStateResponse, error) {
				if setup {
					state.reset("invalid")
					resetLimiters()
				}
				return nil, nil
			},
			"the registration rate limit is exceeded": func(setup bool, _ models.ProviderState) (models.ProviderStateResponse, error) {
				if setup {
					resetLimiters()
					identifierLimiter.Allow("email:budi@example.com")
				}
				return nil, nil
			},
			"the registration service encounters an internal error": func(setup bool, _ models.ProviderState) (models.ProviderStateResponse, error) {
				if setup {
					state.reset("internal")
					resetLimiters()
				}
				return nil, nil
			},
		},
		DisableColoredOutput: true,
	})
	if err != nil {
		t.Fatalf("pact provider verification failed: %v", err)
	}
}
