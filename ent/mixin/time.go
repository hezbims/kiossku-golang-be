package mixin

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema/field"
	entmixin "entgo.io/ent/schema/mixin"
)

// Time adds the standard created_at and updated_at columns.
//
// The database defaults are declared for rows inserted outside the application.
// Updates to updated_at are handled by the database trigger defined in the
// manual migration, so no UpdateDefault is configured here.
type Time struct {
	entmixin.Schema
}

// Fields implements ent.Mixin.
func (Time) Fields() []ent.Field {
	return []ent.Field{
		field.Time("created_at").
			Immutable().
			Default(time.Now).
			Annotations(entsql.DefaultExpr("now()")),
		field.Time("updated_at").
			Default(time.Now).
			Annotations(entsql.DefaultExpr("now()")),
	}
}
