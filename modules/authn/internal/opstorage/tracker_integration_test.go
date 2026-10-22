//go:build integration

package opstorage

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	auditstore "github.com/VinodAtwal/Asmita/modules/audit"
	"github.com/VinodAtwal/Asmita/modules/authn/internal/saml"
)

func trackerTestDSN(t *testing.T) string {
	t.Helper()
	// The repo-wide pattern: skip only when there is no database to talk to
	// (CI runs the integration suite against a Postgres service).
	if os.Getenv("DATABASE_URL") == "" && os.Getenv("CI") == "" {
		t.Skip("DATABASE_URL unset; skipping integration test")
	}
	if d := os.Getenv("DATABASE_URL"); d != "" {
		return d
	}
	return "postgres://asmita:asmita@localhost:5432/asmita?sslmode=disable"
}

func TestTrackerBeginClaim(t *testing.T) {
	dsn := trackerTestDSN(t)
	ctx := context.Background()
	owner, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("owner: %v", err)
	}
	defer owner.Close()
	tenantP, err := tenancy.NewTenantPool(ctx, dsn)
	if err != nil {
		t.Fatalf("tenant: %v", err)
	}
	defer tenantP.Close()

	tenant := tenancy.Tenant{ID: uuid.NewString(), Region: "local"}
	audit := auditstore.NewStore(tenantP)
	tr := NewPostgresTracker(Deps{Pool: tenantP, Audit: audit})

	tx, err := tenancy.Begin(ctx, tenantP, tenant)
	if err != nil {
		t.Fatalf("begin tx: %v", err)
	}
	arID := "_" + uuid.NewString()
	clientID := "_" + uuid.NewString()
	if _, err := tx.Exec(ctx, `INSERT INTO authn.auth_requests (tenant_id, region, id, client_id, response_type, redirect_uri, scopes, expires_at) VALUES ($1,$2,$3,$4,'code','https://c/c','{}', now() + interval '10 minutes')`, tenant.ID, tenant.Region, arID, clientID); err != nil {
		t.Fatalf("insert: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}

	samlReq := "_" + uuid.NewString()
	relay := "relay-opaque-handle"
	if err := tr.Begin(ctx, tenant, arID, samlReq, relay, "https://idp.test/metadata"); err != nil {
		t.Fatalf("begin: %v", err)
	}

	// verify columns
	var gotSAML, gotRelay, gotIssuer string
	var consumed *string
	if err := owner.QueryRow(ctx, `SELECT coalesce(saml_request_id,''), coalesce(saml_relay_state,''), coalesce(saml_issuer,''), saml_consumed_at::text FROM authn.auth_requests WHERE id = $1`, arID).Scan(&gotSAML, &gotRelay, &gotIssuer, &consumed); err != nil {
		t.Fatalf("select: %v", err)
	}
	if gotSAML != samlReq || gotRelay != relay || gotIssuer != "https://idp.test/metadata" {
		t.Fatalf("columns: %q %q %q", gotSAML, gotRelay, gotIssuer)
	}
	if consumed != nil {
		t.Fatalf("consumed should be null")
	}

	aID, sID, err := tr.Claim(ctx, tenant, relay)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if aID != arID || sID != samlReq {
		t.Fatalf("claim ids: %q %q", aID, sID)
	}

	if _, _, err := tr.Claim(ctx, tenant, relay); err != saml.ErrNoPendingRequest {
		t.Fatalf("second claim: %v", err)
	}
}
