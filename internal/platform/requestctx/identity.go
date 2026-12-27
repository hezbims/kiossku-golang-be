package requestctx

import (
	"context"

	"github.com/google/uuid"
)

// UserType distinguishes anonymous Supabase users from registered users.
type UserType string

const (
	// UserTypeAnonymous identifies a Supabase anonymous user.
	UserTypeAnonymous UserType = "anonymous"
	// UserTypeRegistered identifies a permanent Supabase user.
	UserTypeRegistered UserType = "registered"
)

// Identity is the authenticated user attached to a request.
type Identity struct {
	UserID uuid.UUID
	Type   UserType
}

// IsAnonymous reports whether the identity belongs to an anonymous user.
func (i Identity) IsAnonymous() bool {
	return i.Type == UserTypeAnonymous
}

type identityContextKey struct{}

// WithIdentity returns a copy of ctx carrying the authenticated identity.
func WithIdentity(ctx context.Context, identity Identity) context.Context {
	return context.WithValue(ctx, identityContextKey{}, identity)
}

// IdentityFromContext extracts the authenticated identity from ctx.
func IdentityFromContext(ctx context.Context) (Identity, bool) {
	identity, ok := ctx.Value(identityContextKey{}).(Identity)
	return identity, ok
}
