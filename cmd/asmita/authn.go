package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/libs/cache"
	"github.com/VinodAtwal/Asmita/libs/spi"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
	"github.com/VinodAtwal/Asmita/modules/audit"
	"github.com/VinodAtwal/Asmita/modules/authn"
	"github.com/VinodAtwal/Asmita/modules/authz"
	"github.com/VinodAtwal/Asmita/modules/directory"
	"github.com/VinodAtwal/Asmita/modules/gateway/contract"
)

// wireAuthn mounts the OIDC OP when AUTHN_ISSUER_BASE is set (deny-closed
// otherwise, mirroring wireDirectory; D016 §7.9).
func wireAuthn(ctx context.Context, log *slog.Logger, checks *contract.Registry, tenantPool, systemPool *pgxpool.Pool, tenantDSN string, auditStore *audit.Store, resolveEffective func(ctx context.Context, tenantID string) (tenantconfig.Effective, bool), cacheStore cache.Cache, cfg *authn.Config) ([]contract.Route, error) {
	if cfg == nil {
		log.Warn("authn disabled: AUTHN_ISSUER_BASE unset")
		return nil, nil
	}
	lookupPool, err := tenancy.NewLookupPool(ctx, envOr("LOOKUP_DATABASE_URL", tenantDSN))
	if err != nil {
		return nil, fmt.Errorf("lookup pool: %w", err)
	}
	checks.Register(authn.Readiness(tenantPool, systemPool))
	// One collaborator set for both self-service views: NewUserWriter and
	// NewUserReader build the same stateless service, so the composition root
	// hands them the same pools rather than two hand-rolled literals.
	userDeps := directory.UserDeps{TenantPool: tenantPool, SystemPool: systemPool, Audit: auditStore, Log: log}
	routes, deliverer, err := authn.OPRoutes(*cfg, authn.Deps{
		TenantPool:       tenantPool,
		SystemPool:       systemPool,
		Tenants:          directory.NewResolver(lookupPool),
		Audit:            auditStore,
		Log:              log,
		Cache:            cacheStore,
		ResolveEffective: resolveEffective,
		// The directory's subject-key lookup: the SAML SP resolves the
		// assertion's NameID through it, using the tenant's configured
		// name-id attribute (M2.6 D11).
		Users: directory.NewSubjectResolver(tenantPool),
		// The directory-owned password check the sign-in flow consumes
		// (032a seam, 032c §5.9): nil ⇒ every credential POST fails closed.
		Credentials: directory.NewCredentialVerifier(tenantPool),
		// Registration + self-service seams (032ea §4): the attribute schema is
		// the only validation authority, the writer owns the one-transaction
		// create/update spine, and the reader pre-fills A7 and the account
		// surface. Each is nil-able and deny-closed in flows.
		Attrs:     directory.NewAttributeSchemaReader(tenantPool, log),
		SelfUsers: directory.NewUserWriter(userDeps),
		Account:   directory.NewUserReader(userDeps),
		// A11's identifier→subject lookup (032eb): nil ⇒ recovery fails closed
		// with a terminal 500, never a code for an unresolved subject.
		Identifiers: directory.NewIdentifierResolver(tenantPool),
	})
	if err != nil {
		lookupPool.Close()
		return nil, err
	}
	// authn outbox relay (034a §3.7) — same shape as wireDirectoryRelay, but it
	// must not precede OPRoutes: the deliverer comes from there.
	checks.Register(authn.NewOutboxLagChecker(systemPool))
	poll := time.Duration(envInt("AUTHN_RELAY_POLL_MS", envInt("AUDIT_RELAY_POLL_MS", 500))) * time.Millisecond
	batch := envInt("AUTHN_RELAY_BATCH", envInt("AUDIT_RELAY_BATCH", 100))
	pub, perr := spi.Default()
	if perr != nil {
		log.Warn("no default publisher for authn relay; facts wait, deliveries run", "err", perr)
		pub = nil // §3.4: nil publisher ⇒ fact rows wait; deliver rows still drain
	}
	go func() {
		log.Info("authn relay started", "poll", poll.String(), "batch", batch)
		authn.NewOutboxRelay(systemPool, pub, deliverer, poll, batch, log).Run(ctx)
	}()
	return routes, nil
}

// runSeedOIDCConformance implements "asmita seed-oidc-conformance": it seeds the
// tenant (directory Provisioner) then the authn clients + active signing key
// (D016 §7.8). The orchestrator is the only place both modules meet.
func runSeedOIDCConformance(args []string) error {
	fs := flag.NewFlagSet("seed-oidc-conformance", flag.ExitOnError)
	slug := fs.String("tenant", "conformance", "tenant slug")
	region := fs.String("region", "local", "tenant region")
	alg := fs.String("alg", "EdDSA", "signing algorithm")
	var redirectURIs stringSliceFlag
	fs.Var(&redirectURIs, "redirect-uri", "client redirect URI (repeatable)")
	basicSecret := fs.String("client-secret-basic", "conformance-basic-secret", "client_secret_basic secret")
	postSecret := fs.String("client-secret-post", "conformance-post-secret", "client_secret_post secret")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if len(redirectURIs) == 0 {
		redirectURIs = stringSliceFlag{"https://localhost.emobix.co.uk:8443/test/a/asmita/callback"}
	}

	cfg, err := authn.ConfigFromEnv()
	if err != nil {
		return err
	}
	ctx := context.Background()
	systemDSN := os.Getenv("SYSTEM_DATABASE_URL")
	if systemDSN == "" {
		systemDSN = os.Getenv("DATABASE_URL")
	}
	pool, err := tenancy.NewSystemPool(ctx, systemDSN)
	if err != nil {
		return err
	}
	defer pool.Close()

	tenant, err := directory.NewProvisioner(pool).EnsureTenant(ctx, *slug, *region)
	if err != nil {
		return err
	}
	if err := authz.SeedBuiltin(ctx, pool, tenancy.Tenant{ID: tenant.ID, Region: tenant.Region}); err != nil {
		return fmt.Errorf("authz seed: %w", err)
	}
	if err := directory.NewProvisioner(pool).EnsureSeedUser(ctx, tenant, authn.SeedSubject); err != nil {
		return err
	}
	return authn.Seed(ctx, pool, authn.SeedConfig{
		Tenant:     tenancy.Tenant{ID: tenant.ID, Region: tenant.Region},
		SigningAlg: *alg,
		Clients: []authn.SeedClient{
			{ClientID: "asmita-basic", Secret: *basicSecret, AppType: "web", RedirectURIs: redirectURIs, DisplayName: "Asmita Basic"},
			{ClientID: "asmita-post", Secret: *postSecret, AppType: "web", RedirectURIs: redirectURIs, DisplayName: "Asmita Post"},
			{ClientID: "asmita-pkce", AppType: "spa", RedirectURIs: redirectURIs, DisplayName: "Asmita PKCE"},
		},
	}, cfg.SigningKeyMaster)
}

// runRotateSigningKey implements "asmita rotate-signing-key -tenant <slug>".
func runRotateSigningKey(args []string) error {
	fs := flag.NewFlagSet("rotate-signing-key", flag.ExitOnError)
	slug := fs.String("tenant", "", "tenant slug (required)")
	alg := fs.String("alg", "", "algorithm family to rotate (default: all active families)")
	force := fs.Bool("force", false, "retire the outgoing key immediately")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *slug == "" {
		return errors.New("usage: asmita rotate-signing-key -tenant <slug> [-alg <alg>] [-force]")
	}
	cfg, err := authn.ConfigFromEnv()
	if err != nil {
		return err
	}
	dsn := os.Getenv("SYSTEM_DATABASE_URL")
	if dsn == "" {
		dsn = os.Getenv("DATABASE_URL")
	}
	ctx := context.Background()
	pool, err := tenancy.NewSystemPool(ctx, dsn)
	if err != nil {
		return err
	}
	defer pool.Close()
	lookupPool, err := tenancy.NewLookupPool(ctx, envOr("LOOKUP_DATABASE_URL", dsn))
	if err != nil {
		return err
	}
	defer lookupPool.Close()

	t, err := directory.NewResolver(lookupPool).ResolveBySlug(ctx, *slug)
	if err != nil {
		return err
	}
	kids, err := authn.RotateSigningKey(ctx, pool, tenancy.Tenant{ID: t.ID, Region: t.Region}, cfg.SigningKeyMaster, *alg, *force, cfg.AccessTokenTTL, audit.NewStore(pool))
	if err != nil {
		return err
	}
	for _, kid := range kids {
		fmt.Printf("active kid=%s tenant=%s\n", kid, *slug)
	}
	return nil
}

// runSAMLSPKey implements "asmita saml-sp-key -tenant <slug>". The SAML
// Service Provider has its own RSA key (D031 D13 as amended 2026-10-22), so
// the tenant's OIDC signing algorithm stays free; this command creates that
// key (or rotates it) and nothing else.
func runSAMLSPKey(args []string) error {
	fs := flag.NewFlagSet("saml-sp-key", flag.ExitOnError)
	slug := fs.String("tenant", "", "tenant slug (required)")
	rotate := fs.Bool("rotate", false, "rotate the existing sp key")
	force := fs.Bool("force", false, "retire the outgoing sp key immediately")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *slug == "" {
		return errors.New("usage: asmita saml-sp-key -tenant <slug> [-rotate] [-force]")
	}
	cfg, err := authn.ConfigFromEnv()
	if err != nil {
		return err
	}
	dsn := os.Getenv("SYSTEM_DATABASE_URL")
	if dsn == "" {
		dsn = os.Getenv("DATABASE_URL")
	}
	ctx := context.Background()
	pool, err := tenancy.NewSystemPool(ctx, dsn)
	if err != nil {
		return err
	}
	defer pool.Close()
	lookupPool, err := tenancy.NewLookupPool(ctx, envOr("LOOKUP_DATABASE_URL", dsn))
	if err != nil {
		return err
	}
	defer lookupPool.Close()

	t, err := directory.NewResolver(lookupPool).ResolveBySlug(ctx, *slug)
	if err != nil {
		return err
	}
	tenant := tenancy.Tenant{ID: t.ID, Region: t.Region}
	var kid string
	if *rotate {
		kid, err = authn.RotateSAMLKey(ctx, pool, tenant, cfg.SigningKeyMaster, *force, cfg.AccessTokenTTL, audit.NewStore(pool))
	} else {
		kid, err = authn.EnsureSAMLKey(ctx, pool, tenant, cfg.SigningKeyMaster)
	}
	if err != nil {
		return err
	}
	fmt.Printf("saml sp kid=%s tenant=%s\n", kid, *slug)
	return nil
}

type stringSliceFlag []string

func (s *stringSliceFlag) String() string { return strings.Join(*s, ",") }

func (s *stringSliceFlag) Set(v string) error {
	*s = append(*s, v)
	return nil
}
