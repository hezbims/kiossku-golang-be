-- Reference data for property types and facilities.
-- Keep these values in sync with cmd/seed.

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
