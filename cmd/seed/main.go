package main

import (
	"context"
	"log"
	"os"
	"time"

	entsql "entgo.io/ent/dialect/sql"

	"github.com/hezbims/kiossku-golang-be/internal/platform/database"
)

type propertyTypeSeed struct {
	code      string
	name      string
	sortOrder int16
}

type facilitySeed struct {
	code      string
	name      string
	sortOrder int16
}

// Keep these values in sync with the seed_reference_data migration.
var (
	propertyTypes = []propertyTypeSeed{
		{code: "kios", name: "Kios", sortOrder: 1},
		{code: "ruko", name: "Ruko", sortOrder: 2},
		{code: "lapak", name: "Lapak", sortOrder: 3},
		{code: "lahan", name: "Lahan", sortOrder: 4},
		{code: "gudang", name: "Gudang", sortOrder: 5},
	}
	facilities = []facilitySeed{
		{code: "air", name: "Air", sortOrder: 1},
		{code: "listrik", name: "Listrik", sortOrder: 2},
	}
)

func main() {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		log.Fatal("DATABASE_URL is required")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	db, err := database.New(ctx, dsn)
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	defer db.Close()
	client := db.Client

	for _, seed := range propertyTypes {
		err := client.PropertyType.Create().
			SetID(seed.code).
			SetName(seed.name).
			SetSortOrder(seed.sortOrder).
			OnConflict(entsql.ConflictColumns("code")).
			UpdateNewValues().
			Exec(ctx)
		if err != nil {
			log.Fatalf("seed property type %q: %v", seed.code, err)
		}
	}

	for _, seed := range facilities {
		err := client.Facility.Create().
			SetID(seed.code).
			SetName(seed.name).
			SetSortOrder(seed.sortOrder).
			OnConflict(entsql.ConflictColumns("code")).
			UpdateNewValues().
			Exec(ctx)
		if err != nil {
			log.Fatalf("seed facility %q: %v", seed.code, err)
		}
	}

	log.Printf("seeded %d property types and %d facilities", len(propertyTypes), len(facilities))
}
