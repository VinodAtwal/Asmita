package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/cmd/asmita/internal/migrate"
	"github.com/VinodAtwal/Asmita/cmd/asmita/internal/otelx"
	"github.com/VinodAtwal/Asmita/libs/spi"
	"github.com/VinodAtwal/Asmita/libs/tenancy"
	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
	"github.com/VinodAtwal/Asmita/modules/audit"
	"github.com/VinodAtwal/Asmita/modules/authn"
	authzcontract "github.com/VinodAtwal/Asmita/modules/authz/contract"
	"github.com/VinodAtwal/Asmita/modules/directory"
	"github.com/VinodAtwal/Asmita/modules/gateway"
	"github.com/VinodAtwal/Asmita/modules/gateway/contract"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "migrate" {
		if err := runMigrate(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "migrate:", err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "admin-prove" {
		if err := runAdminProve(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "admin-prove:", err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "provision-logins" {
		if err := runProvisionLogins(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "provision-logins:", err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "seed-oidc-conformance" {
		if err := directory.RegisterHashersFromEnv(); err != nil {
			fmt.Fprintln(os.Stderr, "seed-oidc-conformance:", err)
			os.Exit(1)
		}
		if err := runSeedOIDCConformance(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "seed-oidc-conformance:", err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "rotate-signing-key" {
		if err := runRotateSigningKey(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "rotate-signing-key:", err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "saml-sp-key" {
		if err := runSAMLSPKey(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "saml-sp-key:", err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "authz-grant" {
		if err := runAuthzGrant(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "authz-grant:", err)
			os.Exit(1)
		}
		return
	}

	addr := envOr("HTTP_ADDR", ":8080")
	log := newJSONLogger(os.Stdout)
	slog.SetDefault(log)

	if err := directory.RegisterHashersFromEnv(); err != nil {
		log.Error("register password hashers failed", "err", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	tp, err := otelx.Setup("asmita")
	if err != nil {
		log.Error("otel setup failed", "err", err)
		os.Exit(1)
	}
	if tp != nil {
		defer func() {
			if err := tp.Shutdown(context.Background()); err != nil {
				log.Error("otel shutdown failed", "err", err)
			}
		}()
	}

	checks := contract.NewRegistry()
	checks.Register(gateway.SelfCheck())
	var routes []contract.Route
	// pepCfg is nil until DIRECTORY_TENANT_ID configures the admin surface:
	// nil ⇒ fail-closed — every non-exempt route denies (pep_unavailable),
	// every exempt route still serves (036c §3.10).
	var pepCfg *gateway.PEPConfig
	if dsn := os.Getenv("DATABASE_URL"); dsn != "" {
		pool, err := pgxpool.New(ctx, dsn)
		if err != nil {
			log.Error("postgres pool init failed", "err", err)
			os.Exit(1)
		}
		defer pool.Close()
		checks.Register(postgresChecker{pool: pool})

		tenantPool, err := tenancy.NewTenantPool(ctx, envOr("TENANT_DATABASE_URL", dsn))
		if err != nil {
			log.Error("tenant pool init failed", "err", err)
			os.Exit(1)
		}
		defer tenantPool.Close()

		systemPool, err := tenancy.NewSystemPool(ctx, envOr("SYSTEM_DATABASE_URL", dsn))
		if err != nil {
			log.Error("system pool init failed", "err", err)
			os.Exit(1)
		}
		defer systemPool.Close()

		auditStore := wireAudit(ctx, log, checks, pool)
		wireDirectoryRelay(ctx, log, checks, systemPool)

		reg, err := newRegistry()
		if err != nil {
			log.Error("tenant-config registry wiring failed", "err", err)
			os.Exit(1)
		}
		var authnCfg *authn.Config
		if authn.Enabled() {
			c, err := authn.ConfigFromEnv()
			if err != nil {
				log.Error("authn config invalid", "err", err)
				os.Exit(1)
			}
			authnCfg = &c
			if err := authn.RegisterConfig(reg, authn.SessionDefaults{
				AccessTTL:  c.AccessTokenTTL,
				RefreshTTL: c.RefreshTokenTTL,
			}); err != nil {
				log.Error("tenant-config registry wiring failed", "err", err)
				os.Exit(1)
			}
		}
		res, cacheStore := wireConfRes(ctx, log, tenantPool, reg)
		defer func() { _ = cacheStore.Close() }()

		chkCache, err := wireAuthzChecker(ctx, log, tenantPool, auditStore)
		if err != nil {
			log.Error("authz checker wiring failed", "err", err)
			os.Exit(1)
		}
		defer func() { _ = chkCache.Close() }()
		onConfigChange := func(hookCtx context.Context, tenantID string) { res.Invalidate(hookCtx, tenantID) }

		routes = append(routes, wireDirectory(log, tenantPool, systemPool, auditStore, reg, onConfigChange)...)
		routes = append(routes, wireAuthz(log, tenantPool, auditStore)...)

		authnRoutes, principalResolver, err := wireAuthn(ctx, log, checks, tenantPool, systemPool, envOr("TENANT_DATABASE_URL", dsn), auditStore, res.Resolve, cacheStore, authnCfg)
		if err != nil {
			log.Error("authn wiring failed", "err", err)
			os.Exit(1)
		}
		routes = append(routes, authnRoutes...)
		if authnCfg != nil {
			authn.StartSessionMaintenance(ctx, systemPool, auditStore, authnCfg.SessionPurgeInterval, log)
		}

		// The gateway PEP (036c §3.10) — after wireAuthzChecker (registers
		// DefaultChecker, :156) and wireAuthn (provides the resolver), before
		// NewRouter consumes the snapshot outside this block. No bypass knob
		// exists: DIRECTORY_TENANT_ID gates the admin routes themselves.
		if tenantID := os.Getenv("DIRECTORY_TENANT_ID"); tenantID != "" {
			pepCfg = &gateway.PEPConfig{
				Resolver: principalResolver, // nil when authn disabled ⇒ gated routes 401
				Auditor:  auditStore,        // 036e §3.8 — decision rows; same *audit.Store as every consumer
				Tenant:   tenancy.Tenant{ID: tenantID, Region: envOr("DIRECTORY_REGION", "local")},
				Timeout:  envDuration("AUTHZ_PEP_TIMEOUT", 200*time.Millisecond),
				Log:      log,
			}
			if chk, cerr := authzcontract.Default(); cerr != nil {
				log.Error("pep: no checker registered; non-exempt routes deny (pdp_failure)", "err", cerr)
			} else {
				pepCfg.Checker = chk
			}
			if principalResolver == nil {
				log.Error("pep: authn disabled; non-exempt routes deny (401)")
			}
		}
	}

	// Static assets are tenant-independent (032b §5.7 / D4) — mounted whether
	// or not a DATABASE_URL configured the rest of the gateway.
	routes = append(routes, uiRoutes()...)

	srv := &http.Server{
		Addr:              addr,
		Handler:           gateway.NewRouter(log, checks, pepCfg, routes...),
		ReadHeaderTimeout: 5 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Info("gateway listening", "addr", addr)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
		log.Info("shutting down")
		shutCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutCtx); err != nil {
			log.Error("shutdown failed", "err", err)
			os.Exit(1)
		}
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			log.Error("server failed", "err", err)
			os.Exit(1)
		}
	}
}

type postgresChecker struct {
	pool *pgxpool.Pool
}

func (postgresChecker) Name() string        { return "postgres" }
func (postgresChecker) Kind() contract.Kind { return contract.KindDependency }
func (postgresChecker) Critical() bool      { return true }
func (c postgresChecker) Check(ctx context.Context) contract.Result {
	if err := c.pool.Ping(ctx); err != nil {
		return contract.Result{Status: contract.StatusFail, Detail: err.Error()}
	}
	return contract.Result{Status: contract.StatusPass, Detail: "connected"}
}

// wireAudit wires the audit module: store, spi inbox publisher (default), relay
// goroutine, and outbox-lag checker (D006). The M0 demo probe route is removed
// at M1.5 (issue #106). Returns the audit store so the directory write path can
// use it as the in-tx audit recorder (D008 §3).
func wireAudit(ctx context.Context, log *slog.Logger, checks *contract.Registry, pool *pgxpool.Pool) *audit.Store {
	store := audit.NewStore(pool)
	checks.Register(audit.NewOutboxLagChecker(store))

	if err := spi.Register(spi.DefaultPublisher, audit.NewInboxPublisher(store)); err != nil {
		log.Error("spi register inbox publisher", "err", err)
	}

	poll := time.Duration(envInt("AUDIT_RELAY_POLL_MS", 500)) * time.Millisecond
	batch := envInt("AUDIT_RELAY_BATCH", 100)
	pub, err := spi.Default()
	if err != nil {
		log.Error("no default publisher", "err", err)
		pub = nil
	}
	go func() {
		if pub == nil {
			return
		}
		log.Info("audit relay started", "poll", poll.String(), "batch", batch)
		audit.NewRelay(store, pub, poll, batch, log).Run(ctx)
	}()
	return store
}

// wireDirectoryRelay starts the directory outbox relay (an instance job on the
// system_batch pool, independent of DIRECTORY_TENANT_ID) and registers its lag
// checker (013 §3.6). It reuses wireAudit's default publisher; a missing
// publisher skips the relay rather than starting it nil.
func wireDirectoryRelay(ctx context.Context, log *slog.Logger, checks *contract.Registry, systemPool *pgxpool.Pool) {
	checks.Register(directory.NewOutboxLagChecker(systemPool))

	poll := time.Duration(envInt("DIRECTORY_RELAY_POLL_MS", envInt("AUDIT_RELAY_POLL_MS", 500))) * time.Millisecond
	batch := envInt("DIRECTORY_RELAY_BATCH", envInt("AUDIT_RELAY_BATCH", 100))
	pub, err := spi.Default()
	if err != nil {
		log.Error("no default publisher for directory relay", "err", err)
		return
	}
	go func() {
		log.Info("directory relay started", "poll", poll.String(), "batch", batch)
		directory.NewOutboxRelay(systemPool, pub, poll, batch, log).Run(ctx)
	}()
}

// wireDirectory mounts the directory admin CRUD routes when DIRECTORY_TENANT_ID
// is set (deny-closed otherwise; 012 §3.2). onConfigChange is the post-commit
// hook the tenant-config write path fires to invalidate the cached Effective
// (018 §5.6).
func wireDirectory(log *slog.Logger, tenantPool, systemPool *pgxpool.Pool, auditStore *audit.Store, reg *tenantconfig.Registry, onConfigChange func(ctx context.Context, tenantID string)) []contract.Route {
	tenantID := os.Getenv("DIRECTORY_TENANT_ID")
	if tenantID == "" {
		log.Warn("directory admin API disabled: DIRECTORY_TENANT_ID unset")
		return nil
	}
	region := envOr("DIRECTORY_REGION", "local")
	log.Warn("directory admin API enabled (PEP-gated since M3.3; env tenant stand-in until the M5.1 console)", "tenant_id", tenantID, "region", region)
	return directory.AdminRoutes(directory.AdminConfig{TenantID: tenantID, Region: region, Registry: reg, OnConfigChange: onConfigChange}, tenantPool, systemPool, auditStore, auditStore, log)
}

func envOr(k, dflt string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return dflt
}

func envInt(k string, dflt int) int {
	v := os.Getenv(k)
	if v == "" {
		return dflt
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return dflt
	}
	return n
}

// envDuration parses a Go duration string (e.g. "60s", "5m"). An empty or
// unparseable value falls back to dflt, mirroring envInt (018 §5.4).
func envDuration(k string, dflt time.Duration) time.Duration {
	v := os.Getenv(k)
	if v == "" {
		return dflt
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return dflt
	}
	return d
}

// runAdminProve implements "asmita admin-prove <user_id>": the M1.5 end-to-end
// proof. It verifies the lineage shows exactly one directory.users row and one
// audit_log row (action=user.create, subject=<user_id>) for the created user,
// and reports the idempotency rows for the create surface (a replayed request
// adds none).
func runAdminProve(args []string) error {
	if len(args) != 1 {
		return errors.New("usage: asmita admin-prove <user_id>")
	}
	userID := args[0]
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return errors.New("DATABASE_URL is required")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return err
	}
	defer pool.Close()

	var users int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM directory.users WHERE id = $1`, userID).Scan(&users); err != nil {
		return fmt.Errorf("count users: %w", err)
	}
	fmt.Printf("users=%d ", users)
	if users != 1 {
		return fmt.Errorf("directory.users row missing (want 1, got %d)", users)
	}

	var audits int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit.audit_log
		WHERE action = 'user.create' AND subject = $1`, userID).Scan(&audits); err != nil {
		return fmt.Errorf("count audit rows: %w", err)
	}
	fmt.Printf("audit_user_create=%d ", audits)
	if audits != 1 {
		return fmt.Errorf("audit.audit_log user.create row missing (want 1, got %d)", audits)
	}

	var idem int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM directory.idempotency_keys
		WHERE surface = 'POST /admin/v1/users'`).Scan(&idem); err != nil {
		return fmt.Errorf("count idempotency rows: %w", err)
	}
	fmt.Printf("idempotency_rows=%d\nOK\n", idem)
	if idem < 1 {
		return fmt.Errorf("no idempotency row for the create surface (want >= 1)")
	}
	return nil
}

// runMigrate implements "asmita migrate <schema> <up|down>" against the
// default DSN. It is a deploy-time tool; the app never migrates on bootstrap.
func runMigrate(args []string) error {
	fs := flag.NewFlagSet("migrate", flag.ExitOnError)
	schema := fs.String("schema", "", "target schema (module name)")
	dir := fs.String("dir", ".", "directory containing migration SQL")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *schema == "" {
		return errors.New("-schema is required")
	}
	rest := fs.Args()
	if len(rest) != 1 || (rest[0] != "up" && rest[0] != "down") {
		return errors.New("usage: asmita migrate -schema <name> -dir <path> <up|down>")
	}

	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return errors.New("DATABASE_URL is required")
	}

	s := migrate.Schema{Name: *schema, FS: os.DirFS(*dir), Dir: "."}
	ctx := context.Background()
	if rest[0] == "up" {
		return migrate.Up(ctx, dsn, s)
	}
	return migrate.Down(ctx, dsn, s)
}
