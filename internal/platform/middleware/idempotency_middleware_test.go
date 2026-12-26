package middleware

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/hezbims/kiossku-golang-be/internal/platform/idempotency"
)

const middlewareTestKey = "123e4567-e89b-42d3-a456-426614174000"

type memoryIdempotencyStore struct {
	mu      sync.Mutex
	records map[uuid.UUID]*idempotency.Record
}

func newMemoryIdempotencyStore() *memoryIdempotencyStore {
	return &memoryIdempotencyStore{records: make(map[uuid.UUID]*idempotency.Record)}
}

func (s *memoryIdempotencyStore) Find(_ context.Context, scope, subject string, key uuid.UUID) (*idempotency.Record, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.records[key]
	if !ok || record.Scope != scope || record.Subject != subject {
		return nil, false, nil
	}
	return cloneRecord(record), true, nil
}

func (s *memoryIdempotencyStore) Reserve(_ context.Context, scope, subject string, key uuid.UUID, hash string, now, expiresAt time.Time) (*idempotency.Record, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if existing, ok := s.records[key]; ok && !existing.ExpiresAt.Before(now) {
		return cloneRecord(existing), false, nil
	}
	record := &idempotency.Record{
		ID:          uuid.Must(uuid.NewV7()),
		Scope:       scope,
		Subject:     subject,
		Key:         key,
		RequestHash: hash,
		Status:      idempotency.StatusPending,
		ExpiresAt:   expiresAt,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	s.records[key] = record
	return cloneRecord(record), true, nil
}

func (s *memoryIdempotencyStore) MarkSucceeded(_ context.Context, id uuid.UUID, status int, body json.RawMessage) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, record := range s.records {
		if record.ID == id {
			record.Status = idempotency.StatusSucceeded
			record.ResponseStatus = &status
			record.ResponseBody = append(json.RawMessage(nil), body...)
		}
	}
	return nil
}

func (s *memoryIdempotencyStore) MarkFailed(_ context.Context, id uuid.UUID, status int, body json.RawMessage) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, record := range s.records {
		if record.ID == id {
			record.Status = idempotency.StatusFailed
			record.ResponseStatus = &status
			record.ResponseBody = append(json.RawMessage(nil), body...)
		}
	}
	return nil
}

func (s *memoryIdempotencyStore) Delete(_ context.Context, id uuid.UUID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for key, record := range s.records {
		if record.ID == id {
			delete(s.records, key)
		}
	}
	return nil
}

func cloneRecord(record *idempotency.Record) *idempotency.Record {
	copyRecord := *record
	if record.ResponseStatus != nil {
		status := *record.ResponseStatus
		copyRecord.ResponseStatus = &status
	}
	copyRecord.ResponseBody = append(json.RawMessage(nil), record.ResponseBody...)
	return &copyRecord
}

func idempotencyTestRouter(handler gin.HandlerFunc, cfg IdempotencyConfig) (*gin.Engine, *memoryIdempotencyStore) {
	gin.SetMode(gin.TestMode)
	store := newMemoryIdempotencyStore()
	if cfg.Scope == "" {
		cfg.Scope = "test.scope"
	}
	router := gin.New()
	router.POST("/test", Idempotency(store, cfg), handler)
	return router, store
}

func performIdempotentRequest(t *testing.T, router *gin.Engine, key, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/test", bytes.NewReader([]byte(body)))
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestIdempotencyReplaysResponseAndRejectsConflict(t *testing.T) {
	calls := 0
	router, store := idempotencyTestRouter(func(c *gin.Context) {
		calls++
		c.JSON(http.StatusCreated, gin.H{"ok": true})
	}, IdempotencyConfig{TTL: time.Hour})

	first := performIdempotentRequest(t, router, middlewareTestKey, `{"name":"a"}`)
	if first.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", first.Code, first.Body.String())
	}
	second := performIdempotentRequest(t, router, middlewareTestKey, `{"name":"a"}`)
	if second.Code != http.StatusCreated || second.Body.String() != first.Body.String() {
		t.Fatalf("expected replayed 201, got %d: %s", second.Code, second.Body.String())
	}
	if calls != 1 {
		t.Fatalf("expected one handler call, got %d", calls)
	}

	conflict := performIdempotentRequest(t, router, middlewareTestKey, `{"name":"b"}`)
	if conflict.Code != http.StatusConflict || conflict.Body.Len() != 0 {
		t.Fatalf("expected bare 409, got %d: %s", conflict.Code, conflict.Body.String())
	}
	if calls != 1 {
		t.Fatalf("expected one handler call after conflict, got %d", calls)
	}
	record := store.records[uuid.MustParse(middlewareTestKey)]
	if record == nil || record.Status != idempotency.StatusSucceeded {
		t.Fatalf("expected succeeded record, got %#v", record)
	}
}

func TestIdempotencyRejectsInvalidKey(t *testing.T) {
	router, store := idempotencyTestRouter(func(c *gin.Context) {
		t.Fatal("handler should not run for invalid key")
	}, IdempotencyConfig{})

	for _, key := range []string{"", "not-a-uuid"} {
		rec := performIdempotentRequest(t, router, key, `{}`)
		if rec.Code != http.StatusBadRequest || rec.Body.Len() != 0 {
			t.Fatalf("expected bare 400 for key %q, got %d: %s", key, rec.Code, rec.Body.String())
		}
	}
	if len(store.records) != 0 {
		t.Fatalf("expected no records, got %d", len(store.records))
	}
}

func TestIdempotencyServerErrorStaysPending(t *testing.T) {
	calls := 0
	router, store := idempotencyTestRouter(func(c *gin.Context) {
		calls++
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "pending"})
	}, IdempotencyConfig{TTL: time.Hour, PendingGrace: time.Minute})

	first := performIdempotentRequest(t, router, middlewareTestKey, `{"name":"a"}`)
	if first.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", first.Code)
	}
	record := store.records[uuid.MustParse(middlewareTestKey)]
	if record == nil || record.Status != idempotency.StatusPending {
		t.Fatalf("expected pending record, got %#v", record)
	}

	second := performIdempotentRequest(t, router, middlewareTestKey, `{"name":"a"}`)
	if second.Code != http.StatusConflict || second.Body.Len() != 0 {
		t.Fatalf("expected bare 409 in progress, got %d: %s", second.Code, second.Body.String())
	}
	if calls != 1 {
		t.Fatalf("expected one handler call, got %d", calls)
	}
}

func TestIdempotencyDefaultRetriesStalePending(t *testing.T) {
	calls := 0
	router, store := idempotencyTestRouter(func(c *gin.Context) {
		calls++
		if calls == 1 {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "pending"})
			return
		}
		c.JSON(http.StatusCreated, gin.H{"ok": true})
	}, IdempotencyConfig{TTL: time.Hour, PendingGrace: time.Minute})

	performIdempotentRequest(t, router, middlewareTestKey, `{"name":"a"}`)
	store.records[uuid.MustParse(middlewareTestKey)].UpdatedAt = time.Now().Add(-2 * time.Minute)

	second := performIdempotentRequest(t, router, middlewareTestKey, `{"name":"a"}`)
	if second.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", second.Code, second.Body.String())
	}
	if calls != 2 {
		t.Fatalf("expected retry handler call, got %d", calls)
	}
	if record := store.records[uuid.MustParse(middlewareTestKey)]; record.Status != idempotency.StatusSucceeded {
		t.Fatalf("expected succeeded record, got %#v", record)
	}
}

func TestIdempotencyOnPendingActions(t *testing.T) {
	t.Run("persist", func(t *testing.T) {
		calls := 0
		retried := false
		router, store := idempotencyTestRouter(func(c *gin.Context) {
			calls++
			retried = IsIdempotencyRetry(c)
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "pending"})
		}, IdempotencyConfig{
			TTL: time.Hour,
			OnPending: func(c *gin.Context, record *idempotency.Record, body []byte) PendingAction {
				c.JSON(http.StatusCreated, gin.H{"reconciled": true})
				return PendingPersist
			},
		})

		performIdempotentRequest(t, router, middlewareTestKey, `{"name":"a"}`)
		second := performIdempotentRequest(t, router, middlewareTestKey, `{"name":"a"}`)
		if second.Code != http.StatusCreated || calls != 1 || retried {
			t.Fatalf("expected persisted reconcile response, got %d calls=%d retried=%v", second.Code, calls, retried)
		}
		if record := store.records[uuid.MustParse(middlewareTestKey)]; record.Status != idempotency.StatusSucceeded {
			t.Fatalf("expected succeeded record, got %#v", record)
		}
	})

	t.Run("keep", func(t *testing.T) {
		calls := 0
		router, store := idempotencyTestRouter(func(c *gin.Context) {
			calls++
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "pending"})
		}, IdempotencyConfig{
			TTL: time.Hour,
			OnPending: func(c *gin.Context, record *idempotency.Record, body []byte) PendingAction {
				c.JSON(http.StatusConflict, gin.H{"error": "in progress"})
				return PendingKeep
			},
		})

		performIdempotentRequest(t, router, middlewareTestKey, `{"name":"a"}`)
		second := performIdempotentRequest(t, router, middlewareTestKey, `{"name":"a"}`)
		if second.Code != http.StatusConflict || calls != 1 {
			t.Fatalf("expected kept pending response, got %d calls=%d", second.Code, calls)
		}
		if record := store.records[uuid.MustParse(middlewareTestKey)]; record.Status != idempotency.StatusPending {
			t.Fatalf("expected pending record, got %#v", record)
		}
	})

	t.Run("retry", func(t *testing.T) {
		calls := 0
		var retried bool
		var retryRecordID uuid.UUID
		router, store := idempotencyTestRouter(func(c *gin.Context) {
			calls++
			retried = IsIdempotencyRetry(c)
			retryRecordID = IdempotencyRecord(c).ID
			if calls == 1 {
				c.JSON(http.StatusServiceUnavailable, gin.H{"error": "pending"})
				return
			}
			c.JSON(http.StatusCreated, gin.H{"ok": true})
		}, IdempotencyConfig{
			TTL: time.Hour,
			OnPending: func(c *gin.Context, record *idempotency.Record, body []byte) PendingAction {
				return PendingRetry
			},
		})

		performIdempotentRequest(t, router, middlewareTestKey, `{"name":"a"}`)
		recordID := store.records[uuid.MustParse(middlewareTestKey)].ID
		second := performIdempotentRequest(t, router, middlewareTestKey, `{"name":"a"}`)
		if second.Code != http.StatusCreated || calls != 2 || !retried || retryRecordID != recordID {
			t.Fatalf("expected retry with same record, got %d calls=%d retried=%v id=%s", second.Code, calls, retried, retryRecordID)
		}
	})
}

func TestIdempotencyReplaysEmptyBodyFailure(t *testing.T) {
	calls := 0
	router, store := idempotencyTestRouter(func(c *gin.Context) {
		calls++
		c.Status(http.StatusBadRequest)
	}, IdempotencyConfig{TTL: time.Hour})

	first := performIdempotentRequest(t, router, middlewareTestKey, `{}`)
	if first.Code != http.StatusBadRequest || first.Body.Len() != 0 {
		t.Fatalf("expected bare 400, got %d: %s", first.Code, first.Body.String())
	}
	record := store.records[uuid.MustParse(middlewareTestKey)]
	if record == nil || record.Status != idempotency.StatusFailed || len(record.ResponseBody) != 0 {
		t.Fatalf("expected failed empty-body record, got %#v", record)
	}

	second := performIdempotentRequest(t, router, middlewareTestKey, `{}`)
	if second.Code != http.StatusBadRequest || second.Body.Len() != 0 {
		t.Fatalf("expected replayed bare 400, got %d: %s", second.Code, second.Body.String())
	}
	if calls != 1 {
		t.Fatalf("expected one handler call, got %d", calls)
	}
}

func TestIdempotencySkipPersistenceReleasesKey(t *testing.T) {
	calls := 0
	router, store := idempotencyTestRouter(func(c *gin.Context) {
		calls++
		if calls == 1 {
			SkipIdempotencyPersistence(c)
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "invalid"})
			return
		}
		c.JSON(http.StatusCreated, gin.H{"ok": true})
	}, IdempotencyConfig{TTL: time.Hour})

	first := performIdempotentRequest(t, router, middlewareTestKey, `{"name":"bad"}`)
	if first.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422, got %d", first.Code)
	}
	if len(store.records) != 0 {
		t.Fatalf("expected reserved record to be released, got %d", len(store.records))
	}

	second := performIdempotentRequest(t, router, middlewareTestKey, `{"name":"good"}`)
	if second.Code != http.StatusCreated {
		t.Fatalf("expected 201 after release, got %d: %s", second.Code, second.Body.String())
	}
}
