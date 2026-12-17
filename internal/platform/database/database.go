package database

import (
	"context"
	"database/sql"
	"fmt"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/hezbims/kiossku-golang-be/ent"
)

// DB wraps the generated ent client and the underlying SQL connection so
// features can use ent for application tables and raw SQL for Supabase's
// managed auth schema.
type DB struct {
	Client *ent.Client
	SQL    *sql.DB
}

// New opens a PostgreSQL connection and returns a database wrapper with the
// application's cross-cutting behaviors registered.
func New(ctx context.Context, dsn string) (*DB, error) {
	sqlDB, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	if err := sqlDB.PingContext(ctx); err != nil {
		sqlDB.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}

	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, sqlDB)))
	registerSoftDelete(client)
	return &DB{Client: client, SQL: sqlDB}, nil
}

// Close closes both the ent client and the underlying SQL connection.
func (db *DB) Close() error {
	if db == nil {
		return nil
	}
	entErr := db.Client.Close()
	sqlErr := db.SQL.Close()
	if entErr != nil {
		return entErr
	}
	return sqlErr
}
