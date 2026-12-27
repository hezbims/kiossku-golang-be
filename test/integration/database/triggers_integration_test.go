//go:build integration

package database_test

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hezbims/kiossku-golang-be/internal/platform/database"
	"github.com/hezbims/kiossku-golang-be/test/testutils"
)

func TestMain(m *testing.M) {
	os.Exit(testutils.Main(m))
}

func TestMigrationsSeedReferenceData(t *testing.T) {
	db := testutils.Postgres(t)
	ctx := context.Background()

	var propertyTypes, facilities int
	if err := db.SQL.QueryRowContext(ctx, `SELECT count(*) FROM property_types`).Scan(&propertyTypes); err != nil {
		t.Fatalf("count property_types: %v", err)
	}
	if err := db.SQL.QueryRowContext(ctx, `SELECT count(*) FROM facilities`).Scan(&facilities); err != nil {
		t.Fatalf("count facilities: %v", err)
	}
	if propertyTypes < 5 {
		t.Fatalf("expected seeded property_types, got %d", propertyTypes)
	}
	if facilities < 2 {
		t.Fatalf("expected seeded facilities, got %d", facilities)
	}
}

func TestSetUpdatedAtTriggers(t *testing.T) {
	t.Run("users", func(t *testing.T) {
		db := testutils.Postgres(t)
		ctx := context.Background()
		userID := testutils.MustInsertAuthUser(t, db, testutils.AuthUser{
			Email:     "trigger-user@example.com",
			FullName:  "Trigger User",
			PhoneE164: "+628111111111",
		})

		assertUpdatedAtAdvances(t, db, ctx,
			`SELECT updated_at FROM public.users WHERE id = $1`,
			[]any{userID},
			`UPDATE public.users SET full_name = 'Updated User' WHERE id = $1`,
			[]any{userID},
		)
	})

	t.Run("property_types", func(t *testing.T) {
		db := testutils.Postgres(t)
		ctx := context.Background()
		if _, err := db.SQL.ExecContext(
			ctx,
			`INSERT INTO property_types (code, name, sort_order) VALUES ('trigger_pt', 'Trigger PT', 99)`,
		); err != nil {
			t.Fatalf("insert property type: %v", err)
		}
		t.Cleanup(func() {
			_, _ = db.SQL.ExecContext(context.Background(), `DELETE FROM property_types WHERE code = 'trigger_pt'`)
		})

		assertUpdatedAtAdvances(t, db, ctx,
			`SELECT updated_at FROM property_types WHERE code = $1`,
			[]any{"trigger_pt"},
			`UPDATE property_types SET name = 'Updated PT' WHERE code = $1`,
			[]any{"trigger_pt"},
		)
	})

	t.Run("facilities", func(t *testing.T) {
		db := testutils.Postgres(t)
		ctx := context.Background()
		if _, err := db.SQL.ExecContext(
			ctx,
			`INSERT INTO facilities (code, name, sort_order) VALUES ('trigger_fac', 'Trigger Facility', 99)`,
		); err != nil {
			t.Fatalf("insert facility: %v", err)
		}
		t.Cleanup(func() {
			_, _ = db.SQL.ExecContext(context.Background(), `DELETE FROM facilities WHERE code = 'trigger_fac'`)
		})

		assertUpdatedAtAdvances(t, db, ctx,
			`SELECT updated_at FROM facilities WHERE code = $1`,
			[]any{"trigger_fac"},
			`UPDATE facilities SET name = 'Updated Facility' WHERE code = $1`,
			[]any{"trigger_fac"},
		)
	})

	t.Run("products", func(t *testing.T) {
		db := testutils.Postgres(t)
		ctx := context.Background()
		userID := testutils.MustInsertAuthUser(t, db, testutils.AuthUser{
			Email:     "trigger-product@example.com",
			FullName:  "Trigger Product",
			PhoneE164: "+628111111112",
		})
		productID := uuid.Must(uuid.NewV7())
		if _, err := db.SQL.ExecContext(
			ctx,
			`INSERT INTO products (
				id, title, sale_type, payment_type, price,
				province, city, district, village, full_address,
				land_area, building_area, length, width, floors,
				electricity_capacity, property_type_code, user_id
			) VALUES (
				$1, 'Trigger Product', 'sewa', 'fix', 1000000,
				'{"id":"1","name":"Province","source":"test"}'::jsonb,
				'{"id":"2","name":"City","source":"test"}'::jsonb,
				'{"id":"3","name":"District","source":"test"}'::jsonb,
				'{"id":"4","name":"Village","source":"test"}'::jsonb,
				'Test Address', 10, 10, 10, 10, 1, 1300, 'kios', $2
			)`,
			productID,
			userID,
		); err != nil {
			t.Fatalf("insert product: %v", err)
		}

		assertUpdatedAtAdvances(t, db, ctx,
			`SELECT updated_at FROM products WHERE id = $1`,
			[]any{productID},
			`UPDATE products SET title = 'Updated Product' WHERE id = $1`,
			[]any{productID},
		)
	})

	t.Run("idempotency_records", func(t *testing.T) {
		db := testutils.Postgres(t)
		ctx := context.Background()
		recordID := uuid.Must(uuid.NewV7())
		if _, err := db.SQL.ExecContext(
			ctx,
			`INSERT INTO idempotency_records
				(id, scope, subject, idempotency_key, request_hash, status, expires_at)
			 VALUES ($1, 'trigger.test', 'subject', $2, 'hash-1', 'pending', now() + interval '1 hour')`,
			recordID,
			uuid.Must(uuid.NewV7()),
		); err != nil {
			t.Fatalf("insert idempotency record: %v", err)
		}

		assertUpdatedAtAdvances(t, db, ctx,
			`SELECT updated_at FROM idempotency_records WHERE id = $1`,
			[]any{recordID},
			`UPDATE idempotency_records SET request_hash = 'hash-2' WHERE id = $1`,
			[]any{recordID},
		)
	})
}

func assertUpdatedAtAdvances(
	t *testing.T,
	db *database.DB,
	ctx context.Context,
	selectQuery string,
	selectArgs []any,
	updateQuery string,
	updateArgs []any,
) {
	t.Helper()
	var before time.Time
	if err := db.SQL.QueryRowContext(ctx, selectQuery, selectArgs...).Scan(&before); err != nil {
		t.Fatalf("read updated_at before update: %v", err)
	}
	if _, err := db.SQL.ExecContext(ctx, updateQuery, updateArgs...); err != nil {
		t.Fatalf("update row: %v", err)
	}
	var after time.Time
	if err := db.SQL.QueryRowContext(ctx, selectQuery, selectArgs...).Scan(&after); err != nil {
		t.Fatalf("read updated_at after update: %v", err)
	}
	if !after.After(before) {
		t.Fatalf("expected updated_at to advance: before=%s after=%s", before, after)
	}
}

func TestAuthUserTriggerCreatesProfile(t *testing.T) {
	db := testutils.Postgres(t)
	ctx := context.Background()

	userID, err := testutils.InsertAuthUser(ctx, db, testutils.AuthUser{
		Email:          "budi@example.com",
		FullName:       "  Budi Santoso  ",
		PhoneE164:      " +6281234567890 ",
		EmailConfirmed: true,
	})
	if err != nil {
		t.Fatalf("insert auth user: %v", err)
	}

	var fullName, phone string
	if err := db.SQL.QueryRowContext(
		ctx,
		`SELECT full_name, phone_e164 FROM public.users WHERE id = $1 AND deleted_at IS NULL`,
		userID,
	).Scan(&fullName, &phone); err != nil {
		t.Fatalf("load created profile: %v", err)
	}
	if fullName != "Budi Santoso" {
		t.Fatalf("expected trimmed full_name, got %q", fullName)
	}
	if phone != "+6281234567890" {
		t.Fatalf("expected trimmed phone_e164, got %q", phone)
	}
}

func TestAuthUserTriggerValidation(t *testing.T) {
	tests := []struct {
		name       string
		user       testutils.AuthUser
		wantErrMsg string
	}{
		{
			name: "empty full name",
			user: testutils.AuthUser{
				FullName:  "   ",
				PhoneE164: "+6281234567890",
			},
			wantErrMsg: "FULL_NAME_EMPTY",
		},
		{
			name: "full name too long",
			user: testutils.AuthUser{
				FullName:  strings.Repeat("a", 101),
				PhoneE164: "+6281234567890",
			},
			wantErrMsg: "FULL_NAME_INVALID",
		},
		{
			name: "invalid phone number",
			user: testutils.AuthUser{
				FullName:  "Budi Santoso",
				PhoneE164: "12345",
			},
			wantErrMsg: "PHONE_NUMBER_INVALID",
		},
		{
			name: "missing phone number",
			user: testutils.AuthUser{
				FullName: "Budi Santoso",
			},
			wantErrMsg: "PHONE_NUMBER_INVALID",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := testutils.Postgres(t)
			ctx := context.Background()
			tt.user.ID = uuid.Must(uuid.NewV7())
			tt.user.Email = "invalid-trigger@example.com"

			_, err := testutils.InsertAuthUser(ctx, db, tt.user)
			if err == nil {
				t.Fatalf("expected error containing %q", tt.wantErrMsg)
			}
			if !strings.Contains(err.Error(), tt.wantErrMsg) {
				t.Fatalf("expected error containing %q, got %v", tt.wantErrMsg, err)
			}

			var count int
			if err := db.SQL.QueryRowContext(
				ctx,
				`SELECT count(*) FROM public.users WHERE id = $1`,
				tt.user.ID,
			).Scan(&count); err != nil {
				t.Fatalf("count profiles: %v", err)
			}
			if count != 0 {
				t.Fatalf("expected no profile for failed trigger, got %d", count)
			}
		})
	}
}

func TestAuthUserTriggerSkipsAnonymousUsers(t *testing.T) {
	tests := []struct {
		name string
		user testutils.AuthUser
	}{
		{
			name: "is_anonymous flag",
			user: testutils.AuthUser{
				IsAnonymous: true,
			},
		},
		{
			name: "anonymous provider metadata",
			user: testutils.AuthUser{
				AnonymousProvider: true,
				FullName:          "Anonymous User",
				PhoneE164:         "+6281234567890",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := testutils.Postgres(t)
			ctx := context.Background()
			tt.user.ID = uuid.Must(uuid.NewV7())
			tt.user.Email = "anonymous@example.com"

			if _, err := testutils.InsertAuthUser(ctx, db, tt.user); err != nil {
				t.Fatalf("insert anonymous auth user: %v", err)
			}

			var profiles, authUsers int
			if err := db.SQL.QueryRowContext(
				ctx,
				`SELECT count(*) FROM public.users WHERE id = $1`,
				tt.user.ID,
			).Scan(&profiles); err != nil {
				t.Fatalf("count profiles: %v", err)
			}
			if err := db.SQL.QueryRowContext(
				ctx,
				`SELECT count(*) FROM auth.users WHERE id = $1`,
				tt.user.ID,
			).Scan(&authUsers); err != nil {
				t.Fatalf("count auth users: %v", err)
			}
			if authUsers != 1 {
				t.Fatalf("expected anonymous auth user to exist, got %d", authUsers)
			}
			if profiles != 0 {
				t.Fatalf("expected no profile for anonymous user, got %d", profiles)
			}
		})
	}
}
