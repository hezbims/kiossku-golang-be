env "local" {
  // The ent schema is the desired state for regular tables, columns,
  // constraints, and indexes.
  src = "ent://ent/schema"

  // Atlas uses a disposable database to replay the migration directory and
  // compute the diff. Docker must be available.
  dev = "docker://postgres/18/dev?search_path=public"

  migration {
    dir = "file://migrations"

    // These objects are authored by hand in migrations/ because ent cannot
    // express functional index parts or database triggers.
    exclude = [
      "products.products_province_name_idx",
      "products.products_city_name_idx",
      "products.products_district_name_idx",
      "products.products_village_name_idx",
      "products.products_property_types_products",
      "product_facilities.product_facilities_facilities_facility",
      "users.users_set_updated_at",
      "property_types.property_types_set_updated_at",
      "facilities.facilities_set_updated_at",
      "products.products_set_updated_at",
      "idempotency_records.idempotency_records_set_updated_at",
      "set_updated_at",
      "handle_new_auth_user",
    ]
  }
}
