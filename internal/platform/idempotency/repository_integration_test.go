//go:build integration

package idempotency_test

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hezbims/kiossku-golang-be/internal/platform/idempotency"
	"github.com/hezbims/kiossku-golang-be/test/testutils"
)

func TestMain(m *testing.M) {
	os.Exit(testutils.Main(m))
}

func newRepository(t *testing.T) *idempotency.Repository {
	t.Helper()
	db := testutils.Postgres(t)
	return idempotency.NewRepository(db.Client)
}

func reserveRecord(
	t *testing.T,
	repo *idempotency.Repository,
	scope, subject string,
	key uuid.UUID,
	requestHash string,
	now, expiresAt time.Time,
) *idempotency.Record {
	t.Helper()
	record, created, err := repo.Reserve(context.Background(), scope, subject, key, requestHash, now, expiresAt)
	if err != nil {
		t.Fatalf("Reserve: %v", err)
	}
	if !created {
		t.Fatalf("expected record to be created")
	}
	return record
}

func assertJSONEqual(t *testing.T, got, want []byte) {
	t.Helper()
	var gotValue, wantValue any
	if err := json.Unmarshal(got, &gotValue); err != nil {
		t.Fatalf("unmarshal got JSON: %v", err)
	}
	if err := json.Unmarshal(want, &wantValue); err != nil {
		t.Fatalf("unmarshal want JSON: %v", err)
	}
	gotCanonical, _ := json.Marshal(gotValue)
	wantCanonical, _ := json.Marshal(wantValue)
	if string(gotCanonical) != string(wantCanonical) {
		t.Fatalf("unexpected JSON body: got %s want %s", got, want)
	}
}

func TestRepositoryFind(t *testing.T) {
	repo := newRepository(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	key := uuid.Must(uuid.NewV7())

	record, found, err := repo.Find(ctx, "auth.register", "anonymous", key)
	if err != nil {
		t.Fatalf("Find missing: %v", err)
	}
	if found || record != nil {
		t.Fatalf("expected no record, got %#v found=%v", record, found)
	}

	created := reserveRecord(t, repo, "auth.register", "anonymous", key, "hash-1", now, now.Add(time.Hour))
	if err := repo.MarkSucceeded(ctx, created.ID, 201, json.RawMessage(`{"data":{"user_id":"abc"}}`)); err != nil {
		t.Fatalf("MarkSucceeded: %v", err)
	}

	record, found, err = repo.Find(ctx, "auth.register", "anonymous", key)
	if err != nil {
		t.Fatalf("Find: %v", err)
	}
	if !found || record == nil {
		t.Fatal("expected record to be found")
	}
	if record.ID != created.ID ||
		record.Scope != "auth.register" ||
		record.Subject != "anonymous" ||
		record.Key != key ||
		record.RequestHash != "hash-1" ||
		record.Status != idempotency.StatusSucceeded {
		t.Fatalf("unexpected record mapping: %#v", record)
	}
	if record.ResponseStatus == nil || *record.ResponseStatus != 201 {
		t.Fatalf("unexpected response status: %#v", record.ResponseStatus)
	}
	assertJSONEqual(t, record.ResponseBody, []byte(`{"data":{"user_id":"abc"}}`))
}

func TestRepositoryReserve(t *testing.T) {
	repo := newRepository(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	key := uuid.Must(uuid.NewV7())

	first := reserveRecord(t, repo, "auth.register", "anonymous", key, "hash-1", now, now.Add(time.Hour))
	if first.Status != idempotency.StatusPending || first.Key != key || first.RequestHash != "hash-1" {
		t.Fatalf("unexpected reserved record: %#v", first)
	}

	existing, created, err := repo.Reserve(ctx, "auth.register", "anonymous", key, "hash-2", now.Add(time.Minute), now.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("Reserve duplicate: %v", err)
	}
	if created {
		t.Fatal("expected existing record to be returned")
	}
	if existing.ID != first.ID || existing.RequestHash != "hash-1" {
		t.Fatalf("expected original record, got %#v", existing)
	}

	replaced, created, err := repo.Reserve(ctx, "auth.register", "anonymous", key, "hash-3", now.Add(2*time.Hour), now.Add(3*time.Hour))
	if err != nil {
		t.Fatalf("Reserve expired: %v", err)
	}
	if !created {
		t.Fatal("expected expired record to be replaced")
	}
	if replaced.ID == first.ID || replaced.Status != idempotency.StatusPending || replaced.RequestHash != "hash-3" {
		t.Fatalf("unexpected replacement record: %#v", replaced)
	}

	found, ok, err := repo.Find(ctx, "auth.register", "anonymous", key)
	if err != nil {
		t.Fatalf("Find after replace: %v", err)
	}
	if !ok || found.ID != replaced.ID || found.RequestHash != "hash-3" {
		t.Fatalf("expected replacement record to be persisted, got %#v", found)
	}
}

func TestRepositoryMarkSucceeded(t *testing.T) {
	repo := newRepository(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)

	t.Run("stores status and JSON body", func(t *testing.T) {
		key := uuid.Must(uuid.NewV7())
		record := reserveRecord(t, repo, "auth.register", "anonymous", key, "hash", now, now.Add(time.Hour))

		body := json.RawMessage(`{"data":{"ok":true}}`)
		if err := repo.MarkSucceeded(ctx, record.ID, 201, body); err != nil {
			t.Fatalf("MarkSucceeded: %v", err)
		}

		got, found, err := repo.Find(ctx, "auth.register", "anonymous", key)
		if err != nil || !found {
			t.Fatalf("Find: found=%v err=%v", found, err)
		}
		if got.Status != idempotency.StatusSucceeded {
			t.Fatalf("unexpected status: %s", got.Status)
		}
		if got.ResponseStatus == nil || *got.ResponseStatus != 201 {
			t.Fatalf("unexpected response status: %#v", got.ResponseStatus)
		}
		assertJSONEqual(t, got.ResponseBody, body)
	})

	t.Run("empty body stays null", func(t *testing.T) {
		key := uuid.Must(uuid.NewV7())
		record := reserveRecord(t, repo, "auth.register", "anonymous", key, "hash", now, now.Add(time.Hour))

		if err := repo.MarkSucceeded(ctx, record.ID, 204, nil); err != nil {
			t.Fatalf("MarkSucceeded: %v", err)
		}
		got, found, err := repo.Find(ctx, "auth.register", "anonymous", key)
		if err != nil || !found {
			t.Fatalf("Find: found=%v err=%v", found, err)
		}
		if len(got.ResponseBody) != 0 {
			t.Fatalf("expected empty response body, got %s", got.ResponseBody)
		}
		if got.ResponseStatus == nil || *got.ResponseStatus != 204 {
			t.Fatalf("unexpected response status: %#v", got.ResponseStatus)
		}
	})

	t.Run("missing record errors", func(t *testing.T) {
		if err := repo.MarkSucceeded(ctx, uuid.Must(uuid.NewV7()), 200, nil); err == nil {
			t.Fatal("expected error for missing record")
		}
	})
}

func TestRepositoryMarkFailed(t *testing.T) {
	repo := newRepository(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)

	t.Run("stores status and JSON body", func(t *testing.T) {
		key := uuid.Must(uuid.NewV7())
		record := reserveRecord(t, repo, "auth.register", "anonymous", key, "hash", now, now.Add(time.Hour))

		body := json.RawMessage(`{"errors":[{"type":"EMAIL_ALREADY_USED"}]}`)
		if err := repo.MarkFailed(ctx, record.ID, 422, body); err != nil {
			t.Fatalf("MarkFailed: %v", err)
		}

		got, found, err := repo.Find(ctx, "auth.register", "anonymous", key)
		if err != nil || !found {
			t.Fatalf("Find: found=%v err=%v", found, err)
		}
		if got.Status != idempotency.StatusFailed {
			t.Fatalf("unexpected status: %s", got.Status)
		}
		if got.ResponseStatus == nil || *got.ResponseStatus != 422 {
			t.Fatalf("unexpected response status: %#v", got.ResponseStatus)
		}
		assertJSONEqual(t, got.ResponseBody, body)
	})

	t.Run("empty body stays null", func(t *testing.T) {
		key := uuid.Must(uuid.NewV7())
		record := reserveRecord(t, repo, "auth.register", "anonymous", key, "hash", now, now.Add(time.Hour))

		if err := repo.MarkFailed(ctx, record.ID, 409, nil); err != nil {
			t.Fatalf("MarkFailed: %v", err)
		}
		got, found, err := repo.Find(ctx, "auth.register", "anonymous", key)
		if err != nil || !found {
			t.Fatalf("Find: found=%v err=%v", found, err)
		}
		if len(got.ResponseBody) != 0 {
			t.Fatalf("expected empty response body, got %s", got.ResponseBody)
		}
		if got.ResponseStatus == nil || *got.ResponseStatus != 409 {
			t.Fatalf("unexpected response status: %#v", got.ResponseStatus)
		}
	})
}

func TestRepositoryDelete(t *testing.T) {
	repo := newRepository(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	key := uuid.Must(uuid.NewV7())

	record := reserveRecord(t, repo, "auth.register", "anonymous", key, "hash", now, now.Add(time.Hour))
	if err := repo.Delete(ctx, record.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	_, found, err := repo.Find(ctx, "auth.register", "anonymous", key)
	if err != nil {
		t.Fatalf("Find after delete: %v", err)
	}
	if found {
		t.Fatal("expected record to be deleted")
	}

	if err := repo.Delete(ctx, uuid.Must(uuid.NewV7())); err != nil {
		t.Fatalf("Delete missing should be ignored: %v", err)
	}
}

func TestRepositoryDeleteExpired(t *testing.T) {
	repo := newRepository(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	cutoff := now.Add(time.Hour)

	for i, expiresAt := range []time.Time{
		now.Add(-time.Hour),
		now.Add(30 * time.Minute),
		cutoff,
		now.Add(2 * time.Hour),
	} {
		reserveRecord(
			t,
			repo,
			"auth.register",
			"anonymous",
			uuid.Must(uuid.NewV7()),
			"hash-"+string(rune('a'+i)),
			now,
			expiresAt,
		)
	}

	deleted, err := repo.DeleteExpired(ctx, cutoff)
	if err != nil {
		t.Fatalf("DeleteExpired: %v", err)
	}
	if deleted != 2 {
		t.Fatalf("expected 2 expired records deleted, got %d", deleted)
	}
}
