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

	"github.com/hezbims/kiossku-golang-be/ent/mixin"
)

// Product holds the schema definition for the Product entity.
type Product struct {
	ent.Schema
}

// Mixin of the Product.
func (Product) Mixin() []ent.Mixin {
	return []ent.Mixin{mixin.Time{}}
}

// Fields of the Product.
func (Product) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).
			Default(newUUIDv7).
			Annotations(entsql.DefaultExpr("uuidv7()")),
		field.UUID("user_id", uuid.UUID{}),
		field.String("property_type_code").
			MaxLen(20).
			SchemaType(map[string]string{dialect.Postgres: "varchar(20)"}),
		field.String("title").
			MaxLen(150).
			SchemaType(map[string]string{dialect.Postgres: "varchar(150)"}),
		field.Enum("sale_type").
			Values("sewa", "jual").
			SchemaType(map[string]string{dialect.Postgres: "varchar(10)"}),
		field.Enum("price_type").
			Values("tahunan", "bulanan").
			Default("tahunan").
			SchemaType(map[string]string{dialect.Postgres: "varchar(10)"}),
		field.Enum("payment_type").
			Values("fix", "nego").
			SchemaType(map[string]string{dialect.Postgres: "varchar(10)"}),
		field.Int32("price").
			Positive(),
		field.JSON("province", Region{}),
		field.JSON("city", Region{}),
		field.JSON("district", Region{}),
		field.JSON("village", Region{}),
		field.String("full_address").
			MaxLen(255).
			SchemaType(map[string]string{dialect.Postgres: "varchar(255)"}),
		field.Int32("land_area").
			Positive(),
		field.Int32("building_area").
			Positive(),
		field.Int32("length").
			Positive(),
		field.Int32("width").
			Positive(),
		field.Int16("floors").
			Positive(),
		field.Int32("electricity_capacity").
			Positive(),
		field.String("description").
			Optional().
			Nillable().
			SchemaType(map[string]string{dialect.Postgres: "text"}),
		field.Int16("status").
			Default(1),
	}
}

// Edges of the Product.
func (Product) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("user", User.Type).
			Ref("products").
			Field("user_id").
			Unique().
			Required(),
		edge.From("property_type", PropertyType.Type).
			Ref("products").
			Field("property_type_code").
			Unique().
			Required(),
		edge.To("images", ProductImage.Type).
			Annotations(entsql.OnDelete(entsql.Cascade)),
		edge.To("facilities", Facility.Type).
			Through("product_facilities", ProductFacility.Type),
	}
}

// Indexes of the Product.
//
// The region-name expression indexes are created in the manual migration
// because ent cannot express functional index parts.
func (Product) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("user_id").
			StorageKey("products_user_id_idx"),
		index.Fields("property_type_code").
			StorageKey("products_property_type_idx"),
		index.Fields("sale_type").
			StorageKey("products_sale_type_idx"),
		index.Fields("price").
			StorageKey("products_price_idx"),
		index.Fields("created_at").
			Annotations(
				entsql.Desc(),
				entsql.IndexWhere("status = 1"),
			).
			StorageKey("products_active_listing_idx"),
	}
}

// Annotations of the Product.
func (Product) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Checks(map[string]string{
			"products_sale_type_check":      "sale_type IN ('sewa','jual')",
			"products_price_type_check":     "price_type IN ('tahunan','bulanan')",
			"products_payment_type_check":   "payment_type IN ('fix','nego')",
			"products_price_check":          "price > 0",
			"products_land_area_check":      "land_area > 0",
			"products_building_area_check":  "building_area > 0",
			"products_length_check":         "length > 0",
			"products_width_check":          "width > 0",
			"products_floors_check":         "floors > 0",
			"products_electricity_check":    "electricity_capacity > 0",
			"products_status_check":         "status IN (0,1,2,3)",
			"products_province_shape_check": "province ? 'id' AND province ? 'name' AND province ? 'source'",
			"products_city_shape_check":     "city ? 'id' AND city ? 'name' AND city ? 'source'",
			"products_district_shape_check": "district ? 'id' AND district ? 'name' AND district ? 'source'",
			"products_village_shape_check":  "village ? 'id' AND village ? 'name' AND village ? 'source'",
		}),
	}
}
