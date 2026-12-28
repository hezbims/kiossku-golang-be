//go:build integration

package migrations_test

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/hezbims/kiossku-golang-be/internal/platform/database"
	"github.com/hezbims/kiossku-golang-be/test/testutils"
)

const (
	beforeSkipAnonymousUsers = "20261217040400"
	skipAnonymousUsers       = "20261227000000"
)

func TestMain(m *testing.M) {
	os.Exit(testutils.Main(m))
}

// Migration 20261227000000 replaces handle_new_auth_user() so anonymous
// Supabase users no longer get an application profile.
func TestMigration_20261227000000_SkipsAnonymousUserProfiles(t *testing.T) {
	tests := []struct {
		name string
		user testutils.AuthUser
	}{
		{
			name: "is_anonymous flag",
			user: testutils.AuthUser{
				FullName:    "Anonymous User",
				PhoneE164:   "+6281234567890",
				IsAnonymous: true,
			},
		},
		{
			name: "anonymous provider metadata",
			user: testutils.AuthUser{
				FullName:          "Anonymous User",
				PhoneE164:         "+6281234567890",
				AnonymousProvider: true,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			db := testutils.MigrationDB(t)
			db.ApplyMigrations(t, beforeSkipAnonymousUsers)

			// Pre-state: before the migration the trigger creates a profile even
			// for anonymous auth users.
			beforeID := testutils.MustInsertAuthUser(t, db.DB, tt.user)
			assertProfileCount(t, db.DB, ctx, beforeID, 1)

			// Migrate.
			db.ApplyMigrations(t, skipAnonymousUsers)

			// Post-state: anonymous auth users are skipped.
			afterID := testutils.MustInsertAuthUser(t, db.DB, tt.user)
			assertProfileCount(t, db.DB, ctx, afterID, 0)
		})
	}
}

// The migration only replaces the trigger function. Permanent users must keep
// creating validated profiles before and after it is applied.
func TestMigration_20261227000000_KeepsPermanentUserProfiles(t *testing.T) {
	ctx := context.Background()
	db := testutils.MigrationDB(t)
	db.ApplyMigrations(t, beforeSkipAnonymousUsers)

	// Pre-state.
	assertPermanentUserProfileBehaviour(t, db.DB, ctx, " +6281234567890 ")

	// Migrate.
	db.ApplyMigrations(t, skipAnonymousUsers)

	// Post-state.
	assertPermanentUserProfileBehaviour(t, db.DB, ctx, " +6281234567891 ")
}

func assertPermanentUserProfileBehaviour(t *testing.T, db *database.DB, ctx context.Context, rawPhone string) {
	t.Helper()
	wantPhone := strings.TrimSpace(rawPhone)

	validID := testutils.MustInsertAuthUser(t, db, testutils.AuthUser{
		Email:     "permanent@example.com",
		FullName:  "  Budi Santoso  ",
		PhoneE164: rawPhone,
	})
	var fullName, phone string
	if err := db.SQL.QueryRowContext(
		ctx,
		`SELECT full_name, phone_e164 FROM public.users WHERE id = $1 AND deleted_at IS NULL`,
		validID,
	).Scan(&fullName, &phone); err != nil {
		t.Fatalf("load created profile: %v", err)
	}
	if fullName != "Budi Santoso" {
		t.Fatalf("expected trimmed full_name, got %q", fullName)
	}
	if phone != wantPhone {
		t.Fatalf("expected trimmed phone_e164, got %q", phone)
	}

	invalidID := uuid.Must(uuid.NewV7())
	_, err := testutils.InsertAuthUser(ctx, db, testutils.AuthUser{
		ID:        invalidID,
		Email:     "invalid@example.com",
		FullName:  "   ",
		PhoneE164: "+6281234567892",
	})
	if err == nil {
		t.Fatalf("expected invalid profile insert to fail")
	}
	if !strings.Contains(err.Error(), "FULL_NAME_EMPTY") {
		t.Fatalf("expected FULL_NAME_EMPTY error, got %v", err)
	}
	assertProfileCount(t, db, ctx, invalidID, 0)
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
