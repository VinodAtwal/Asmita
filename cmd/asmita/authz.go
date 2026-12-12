package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/libs/cache"
	"github.com/VinodAtwal/Asmita/modules/audit"
	"github.com/VinodAtwal/Asmita/modules/authz"
	authzcontract "github.com/VinodAtwal/Asmita/modules/authz/contract"
	"github.com/VinodAtwal/Asmita/modules/directory"
	"github.com/VinodAtwal/Asmita/modules/gateway/contract"
	rediscache "github.com/VinodAtwal/Asmita/plugins/cache-redis"
)

// wireAuthz mounts the authz admin routes on the SAME dev-admin tenant as the
// directory admin API (DIRECTORY_TENANT_ID — one env for the whole /admin/v1
// surface; deny-closed when unset; 036a §3.9). The PrincipalReader impl is
// constructed here: only cmd wires modules (STRUCTURE rule 1).
func wireAuthz(log *slog.Logger, tenantPool *pgxpool.Pool, auditStore *audit.Store) []contract.Route {
	tenantID := os.Getenv("DIRECTORY_TENANT_ID")
	if tenantID == "" {
		log.Warn("authz admin API disabled: DIRECTORY_TENANT_ID unset")
		return nil
	}
	region := envOr("DIRECTORY_REGION", "local")
	log.Warn("authz admin API enabled (RBAC-enforced by the gateway PEP)", "tenant_id", tenantID, "region", region)
	return authz.AdminRoutes(authz.AdminConfig{TenantID: tenantID, Region: region}, authz.AdminDeps{
		TenantPool: tenantPool,
		Audit:      auditStore,
		Log:        log,
		Principals: directory.NewPrincipalReader(tenantPool),
	})
}

// wireAuthzChecker builds and registers the default PG PDP (036b §3.9). NOT
// gated on DIRECTORY_TENANT_ID (that env scopes the dev-admin *routes*; the
// checker is tenant-from-ctx). Opens the decision cache (confres pattern),
// builds the PDP, registers it under DefaultChecker. Returns the cache so the
// caller owns its lifecycle (wireConfRes precedent).
//
// IMPORT ALIAS: this file imports gateway/contract as `contract` (authz.go
// above), so modules/authz/contract is aliased authzcontract.
func wireAuthzChecker(ctx context.Context, log *slog.Logger, tenantPool *pgxpool.Pool,
	auditStore *audit.Store) (cache.Cache, error) {
	timeout := envDuration("AUTHZ_CHECK_TIMEOUT", 100*time.Millisecond) // Q2
	ttl := envDuration("AUTHZ_CHECK_CACHE_TTL", 30*time.Second)         // Q4
	// Clamp: ttl <= 0 would make the memory provider store entries that NEVER
	// expire (memory.go: expiresAt stays 0) — silently breaking Q4's
	// directory-staleness bound. Deny-closed default back to 30s.
	if ttl <= 0 {
		ttl = 30 * time.Second
	}
	if timeout <= 0 {
		timeout = 100 * time.Millisecond
	}
	provider := envOr("AUTHZ_CHECK_CACHE_PROVIDER", "memory") // B9
	// B9 must register the selected provider itself: wireConfRes only
	// registers redis when TENANT_CONFIG_CACHE_PROVIDER=redis (confres.go),
	// so AUTHZ_CHECK_CACHE_PROVIDER=redis alone would otherwise boot-fatal at
	// cache.Open (036b grill-2 F5). ErrDuplicate = wireConfRes already did.
	if provider == rediscache.Name {
		if err := rediscache.Register(); err != nil && !errors.Is(err, cache.ErrDuplicate) {
			return nil, fmt.Errorf("authz check cache: register redis: %w", err)
		}
	}
	// Clamp: max <= 0 would silently disable the Q6=a bound (memory.go only
	// enforces max > 0) — same footgun class as the TTL clamp above (B12).
	maxEntries := envInt("AUTHZ_CHECK_CACHE_MAX", 10000)
	if maxEntries <= 0 {
		maxEntries = 10000
	}
	c, err := cache.Open(ctx, provider, cache.Config{
		URL:        envOr("AUTHZ_CHECK_CACHE_URL", ""), // redis only
		DefaultTTL: ttl,
		MaxEntries: maxEntries, // Q6=a: bound orphaned version-keys
		Log:        log,
	})
	if err != nil {
		return nil, fmt.Errorf("authz check cache: %w", err)
	}
	chk := authz.NewPGChecker(authz.CheckerConfig{Timeout: timeout, CacheTTL: ttl},
		authz.CheckerDeps{TenantPool: tenantPool, Audit: auditStore, Log: log,
			Members: directory.NewMembershipReader(tenantPool), Cache: c})
	if err := authzcontract.Register(authzcontract.DefaultChecker,
		func() (authzcontract.Checker, error) { return chk, nil }); err != nil {
		_ = c.Close()
		return nil, err
	}
	return c, nil
}
