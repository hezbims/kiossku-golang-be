package schema

import (
	"time"

	"github.com/google/uuid"

	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// ProductImage holds the schema definition for the ProductImage entity.
type ProductImage struct {
	ent.Schema
}

// Fields of the ProductImage.
func (ProductImage) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).
			Default(newUUIDv7).
			Annotations(entsql.DefaultExpr("uuidv7()")),
		field.UUID("product_id", uuid.UUID{}),
		field.Enum("storage_type").
			Values("local", "s3").
			SchemaType(map[string]string{dialect.Postgres: "varchar(20)"}),
		field.String("storage_key").
			SchemaType(map[string]string{dialect.Postgres: "text"}),
		field.String("mime_type").
			MaxLen(100).
			SchemaType(map[string]string{dialect.Postgres: "varchar(100)"}),
		field.Int64("size_bytes").
			Positive(),
		field.Int32("width").
			Positive(),
		field.Int32("height").
			Positive(),
		field.Int16("sort_order").
			Default(0),
		field.Time("created_at").
			Immutable().
			Default(time.Now).
			Annotations(entsql.DefaultExpr("now()")),
	}
}

// Edges of the ProductImage.
func (ProductImage) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("product", Product.Type).
			Ref("images").
			Field("product_id").
			Unique().
			Required(),
	}
}

// Indexes of the ProductImage.
func (ProductImage) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("product_id", "sort_order").
			StorageKey("product_images_product_id_idx"),
		index.Fields("product_id", "sort_order").
			Unique().
			StorageKey("product_images_product_sort_unique_idx"),
	}
}

// Annotations of the ProductImage.
func (ProductImage) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Checks(map[string]string{
			"product_images_storage_type_check": "storage_type IN ('local','s3')",
			"product_images_size_bytes_check":   "size_bytes > 0",
			"product_images_width_check":        "width > 0",
			"product_images_height_check":       "height > 0",
		}),
	}
}
