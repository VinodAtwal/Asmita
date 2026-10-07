// Package migrate runs per-schema Postgres migrations via golang-migrate.
//
// A module owns its schema; its migration SQL lives embedded under
// modules/<name>/migrations (STRUCTURE.md §2.6). This runner targets one
// schema at a time by pinning search_path, so each module's schema_migrations
// bookkeeping and relational objects never collide with another module's.
// It is a deploy-time tool only (STRUCTURE.md §2.6.3) — never invoked from app
// bootstrap.
package migrate

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"strings"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/jackc/pgx/v5"
)

// Schema is one module-owned schema plus its embedded migration files.
type Schema struct {
	Name string
	FS   fs.FS
	Dir  string // subdirectory of FS holding the *.sql files ("." or "migrations")
}

// Up applies all pending migrations for schema.
func Up(ctx context.Context, baseDSN string, s Schema) error {
	m, err := open(ctx, baseDSN, s)
	if err != nil {
		return err
	}
	defer closeMigrate(m)

	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("migrate %s up: %w", s.Name, err)
	}
	return nil
}

func closeMigrate(m *migrate.Migrate) { _, _ = m.Close() }

// Down reverts one step of schema. A deployment validates down→up on a test DB;
// in production a down must be intentional and reviewed.
func Down(ctx context.Context, baseDSN string, s Schema) error {
	m, err := open(ctx, baseDSN, s)
	if err != nil {
		return err
	}
	defer closeMigrate(m)

	if err := m.Steps(-1); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("migrate %s down: %w", s.Name, err)
	}
	return nil
}

// open ensures the schema exists and returns a migration instance whose
// connection runs entirely inside that schema.
func open(ctx context.Context, baseDSN string, s Schema) (*migrate.Migrate, error) {
	if err := ensureSchema(ctx, baseDSN, s.Name); err != nil {
		return nil, err
	}

	src, err := iofs.New(s.FS, s.Dir)
	if err != nil {
		return nil, fmt.Errorf("migrate %s: source %q: %w", s.Name, s.Dir, err)
	}

	m, err := migrate.NewWithSourceInstance("iofs", src, scopedDSN(baseDSN, s.Name))
	if err != nil {
		return nil, fmt.Errorf("migrate %s: %w", s.Name, err)
	}
	return m, nil
}

// ensureSchema creates the module's schema if missing. Schema names come from
// module wiring (trusted identifiers); they are still quoted defensively.
func ensureSchema(ctx context.Context, baseDSN, schema string) error {
	conn, err := pgx.Connect(ctx, baseDSN)
	if err != nil {
		return fmt.Errorf("migrate %s: connect: %w", schema, err)
	}
	defer func() { _ = conn.Close(ctx) }()

	q := fmt.Sprintf(`CREATE SCHEMA IF NOT EXISTS %s`, pgx.Identifier{schema}.Sanitize())
	if _, err := conn.Exec(ctx, q); err != nil {
		return fmt.Errorf("migrate %s: create schema: %w", schema, err)
	}
	return nil
}

// scopedDSN rewrites the golang-migrate URL to the pgx5 driver, pins search_path
// to the schema, and runs multi-statement files server-side via the simple
// protocol (STRUCTURE §2.6 requires per-module SQL files; golang-migrate's own
// client-side ';' splitter cannot parse $$ function bodies, and extended-protocol
// Exec rejects multiple statements).
func scopedDSN(baseDSN, schema string) string {
	u, err := url.Parse(baseDSN)
	dsn := baseDSN
	if err == nil && u.Scheme != "" {
		u.Scheme = "pgx5"
		q := u.Query()
		q.Set("search_path", schema)
		q.Set("default_query_exec_mode", "simple_protocol")
		u.RawQuery = q.Encode()
		dsn = u.String()
	} else {
		sep := "?"
		if strings.Contains(dsn, "?") {
			sep = "&"
		}
		dsn += sep + "search_path=" + url.QueryEscape(schema) + "&default_query_exec_mode=simple_protocol"
	}
	return dsn
}
