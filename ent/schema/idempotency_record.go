package schema

import (
	"encoding/json"

	"github.com/google/uuid"

	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"

	"github.com/hezbims/kiossku-golang-be/ent/mixin"
)

// IdempotencyRecord stores idempotency state and the replayable response for
// an operation scoped by endpoint/action and subject.
type IdempotencyRecord struct {
	ent.Schema
}

// Mixin of the IdempotencyRecord.
func (IdempotencyRecord) Mixin() []ent.Mixin {
	return []ent.Mixin{mixin.Time{}}
}

// Fields of the IdempotencyRecord.
func (IdempotencyRecord) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).
			Default(newUUIDv7),
		field.String("scope").
			MaxLen(64).
			SchemaType(map[string]string{dialect.Postgres: "varchar(64)"}),
		field.String("subject").
			MaxLen(100).
			SchemaType(map[string]string{dialect.Postgres: "varchar(100)"}),
		field.UUID("idempotency_key", uuid.UUID{}),
		field.String("request_hash").
			MaxLen(64).
			SchemaType(map[string]string{dialect.Postgres: "varchar(64)"}),
		field.Enum("status").
			Values("pending", "succeeded", "failed").
			Default("pending").
			SchemaType(map[string]string{dialect.Postgres: "varchar(16)"}),
		field.Int16("response_status").
			Optional().
			Nillable(),
		field.JSON("response_body", json.RawMessage{}).
			Optional().
			SchemaType(map[string]string{dialect.Postgres: "jsonb"}),
		field.Time("expires_at"),
	}
}

// Indexes of the IdempotencyRecord.
func (IdempotencyRecord) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("scope", "subject", "idempotency_key").
			Unique().
			StorageKey("idempotency_records_unique_idx"),
		index.Fields("expires_at").
			StorageKey("idempotency_records_expires_at_idx"),
	}
}
