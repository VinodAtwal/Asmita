package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/audit"
	"github.com/VinodAtwal/Asmita/modules/authz"
	"github.com/VinodAtwal/Asmita/modules/directory"
	directorycontract "github.com/VinodAtwal/Asmita/modules/directory/contract"
)

// runAuthzGrant implements "asmita authz-grant" (036c §3.9, option a): the
// out-of-band first-admin bootstrap. Self-registration must never grant
// privileges (deny-closed), so the grant comes from this local-privileged CLI
// — it needs DATABASE_URL, resolves the subject through the directory seam,
// and writes through the SAME store path as POST /admin/v1/roles/{role}/users
// (one tx: assignment + policy_version bump + metadata-only audit).
//
//	usage: asmita authz-grant -tenant <uuid> (-email <identifier> | -subject <uuid>)
//	                          [-role tenant-admin] [-region local]
//
// Idempotent: re-running prints the identical line (an already-present
// assignment commits nothing — no second bump, no error).
func runAuthzGrant(args []string) error {
	fs := flag.NewFlagSet("authz-grant", flag.ExitOnError)
	tenant := fs.String("tenant", "", "tenant uuid (required)")
	email := fs.String("email", "", "login identifier to resolve to a subject")
	subjectFlag := fs.String("subject", "", "raw subject uuid (tests)")
	role := fs.String("role", "tenant-admin", "role to grant")
	region := fs.String("region", "local", "tenant region")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *tenant == "" {
		return errors.New("usage: asmita authz-grant -tenant <uuid> (-email <identifier> | -subject <uuid>) [-role tenant-admin] [-region local]")
	}
	if (*email == "") == (*subjectFlag == "") {
		return errors.New("pass exactly one of -email or -subject")
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return errors.New("DATABASE_URL is required")
	}
	ctx := context.Background()
	// The env-fallback pattern every pool uses (main.go:115): the tenantlogin
	// role DSN when set, else the dev superuser DSN.
	pool, err := tenancy.NewTenantPool(ctx, envOr("TENANT_DATABASE_URL", dsn))
	if err != nil {
		return err
	}
	defer pool.Close()

	subject := *subjectFlag
	if *email != "" {
		subject, err = directory.NewIdentifierResolver(pool).ResolveSubject(ctx, *tenant, *email)
		if err != nil {
			if errors.Is(err, directorycontract.ErrUserNotFound) {
				return fmt.Errorf("no active user with identifier %q in tenant %s", *email, *tenant)
			}
			return fmt.Errorf("resolve identifier: %w", err)
		}
	}

	// Log on stderr: stdout keeps the role=… subject=… tenant=… contract clean
	// (build decision — the demo greps stdout).
	log := newJSONLogger(os.Stderr)
	if err := authz.EnsureUserAssignment(ctx,
		authz.AdminConfig{TenantID: *tenant, Region: *region},
		authz.AdminDeps{
			TenantPool: pool,
			Audit:      audit.NewStore(pool),
			Log:        log,
			Principals: directory.NewPrincipalReader(pool),
		}, *role, subject); err != nil {
		return err
	}
	fmt.Printf("role=%s subject=%s tenant=%s\n", *role, subject, *tenant)
	return nil
}
