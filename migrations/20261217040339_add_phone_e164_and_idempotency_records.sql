-- Modify "users" table
ALTER TABLE "users" ADD COLUMN "phone_e164" character varying(16) NOT NULL;
-- Create index "users_phone_e164_unique_idx" to table: "users"
CREATE UNIQUE INDEX "users_phone_e164_unique_idx" ON "users" ("phone_e164") WHERE (deleted_at IS NULL);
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
-- Create index "idempotency_records_expires_at_idx" to table: "idempotency_records"
CREATE INDEX "idempotency_records_expires_at_idx" ON "idempotency_records" ("expires_at");
-- Create index "idempotency_records_unique_idx" to table: "idempotency_records"
CREATE UNIQUE INDEX "idempotency_records_unique_idx" ON "idempotency_records" ("scope", "subject", "idempotency_key");
