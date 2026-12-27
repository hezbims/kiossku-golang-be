//go:build integration

package repository_test

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"

	"github.com/hezbims/kiossku-golang-be/internal/auth/shared/repository"
	"github.com/hezbims/kiossku-golang-be/internal/platform/database"
	"github.com/hezbims/kiossku-golang-be/test/testutils"
)

func TestMain(m *testing.M) {
	os.Exit(testutils.Main(m))
}

func newRepository(t *testing.T) (*repository.Repository, *database.DB) {
	t.Helper()
	db := testutils.Postgres(t)
	return repository.NewRepository(db.Client, db.SQL), db
}

func TestRepositoryEmailExists(t *testing.T) {
	repo, db := newRepository(t)
	ctx := context.Background()

	testutils.MustInsertAuthUser(t, db, testutils.AuthUser{
		Email:     "Budi@Example.com",
		FullName:  "Budi Santoso",
		PhoneE164: "+628111111111",
	})

	exists, err := repo.EmailExists(ctx, "budi@example.com")
	if err != nil {
		t.Fatalf("EmailExists: %v", err)
	}
	if !exists {
		t.Fatal("expected email to exist regardless of case")
	}

	exists, err = repo.EmailExists(ctx, "nobody@example.com")
	if err != nil {
		t.Fatalf("EmailExists missing: %v", err)
	}
	if exists {
		t.Fatal("expected missing email to not exist")
	}
}

func TestRepositoryPhoneExistsActiveAndSoftDeleted(t *testing.T) {
	repo, db := newRepository(t)
	ctx := context.Background()

	userID := testutils.MustInsertAuthUser(t, db, testutils.AuthUser{
		Email:     "budi@example.com",
		FullName:  "Budi Santoso",
		PhoneE164: "+6281234567890",
	})

	exists, err := repo.PhoneExists(ctx, "+6281234567890")
	if err != nil {
		t.Fatalf("PhoneExists active: %v", err)
	}
	if !exists {
		t.Fatal("expected active phone to exist")
	}

	if _, err := db.SQL.ExecContext(
		ctx,
		`UPDATE public.users SET deleted_at = now() WHERE id = $1`,
		userID,
	); err != nil {
		t.Fatalf("soft delete user: %v", err)
	}

	exists, err = repo.PhoneExists(ctx, "+6281234567890")
	if err != nil {
		t.Fatalf("PhoneExists soft deleted: %v", err)
	}
	if exists {
		t.Fatal("expected soft-deleted phone to not be considered in use")
	}

	exists, err = repo.PhoneExists(ctx, "+628999999999")
	if err != nil {
		t.Fatalf("PhoneExists missing: %v", err)
	}
	if exists {
		t.Fatal("expected missing phone to not exist")
	}
}

func TestRepositoryFindUserByMarker(t *testing.T) {
	repo, db := newRepository(t)
	ctx := context.Background()

	unconfirmedID := testutils.MustInsertAuthUser(t, db, testutils.AuthUser{
		Email:          "unconfirmed@example.com",
		FullName:       "Unconfirmed User",
		PhoneE164:      "+628111111112",
		AttemptID:      "attempt-unconfirmed",
		EmailConfirmed: false,
	})
	confirmedID := testutils.MustInsertAuthUser(t, db, testutils.AuthUser{
		Email:          "confirmed@example.com",
		FullName:       "Confirmed User",
		PhoneE164:      "+628111111113",
		AttemptID:      "attempt-confirmed",
		EmailConfirmed: true,
	})

	id, confirmed, found, err := repo.FindUserByMarker(ctx, "UNCONFIRMED@example.com", "attempt-unconfirmed")
	if err != nil {
		t.Fatalf("FindUserByMarker unconfirmed: %v", err)
	}
	if !found || id != unconfirmedID || confirmed {
		t.Fatalf("unexpected unconfirmed result: id=%s confirmed=%v found=%v", id, confirmed, found)
	}

	id, confirmed, found, err = repo.FindUserByMarker(ctx, "confirmed@example.com", "attempt-confirmed")
	if err != nil {
		t.Fatalf("FindUserByMarker confirmed: %v", err)
	}
	if !found || id != confirmedID || !confirmed {
		t.Fatalf("unexpected confirmed result: id=%s confirmed=%v found=%v", id, confirmed, found)
	}

	id, confirmed, found, err = repo.FindUserByMarker(ctx, "confirmed@example.com", "wrong-attempt")
	if err != nil {
		t.Fatalf("FindUserByMarker wrong marker: %v", err)
	}
	if found || confirmed || id != uuid.Nil {
		t.Fatalf("expected no result for wrong marker, got id=%s confirmed=%v found=%v", id, confirmed, found)
	}

	id, confirmed, found, err = repo.FindUserByMarker(ctx, "missing@example.com", "attempt-confirmed")
	if err != nil {
		t.Fatalf("FindUserByMarker missing email: %v", err)
	}
	if found || confirmed || id != uuid.Nil {
		t.Fatalf("expected no result for missing email, got id=%s confirmed=%v found=%v", id, confirmed, found)
	}
}
