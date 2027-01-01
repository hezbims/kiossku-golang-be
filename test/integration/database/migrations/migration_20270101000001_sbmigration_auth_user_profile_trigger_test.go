//go:build integration

package migrations_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/hezbims/kiossku-golang-be/internal/platform/database"
	"github.com/hezbims/kiossku-golang-be/test/testutils"
)

const (
	authUserProfileTriggerVersion = "20270101000001"
)

// Migration 20270101000001 adds the Supabase Auth integration: a foreign key to
// auth.users and a trigger that creates a validated public.users profile for
// permanent auth users while skipping anonymous users.
func TestMigration_20270101000001_CreatesProfilesForPermanentAndSkipsAnonymousUsers(t *testing.T) {
	ctx := context.Background()
	db := testutils.MigrationDB(t)
	db.ApplyMigrations(t, initSchemaVersion)

	// Observe (pre-state): before the Supabase migration, auth users do not
	// produce application profiles.
	beforePermanentID := testutils.MustInsertAuthUser(t, db.DB, testutils.AuthUser{
		FullName:  "Before Migration",
		PhoneE164: "+6281234567801",
	})
	assertProfileCount(t, db.DB, ctx, beforePermanentID, 0)
	beforeAnonymousID := testutils.MustInsertAuthUser(t, db.DB, testutils.AuthUser{
		FullName:    "Before Anonymous",
		PhoneE164:   "+6281234567802",
		IsAnonymous: true,
	})
	assertProfileCount(t, db.DB, ctx, beforeAnonymousID, 0)

	// Migrate.
	db.ApplyMigrations(t, authUserProfileTriggerVersion)

	// Observe (post-state): permanent users get a validated profile; anonymous
	// users are still skipped.
	afterPermanentID := testutils.MustInsertAuthUser(t, db.DB, testutils.AuthUser{
		FullName:  "  Budi Santoso  ",
		PhoneE164: " +6281234567890 ",
	})
	var fullName, phone string
	if err := db.SQL.QueryRowContext(
		ctx,
		`SELECT full_name, phone_e164 FROM public.users WHERE id = $1 AND deleted_at IS NULL`,
		afterPermanentID,
	).Scan(&fullName, &phone); err != nil {
		t.Fatalf("load created profile: %v", err)
	}
	if fullName != "Budi Santoso" || phone != "+6281234567890" {
		t.Fatalf("unexpected profile values: full_name=%q phone_e164=%q", fullName, phone)
	}

	for _, user := range []testutils.AuthUser{
		{
			FullName:    "Anonymous Flag",
			PhoneE164:   "+6281234567891",
			IsAnonymous: true,
		},
		{
			FullName:          "Anonymous Provider",
			PhoneE164:         "+6281234567892",
			AnonymousProvider: true,
		},
	} {
		anonymousID := testutils.MustInsertAuthUser(t, db.DB, user)
		assertProfileCount(t, db.DB, ctx, anonymousID, 0)
	}

	// Validation errors still reject invalid permanent users and create no profile.
	invalidID := uuid.Must(uuid.NewV7())
	_, err := testutils.InsertAuthUser(ctx, db.DB, testutils.AuthUser{
		ID:        invalidID,
		Email:     "invalid@example.com",
		FullName:  "   ",
		PhoneE164: "+6281234567893",
	})
	if err == nil {
		t.Fatalf("expected invalid profile insert to fail")
	}
	if !strings.Contains(err.Error(), "FULL_NAME_EMPTY") {
		t.Fatalf("expected FULL_NAME_EMPTY error, got %v", err)
	}
	assertProfileCount(t, db.DB, ctx, invalidID, 0)
}

func assertProfileCount(t *testing.T, db *database.DB, ctx context.Context, authUserID uuid.UUID, want int) {
	t.Helper()
	var got int
	if err := db.SQL.QueryRowContext(
		ctx,
		`SELECT count(*) FROM public.users WHERE id = $1`,
		authUserID,
	).Scan(&got); err != nil {
		t.Fatalf("count profiles for auth user %s: %v", authUserID, err)
	}
	if got != want {
		t.Fatalf("expected %d profiles for auth user %s, got %d", want, authUserID, got)
	}
}
