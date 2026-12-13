// Package db embeds the SQL migrations into the binaries.
package db

import "embed"

//go:embed migrations/*.sql
var Migrations embed.FS
