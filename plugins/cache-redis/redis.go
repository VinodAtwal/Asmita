// Package redis is the plugins/<name> Redis cache provider for libs/cache. It
// owns the go-redis dependency so libs/* stays stdlib-only and the SDK is
// pulled only when cmd/asmita selects the "redis" provider (018 §5.2).
package redis

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/VinodAtwal/Asmita/libs/cache"
	goredis "github.com/redis/go-redis/v9"
)

// Name is the registry name this provider installs.
const Name = "redis"

type client struct {
	rdb *goredis.Client
}

// New builds a Redis-backed cache from cfg.URL. A startup Ping classifies a
// bad URL immediately (fail fast); runtime errors are returned to the caller,
// which degrades to the authoritative read (018 §5.3).
func New(ctx context.Context, cfg cache.Config) (cache.Cache, error) {
	opts, err := goredis.ParseURL(cfg.URL)
	if err != nil {
		return nil, fmt.Errorf("cache-redis: parse url: %w", err)
	}
	rdb := goredis.NewClient(opts)
	if err := rdb.Ping(ctx).Err(); err != nil {
		_ = rdb.Close()
		return nil, fmt.Errorf("cache-redis: ping: %w", err)
	}
	return &client{rdb: rdb}, nil
}

func (c *client) Get(ctx context.Context, key string) ([]byte, bool, error) {
	b, err := c.rdb.Get(ctx, key).Bytes()
	if errors.Is(err, goredis.Nil) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return b, true, nil
}

func (c *client) Set(ctx context.Context, key string, val []byte, ttl time.Duration) error {
	return c.rdb.Set(ctx, key, val, ttl).Err()
}

func (c *client) Delete(ctx context.Context, key string) error {
	return c.rdb.Del(ctx, key).Err()
}

func (c *client) Close() error { return c.rdb.Close() }

// Register installs the Redis provider under Name. It is explicit (no init()
// side effect) and idempotent-safe: re-registering returns cache.ErrDuplicate,
// which the caller may treat as "already registered".
func Register() error {
	return cache.Register(Name, New)
}
