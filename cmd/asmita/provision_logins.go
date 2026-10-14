package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/jackc/pgx/v5/pgxpool"
)

// runProvisionLogins implements "asmita provision-logins": it applies the
// request-path and system-path login-role passwords from the environment after
// migrations have created the roles (014 §3.6.1, revised Q2=C). The migration
// creates tenant_login/system_login passwordless (rule 7: no secret in SQL);
// this deploy-time tool is where the secret is applied on the dev/CI path.
//
// Required: DATABASE_URL (superuser — only the owner can ALTER the roles),
// TENANT_LOGIN_PASSWORD, SYSTEM_LOGIN_PASSWORD. Passwords are never logged or
// interpolated into SQL by hand: the statement is built with PostgreSQL's own
// format('%I', '%L') so quoting is exact.
func runProvisionLogins(args []string) error {
	if len(args) != 0 {
		return errors.New("usage: asmita provision-logins")
	}

	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return errors.New("DATABASE_URL is required")
	}
	tenantPw := os.Getenv("TENANT_LOGIN_PASSWORD")
	systemPw := os.Getenv("SYSTEM_LOGIN_PASSWORD")
	if tenantPw == "" || systemPw == "" {
		return errors.New("TENANT_LOGIN_PASSWORD and SYSTEM_LOGIN_PASSWORD are required")
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return err
	}
	defer pool.Close()

	for _, r := range []struct{ role, password string }{
		{"tenant_login", tenantPw},
		{"system_login", systemPw},
	} {
		if err := setLoginPassword(ctx, pool, r.role, r.password); err != nil {
			return fmt.Errorf("provision %s: %w", r.role, err)
		}
		fmt.Printf("provisioned %s\n", r.role)
	}
	return nil
}

// setLoginPassword runs ALTER ROLE role PASSWORD from a format()-quoted
// statement; the role must exist first (migration 000008). The password value
// travels as a bind parameter into format(), so it is never concatenated.
func setLoginPassword(ctx context.Context, pool *pgxpool.Pool, role, password string) error {
	var stmt string
	if err := pool.QueryRow(ctx,
		`SELECT format('ALTER ROLE %I WITH LOGIN PASSWORD %L', $1::text, $2::text)`,
		role, password).Scan(&stmt); err != nil {
		return err
	}
	if _, err := pool.Exec(ctx, stmt); err != nil {
		return err
	}
	return nil
}
