package schema

import (
	"github.com/google/uuid"

	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"

	"github.com/hezbims/kiossku-golang-be/ent/mixin"
)

// User holds the schema definition for the User entity.
type User struct {
	ent.Schema
}

// Mixin of the User.
func (User) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixin.Time{},
		mixin.SoftDelete{},
	}
}

// Fields of the User.
func (User) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).
			Default(newUUIDv7),
		field.String("full_name").
			MaxLen(100).
			SchemaType(map[string]string{dialect.Postgres: "varchar(100)"}),
		field.String("email").
			MaxLen(255).
			SchemaType(map[string]string{dialect.Postgres: "varchar(255)"}),
		field.String("phone_country_code").
			MaxLen(3).
			SchemaType(map[string]string{dialect.Postgres: "varchar(3)"}),
		field.String("phone_number").
			MaxLen(20).
			SchemaType(map[string]string{dialect.Postgres: "varchar(20)"}),
		field.String("password_hash").
			SchemaType(map[string]string{dialect.Postgres: "text"}).
			Sensitive(),
		field.Time("email_verified_at").
			Optional().
			Nillable(),
	}
}

// Edges of the User.
func (User) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("products", Product.Type).
			Annotations(entsql.OnDelete(entsql.Restrict)),
	}
}

// Indexes of the User.
//
// The case-insensitive unique email index is created in the manual migration
// because ent cannot express the lower(email) expression index.
func (User) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("phone_number").
			Unique().
			Annotations(entsql.IndexWhere("deleted_at IS NULL")).
			StorageKey("users_phone_number_unique_idx"),
		index.Fields("deleted_at").
			StorageKey("users_deleted_at_idx"),
	}
}
