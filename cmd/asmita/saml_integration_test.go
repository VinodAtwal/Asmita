//go:build integration

package main

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/modules/authn"
	"github.com/VinodAtwal/Asmita/modules/directory"
)

// Production-wiring proof for the SAML surface (D031 §5.4). The SAML
// package's own integration tests drive the handler directly and inject the
// tenant context by hand; this one drives the REAL chain — the gateway
// router, the tenant-prefix middleware, the flows router and the SAML
// handler — so the route table and the tenant-context seeding are proven,
// not assumed.
//
// It lives in cmd/asmita because only the composition root may import both
// the directory and authn modules (D016 §7.13 firewall).

func TestSAMLWiringMetadata(t *testing.T) {
	// The tenant keeps the platform's default signing algorithm (EdDSA); the
	// SAML SP has its own RSA key (D031 D13 as amended 2026-10-22), so the
	// OIDC key is never rotated to make SAML work.
	e := newOIDCEnvWithAlg(t, true, "EdDSA")
	if _, err := authn.EnsureSAMLKey(context.Background(), e.sys, tenancy.Tenant{ID: e.tenantID, Region: authnRegion}, testMaster); err != nil {
		t.Fatalf("sp key: %v", err)
	}

	// Path mode: the tenant prefix is /t/{slug} (D016 §7.6).
	rec := e.do(http.MethodGet, "/t/"+e.slug+"/saml/metadata", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "samlmetadata") {
		t.Fatalf("content-type %q", ct)
	}
	body := rec.Body.String()
	entityID := "https://id.test/t/" + e.slug + "/saml/metadata"
	if !strings.Contains(body, entityID) {
		t.Fatalf("metadata missing the sp entity id %q:\n%s", entityID, body)
	}
	if !strings.Contains(body, "https://id.test/t/"+e.slug+"/saml/acs") {
		t.Fatalf("metadata missing the acs url:\n%s", body)
	}
}

// The composition root injects the directory's subject-key lookup, so a SAML
// NameID resolves to a real directory user (M2.6 D11). This proves the
// directory half of that chain in the real deployment environment.
func TestSAMLWiringDirectorySubjectResolution(t *testing.T) {
	e := newOIDCEnvWithAlg(t, true, "EdDSA")
	ctx := context.Background()

	// The conformance seed subject is shared across tenants by id, so this
	// test creates its own directory user for its tenant.
	email := "saml-wiring-" + e.slug + "@example.test"
	userID := uuid.NewString()
	if _, err := e.sys.Exec(ctx, `
		INSERT INTO directory.users (id, tenant_id, region, email, name)
		VALUES ($1,$2,$3,$4,$5)`,
		userID, e.tenantID, authnRegion, email, "SAML Wiring"); err != nil {
		t.Fatalf("seed directory user: %v", err)
	}
	t.Cleanup(func() {
		_, _ = e.sys.Exec(ctx, "DELETE FROM directory.users WHERE id = $1", userID)
	})

	subject, err := directory.NewSubjectResolver(e.tenantPool).
		ResolveBySubjectKey(ctx, e.tenantID, "email", email)
	if err != nil {
		t.Fatalf("resolve subject: %v", err)
	}
	if subject != userID {
		t.Fatalf("subject = %q, want %q", subject, userID)
	}
}

// The SAML routes are tenant-scoped: an unknown tenant is refused by the
// middleware before the SAML handler sees the request.
func TestSAMLWiringUnknownTenant(t *testing.T) {
	e := newOIDCEnvWithAlg(t, true, "EdDSA")
	rec := e.do(http.MethodGet, "/t/nope-not-a-tenant/saml/metadata", nil, nil)
	if rec.Code == http.StatusOK {
		t.Fatalf("status %d: an unknown tenant must not reach the saml surface", rec.Code)
	}
}
