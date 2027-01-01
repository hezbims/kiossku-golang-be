-- Application-owned schema with no dependency on Supabase-managed objects.
-- This migration must remain runnable without Supabase.

-- Create "facilities" table
CREATE TABLE "facilities" (
  "code" character varying(30) NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL DEFAULT now(),
  "name" character varying(50) NOT NULL,
  "sort_order" smallint NOT NULL DEFAULT 0,
  "is_active" boolean NOT NULL DEFAULT true,
  PRIMARY KEY ("code")
);

-- Create "property_types" table
CREATE TABLE "property_types" (
  "code" character varying(20) NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL DEFAULT now(),
  "name" character varying(50) NOT NULL,
  "sort_order" smallint NOT NULL DEFAULT 0,
  "is_active" boolean NOT NULL DEFAULT true,
  PRIMARY KEY ("code")
);

-- Create "users" table
CREATE TABLE "users" (
  "id" uuid NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL DEFAULT now(),
  "deleted_at" timestamptz NULL,
  "full_name" character varying(100) NOT NULL,
  "phone_e164" character varying(16) NOT NULL,
  PRIMARY KEY ("id")
);
CREATE INDEX "users_deleted_at_idx" ON "users" ("deleted_at");
CREATE UNIQUE INDEX "users_phone_e164_unique_idx" ON "users" ("phone_e164") WHERE (deleted_at IS NULL);

-- Create "products" table
CREATE TABLE "products" (
  "id" uuid NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL DEFAULT now(),
  "title" character varying(150) NOT NULL,
  "sale_type" character varying(10) NOT NULL,
  "price_type" character varying(10) NOT NULL DEFAULT 'tahunan',
  "payment_type" character varying(10) NOT NULL,
  "price" integer NOT NULL,
  "province" jsonb NOT NULL,
  "city" jsonb NOT NULL,
  "district" jsonb NOT NULL,
  "village" jsonb NOT NULL,
  "full_address" character varying(255) NOT NULL,
  "land_area" integer NOT NULL,
  "building_area" integer NOT NULL,
  "length" integer NOT NULL,
  "width" integer NOT NULL,
  "floors" smallint NOT NULL,
  "electricity_capacity" integer NOT NULL,
  "description" text NULL,
  "status" smallint NOT NULL DEFAULT 1,
  "property_type_code" character varying(20) NOT NULL,
  "user_id" uuid NOT NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "products_property_types_products" FOREIGN KEY ("property_type_code") REFERENCES "property_types" ("code") ON UPDATE CASCADE ON DELETE RESTRICT,
  CONSTRAINT "products_users_products" FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "products_building_area_check" CHECK (building_area > 0),
  CONSTRAINT "products_city_shape_check" CHECK ((city ? 'id'::text) AND (city ? 'name'::text) AND (city ? 'source'::text)),
  CONSTRAINT "products_district_shape_check" CHECK ((district ? 'id'::text) AND (district ? 'name'::text) AND (district ? 'source'::text)),
  CONSTRAINT "products_electricity_check" CHECK (electricity_capacity > 0),
  CONSTRAINT "products_floors_check" CHECK (floors > 0),
  CONSTRAINT "products_land_area_check" CHECK (land_area > 0),
  CONSTRAINT "products_length_check" CHECK (length > 0),
  CONSTRAINT "products_payment_type_check" CHECK ((payment_type)::text = ANY ((ARRAY['fix'::character varying, 'nego'::character varying])::text[])),
  CONSTRAINT "products_price_check" CHECK (price > 0),
  CONSTRAINT "products_price_type_check" CHECK ((price_type)::text = ANY ((ARRAY['tahunan'::character varying, 'bulanan'::character varying])::text[])),
  CONSTRAINT "products_province_shape_check" CHECK ((province ? 'id'::text) AND (province ? 'name'::text) AND (province ? 'source'::text)),
  CONSTRAINT "products_sale_type_check" CHECK ((sale_type)::text = ANY ((ARRAY['sewa'::character varying, 'jual'::character varying])::text[])),
  CONSTRAINT "products_status_check" CHECK (status = ANY (ARRAY[0, 1, 2, 3])),
  CONSTRAINT "products_village_shape_check" CHECK ((village ? 'id'::text) AND (village ? 'name'::text) AND (village ? 'source'::text)),
  CONSTRAINT "products_width_check" CHECK (width > 0)
);
CREATE INDEX "products_active_listing_idx" ON "products" ("created_at" DESC) WHERE (status = 1);
CREATE INDEX "products_price_idx" ON "products" ("price");
CREATE INDEX "products_property_type_idx" ON "products" ("property_type_code");
CREATE INDEX "products_sale_type_idx" ON "products" ("sale_type");
CREATE INDEX "products_user_id_idx" ON "products" ("user_id");
CREATE INDEX "products_province_name_idx" ON "products" ((province->>'name'));
CREATE INDEX "products_city_name_idx" ON "products" ((city->>'name'));
CREATE INDEX "products_district_name_idx" ON "products" ((district->>'name'));
CREATE INDEX "products_village_name_idx" ON "products" ((village->>'name'));

-- Create "product_facilities" table
CREATE TABLE "product_facilities" (
  "product_id" uuid NOT NULL,
  "facility_code" character varying(30) NOT NULL,
  PRIMARY KEY ("product_id", "facility_code"),
  CONSTRAINT "product_facilities_facilities_facility" FOREIGN KEY ("facility_code") REFERENCES "facilities" ("code") ON UPDATE CASCADE ON DELETE RESTRICT,
  CONSTRAINT "product_facilities_products_product" FOREIGN KEY ("product_id") REFERENCES "products" ("id") ON UPDATE NO ACTION ON DELETE CASCADE
);
CREATE INDEX "product_facilities_facility_idx" ON "product_facilities" ("facility_code", "product_id");

-- Create "product_images" table
CREATE TABLE "product_images" (
  "id" uuid NOT NULL,
  "storage_type" character varying(20) NOT NULL,
  "storage_key" text NOT NULL,
  "mime_type" character varying(100) NOT NULL,
  "size_bytes" bigint NOT NULL,
  "width" integer NOT NULL,
  "height" integer NOT NULL,
  "sort_order" smallint NOT NULL DEFAULT 0,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "product_id" uuid NOT NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "product_images_products_images" FOREIGN KEY ("product_id") REFERENCES "products" ("id") ON UPDATE NO ACTION ON DELETE CASCADE,
  CONSTRAINT "product_images_height_check" CHECK (height > 0),
  CONSTRAINT "product_images_size_bytes_check" CHECK (size_bytes > 0),
  CONSTRAINT "product_images_storage_type_check" CHECK ((storage_type)::text = ANY ((ARRAY['local'::character varying, 's3'::character varying])::text[])),
  CONSTRAINT "product_images_width_check" CHECK (width > 0)
);
CREATE INDEX "product_images_product_id_idx" ON "product_images" ("product_id", "sort_order");
CREATE UNIQUE INDEX "product_images_product_sort_unique_idx" ON "product_images" ("product_id", "sort_order");

-- Create "idempotency_records" table
CREATE TABLE "idempotency_records" (
  "id" uuid NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL DEFAULT now(),
  "scope" character varying(64) NOT NULL,
  "subject" character varying(100) NOT NULL,
  "idempotency_key" uuid NOT NULL,
  "request_hash" character varying(64) NOT NULL,
  "status" character varying(16) NOT NULL DEFAULT 'pending',
  "response_status" smallint NULL,
  "response_body" jsonb NULL,
  "expires_at" timestamptz NOT NULL,
  PRIMARY KEY ("id")
);
CREATE INDEX "idempotency_records_expires_at_idx" ON "idempotency_records" ("expires_at");
CREATE UNIQUE INDEX "idempotency_records_unique_idx" ON "idempotency_records" ("scope", "subject", "idempotency_key");

-- Maintain updated_at on every UPDATE.
CREATE OR REPLACE FUNCTION "set_updated_at"()
RETURNS trigger AS $$
BEGIN
  NEW."updated_at" = now();
  RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER "users_set_updated_at"
BEFORE UPDATE ON "users"
FOR EACH ROW EXECUTE FUNCTION "set_updated_at"();

CREATE TRIGGER "property_types_set_updated_at"
BEFORE UPDATE ON "property_types"
FOR EACH ROW EXECUTE FUNCTION "set_updated_at"();

CREATE TRIGGER "facilities_set_updated_at"
BEFORE UPDATE ON "facilities"
FOR EACH ROW EXECUTE FUNCTION "set_updated_at"();

CREATE TRIGGER "products_set_updated_at"
BEFORE UPDATE ON "products"
FOR EACH ROW EXECUTE FUNCTION "set_updated_at"();

CREATE TRIGGER "idempotency_records_set_updated_at"
BEFORE UPDATE ON "idempotency_records"
FOR EACH ROW EXECUTE FUNCTION "set_updated_at"();

-- Reference data for property types and facilities.
INSERT INTO "property_types" ("code", "name", "sort_order") VALUES
  ('kios',   'Kios',   1),
  ('ruko',   'Ruko',   2),
  ('lapak',  'Lapak',  3),
  ('lahan',  'Lahan',  4),
  ('gudang', 'Gudang', 5)
ON CONFLICT ("code") DO NOTHING;

INSERT INTO "facilities" ("code", "name", "sort_order") VALUES
  ('air',     'Air',     1),
  ('listrik', 'Listrik', 2)
ON CONFLICT ("code") DO NOTHING;
