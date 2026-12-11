package foundation

import (
	"fmt"
	"path/filepath"

	"github.com/samehelhawary/golara-framework/cache"
	"github.com/samehelhawary/golara-framework/config/env"
	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/redis"
	"github.com/samehelhawary/golara-framework/support/str"
)

// Redis returns the application's Redis connection manager. Connections
// open on first use.
func (a *App) Redis() *redis.Manager { return a.redis }

// Cache returns the application's cache manager: its stores provide the
// locks and keys the queue and the scheduler use.
func (a *App) Cache() *cache.Manager { return a.cache }

// defaultRedisConfig is the redis part of the source framework's
// config/database.php.
func defaultRedisConfig(e *env.Env) map[string]any {
	conn := func(dbKey, db string) map[string]any {
		return map[string]any{
			"url":               e.String("REDIS_URL", ""),
			"host":              e.String("REDIS_HOST", "127.0.0.1"),
			"username":          e.String("REDIS_USERNAME", ""),
			"password":          e.String("REDIS_PASSWORD", ""),
			"port":              e.String("REDIS_PORT", "6379"),
			"database":          e.String(dbKey, db),
			"max_retries":       e.String("REDIS_MAX_RETRIES", "3"),
			"backoff_algorithm": e.String("REDIS_BACKOFF_ALGORITHM", "decorrelated_jitter"),
			"backoff_base":      e.String("REDIS_BACKOFF_BASE", "100"),
			"backoff_cap":       e.String("REDIS_BACKOFF_CAP", "1000"),
		}
	}
	return map[string]any{
		"client": e.String("REDIS_CLIENT", "go-redis"),
		"options": map[string]any{
			"cluster": e.String("REDIS_CLUSTER", "redis"),
			"prefix":  e.String("REDIS_PREFIX", str.Slug(e.String("APP_NAME", "Golara"))+"-database-"),
		},
		"default": conn("REDIS_DB", "0"),
		"cache":   conn("REDIS_CACHE_DB", "1"),
	}
}

// defaultCacheConfig is the source framework's config/cache.php. The
// default store is "array" rather than the source's "database" until the
// application skeleton ships the cache tables (CACHE_STORE=database works
// once they exist).
func defaultCacheConfig(e *env.Env, storage string) map[string]any {
	data := filepath.Join(storage, "framework", "cache", "data")
	return map[string]any{
		"default": e.String("CACHE_STORE", "array"),
		"stores": map[string]any{
			"array": map[string]any{"driver": "array"},
			"database": map[string]any{
				"driver":          "database",
				"connection":      e.String("DB_CACHE_CONNECTION", ""),
				"table":           e.String("DB_CACHE_TABLE", "cache"),
				"lock_connection": e.String("DB_CACHE_LOCK_CONNECTION", ""),
				"lock_table":      e.String("DB_CACHE_LOCK_TABLE", ""),
			},
			"redis": map[string]any{
				"driver":          "redis",
				"connection":      e.String("REDIS_CACHE_CONNECTION", "cache"),
				"lock_connection": e.String("REDIS_CACHE_LOCK_CONNECTION", "default"),
			},
			"file": map[string]any{
				"driver":    "file",
				"path":      data,
				"lock_path": data,
			},
			"failover": map[string]any{
				"driver": "failover",
				"stores": []any{"database", "array"},
			},
			"null": map[string]any{"driver": "null"},
		},
		"prefix": e.String("CACHE_PREFIX", str.Slug(e.String("APP_NAME", "Golara"))+"-cache-"),
	}
}

// registerCache builds the Redis and cache managers from the
// configuration; nothing connects until a store or connection is used.
func (a *App) registerCache() error {
	rcfg, err := redis.ConfigFromRepository(a.config)
	if err != nil {
		return fmt.Errorf("foundation: redis: %w", err)
	}
	a.redis = redis.NewManager(rcfg)
	container.Instance(a.container, a.redis)
	a.cache = cache.NewManager(cache.ConfigFromRepository(a.config), a.db, a.redis)
	a.cache.SetEvents(a.events)
	container.Instance(a.container, a.cache)
	// Cache::memo(): one set of memoized repositories per request or job.
	container.Scoped(a.container, func(container.Resolver) (*cache.Memos, error) { return cache.NewMemos(), nil })
	return nil
}
