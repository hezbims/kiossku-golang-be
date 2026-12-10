package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"

	"github.com/hezbims/kiossku-golang-be/ent/mixin"
)

// Facility holds the schema definition for the Facility entity.
type Facility struct {
	ent.Schema
}

// Mixin of the Facility.
func (Facility) Mixin() []ent.Mixin {
	return []ent.Mixin{mixin.Time{}}
}

// Fields of the Facility.
func (Facility) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").
			StorageKey("code").
			MaxLen(30).
			NotEmpty().
			Immutable().
			SchemaType(map[string]string{dialect.Postgres: "varchar(30)"}),
		field.String("name").
			MaxLen(50).
			SchemaType(map[string]string{dialect.Postgres: "varchar(50)"}),
		field.Int16("sort_order").
			Default(0),
		field.Bool("is_active").
			Default(true),
	}
}

// Edges of the Facility.
func (Facility) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("products", Product.Type).
			Ref("facilities").
			Through("product_facilities", ProductFacility.Type),
	}
}
