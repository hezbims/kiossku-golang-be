package repository

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/google/uuid"

	"github.com/hezbims/kiossku-golang-be/ent"
	"github.com/hezbims/kiossku-golang-be/ent/user"
)

// Repository is the shared auth persistence adapter for identity lookups.
// Application profiles use ent, while Supabase Auth data is queried from the
// Supabase-managed auth schema.
type Repository struct {
	client *ent.Client
	sqlDB  *sql.DB
}

// NewRepository creates a registration identity repository.
func NewRepository(client *ent.Client, sqlDB *sql.DB) *Repository {
	return &Repository{client: client, sqlDB: sqlDB}
}

// EmailExists checks whether an email already exists in Supabase auth.users.
func (r *Repository) EmailExists(ctx context.Context, email string) (bool, error) {
	var exists bool
	err := r.sqlDB.QueryRowContext(
		ctx,
		`SELECT EXISTS (SELECT 1 FROM auth.users WHERE lower(email) = lower($1))`,
		email,
	).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("check email existence: %w", err)
	}
	return exists, nil
}

// PhoneExists checks whether a normalized phone is already used by an active
// application profile.
func (r *Repository) PhoneExists(ctx context.Context, phoneE164 string) (bool, error) {
	exists, err := r.client.User.Query().
		Where(user.PhoneE164EQ(phoneE164)).
		Exist(ctx)
	if err != nil {
		return false, fmt.Errorf("check phone existence: %w", err)
	}
	return exists, nil
}

// FindUserByMarker reconciles an ambiguous Supabase signup by looking for a
// user with the same email and registration idempotency marker in metadata.
func (r *Repository) FindUserByMarker(ctx context.Context, email, marker string) (uuid.UUID, bool, bool, error) {
	var rawID string
	var emailConfirmed bool
	err := r.sqlDB.QueryRowContext(
		ctx,
		`SELECT id::text, (email_confirmed_at IS NOT NULL)
		 FROM auth.users
		 WHERE lower(email) = lower($1)
		   AND raw_user_meta_data->>'registration_attempt_id' = $2
		 LIMIT 1`,
		email,
		marker,
	).Scan(&rawID, &emailConfirmed)
	if err != nil {
		if err == sql.ErrNoRows {
			return uuid.Nil, false, false, nil
		}
		return uuid.Nil, false, false, fmt.Errorf("find supabase user by marker: %w", err)
	}
	id, parseErr := uuid.Parse(rawID)
	if parseErr != nil {
		return uuid.Nil, false, false, fmt.Errorf("parse supabase user id: %w", parseErr)
	}
	return id, emailConfirmed, true, nil
}
