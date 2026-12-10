package schema

import (
	"github.com/google/uuid"

	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// ProductFacility holds the edge schema for the product/facility relation.
// The composite primary key is declared in Annotations.
type ProductFacility struct {
	ent.Schema
}

// Fields of the ProductFacility.
func (ProductFacility) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("product_id", uuid.UUID{}),
		field.String("facility_code").
			MaxLen(30).
			SchemaType(map[string]string{dialect.Postgres: "varchar(30)"}),
	}
}

// Edges of the ProductFacility.
func (ProductFacility) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("product", Product.Type).
			Unique().
			Required().
			Field("product_id").
			Annotations(entsql.OnDelete(entsql.Cascade)),
		edge.To("facility", Facility.Type).
			Unique().
			Required().
			Field("facility_code").
			Annotations(entsql.OnDelete(entsql.Restrict)),
	}
}

// Annotations of the ProductFacility.
func (ProductFacility) Annotations() []schema.Annotation {
	return []schema.Annotation{
		field.ID("product_id", "facility_code"),
	}
}

// Indexes of the ProductFacility.
func (ProductFacility) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("facility_code", "product_id").
			StorageKey("product_facilities_facility_idx"),
	}
}
