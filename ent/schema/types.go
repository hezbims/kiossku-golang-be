package schema

import "github.com/google/uuid"

// newUUIDv7 returns a time-ordered UUID. The database has no default for id
// columns, so every row ID is populated by the application before insert.
func newUUIDv7() uuid.UUID {
	return uuid.Must(uuid.NewV7())
}

// Region is the JSONB payload stored for province, city, district, and village.
type Region struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Source string `json:"source"`
}
