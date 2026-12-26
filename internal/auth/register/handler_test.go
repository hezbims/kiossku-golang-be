package register

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/hezbims/kiossku-golang-be/internal/auth/shared/domain"
	"github.com/hezbims/kiossku-golang-be/internal/platform/idempotency"
	"github.com/hezbims/kiossku-golang-be/internal/platform/middleware"
	"github.com/hezbims/kiossku-golang-be/internal/platform/supabase"
)

const testIdempotencyKey = "123e4567-e89b-42d3-a456-426614174000"

func testRouter(svc *Service, idem idempotency.Store, limit int) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	handler := NewHandler(svc)
	router.POST(
		"/api/auth/register",
		middleware.RateLimitIP(middleware.NewLimiter(limit, time.Minute)),
		RateLimitIdentifier(middleware.NewLimiter(limit, time.Minute)),
		RegisterIdempotency(idem, handler),
		handler.Register,
	)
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

func errorPayload(t *testing.T, rec *httptest.ResponseRecorder) []responseErrorItem {
	t.Helper()
	var payload struct {
		Errors []responseErrorItem `json:"errors"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	return payload.Errors
}

type responseErrorItem struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

func TestHandlerRegisterAccepted(t *testing.T) {
	repo := newFakeRepository()
	idem := newFakeIdempotencyStore()
	userID := uuid.Must(uuid.NewV7())
	provider := &fakeProvider{result: supabase.SignUpResult{
		UserID:                    userID.String(),
		EmailVerificationRequired: true,
	}}
	router := testRouter(NewService(repo, provider), idem, 100)

	rec := performRegister(t, router, testIdempotencyKey, requestBody())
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
	record := idem.records[uuid.MustParse(testIdempotencyKey)]
	if record == nil || record.Status != idempotency.StatusSucceeded {
		t.Fatalf("expected succeeded record, got %#v", record)
	}
}

func TestHandlerRegisterIdempotentReplay(t *testing.T) {
	repo := newFakeRepository()
	idem := newFakeIdempotencyStore()
	userID := uuid.Must(uuid.NewV7())
	provider := &fakeProvider{result: supabase.SignUpResult{
		UserID:                    userID.String(),
		EmailVerificationRequired: true,
	}}
	router := testRouter(NewService(repo, provider), idem, 100)

	first := performRegister(t, router, testIdempotencyKey, requestBody())
	if first.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", first.Code, first.Body.String())
	}
	second := performRegister(t, router, testIdempotencyKey, requestBody())
	if second.Code != http.StatusCreated {
		t.Fatalf("expected replayed 201, got %d: %s", second.Code, second.Body.String())
	}
	if second.Body.String() != first.Body.String() {
		t.Fatalf("expected replayed body %s, got %s", first.Body.String(), second.Body.String())
	}
	if provider.calls != 1 {
		t.Fatalf("expected one signup call, got %d", provider.calls)
	}
}

func TestHandlerRegisterIdempotencyKeyConflict(t *testing.T) {
	repo := newFakeRepository()
	idem := newFakeIdempotencyStore()
	provider := &fakeProvider{result: supabase.SignUpResult{
		UserID:                    uuid.Must(uuid.NewV7()).String(),
		EmailVerificationRequired: true,
	}}
	router := testRouter(NewService(repo, provider), idem, 100)

	first := performRegister(t, router, testIdempotencyKey, requestBody())
	if first.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", first.Code, first.Body.String())
	}

	body := requestBody()
	body["full_name"] = "Different Name"
	rec := performRegister(t, router, testIdempotencyKey, body)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("expected empty body for conflict, got %s", rec.Body.String())
	}
	if provider.calls != 1 {
		t.Fatalf("expected one signup call, got %d", provider.calls)
	}
}

func TestHandlerRegisterInvalidEmail(t *testing.T) {
	repo := newFakeRepository()
	idem := newFakeIdempotencyStore()
	provider := &fakeProvider{}
	router := testRouter(NewService(repo, provider), idem, 100)
	body := requestBody()
	body["email"] = "not-an-email"

	rec := performRegister(t, router, testIdempotencyKey, body)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422, got %d: %s", rec.Code, rec.Body.String())
	}

	payload := errorPayload(t, rec)
	if len(payload) == 0 || payload[0].Type != string(domain.CodeEmailInvalid) || payload[0].Message != "Email is invalid" {
		t.Fatalf("unexpected error payload: %s", rec.Body.String())
	}
	if provider.calls != 0 {
		t.Fatalf("provider should not be called, got %d calls", provider.calls)
	}
	if len(idem.records) != 0 {
		t.Fatalf("validation failure should not reserve an idempotency record")
	}
}

func TestHandlerRegisterRejectsInvalidIdempotencyKey(t *testing.T) {
	router := testRouter(NewService(newFakeRepository(), &fakeProvider{}), newFakeIdempotencyStore(), 100)
	rec := performRegister(t, router, "not-a-uuid", requestBody())
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("expected empty body, got %s", rec.Body.String())
	}
}

func TestHandlerRegisterRateLimited(t *testing.T) {
	router := testRouter(NewService(newFakeRepository(), &fakeProvider{}), newFakeIdempotencyStore(), 1)
	body := requestBody()
	body["email"] = "invalid"
	performRegister(t, router, testIdempotencyKey, body)
	rec := performRegister(t, router, testIdempotencyKey, body)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("expected empty body, got %s", rec.Body.String())
	}
}

func TestHandlerRegisterProviderRateLimitedReturnsBareStatus(t *testing.T) {
	repo := newFakeRepository()
	idem := newFakeIdempotencyStore()
	provider := &fakeProvider{err: &supabase.APIError{
		StatusCode: 429,
		ErrorCode:  "over_request_rate_limit",
		Message:    "Too many requests",
	}}
	router := testRouter(NewService(repo, provider), idem, 100)

	first := performRegister(t, router, testIdempotencyKey, requestBody())
	if first.Code != http.StatusTooManyRequests || first.Body.Len() != 0 {
		t.Fatalf("expected bare 429, got %d: %s", first.Code, first.Body.String())
	}
	second := performRegister(t, router, testIdempotencyKey, requestBody())
	if second.Code != http.StatusTooManyRequests || second.Body.Len() != 0 {
		t.Fatalf("expected replayed bare 429, got %d: %s", second.Code, second.Body.String())
	}
	if provider.calls != 1 {
		t.Fatalf("expected one signup call, got %d", provider.calls)
	}
}

func TestHandlerRegisterAmbiguousErrorReconcilesExistingUser(t *testing.T) {
	repo := newFakeRepository()
	idem := newFakeIdempotencyStore()
	userID := uuid.Must(uuid.NewV7())
	provider := &fakeProvider{err: errors.New("timeout")}
	router := testRouter(NewService(repo, provider), idem, 100)
	key := uuid.MustParse(testIdempotencyKey)

	first := performRegister(t, router, testIdempotencyKey, requestBody())
	if first.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d: %s", first.Code, first.Body.String())
	}
	record := idem.records[key]
	if record == nil || record.Status != idempotency.StatusPending {
		t.Fatalf("expected pending record, got %#v", record)
	}

	repo.markerUsers["budi@example.com:"+record.ID.String()] = fakeMarkerUser{
		userID:         userID,
		emailConfirmed: false,
	}

	second := performRegister(t, router, testIdempotencyKey, requestBody())
	if second.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", second.Code, second.Body.String())
	}
	var payload struct {
		Data RegisterResult `json:"data"`
	}
	if err := json.Unmarshal(second.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Data.UserID != userID.String() || !payload.Data.EmailVerificationRequired {
		t.Fatalf("unexpected response: %s", second.Body.String())
	}
	if provider.calls != 1 {
		t.Fatalf("expected no retry signup when user already exists, got %d", provider.calls)
	}
	if record.Status != idempotency.StatusSucceeded {
		t.Fatalf("expected succeeded record, got %#v", record)
	}
}

func TestHandlerRegisterPendingInProgress(t *testing.T) {
	repo := newFakeRepository()
	idem := newFakeIdempotencyStore()
	provider := &fakeProvider{err: errors.New("timeout")}
	router := testRouter(NewService(repo, provider), idem, 100)

	first := performRegister(t, router, testIdempotencyKey, requestBody())
	if first.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d: %s", first.Code, first.Body.String())
	}
	second := performRegister(t, router, testIdempotencyKey, requestBody())
	if second.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d: %s", second.Code, second.Body.String())
	}
	if second.Body.Len() != 0 {
		t.Fatalf("expected empty body for in-progress conflict, got %s", second.Body.String())
	}
	if provider.calls != 1 {
		t.Fatalf("expected one signup call, got %d", provider.calls)
	}
}

func TestHandlerRegisterStalePendingRetriesSignup(t *testing.T) {
	repo := newFakeRepository()
	idem := newFakeIdempotencyStore()
	userID := uuid.Must(uuid.NewV7())
	provider := &fakeProvider{err: errors.New("timeout")}
	router := testRouter(NewService(repo, provider), idem, 100)
	key := uuid.MustParse(testIdempotencyKey)

	if rec := performRegister(t, router, testIdempotencyKey, requestBody()); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d: %s", rec.Code, rec.Body.String())
	}
	record := idem.records[key]
	record.UpdatedAt = time.Now().Add(-time.Minute)
	repo.emailExists = true
	provider.err = nil
	provider.result = supabase.SignUpResult{
		UserID:                    userID.String(),
		EmailVerificationRequired: true,
	}

	rec := performRegister(t, router, testIdempotencyKey, requestBody())
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	if provider.calls != 2 {
		t.Fatalf("expected retry signup call, got %d", provider.calls)
	}
	if record.Status != idempotency.StatusSucceeded {
		t.Fatalf("expected succeeded record, got %#v", record)
	}
}

func TestHandlerRegisterStalePendingDuplicateEmailReconciles(t *testing.T) {
	repo := newFakeRepository()
	idem := newFakeIdempotencyStore()
	userID := uuid.Must(uuid.NewV7())
	provider := &fakeProvider{err: errors.New("timeout")}
	router := testRouter(NewService(repo, provider), idem, 100)
	key := uuid.MustParse(testIdempotencyKey)

	if rec := performRegister(t, router, testIdempotencyKey, requestBody()); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d: %s", rec.Code, rec.Body.String())
	}
	record := idem.records[key]
	record.UpdatedAt = time.Now().Add(-time.Minute)
	repo.markerUsers["budi@example.com:"+record.ID.String()] = fakeMarkerUser{
		userID:         userID,
		emailConfirmed: true,
	}
	// Simulate the first reconcile not seeing the user yet, then the duplicate
	// email response from SignUp triggering a second reconcile.
	repo.markerMisses = 1
	provider.err = supabase.ErrEmailAlreadyUsed

	rec := performRegister(t, router, testIdempotencyKey, requestBody())
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var payload struct {
		Data RegisterResult `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Data.UserID != userID.String() || payload.Data.EmailVerificationRequired {
		t.Fatalf("unexpected response: %s", rec.Body.String())
	}
	if provider.calls != 2 {
		t.Fatalf("expected retry signup call, got %d", provider.calls)
	}
}

func TestHandlerRegisterReplaysFailedResponse(t *testing.T) {
	repo := newFakeRepository()
	idem := newFakeIdempotencyStore()
	provider := &fakeProvider{err: &supabase.APIError{
		StatusCode: 422,
		ErrorCode:  "user_already_exists",
		Message:    "User already exists",
	}}
	router := testRouter(NewService(repo, provider), idem, 100)

	first := performRegister(t, router, testIdempotencyKey, requestBody())
	if first.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422, got %d: %s", first.Code, first.Body.String())
	}
	items := errorPayload(t, first)
	if len(items) == 0 || items[0].Type != string(domain.CodeEmailAlreadyUsed) {
		t.Fatalf("unexpected error payload: %s", first.Body.String())
	}

	second := performRegister(t, router, testIdempotencyKey, requestBody())
	if second.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected replayed 422, got %d: %s", second.Code, second.Body.String())
	}
	if second.Body.String() != first.Body.String() {
		t.Fatalf("expected replayed body %s, got %s", first.Body.String(), second.Body.String())
	}
	if provider.calls != 1 {
		t.Fatalf("expected one signup call, got %d", provider.calls)
	}
}
