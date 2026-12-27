//go:build integration

package register_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/hezbims/kiossku-golang-be/internal/auth"
	"github.com/hezbims/kiossku-golang-be/internal/auth/register"
	authrepository "github.com/hezbims/kiossku-golang-be/internal/auth/shared/repository"
	"github.com/hezbims/kiossku-golang-be/internal/platform/database"
	"github.com/hezbims/kiossku-golang-be/internal/platform/idempotency"
	"github.com/hezbims/kiossku-golang-be/internal/platform/middleware"
	"github.com/hezbims/kiossku-golang-be/internal/platform/supabase"
	"github.com/hezbims/kiossku-golang-be/test/testutils"
	"github.com/hezbims/kiossku-golang-be/test/testutils/fakes"
)

const integrationIdempotencyKey = "123e4567-e89b-42d3-a456-426614174000"

func TestMain(m *testing.M) {
	os.Exit(testutils.Main(m))
}

type integrationEnv struct {
	db       *database.DB
	provider *fakes.AuthProvider
	idemRepo *idempotency.Repository
	router   *gin.Engine
}

func newIntegrationEnv(t *testing.T) *integrationEnv {
	t.Helper()
	gin.SetMode(gin.TestMode)

	db := testutils.Postgres(t)
	provider := &fakes.AuthProvider{}
	authRepo := authrepository.NewRepository(db.Client, db.SQL)
	idemRepo := idempotency.NewRepository(db.Client)

	router := gin.New()
	ipLimiter := middleware.NewLimiter(1000, time.Minute)
	identifierLimiter := middleware.NewLimiter(1000, time.Minute)
	auth.RegisterRoutes(
		router.Group("/api"),
		register.NewHandler(register.NewService(authRepo, provider)),
		idemRepo,
		ipLimiter,
		identifierLimiter,
	)

	return &integrationEnv{
		db:       db,
		provider: provider,
		idemRepo: idemRepo,
		router:   router,
	}
}

func (e *integrationEnv) simulateSignUp(t *testing.T, userID uuid.UUID, confirmed bool) {
	t.Helper()
	e.provider.SetSignUpFunc(func(ctx context.Context, input supabase.SignUpInput) (supabase.SignUpResult, error) {
		_, err := testutils.InsertAuthUser(ctx, e.db, testutils.AuthUser{
			ID:             userID,
			Email:          input.Email,
			EmailConfirmed: confirmed,
			FullName:       input.FullName,
			PhoneE164:      input.PhoneE164,
			AttemptID:      input.AttemptID,
		})
		if err != nil {
			return supabase.SignUpResult{}, err
		}
		return supabase.SignUpResult{
			UserID:                    userID.String(),
			EmailVerificationRequired: !confirmed,
		}, nil
	})
}

func registerBody() map[string]any {
	return map[string]any{
		"email":              "budi@example.com",
		"full_name":          "Budi Santoso",
		"password":           "secret123",
		"phone_country_code": "62",
		"phone_number":       "81234567890",
	}
}

func postRegister(t *testing.T, router *gin.Engine, key string, body map[string]any) *httptest.ResponseRecorder {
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

type errorItem struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

func decodeErrors(t *testing.T, rec *httptest.ResponseRecorder) []errorItem {
	t.Helper()
	var payload struct {
		Errors []errorItem `json:"errors"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode error envelope: %v: %s", err, rec.Body.String())
	}
	return payload.Errors
}

func decodeResult(t *testing.T, rec *httptest.ResponseRecorder) register.RegisterResult {
	t.Helper()
	var payload struct {
		Data register.RegisterResult `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode success envelope: %v: %s", err, rec.Body.String())
	}
	return payload.Data
}

func canonicalJSON(t *testing.T, raw []byte) string {
	t.Helper()
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatalf("decode JSON: %v: %s", err, raw)
	}
	out, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("encode JSON: %v", err)
	}
	return string(out)
}

func (e *integrationEnv) findRecord(t *testing.T, key string) *idempotency.Record {
	t.Helper()
	parsedKey := uuid.MustParse(key)
	record, found, err := e.idemRepo.Find(context.Background(), "auth.register", "anonymous", parsedKey)
	if err != nil {
		t.Fatalf("find idempotency record: %v", err)
	}
	if !found || record == nil {
		t.Fatalf("expected idempotency record for key %s", key)
	}
	return record
}

func backdateIdempotencyRecord(t *testing.T, db *database.DB, id uuid.UUID, updatedAt time.Time) {
	t.Helper()
	ctx := context.Background()
	tx, err := db.SQL.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin backdate transaction: %v", err)
	}
	defer func() { _ = tx.Rollback() }()

	// Bypass only the updated_at trigger inside this transaction so the
	// middleware sees a stale pending record.
	if _, err := tx.ExecContext(ctx, `SET LOCAL session_replication_role = replica`); err != nil {
		t.Fatalf("disable triggers for backdate: %v", err)
	}
	if _, err := tx.ExecContext(
		ctx,
		`UPDATE idempotency_records SET updated_at = $2 WHERE id = $1`,
		id,
		updatedAt,
	); err != nil {
		t.Fatalf("backdate idempotency record: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit backdate transaction: %v", err)
	}
}

func TestRegisterIntegrationHappyPath(t *testing.T) {
	env := newIntegrationEnv(t)
	userID := uuid.Must(uuid.NewV7())
	env.simulateSignUp(t, userID, false)

	rec := postRegister(t, env.router, integrationIdempotencyKey, registerBody())
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	result := decodeResult(t, rec)
	if result.UserID != userID.String() || !result.EmailVerificationRequired {
		t.Fatalf("unexpected response: %s", rec.Body.String())
	}

	if env.provider.CallCount() != 1 {
		t.Fatalf("expected one provider call, got %d", env.provider.CallCount())
	}
	record := env.findRecord(t, integrationIdempotencyKey)
	call := env.provider.Calls()[0]
	if call.AttemptID != record.ID.String() {
		t.Fatalf("expected attempt ID %s, got %s", record.ID, call.AttemptID)
	}
	if call.PhoneE164 != "+6281234567890" {
		t.Fatalf("unexpected provider phone input: %s", call.PhoneE164)
	}
	if record.Status != idempotency.StatusSucceeded {
		t.Fatalf("expected succeeded record, got %s", record.Status)
	}
	if record.ResponseStatus == nil || *record.ResponseStatus != http.StatusCreated {
		t.Fatalf("unexpected stored status: %#v", record.ResponseStatus)
	}

	var fullName, phone string
	if err := env.db.SQL.QueryRowContext(
		context.Background(),
		`SELECT full_name, phone_e164 FROM public.users WHERE id = $1 AND deleted_at IS NULL`,
		userID,
	).Scan(&fullName, &phone); err != nil {
		t.Fatalf("load profile: %v", err)
	}
	if fullName != "Budi Santoso" || phone != "+6281234567890" {
		t.Fatalf("unexpected profile: full_name=%q phone=%q", fullName, phone)
	}
}

func TestRegisterIntegrationDuplicateEmail(t *testing.T) {
	env := newIntegrationEnv(t)
	testutils.MustInsertAuthUser(t, env.db, testutils.AuthUser{
		Email:     "Budi@Example.com",
		FullName:  "Existing User",
		PhoneE164: "+628999999999",
	})

	rec := postRegister(t, env.router, integrationIdempotencyKey, registerBody())
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422, got %d: %s", rec.Code, rec.Body.String())
	}
	items := decodeErrors(t, rec)
	if len(items) == 0 || items[0].Type != "EMAIL_ALREADY_USED" {
		t.Fatalf("unexpected errors: %s", rec.Body.String())
	}
	if env.provider.CallCount() != 0 {
		t.Fatalf("expected provider not to be called, got %d calls", env.provider.CallCount())
	}
	record := env.findRecord(t, integrationIdempotencyKey)
	if record.Status != idempotency.StatusFailed {
		t.Fatalf("expected failed record, got %s", record.Status)
	}
	if record.ResponseStatus == nil || *record.ResponseStatus != http.StatusUnprocessableEntity {
		t.Fatalf("unexpected stored status: %#v", record.ResponseStatus)
	}
}

func TestRegisterIntegrationDuplicatePhone(t *testing.T) {
	env := newIntegrationEnv(t)
	testutils.MustInsertAuthUser(t, env.db, testutils.AuthUser{
		Email:     "existing@example.com",
		FullName:  "Existing User",
		PhoneE164: "+6281234567890",
	})

	rec := postRegister(t, env.router, integrationIdempotencyKey, registerBody())
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422, got %d: %s", rec.Code, rec.Body.String())
	}
	items := decodeErrors(t, rec)
	foundPhoneError := false
	for _, item := range items {
		if item.Type == "PHONE_NUMBER_ALREADY_USED" {
			foundPhoneError = true
		}
	}
	if !foundPhoneError {
		t.Fatalf("expected PHONE_NUMBER_ALREADY_USED error, got %s", rec.Body.String())
	}
	if env.provider.CallCount() != 0 {
		t.Fatalf("expected provider not to be called, got %d calls", env.provider.CallCount())
	}
}

func TestRegisterIntegrationAllowsSoftDeletedPhone(t *testing.T) {
	env := newIntegrationEnv(t)
	oldUserID := testutils.MustInsertAuthUser(t, env.db, testutils.AuthUser{
		Email:     "old@example.com",
		FullName:  "Old User",
		PhoneE164: "+6281234567890",
	})
	if _, err := env.db.SQL.ExecContext(
		context.Background(),
		`UPDATE public.users SET deleted_at = now() WHERE id = $1`,
		oldUserID,
	); err != nil {
		t.Fatalf("soft delete old user: %v", err)
	}

	newUserID := uuid.Must(uuid.NewV7())
	env.simulateSignUp(t, newUserID, false)

	rec := postRegister(t, env.router, integrationIdempotencyKey, registerBody())
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	if env.provider.CallCount() != 1 {
		t.Fatalf("expected one provider call, got %d", env.provider.CallCount())
	}
	result := decodeResult(t, rec)
	if result.UserID != newUserID.String() {
		t.Fatalf("unexpected user ID: %s", result.UserID)
	}

	var activeProfiles int
	if err := env.db.SQL.QueryRowContext(
		context.Background(),
		`SELECT count(*) FROM public.users WHERE phone_e164 = $1 AND deleted_at IS NULL`,
		"+6281234567890",
	).Scan(&activeProfiles); err != nil {
		t.Fatalf("count active profiles: %v", err)
	}
	if activeProfiles != 1 {
		t.Fatalf("expected one active profile for reused phone, got %d", activeProfiles)
	}
}

func TestRegisterIntegrationIdempotentReplay(t *testing.T) {
	env := newIntegrationEnv(t)
	env.simulateSignUp(t, uuid.Must(uuid.NewV7()), false)

	first := postRegister(t, env.router, integrationIdempotencyKey, registerBody())
	if first.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", first.Code, first.Body.String())
	}
	second := postRegister(t, env.router, integrationIdempotencyKey, registerBody())
	if second.Code != http.StatusCreated {
		t.Fatalf("expected replayed 201, got %d: %s", second.Code, second.Body.String())
	}
	if canonicalJSON(t, second.Body.Bytes()) != canonicalJSON(t, first.Body.Bytes()) {
		t.Fatalf("expected replayed body %s, got %s", first.Body.String(), second.Body.String())
	}
	if env.provider.CallCount() != 1 {
		t.Fatalf("expected one provider call, got %d", env.provider.CallCount())
	}
}

func TestRegisterIntegrationIdempotencyKeyConflict(t *testing.T) {
	env := newIntegrationEnv(t)
	env.simulateSignUp(t, uuid.Must(uuid.NewV7()), false)

	first := postRegister(t, env.router, integrationIdempotencyKey, registerBody())
	if first.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", first.Code, first.Body.String())
	}

	body := registerBody()
	body["full_name"] = "Different Name"
	second := postRegister(t, env.router, integrationIdempotencyKey, body)
	if second.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d: %s", second.Code, second.Body.String())
	}
	if second.Body.Len() != 0 {
		t.Fatalf("expected empty body for conflict, got %s", second.Body.String())
	}
	if env.provider.CallCount() != 1 {
		t.Fatalf("expected one provider call, got %d", env.provider.CallCount())
	}
}

func TestRegisterIntegrationReconcilesPendingSignup(t *testing.T) {
	env := newIntegrationEnv(t)
	env.provider.SetSignUpFunc(func(context.Context, supabase.SignUpInput) (supabase.SignUpResult, error) {
		return supabase.SignUpResult{}, errors.New("timeout")
	})

	first := postRegister(t, env.router, integrationIdempotencyKey, registerBody())
	if first.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d: %s", first.Code, first.Body.String())
	}
	items := decodeErrors(t, first)
	if len(items) == 0 || items[0].Type != "REGISTRATION_PENDING" {
		t.Fatalf("unexpected errors: %s", first.Body.String())
	}
	record := env.findRecord(t, integrationIdempotencyKey)
	if record.Status != idempotency.StatusPending {
		t.Fatalf("expected pending record, got %s", record.Status)
	}
	if env.provider.CallCount() != 1 {
		t.Fatalf("expected one provider call, got %d", env.provider.CallCount())
	}

	// Simulate the ambiguous signup having actually created the auth user.
	userID := testutils.MustInsertAuthUser(t, env.db, testutils.AuthUser{
		Email:          "budi@example.com",
		FullName:       "Budi Santoso",
		PhoneE164:      "+6281234567890",
		AttemptID:      record.ID.String(),
		EmailConfirmed: false,
	})

	second := postRegister(t, env.router, integrationIdempotencyKey, registerBody())
	if second.Code != http.StatusCreated {
		t.Fatalf("expected 201 after reconcile, got %d: %s", second.Code, second.Body.String())
	}
	result := decodeResult(t, second)
	if result.UserID != userID.String() || !result.EmailVerificationRequired {
		t.Fatalf("unexpected reconciled response: %s", second.Body.String())
	}
	if env.provider.CallCount() != 1 {
		t.Fatalf("expected no new provider call during reconcile, got %d", env.provider.CallCount())
	}
	record = env.findRecord(t, integrationIdempotencyKey)
	if record.Status != idempotency.StatusSucceeded {
		t.Fatalf("expected succeeded record, got %s", record.Status)
	}
	if record.ResponseStatus == nil || *record.ResponseStatus != http.StatusCreated {
		t.Fatalf("unexpected stored status: %#v", record.ResponseStatus)
	}
}

func TestRegisterIntegrationPendingInProgressThenStaleRetry(t *testing.T) {
	env := newIntegrationEnv(t)
	userID := uuid.Must(uuid.NewV7())

	var mu sync.Mutex
	attempts := 0
	env.provider.SetSignUpFunc(func(ctx context.Context, input supabase.SignUpInput) (supabase.SignUpResult, error) {
		mu.Lock()
		attempts++
		attempt := attempts
		mu.Unlock()

		if attempt == 1 {
			return supabase.SignUpResult{}, errors.New("timeout")
		}
		if _, err := testutils.InsertAuthUser(ctx, env.db, testutils.AuthUser{
			ID:             userID,
			Email:          input.Email,
			FullName:       input.FullName,
			PhoneE164:      input.PhoneE164,
			AttemptID:      input.AttemptID,
			EmailConfirmed: false,
		}); err != nil {
			return supabase.SignUpResult{}, err
		}
		return supabase.SignUpResult{
			UserID:                    userID.String(),
			EmailVerificationRequired: true,
		}, nil
	})

	first := postRegister(t, env.router, integrationIdempotencyKey, registerBody())
	if first.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d: %s", first.Code, first.Body.String())
	}
	record := env.findRecord(t, integrationIdempotencyKey)

	second := postRegister(t, env.router, integrationIdempotencyKey, registerBody())
	if second.Code != http.StatusConflict {
		t.Fatalf("expected 409 while pending within grace, got %d: %s", second.Code, second.Body.String())
	}
	if second.Body.Len() != 0 {
		t.Fatalf("expected empty body for in-progress conflict, got %s", second.Body.String())
	}
	if env.provider.CallCount() != 1 {
		t.Fatalf("expected one provider call, got %d", env.provider.CallCount())
	}

	backdateIdempotencyRecord(t, env.db, record.ID, time.Now().Add(-time.Minute))

	third := postRegister(t, env.router, integrationIdempotencyKey, registerBody())
	if third.Code != http.StatusCreated {
		t.Fatalf("expected 201 on stale pending retry, got %d: %s", third.Code, third.Body.String())
	}
	result := decodeResult(t, third)
	if result.UserID != userID.String() {
		t.Fatalf("unexpected retried response: %s", third.Body.String())
	}
	if env.provider.CallCount() != 2 {
		t.Fatalf("expected retry signup call, got %d", env.provider.CallCount())
	}
	record = env.findRecord(t, integrationIdempotencyKey)
	if record.Status != idempotency.StatusSucceeded {
		t.Fatalf("expected succeeded record, got %s", record.Status)
	}
}

func TestRegisterIntegrationReplaysFailedResponse(t *testing.T) {
	env := newIntegrationEnv(t)
	env.provider.SetSignUpFunc(func(context.Context, supabase.SignUpInput) (supabase.SignUpResult, error) {
		return supabase.SignUpResult{}, &supabase.APIError{
			StatusCode: 422,
			ErrorCode:  "user_already_exists",
			Message:    "User already exists",
		}
	})

	first := postRegister(t, env.router, integrationIdempotencyKey, registerBody())
	if first.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422, got %d: %s", first.Code, first.Body.String())
	}
	items := decodeErrors(t, first)
	if len(items) == 0 || items[0].Type != "EMAIL_ALREADY_USED" {
		t.Fatalf("unexpected errors: %s", first.Body.String())
	}
	record := env.findRecord(t, integrationIdempotencyKey)
	if record.Status != idempotency.StatusFailed {
		t.Fatalf("expected failed record, got %s", record.Status)
	}

	second := postRegister(t, env.router, integrationIdempotencyKey, registerBody())
	if second.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected replayed 422, got %d: %s", second.Code, second.Body.String())
	}
	if canonicalJSON(t, second.Body.Bytes()) != canonicalJSON(t, first.Body.Bytes()) {
		t.Fatalf("expected replayed body %s, got %s", first.Body.String(), second.Body.String())
	}
	if env.provider.CallCount() != 1 {
		t.Fatalf("expected one provider call, got %d", env.provider.CallCount())
	}
}
