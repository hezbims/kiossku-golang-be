-- This migration contains objects that ent cannot express:
--   * functional and partial indexes
--   * the updated_at trigger
--   * ON UPDATE CASCADE foreign keys
--
-- The names below are excluded from `atlas migrate diff` in atlas.hcl.

-- ON UPDATE CASCADE for immutable lookup codes.
ALTER TABLE "products" DROP CONSTRAINT "products_property_types_products";
ALTER TABLE "products" ADD CONSTRAINT "products_property_types_products"
  FOREIGN KEY ("property_type_code") REFERENCES "property_types" ("code")
  ON UPDATE CASCADE ON DELETE RESTRICT;

ALTER TABLE "product_facilities" DROP CONSTRAINT "product_facilities_facilities_facility";
ALTER TABLE "product_facilities" ADD CONSTRAINT "product_facilities_facilities_facility"
  FOREIGN KEY ("facility_code") REFERENCES "facilities" ("code")
  ON UPDATE CASCADE ON DELETE RESTRICT;

-- Case-insensitive unique email for non-deleted users.
CREATE UNIQUE INDEX "users_email_unique_idx"
  ON "users" ((lower("email")))
  WHERE "deleted_at" IS NULL;

-- Region-name filters.
CREATE INDEX "products_province_name_idx" ON "products" ((province->>'name'));
CREATE INDEX "products_city_name_idx" ON "products" ((city->>'name'));
CREATE INDEX "products_district_name_idx" ON "products" ((district->>'name'));
CREATE INDEX "products_village_name_idx" ON "products" ((village->>'name'));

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
