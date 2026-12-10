package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"

	"github.com/hezbims/kiossku-golang-be/ent/mixin"
)

// PropertyType holds the schema definition for the PropertyType entity.
type PropertyType struct {
	ent.Schema
}

// Mixin of the PropertyType.
func (PropertyType) Mixin() []ent.Mixin {
	return []ent.Mixin{mixin.Time{}}
}

// Fields of the PropertyType.
func (PropertyType) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").
			StorageKey("code").
			MaxLen(20).
			NotEmpty().
			Immutable().
			SchemaType(map[string]string{dialect.Postgres: "varchar(20)"}),
		field.String("name").
			MaxLen(50).
			SchemaType(map[string]string{dialect.Postgres: "varchar(50)"}),
		field.Int16("sort_order").
			Default(0),
		field.Bool("is_active").
			Default(true),
	}
}

// Edges of the PropertyType.
func (PropertyType) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("products", Product.Type).
			Annotations(entsql.OnDelete(entsql.Restrict)),
	}
}
