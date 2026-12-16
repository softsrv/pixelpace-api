package main

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strconv"
	"strings"

	"github.com/golang-migrate/migrate/v4"
	pgxmigrate "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"

	schema "github.com/softsrv/pixelpace-api/db"
)

const migrateUsage = `usage: api migrate <command>

Applies the migrations built into this binary (db/migrations) to DATABASE_URL.

  up          apply every pending migration
  down [N]    roll back N migrations (default 1)
  version     print the current version (and whether it is dirty)
  force V     record version V without running anything, to clear a dirty
              state after fixing a failed migration by hand
`

// migrateCmd is a parsed `api migrate` command line.
type migrateCmd struct {
	op string // up, down, version, force
	n  int    // down: steps; force: version
}

func parseMigrateArgs(args []string) (migrateCmd, error) {
	if len(args) == 0 {
		return migrateCmd{}, errors.New("missing command")
	}
	op, rest := args[0], args[1:]
	switch op {
	case "up", "version":
		if len(rest) != 0 {
			return migrateCmd{}, fmt.Errorf("%s takes no arguments", op)
		}
		return migrateCmd{op: op}, nil
	case "down":
		if len(rest) == 0 {
			return migrateCmd{op: op, n: 1}, nil
		}
		if len(rest) > 1 {
			return migrateCmd{}, errors.New("down takes at most one argument")
		}
		n, err := strconv.Atoi(rest[0])
		if err != nil || n < 1 {
			return migrateCmd{}, fmt.Errorf("down: %q is not a positive number of steps", rest[0])
		}
		return migrateCmd{op: op, n: n}, nil
	case "force":
		if len(rest) != 1 {
			return migrateCmd{}, errors.New("force takes exactly one version")
		}
		v, err := strconv.Atoi(rest[0])
		if err != nil || v < -1 {
			return migrateCmd{}, fmt.Errorf("force: %q is not a version", rest[0])
		}
		return migrateCmd{op: op, n: v}, nil
	}
	return migrateCmd{}, fmt.Errorf("unknown command %q", op)
}

// runMigrate implements `api migrate ...` and returns the process exit code.
// It needs only DATABASE_URL (from the environment or the config file), so it
// runs as a one-shot step before the API starts.
func runMigrate(args []string, stdout, stderr io.Writer) int {
	cmd, err := parseMigrateArgs(args)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "api migrate: %v\n\n%s", err, migrateUsage)
		return 2
	}
	if err := loadConfigFile(); err != nil {
		slog.Error("load config file", "error", err)
		return 1
	}
	setupLogger(getEnvOrDefault("APP_ENV", "development"))
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		slog.Error("required environment variable DATABASE_URL is not set")
		return 1
	}

	m, err := newMigrator(url)
	if err != nil {
		slog.Error("migrate: open", "error", err)
		return 1
	}
	defer func() {
		if srcErr, dbErr := m.Close(); srcErr != nil || dbErr != nil {
			slog.Warn("migrate: close", "source_error", srcErr, "database_error", dbErr)
		}
	}()

	switch cmd.op {
	case "up":
		err = m.Up()
	case "down":
		err = m.Steps(-cmd.n)
	case "force":
		err = m.Force(cmd.n)
	}
	if errors.Is(err, migrate.ErrNoChange) {
		err = nil
	}
	if err != nil {
		slog.Error("migrate: "+cmd.op, "error", err)
		return 1
	}

	v, dirty, err := m.Version()
	switch {
	case errors.Is(err, migrate.ErrNilVersion):
		_, _ = fmt.Fprintln(stdout, "version: none (no migrations applied)")
	case err != nil:
		slog.Error("migrate: version", "error", err)
		return 1
	case dirty:
		_, _ = fmt.Fprintf(stdout, "version: %d (dirty: migration %d failed part-way. Make the database match one side by hand, then record it: `api migrate force %d` if its changes are in place, `api migrate force %d` if they are not)\n", v, v, v, v-1)
		if cmd.op == "version" {
			return 1
		}
	default:
		_, _ = fmt.Fprintf(stdout, "version: %d\n", v)
	}
	return 0
}

func newMigrator(url string) (*migrate.Migrate, error) {
	src, err := iofs.New(schema.Migrations, "migrations")
	if err != nil {
		return nil, fmt.Errorf("read embedded migrations: %w", err)
	}
	connCfg, err := pgx.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("parse DATABASE_URL: %w", err)
	}
	sqlDB := stdlib.OpenDB(*connCfg)
	// WithInstance takes Postgres's advisory lock for the run, so two
	// migrators started together apply each migration once.
	driver, err := pgxmigrate.WithInstance(sqlDB, &pgxmigrate.Config{})
	if err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("connect: %w", err)
	}
	m, err := migrate.NewWithInstance("iofs", src, "pgx5", driver)
	if err != nil {
		return nil, err
	}
	m.Log = migrateLogger{}
	return m, nil
}

// migrateLogger reports each applied migration through slog.
type migrateLogger struct{}

func (migrateLogger) Printf(format string, v ...any) {
	slog.Info("migrate: " + strings.TrimSpace(fmt.Sprintf(format, v...)))
}

func (migrateLogger) Verbose() bool { return false }
