-- Drop index "users_email_unique_idx" from table: "users"
DROP INDEX "users_email_unique_idx";
-- Modify "users" table
ALTER TABLE "users" DROP COLUMN "email", DROP COLUMN "phone_number", DROP COLUMN "password_hash", DROP COLUMN "email_verified_at", DROP COLUMN "phone_country_code";
