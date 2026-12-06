package workbuddy

import (
	"embed"

	"poietica/internal/base/db"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

// Migrations returns the service's private tables.
func Migrations() []db.Migration {
	entries, err := migrationFS.ReadDir("migrations")
	if err != nil {
		panic(err)
	}
	var out []db.Migration
	for _, e := range entries {
		data, err := migrationFS.ReadFile("migrations/" + e.Name())
		if err != nil {
			panic(err)
		}
		out = append(out, db.Migration{
			Module: "workbuddy", Version: len(out) + 1, Name: e.Name(), SQL: string(data),
		})
	}
	return out
}
