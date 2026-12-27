package testutils

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hezbims/kiossku-golang-be/internal/platform/database"
)

// AuthUser describes a row inserted into the minimal auth.users fixture. The
// handle_new_auth_user trigger reacts to inserts in this table.
type AuthUser struct {
	ID                uuid.UUID
	Email             string
	EmailConfirmed    bool
	FullName          string
	PhoneE164         string
	AttemptID         string
	IsAnonymous       bool
	AnonymousProvider bool
}

// InsertAuthUser inserts an auth.users row and returns its ID. The
// handle_new_auth_user trigger may also create a public.users profile.
func InsertAuthUser(ctx context.Context, db *database.DB, user AuthUser) (uuid.UUID, error) {
	if user.ID == uuid.Nil {
		user.ID = uuid.Must(uuid.NewV7())
	}

	userMeta := map[string]any{}
	if user.FullName != "" {
		userMeta["full_name"] = user.FullName
	}
	if user.PhoneE164 != "" {
		userMeta["phone_e164"] = user.PhoneE164
	}
	if user.AttemptID != "" {
		userMeta["registration_attempt_id"] = user.AttemptID
	}
	userMetaJSON, err := json.Marshal(userMeta)
	if err != nil {
		return uuid.Nil, fmt.Errorf("marshal raw_user_meta_data: %w", err)
	}

	appMeta := map[string]any{}
	if user.AnonymousProvider {
		appMeta["provider"] = "anonymous"
	}
	appMetaJSON, err := json.Marshal(appMeta)
	if err != nil {
		return uuid.Nil, fmt.Errorf("marshal raw_app_meta_data: %w", err)
	}

	var emailConfirmedAt *time.Time
	if user.EmailConfirmed {
		now := time.Now()
		emailConfirmedAt = &now
	}

	_, err = db.SQL.ExecContext(
		ctx,
		`INSERT INTO auth.users
			(id, email, email_confirmed_at, raw_user_meta_data, raw_app_meta_data, is_anonymous)
		 VALUES ($1, NULLIF($2, ''), $3, $4, $5, $6)`,
		user.ID,
		user.Email,
		emailConfirmedAt,
		userMetaJSON,
		appMetaJSON,
		user.IsAnonymous,
	)
	if err != nil {
		return uuid.Nil, err
	}
	return user.ID, nil
}

// MustInsertAuthUser inserts an auth.users row and fails the test on error.
func MustInsertAuthUser(t testing.TB, db *database.DB, user AuthUser) uuid.UUID {
	t.Helper()
	id, err := InsertAuthUser(context.Background(), db, user)
	if err != nil {
		t.Fatalf("insert auth user: %v", err)
	}
	return id
}
