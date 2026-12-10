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
  "id" uuid NOT NULL DEFAULT uuidv7(),
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL DEFAULT now(),
  "deleted_at" timestamptz NULL,
  "full_name" character varying(100) NOT NULL,
  "email" character varying(255) NOT NULL,
  "phone_number" character varying(20) NOT NULL,
  "password_hash" text NOT NULL,
  "email_verified_at" timestamptz NULL,
  PRIMARY KEY ("id")
);
-- Create index "users_deleted_at_idx" to table: "users"
CREATE INDEX "users_deleted_at_idx" ON "users" ("deleted_at");
-- Create index "users_phone_number_unique_idx" to table: "users"
CREATE UNIQUE INDEX "users_phone_number_unique_idx" ON "users" ("phone_number") WHERE (deleted_at IS NULL);
-- Create "products" table
CREATE TABLE "products" (
  "id" uuid NOT NULL DEFAULT uuidv7(),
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
  CONSTRAINT "products_property_types_products" FOREIGN KEY ("property_type_code") REFERENCES "property_types" ("code") ON UPDATE NO ACTION ON DELETE RESTRICT,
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
-- Create index "products_active_listing_idx" to table: "products"
CREATE INDEX "products_active_listing_idx" ON "products" ("created_at" DESC) WHERE (status = 1);
-- Create index "products_price_idx" to table: "products"
CREATE INDEX "products_price_idx" ON "products" ("price");
-- Create index "products_property_type_idx" to table: "products"
CREATE INDEX "products_property_type_idx" ON "products" ("property_type_code");
-- Create index "products_sale_type_idx" to table: "products"
CREATE INDEX "products_sale_type_idx" ON "products" ("sale_type");
-- Create index "products_user_id_idx" to table: "products"
CREATE INDEX "products_user_id_idx" ON "products" ("user_id");
-- Create "product_facilities" table
CREATE TABLE "product_facilities" (
  "product_id" uuid NOT NULL,
  "facility_code" character varying(30) NOT NULL,
  PRIMARY KEY ("product_id", "facility_code"),
  CONSTRAINT "product_facilities_facilities_facility" FOREIGN KEY ("facility_code") REFERENCES "facilities" ("code") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "product_facilities_products_product" FOREIGN KEY ("product_id") REFERENCES "products" ("id") ON UPDATE NO ACTION ON DELETE CASCADE
);
-- Create index "product_facilities_facility_idx" to table: "product_facilities"
CREATE INDEX "product_facilities_facility_idx" ON "product_facilities" ("facility_code", "product_id");
-- Create "product_images" table
CREATE TABLE "product_images" (
  "id" uuid NOT NULL DEFAULT uuidv7(),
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
-- Create index "product_images_product_id_idx" to table: "product_images"
CREATE INDEX "product_images_product_id_idx" ON "product_images" ("product_id", "sort_order");
-- Create index "product_images_product_sort_unique_idx" to table: "product_images"
CREATE UNIQUE INDEX "product_images_product_sort_unique_idx" ON "product_images" ("product_id", "sort_order");
