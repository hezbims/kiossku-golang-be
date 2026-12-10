package schema

import "github.com/google/uuid"

// newUUIDv7 returns a time-ordered UUID. The database default uuidv7() covers
// rows inserted outside the application.
func newUUIDv7() uuid.UUID {
	return uuid.Must(uuid.NewV7())
}

// Region is the JSONB payload stored for province, city, district, and village.
type Region struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Source string `json:"source"`
}
