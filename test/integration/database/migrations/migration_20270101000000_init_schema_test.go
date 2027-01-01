//go:build integration

package migrations_test

import (
	"context"
	"os"
	"testing"

	"github.com/hezbims/kiossku-golang-be/test/testutils"
)

const (
	initSchemaVersion = "20270101000000"
)

func TestMain(m *testing.M) {
	os.Exit(testutils.Main(m))
}

func TestMigration_20270101000000_CreatesApplicationSchemaWithoutSupabase(t *testing.T) {
	ctx := context.Background()
	db := testutils.MigrationDB(t)

	// The first migration is intentionally independent from Supabase. Remove
	// the auth fixture to prove it applies to a plain PostgreSQL database.
	if _, err := db.SQL.ExecContext(ctx, `DROP SCHEMA auth CASCADE`); err != nil {
		t.Fatalf("drop auth fixture: %v", err)
	}

	// Observe (pre-state): application tables do not exist yet.
	if tableExists(t, db, "public.users") {
		t.Fatalf("expected public.users to be absent before migration")
	}

	// Migrate.
	db.ApplyMigrations(t, initSchemaVersion)

	// Observe (post-state): application tables exist and reference data is seeded.
	for _, table := range []string{
		"public.facilities",
		"public.property_types",
		"public.users",
		"public.products",
		"public.product_facilities",
		"public.product_images",
		"public.idempotency_records",
	} {
		if !tableExists(t, db, table) {
			t.Fatalf("expected table %s to exist after migration", table)
		}
	}

	var propertyTypeName string
	if err := db.SQL.QueryRowContext(
		ctx,
		`SELECT name FROM public.property_types WHERE code = 'kios'`,
	).Scan(&propertyTypeName); err != nil {
		t.Fatalf("read seeded property type: %v", err)
	}
	if propertyTypeName != "Kios" {
		t.Fatalf("expected seeded property type Kios, got %q", propertyTypeName)
	}
}

func TestMigration_20270101000000_InstallsUpdatedAtTrigger(t *testing.T) {
	ctx := context.Background()
	db := testutils.MigrationDB(t)

	// Observe (pre-state): the trigger function is absent.
	var functionExists bool
	if err := db.SQL.QueryRowContext(
		ctx,
		`SELECT EXISTS (SELECT 1 FROM pg_proc WHERE proname = 'set_updated_at')`,
	).Scan(&functionExists); err != nil {
		t.Fatalf("check set_updated_at before migration: %v", err)
	}
	if functionExists {
		t.Fatalf("expected set_updated_at to be absent before migration")
	}

	// Migrate.
	db.ApplyMigrations(t, initSchemaVersion)

	// Observe (post-state): updating a facility advances updated_at.
	if _, err := db.SQL.ExecContext(
		ctx,
		`INSERT INTO public.facilities (code, name, sort_order) VALUES ('migration_fac', 'Migration Facility', 99)`,
	); err != nil {
		t.Fatalf("insert facility: %v", err)
	}
	if _, err := db.SQL.ExecContext(
		ctx,
		`UPDATE public.facilities SET updated_at = now() - interval '1 day' WHERE code = 'migration_fac'`,
	); err != nil {
		t.Fatalf("set old updated_at: %v", err)
	}
	if _, err := db.SQL.ExecContext(
		ctx,
		`UPDATE public.facilities SET name = 'Updated Facility' WHERE code = 'migration_fac'`,
	); err != nil {
		t.Fatalf("update facility: %v", err)
	}

	var stale bool
	if err := db.SQL.QueryRowContext(
		ctx,
		`SELECT updated_at < now() - interval '1 hour' FROM public.facilities WHERE code = 'migration_fac'`,
	).Scan(&stale); err != nil {
		t.Fatalf("read updated_at: %v", err)
	}
	if stale {
		t.Fatalf("expected updated_at trigger to refresh updated_at")
	}
}

func tableExists(t *testing.T, db *testutils.MigrationTestDB, table string) bool {
	t.Helper()
	var exists bool
	if err := db.SQL.QueryRowContext(
		context.Background(),
		`SELECT to_regclass($1) IS NOT NULL`,
		table,
	).Scan(&exists); err != nil {
		t.Fatalf("check table %s: %v", table, err)
	}
	return exists
}
