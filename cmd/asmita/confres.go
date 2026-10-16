package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VinodAtwal/Asmita/cmd/asmita/internal/confres"
	"github.com/VinodAtwal/Asmita/libs/cache"
	"github.com/VinodAtwal/Asmita/libs/tenantconfig"
	"github.com/VinodAtwal/Asmita/libs/tenantconfig/profiles"
	"github.com/VinodAtwal/Asmita/modules/directory"
	rediscache "github.com/VinodAtwal/Asmita/plugins/cache-redis"
)

// wireConfRes wires the D4-A tenant-config resolver (018 §5): it opens the
// configured cache provider (memory by default; redis when selected, which
// requires an explicit registration), builds the resolver, and returns both so
// the caller owns the cache's lifecycle. A bad provider selection or URL is
// fatal at boot (the operator opted in; a misconfig should surface immediately).
func wireConfRes(ctx context.Context, log *slog.Logger, tenantPool *pgxpool.Pool, reg *tenantconfig.Registry) (*confres.Resolver, cache.Cache) {
	const defaultTTL = 60 * time.Second

	provider := envOr("TENANT_CONFIG_CACHE_PROVIDER", cache.DefaultName)
	ttl := envDuration("TENANT_CONFIG_CACHE_TTL", defaultTTL)
	if ttl < time.Second {
		// A non-positive/short TTL disables the cross-process staleness bound
		// (018 §8 Q6); fall back to the default rather than cache forever.
		log.Warn("TENANT_CONFIG_CACHE_TTL below floor; using default", "ttl", ttl.String(), "floor", defaultTTL.String())
		ttl = defaultTTL
	}

	if provider == rediscache.Name {
		if err := rediscache.Register(); err != nil && !errors.Is(err, cache.ErrDuplicate) {
			log.Error("register redis cache provider failed", "err", err)
			os.Exit(1)
		}
	}
	c, err := cache.Open(ctx, provider, cache.Config{
		URL:        envOr("TENANT_CONFIG_CACHE_URL", ""),
		DefaultTTL: ttl,
		Log:        log,
	})
	if err != nil {
		log.Error("cache provider open failed", "provider", provider, "err", err)
		os.Exit(1)
	}
	log.Info("tenant-config cache wired", "provider", provider, "ttl", ttl.String())
	return confres.New(directory.NewConfigReader(tenantPool), reg, profiles.Lookup, c, ttl, 5*time.Second, log), c
}
