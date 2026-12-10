package mixin

import (
	"context"

	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	entmixin "entgo.io/ent/schema/mixin"
)

// SoftDelete adds the deleted_at column used by the soft-delete pattern.
//
// Query filtering and delete interception are registered on the generated
// client in internal/platform/database, which avoids importing generated ent
// code from the schema package during the first code generation run.
type SoftDelete struct {
	entmixin.Schema
}

// Fields implements ent.Mixin.
func (SoftDelete) Fields() []ent.Field {
	return []ent.Field{
		field.Time("deleted_at").Optional().Nillable(),
	}
}

type skipKey struct{}

// SkipSoftDelete returns a context that bypasses soft-delete filtering and
// performs permanent deletes instead.
func SkipSoftDelete(ctx context.Context) context.Context {
	return context.WithValue(ctx, skipKey{}, true)
}

// IsSoftDeleteSkipped reports whether soft-delete behavior is bypassed.
func IsSoftDeleteSkipped(ctx context.Context) bool {
	skip, _ := ctx.Value(skipKey{}).(bool)
	return skip
}
