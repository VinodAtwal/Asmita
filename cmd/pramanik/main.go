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

	"github.com/VinodAtwal/Pramanik/cmd/pramanik/internal/migrate"
	"github.com/VinodAtwal/Pramanik/cmd/pramanik/internal/otelx"
	"github.com/VinodAtwal/Pramanik/libs/spi"
	"github.com/VinodAtwal/Pramanik/modules/audit"
	"github.com/VinodAtwal/Pramanik/modules/gateway"
	"github.com/VinodAtwal/Pramanik/modules/gateway/contract"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "migrate" {
		if err := runMigrate(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "migrate:", err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "demo-prove" {
		if err := runDemoProve(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "demo-prove:", err)
			os.Exit(1)
		}
		return
	}

	addr := os.Getenv("HTTP_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(log)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	tp, err := otelx.Setup("pramanik")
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
	if dsn := os.Getenv("DATABASE_URL"); dsn != "" {
		pool, err := pgxpool.New(ctx, dsn)
		if err != nil {
			log.Error("postgres pool init failed", "err", err)
			os.Exit(1)
		}
		defer pool.Close()
		checks.Register(postgresChecker{pool: pool})
		routes = wireAudit(ctx, log, checks, pool)
	}

	srv := &http.Server{
		Addr:              addr,
		Handler:           gateway.NewRouter(log, checks, routes...),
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

// wireAudit wires the audit module: store, spi inbox publisher (default),
// relay goroutine, outbox-lag checker, and the M0 demo probe route (D006).
// Returns the demo route for gateway mounting. Removed at M1 with the demo.
func wireAudit(ctx context.Context, log *slog.Logger, checks *contract.Registry, pool *pgxpool.Pool) []contract.Route {
	env := func(k, dflt string) string {
		if v := os.Getenv(k); v != "" {
			return v
		}
		return dflt
	}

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

	cfg := audit.DemoConfig{TenantID: env("AUDIT_TENANT_ID", "system"), Region: env("AUDIT_REGION", "local")}
	return []contract.Route{{
		Method:  http.MethodPost,
		Path:    "/v1/demo/probe",
		Handler: audit.NewDemoProbeHandler(store, cfg, log),
	}}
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

// runDemoProve implements "pramanik demo-prove <event_id>": the M0.7 end-to-end
// proof. Verifies the lineage shows one row in demo_probes, audit_log, outbox
// and inbox for the probe's event_id, and that the outbox was drained.
func runDemoProve(args []string) error {
	if len(args) != 1 {
		return errors.New("usage: pramanik demo-prove <event_id>")
	}
	eventID := args[0]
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

	counts := []struct {
		label string
		cond  string
	}{
		{"demo_probes", "id=$1"},
		{"audit_log", "id=$1"},
		{"outbox", "event_id=$1"},
		{"inbox", "event_id=$1"},
	}
	for _, c := range counts {
		var n int
		q := fmt.Sprintf("SELECT count(*) FROM audit.%s WHERE %s", c.label, c.cond)
		if err := pool.QueryRow(ctx, q, eventID).Scan(&n); err != nil {
			return fmt.Errorf("count %s: %w", c.label, err)
		}
		fmt.Printf("%s=%d ", c.label, n)
		if n != 1 {
			return fmt.Errorf("%s missing (want 1, got %d)", c.label, n)
		}
	}

	var pending int
	if err := pool.QueryRow(ctx,
		"SELECT count(*) FROM audit.outbox WHERE published_at IS NULL").Scan(&pending); err != nil {
		return err
	}
	fmt.Printf("outbox_pending=%d", pending)
	if pending != 0 {
		return fmt.Errorf("outbox has %d unpublished rows", pending)
	}

	var tr string
	if err := pool.QueryRow(ctx,
		"SELECT corr_id || '/' || op_id FROM audit.audit_log WHERE id=$1", eventID).Scan(&tr); err != nil {
		return err
	}
	fmt.Printf(" trace=%s\nOK\n", tr)
	return nil
}

// runMigrate implements "pramanik migrate <schema> <up|down>" against the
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
		return errors.New("usage: pramanik migrate -schema <name> -dir <path> <up|down>")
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
