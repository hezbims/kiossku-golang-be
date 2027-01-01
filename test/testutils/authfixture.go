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
	CreatedAt         time.Time
	LastSignInAt      time.Time
}

// AuthSession describes a row inserted into the minimal auth.sessions fixture.
type AuthSession struct {
	ID          uuid.UUID
	UserID      uuid.UUID
	CreatedAt   time.Time
	UpdatedAt   time.Time
	RefreshedAt *time.Time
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

	var createdAt *time.Time
	if !user.CreatedAt.IsZero() {
		createdAt = &user.CreatedAt
	}
	var lastSignInAt *time.Time
	if !user.LastSignInAt.IsZero() {
		lastSignInAt = &user.LastSignInAt
	}

	_, err = db.SQL.ExecContext(
		ctx,
		`INSERT INTO auth.users
			(id, email, email_confirmed_at, raw_user_meta_data, raw_app_meta_data,
			 is_anonymous, created_at, last_sign_in_at)
		 VALUES ($1, NULLIF($2, ''), $3, $4, $5, $6, COALESCE($7, now()), $8)`,
		user.ID,
		user.Email,
		emailConfirmedAt,
		userMetaJSON,
		appMetaJSON,
		user.IsAnonymous,
		createdAt,
		lastSignInAt,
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

// InsertAuthSession inserts an auth.sessions row and returns its ID.
func InsertAuthSession(ctx context.Context, db *database.DB, session AuthSession) (uuid.UUID, error) {
	if session.ID == uuid.Nil {
		session.ID = uuid.Must(uuid.NewV7())
	}
	if session.CreatedAt.IsZero() {
		session.CreatedAt = time.Now().UTC()
	}
	if session.UpdatedAt.IsZero() {
		session.UpdatedAt = session.CreatedAt
	}

	_, err := db.SQL.ExecContext(
		ctx,
		`INSERT INTO auth.sessions (id, user_id, created_at, updated_at, refreshed_at)
		 VALUES ($1, $2, $3, $4, $5)`,
		session.ID,
		session.UserID,
		session.CreatedAt,
		session.UpdatedAt,
		session.RefreshedAt,
	)
	if err != nil {
		return uuid.Nil, err
	}
	return session.ID, nil
}

// MustInsertAuthSession inserts an auth.sessions row and fails the test on error.
func MustInsertAuthSession(t testing.TB, db *database.DB, session AuthSession) uuid.UUID {
	t.Helper()
	id, err := InsertAuthSession(context.Background(), db, session)
	if err != nil {
		t.Fatalf("insert auth session: %v", err)
	}
	return id
}
