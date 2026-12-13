// Package db embeds the SQL migrations (and the dev seed) into the binaries.
package db

import (
	"embed"
	_ "embed" // DevSeed
)

//go:embed migrations/*.sql
var Migrations embed.FS

// DevSeed is sample data for local development (cmd/seed).
//
//go:embed seed/dev.sql
var DevSeed string
