package middleware

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/hezbims/kiossku-golang-be/internal/platform/idempotency"
	"github.com/hezbims/kiossku-golang-be/internal/platform/response"
)

const (
	idempotencyHeaderName = "Idempotency-Key"

	idempotencyRecordContextKey = "platform.middleware.idempotency.record"
	idempotencyRetryContextKey  = "platform.middleware.idempotency.retry"
	idempotencySkipContextKey   = "platform.middleware.idempotency.skip_persistence"

	defaultIdempotencyTTL      = 24 * time.Hour
	defaultIdempotencyGrace    = 30 * time.Second
	defaultIdempotencyMaxBytes = int64(1 << 20)

	idempotencyKeyInvalidType  = "IDEMPOTENCY_KEY_INVALID"
	idempotencyKeyConflictType = "IDEMPOTENCY_KEY_CONFLICT"
	idempotencyInProgressType  = "IDEMPOTENCY_IN_PROGRESS"
	invalidRequestType         = "INVALID_REQUEST"
	internalErrorType          = "INTERNAL_ERROR"

	idempotencyKeyInvalidMessage  = "Idempotency-Key header is invalid"
	idempotencyKeyConflictMessage = "Idempotency-Key was already used with different request data"
	idempotencyInProgressMessage  = "Request with this Idempotency-Key is still in progress"
	invalidRequestMessage         = "Request body is invalid"
	internalErrorMessage          = "Internal server error"
)

var idempotencyKeyPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-4[0-9a-fA-F]{3}-[89abAB][0-9a-fA-F]{3}-[0-9a-fA-F]{12}$`)

// PendingAction tells the idempotency middleware what to do after OnPending
// handles a pending record.
type PendingAction int

const (
	// PendingPersist stores the response written by OnPending as the final
	// outcome for the record.
	PendingPersist PendingAction = iota
	// PendingKeep sends the response written by OnPending without changing the
	// pending record.
	PendingKeep
	// PendingRetry executes the downstream handler with the same pending record.
	PendingRetry
)

// PendingHandler handles an existing pending idempotency record. The callback
// may write a response and return PendingPersist or PendingKeep, or return
// PendingRetry to let the handler execute again.
type PendingHandler func(c *gin.Context, record *idempotency.Record, body []byte) PendingAction

// IdempotencyConfig configures the idempotency middleware. Zero values fall
// back to defaults.
type IdempotencyConfig struct {
	Scope        string
	Subject      func(*gin.Context) string
	TTL          time.Duration
	PendingGrace time.Duration
	Now          func() time.Time
	MaxBodyBytes int64
	RequestHash  func(c *gin.Context, body []byte) string
	OnPending    PendingHandler
}

// Idempotency deduplicates requests per scope, subject, and Idempotency-Key.
// Responses are captured and stored so repeated requests replay the original
// status and body.
func Idempotency(store idempotency.Store, cfg IdempotencyConfig) gin.HandlerFunc {
	if cfg.TTL <= 0 {
		cfg.TTL = defaultIdempotencyTTL
	}
	if cfg.PendingGrace <= 0 {
		cfg.PendingGrace = defaultIdempotencyGrace
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.MaxBodyBytes <= 0 {
		cfg.MaxBodyBytes = defaultIdempotencyMaxBytes
	}
	if cfg.RequestHash == nil {
		cfg.RequestHash = hashRequestBody
	}
	if cfg.Subject == nil {
		cfg.Subject = func(*gin.Context) string { return "anonymous" }
	}

	return func(c *gin.Context) {
		rawKey := strings.TrimSpace(c.GetHeader(idempotencyHeaderName))
		if !idempotencyKeyPattern.MatchString(rawKey) {
			writeIdempotencyError(c, http.StatusBadRequest, idempotencyKeyInvalidType, idempotencyKeyInvalidMessage)
			return
		}
		key, err := uuid.Parse(rawKey)
		if err != nil {
			writeIdempotencyError(c, http.StatusBadRequest, idempotencyKeyInvalidType, idempotencyKeyInvalidMessage)
			return
		}

		body, ok := readAndRestoreBody(c, cfg.MaxBodyBytes)
		if !ok {
			writeIdempotencyError(c, http.StatusBadRequest, invalidRequestType, invalidRequestMessage)
			return
		}

		scope := cfg.Scope
		if scope == "" {
			path := c.FullPath()
			if path == "" {
				path = c.Request.URL.Path
			}
			scope = c.Request.Method + " " + path
		}
		subject := cfg.Subject(c)
		requestHash := cfg.RequestHash(c, body)
		now := cfg.Now()
		ctx := c.Request.Context()

		existing, found, err := store.Find(ctx, scope, subject, key)
		if err != nil {
			writeIdempotencyError(c, http.StatusInternalServerError, internalErrorType, internalErrorMessage)
			return
		}
		if found && !existing.ExpiresAt.Before(now) {
			handleExistingRecord(c, store, cfg, existing, requestHash, body, now)
			return
		}

		record, created, err := store.Reserve(ctx, scope, subject, key, requestHash, now, now.Add(cfg.TTL))
		if err != nil {
			writeIdempotencyError(c, http.StatusInternalServerError, internalErrorType, internalErrorMessage)
			return
		}
		if !created {
			handleExistingRecord(c, store, cfg, record, requestHash, body, now)
			return
		}

		runHandler(c, store, record, false)
	}
}

func handleExistingRecord(
	c *gin.Context,
	store idempotency.Store,
	cfg IdempotencyConfig,
	record *idempotency.Record,
	requestHash string,
	body []byte,
	now time.Time,
) {
	if record.RequestHash != requestHash {
		writeIdempotencyError(c, http.StatusConflict, idempotencyKeyConflictType, idempotencyKeyConflictMessage)
		return
	}

	switch record.Status {
	case idempotency.StatusSucceeded, idempotency.StatusFailed:
		writeStoredResponse(c, record)
	case idempotency.StatusPending:
		handlePendingRecord(c, store, cfg, record, body, now)
	default:
		writeIdempotencyError(c, http.StatusInternalServerError, internalErrorType, internalErrorMessage)
	}
}

func handlePendingRecord(
	c *gin.Context,
	store idempotency.Store,
	cfg IdempotencyConfig,
	record *idempotency.Record,
	body []byte,
	now time.Time,
) {
	if cfg.OnPending == nil {
		if now.Sub(record.UpdatedAt) < cfg.PendingGrace {
			writeIdempotencyError(c, http.StatusConflict, idempotencyInProgressType, idempotencyInProgressMessage)
			return
		}
		runHandler(c, store, record, true)
		return
	}

	capture := beginCapture(c)
	defer capture.restore(c)
	action := cfg.OnPending(c, record, body)
	switch action {
	case PendingPersist:
		if !capture.written() {
			capture.restore(c)
			writeIdempotencyError(c, http.StatusInternalServerError, internalErrorType, internalErrorMessage)
			return
		}
		ok := persistCaptured(c, store, record, capture)
		capture.restore(c)
		if !ok {
			writeIdempotencyError(c, http.StatusInternalServerError, internalErrorType, internalErrorMessage)
			return
		}
		capture.commit(c)
		c.Abort()
	case PendingKeep:
		if !capture.written() {
			capture.restore(c)
			writeIdempotencyError(c, http.StatusInternalServerError, internalErrorType, internalErrorMessage)
			return
		}
		capture.restore(c)
		capture.commit(c)
		c.Abort()
	case PendingRetry:
		capture.restore(c)
		runHandler(c, store, record, true)
	default:
		capture.restore(c)
		writeIdempotencyError(c, http.StatusInternalServerError, internalErrorType, internalErrorMessage)
	}
}

func runHandler(c *gin.Context, store idempotency.Store, record *idempotency.Record, retry bool) {
	c.Set(idempotencyRecordContextKey, record)
	c.Set(idempotencyRetryContextKey, retry)

	capture := beginCapture(c)
	defer capture.restore(c)
	c.Next()
	capture.restore(c)

	if !capture.written() {
		writeIdempotencyError(c, http.StatusInternalServerError, internalErrorType, internalErrorMessage)
		return
	}

	if c.GetBool(idempotencySkipContextKey) {
		if err := store.Delete(c.Request.Context(), record.ID); err != nil {
			writeIdempotencyError(c, http.StatusInternalServerError, internalErrorType, internalErrorMessage)
			return
		}
		capture.commit(c)
		c.Abort()
		return
	}

	if !persistCaptured(c, store, record, capture) {
		writeIdempotencyError(c, http.StatusInternalServerError, internalErrorType, internalErrorMessage)
		return
	}

	capture.commit(c)
	c.Abort()
}

func persistCaptured(c *gin.Context, store idempotency.Store, record *idempotency.Record, capture *responseCapture) bool {
	status := capture.Status()
	body := capture.body.Bytes()
	ctx := c.Request.Context()

	switch {
	case status >= 200 && status < 400:
		return store.MarkSucceeded(ctx, record.ID, status, body) == nil
	case status >= 400 && status < 500:
		return store.MarkFailed(ctx, record.ID, status, body) == nil
	default:
		// Server errors leave the record pending so the request can be retried.
		return true
	}
}

func writeStoredResponse(c *gin.Context, record *idempotency.Record) {
	if record.ResponseStatus == nil || len(record.ResponseBody) == 0 {
		writeIdempotencyError(c, http.StatusInternalServerError, internalErrorType, internalErrorMessage)
		return
	}
	c.Data(*record.ResponseStatus, "application/json; charset=utf-8", record.ResponseBody)
	c.Abort()
}

func writeIdempotencyError(c *gin.Context, status int, code, message string) {
	response.WriteErrors(c, status, []response.ErrorItem{{
		Type:    code,
		Message: message,
	}})
	c.Abort()
}

func readAndRestoreBody(c *gin.Context, maxBytes int64) ([]byte, bool) {
	if c.Request.Body == nil {
		return []byte{}, true
	}

	original := c.Request.Body
	body, err := io.ReadAll(io.LimitReader(original, maxBytes+1))
	if err != nil || int64(len(body)) > maxBytes {
		c.Request.Body = &multiReadCloser{
			Reader: io.MultiReader(bytes.NewReader(body), original),
			Closer: original,
		}
		return nil, false
	}

	c.Request.Body = io.NopCloser(bytes.NewReader(body))
	return body, true
}

type multiReadCloser struct {
	io.Reader
	io.Closer
}

func hashRequestBody(_ *gin.Context, body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

type responseCapture struct {
	gin.ResponseWriter
	status int
	body   bytes.Buffer
}

func beginCapture(c *gin.Context) *responseCapture {
	capture := &responseCapture{ResponseWriter: c.Writer}
	c.Writer = capture
	return capture
}

func (w *responseCapture) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
}

func (w *responseCapture) WriteHeaderNow() {}

func (w *responseCapture) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.body.Write(data)
}

func (w *responseCapture) WriteString(value string) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.body.WriteString(value)
}

func (w *responseCapture) Status() int {
	if w.status == 0 {
		return http.StatusOK
	}
	return w.status
}

func (w *responseCapture) Size() int {
	return w.body.Len()
}

func (w *responseCapture) Written() bool {
	return w.status != 0
}

func (w *responseCapture) Flush() {}

func (w *responseCapture) written() bool {
	return w.status != 0 || w.body.Len() > 0
}

func (w *responseCapture) restore(c *gin.Context) {
	c.Writer = w.ResponseWriter
}

func (w *responseCapture) commit(c *gin.Context) {
	w.ResponseWriter.WriteHeader(w.Status())
	if w.body.Len() > 0 {
		_, _ = w.ResponseWriter.Write(w.body.Bytes())
	}
}

// IdempotencyRecord returns the idempotency record attached to the current
// request, or nil when the route is not protected by idempotency middleware.
func IdempotencyRecord(c *gin.Context) *idempotency.Record {
	value, ok := c.Get(idempotencyRecordContextKey)
	if !ok {
		return nil
	}
	record, _ := value.(*idempotency.Record)
	return record
}

// IsIdempotencyRetry reports whether the handler is executing a pending record
// again instead of a fresh request.
func IsIdempotencyRetry(c *gin.Context) bool {
	return c.GetBool(idempotencyRetryContextKey)
}

// SkipIdempotencyPersistence tells the middleware not to store the response
// and to release the reserved key. Use it for local validation failures that
// should not consume the Idempotency-Key.
func SkipIdempotencyPersistence(c *gin.Context) {
	c.Set(idempotencySkipContextKey, true)
}
