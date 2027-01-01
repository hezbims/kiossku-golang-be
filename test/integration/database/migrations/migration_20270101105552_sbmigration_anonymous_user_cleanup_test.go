//go:build integration

package migrations_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hezbims/kiossku-golang-be/test/testutils"
)

const (
	anonymousUserCleanupVersion = "20270101105552"
	anonymousUserCleanupJobName = "cleanup-anonymous-users"
)

func TestMigration_20270101105552_DeletesInactiveAnonymousUsersAndPreservesOthers(t *testing.T) {
	ctx := context.Background()
	db := testutils.MigrationDB(t)
	db.ApplyMigrations(t, authUserProfileTriggerVersion)

	// Observe (pre-state): the cleanup procedure does not exist yet.
	var procedureExists bool
	if err := db.SQL.QueryRowContext(
		ctx,
		`SELECT to_regprocedure('private.cleanup_anonymous_users(integer, integer)') IS NOT NULL`,
	).Scan(&procedureExists); err != nil {
		t.Fatalf("check cleanup procedure before migration: %v", err)
	}
	if procedureExists {
		t.Fatalf("expected cleanup procedure to be absent before migration")
	}

	now := time.Now().UTC()
	oldInactiveAnonID := testutils.MustInsertAuthUser(t, db.DB, testutils.AuthUser{
		IsAnonymous:  true,
		CreatedAt:    now.Add(-40 * 24 * time.Hour),
		LastSignInAt: now.Add(-40 * 24 * time.Hour),
	})
	oldSessionRefreshedAt := now.Add(-40 * 24 * time.Hour)
	oldSessionID := testutils.MustInsertAuthSession(t, db.DB, testutils.AuthSession{
		UserID:      oldInactiveAnonID,
		CreatedAt:   now.Add(-40 * 24 * time.Hour),
		UpdatedAt:   now.Add(-40 * 24 * time.Hour),
		RefreshedAt: &oldSessionRefreshedAt,
	})
	oldAnonymousProviderID := testutils.MustInsertAuthUser(t, db.DB, testutils.AuthUser{
		AnonymousProvider: true,
		CreatedAt:         now.Add(-45 * 24 * time.Hour),
	})
	oldNeverSignedInAnonID := testutils.MustInsertAuthUser(t, db.DB, testutils.AuthUser{
		IsAnonymous: true,
		CreatedAt:   now.Add(-40 * 24 * time.Hour),
	})
	activeSessionAnonID := testutils.MustInsertAuthUser(t, db.DB, testutils.AuthUser{
		IsAnonymous:  true,
		CreatedAt:    now.Add(-90 * 24 * time.Hour),
		LastSignInAt: now.Add(-40 * 24 * time.Hour),
	})
	recentRefresh := now.Add(-2 * 24 * time.Hour)
	testutils.MustInsertAuthSession(t, db.DB, testutils.AuthSession{
		UserID:      activeSessionAnonID,
		CreatedAt:   now.Add(-90 * 24 * time.Hour),
		UpdatedAt:   recentRefresh,
		RefreshedAt: &recentRefresh,
	})
	activeSignInAnonID := testutils.MustInsertAuthUser(t, db.DB, testutils.AuthUser{
		IsAnonymous:  true,
		CreatedAt:    now.Add(-40 * 24 * time.Hour),
		LastSignInAt: now.Add(-5 * 24 * time.Hour),
	})
	recentAnonID := testutils.MustInsertAuthUser(t, db.DB, testutils.AuthUser{
		IsAnonymous: true,
		CreatedAt:   now.Add(-5 * 24 * time.Hour),
	})
	oldPermanentID := testutils.MustInsertAuthUser(t, db.DB, testutils.AuthUser{
		FullName:     "Old Permanent",
		PhoneE164:    "+6281234500001",
		CreatedAt:    now.Add(-90 * 24 * time.Hour),
		LastSignInAt: now.Add(-80 * 24 * time.Hour),
	})
	convertedAnonID := testutils.MustInsertAuthUser(t, db.DB, testutils.AuthUser{
		IsAnonymous: true,
		CreatedAt:   now.Add(-90 * 24 * time.Hour),
	})
	if _, err := db.SQL.ExecContext(
		ctx,
		`INSERT INTO public.users (id, full_name, phone_e164) VALUES ($1, 'Converted User', '+6281234500002')`,
		convertedAnonID,
	); err != nil {
		t.Fatalf("insert converted user profile: %v", err)
	}

	// Migrate.
	db.ApplyMigrations(t, anonymousUserCleanupVersion)

	// The migration registers the cleanup but does not delete users by itself.
	assertAuthUserExists(t, db, ctx, oldInactiveAnonID, true)

	// Observe (post-state): only inactive anonymous users without an
	// application profile are deleted.
	callCleanupAnonymousUsers(t, db, 30, 5000)

	for _, id := range []uuid.UUID{oldInactiveAnonID, oldAnonymousProviderID, oldNeverSignedInAnonID} {
		assertAuthUserExists(t, db, ctx, id, false)
	}
	for _, id := range []uuid.UUID{
		activeSessionAnonID,
		activeSignInAnonID,
		recentAnonID,
		oldPermanentID,
		convertedAnonID,
	} {
		assertAuthUserExists(t, db, ctx, id, true)
	}

	var sessionExists bool
	if err := db.SQL.QueryRowContext(
		ctx,
		`SELECT EXISTS (SELECT 1 FROM auth.sessions WHERE id = $1)`,
		oldSessionID,
	).Scan(&sessionExists); err != nil {
		t.Fatalf("check deleted user session: %v", err)
	}
	if sessionExists {
		t.Fatalf("expected deleted anonymous user's session to cascade delete")
	}
}

func TestMigration_20270101105552_DeletesInBatches(t *testing.T) {
	ctx := context.Background()
	db := testutils.MigrationDB(t)
	db.ApplyMigrations(t, anonymousUserCleanupVersion)

	now := time.Now().UTC()
	oldestID := testutils.MustInsertAuthUser(t, db.DB, testutils.AuthUser{
		IsAnonymous: true,
		CreatedAt:   now.Add(-42 * 24 * time.Hour),
	})
	middleID := testutils.MustInsertAuthUser(t, db.DB, testutils.AuthUser{
		IsAnonymous: true,
		CreatedAt:   now.Add(-41 * 24 * time.Hour),
	})
	newestID := testutils.MustInsertAuthUser(t, db.DB, testutils.AuthUser{
		IsAnonymous: true,
		CreatedAt:   now.Add(-40 * 24 * time.Hour),
	})

	callCleanupAnonymousUsers(t, db, 30, 2)

	assertAuthUserExists(t, db, ctx, oldestID, false)
	assertAuthUserExists(t, db, ctx, middleID, false)
	assertAuthUserExists(t, db, ctx, newestID, true)

	callCleanupAnonymousUsers(t, db, 30, 2)
	assertAuthUserExists(t, db, ctx, newestID, false)
}

func TestMigration_20270101105552_RespectsRetentionDays(t *testing.T) {
	ctx := context.Background()
	db := testutils.MigrationDB(t)
	db.ApplyMigrations(t, anonymousUserCleanupVersion)

	userID := testutils.MustInsertAuthUser(t, db.DB, testutils.AuthUser{
		IsAnonymous: true,
		CreatedAt:   time.Now().UTC().Add(-45 * 24 * time.Hour),
	})

	callCleanupAnonymousUsers(t, db, 60, 100)
	assertAuthUserExists(t, db, ctx, userID, true)

	callCleanupAnonymousUsers(t, db, 30, 100)
	assertAuthUserExists(t, db, ctx, userID, false)
}

func TestMigration_20270101105552_SchedulesDailyCronJob(t *testing.T) {
	ctx := context.Background()
	db := testutils.MigrationDB(t)
	db.ApplyMigrations(t, authUserProfileTriggerVersion)

	// Observe (pre-state): no cleanup cron job is registered.
	var jobCount int
	if err := db.SQL.QueryRowContext(
		ctx,
		`SELECT count(*) FROM cron.job WHERE jobname = $1`,
		anonymousUserCleanupJobName,
	).Scan(&jobCount); err != nil {
		t.Fatalf("count cleanup cron jobs before migration: %v", err)
	}
	if jobCount != 0 {
		t.Fatalf("expected no cleanup cron job before migration, got %d", jobCount)
	}

	// Migrate.
	db.ApplyMigrations(t, anonymousUserCleanupVersion)

	// Observe (post-state): a daily job calls the cleanup procedure.
	var schedule, command string
	var active bool
	if err := db.SQL.QueryRowContext(
		ctx,
		`SELECT schedule, command, active FROM cron.job WHERE jobname = $1`,
		anonymousUserCleanupJobName,
	).Scan(&schedule, &command, &active); err != nil {
		t.Fatalf("load cleanup cron job: %v", err)
	}
	if schedule != "0 20 * * *" {
		t.Fatalf("expected cron schedule %q, got %q", "0 20 * * *", schedule)
	}
	if !active {
		t.Fatalf("expected cleanup cron job to be active")
	}
	if strings.TrimSpace(command) != "CALL private.cleanup_anonymous_users()" {
		t.Fatalf("expected cron command to call cleanup procedure, got %q", command)
	}
}

func TestMigration_20270101105552_CleanupProcedureIsPrivate(t *testing.T) {
	ctx := context.Background()
	db := testutils.MigrationDB(t)
	db.ApplyMigrations(t, anonymousUserCleanupVersion)

	roleName := "cleanup_test_role_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := db.SQL.ExecContext(ctx, `CREATE ROLE `+roleName); err != nil {
		t.Fatalf("create test role: %v", err)
	}
	t.Cleanup(func() {
		_, _ = db.SQL.ExecContext(context.Background(), `DROP ROLE IF EXISTS `+roleName)
	})

	var canExecute, hasSchemaUsage bool
	if err := db.SQL.QueryRowContext(
		ctx,
		`SELECT has_function_privilege($1, 'private.cleanup_anonymous_users(integer, integer)', 'EXECUTE'),
		        has_schema_privilege($1, 'private', 'USAGE')`,
		roleName,
	).Scan(&canExecute, &hasSchemaUsage); err != nil {
		t.Fatalf("check cleanup procedure privileges: %v", err)
	}
	if canExecute {
		t.Fatalf("expected cleanup procedure not to be executable by %s", roleName)
	}
	if hasSchemaUsage {
		t.Fatalf("expected private schema not to be usable by %s", roleName)
	}
}

func callCleanupAnonymousUsers(t *testing.T, db *testutils.MigrationTestDB, retentionDays, batchSize int) {
	t.Helper()
	statement := fmt.Sprintf("CALL private.cleanup_anonymous_users(%d, %d)", retentionDays, batchSize)
	if _, err := db.SQL.ExecContext(context.Background(), statement); err != nil {
		t.Fatalf("execute %s: %v", statement, err)
	}
}

func assertAuthUserExists(t *testing.T, db *testutils.MigrationTestDB, ctx context.Context, authUserID uuid.UUID, want bool) {
	t.Helper()
	var exists bool
	if err := db.SQL.QueryRowContext(
		ctx,
		`SELECT EXISTS (SELECT 1 FROM auth.users WHERE id = $1)`,
		authUserID,
	).Scan(&exists); err != nil {
		t.Fatalf("check auth user %s: %v", authUserID, err)
	}
	if exists != want {
		t.Fatalf("auth user %s exists = %v, want %v", authUserID, exists, want)
	}
}
