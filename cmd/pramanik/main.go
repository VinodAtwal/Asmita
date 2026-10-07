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
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Pramanik/cmd/pramanik/internal/migrate"
	"github.com/VinodAtwal/Pramanik/cmd/pramanik/internal/otelx"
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
	if dsn := os.Getenv("DATABASE_URL"); dsn != "" {
		pool, err := pgxpool.New(ctx, dsn)
		if err != nil {
			log.Error("postgres pool init failed", "err", err)
			os.Exit(1)
		}
		defer pool.Close()
		checks.Register(postgresChecker{pool: pool})
	}

	srv := &http.Server{
		Addr:              addr,
		Handler:           gateway.NewRouter(log, checks),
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
