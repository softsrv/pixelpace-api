// Package db carries the database schema into the API binary: the migrations
// in db/migrations, applied by `api migrate up` (cmd/api/migrate.go). The
// sqlc-generated query code is a different package, internal/db.
package db

import "embed"

// Migrations holds every golang-migrate file (NNNNNN_name.up.sql and
// .down.sql) under the directory "migrations".
//
//go:embed migrations/*.sql
var Migrations embed.FS
