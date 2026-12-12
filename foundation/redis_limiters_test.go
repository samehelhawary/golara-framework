package foundation

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/cache"
	"github.com/samehelhawary/golara-framework/cache/ratelimit"
	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
	"github.com/samehelhawary/golara-framework/session/cachesession"
)

// sharedStore is a cache store that is not the in-process array store.
type sharedStore struct{ *cache.Memory }

// The rate limiter counts in the cache store named by cache.limiter (the
// default store without it), as the source's RateLimiter binding; the
// array store counts in the in-process MemoryStore.
func TestRateLimiterStore(t *testing.T) {
	app := mustCreate(t, Configure(UseBasePath(t.TempDir())))
	lazy, ok := app.RateLimiter().Store().(*ratelimit.LazyStore)
	if !ok {
		t.Fatalf("limiter store = %T", app.RateLimiter().Store())
	}
	if s, err := lazy.Store(); err != nil {
		t.Fatal(err)
	} else if _, ok := s.(*ratelimit.MemoryStore); !ok {
		t.Errorf("array store limiter = %T", s)
	}

	shared := sharedStore{cache.NewMemory()}
	app2 := mustCreate(t, Configure(UseBasePath(t.TempDir())).
		WithConfig(func(r *config.Repository) error { return r.Set("cache.limiter", "shared") }))
	app2.Cache().Set("shared", shared)
	ctx := context.Background()
	if _, err := app2.RateLimiter().Hit(ctx, "jôhn", time.Minute); err != nil {
		t.Fatal(err)
	}
	if v, ok, _ := shared.Get(ctx, "john"); !ok || string(v) != "1" {
		t.Errorf("counter in the cache store = %q %v", v, ok)
	}
	if _, ok, _ := shared.Get(ctx, "john:timer"); !ok {
		t.Error("timer missing from the cache store")
	}

	app3 := mustCreate(t, Configure(UseBasePath(t.TempDir())).
		WithConfig(func(r *config.Repository) error { return r.Set("cache.limiter", "nope") }))
	if _, err := app3.RateLimiter().Hit(ctx, "k", time.Minute); err == nil {
		t.Error("undefined limiter store accepted")
	}
}

// The cache-based session drivers resolve their cache stores; redis
// sessions use session.connection and session.prefix.
func TestSessionDrivers(t *testing.T) {
	app := mustCreate(t, Configure(UseBasePath(t.TempDir())).WithConfig(func(r *config.Repository) error {
		if err := r.Set("session.connection", "cache"); err != nil {
			return err
		}
		return r.Set("session.prefix", "sess:")
	}))
	t.Cleanup(func() { _ = app.Shutdown(context.Background()) })
	h, err := app.Sessions().Handler("redis")
	if err != nil {
		t.Fatal(err)
	}
	ch, ok := h.(*cachesession.Handler)
	if !ok {
		t.Fatalf("redis handler = %T", h)
	}
	rs, ok := ch.Store().(*cache.Redis)
	if !ok || rs.Connection().Name() != "cache" {
		t.Errorf("redis session store = %T", ch.Store())
	}
	if _, err := app.Sessions().Handler("memcached"); err == nil {
		t.Error("memcached without a memcached store")
	}

	arr := mustCreate(t, Configure(UseBasePath(t.TempDir())).
		WithConfig(func(r *config.Repository) error { return r.Set("session.store", "array") }))
	h, err = arr.Sessions().Handler("dynamodb")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := h.(*cachesession.Handler).Store().(*cache.Memory); !ok {
		t.Errorf("session.store array = %T", h.(*cachesession.Handler).Store())
	}
	// A redis driver over a store that is not redis keeps the store.
	h, err = arr.Sessions().Handler("redis")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := h.(*cachesession.Handler).Store().(*cache.Memory); !ok {
		t.Errorf("redis driver on the array store = %T", h.(*cachesession.Handler).Store())
	}

	bad := mustCreate(t, Configure(UseBasePath(t.TempDir())).
		WithConfig(func(r *config.Repository) error { return r.Set("session.connection", "missing") }))
	if _, err := bad.Sessions().Handler("redis"); err == nil {
		t.Error("missing redis connection accepted")
	}
	if _, err := (&App{}).sessionStore(app.Sessions().Config(), "redis", "redis"); err == nil {
		t.Error("session store without a cache")
	}
	(&App{}).registerSessionDrivers() // no session manager: nothing to do
}

// Integration (GOLARA_REDIS_URL): ThrottleWithRedis counts with the
// DurationLimiter on the default connection; redis sessions round-trip.
func TestRedisLimitersIntegration(t *testing.T) {
	url := os.Getenv("GOLARA_REDIS_URL")
	if url == "" {
		t.Skip("set GOLARA_REDIS_URL to run against redis")
	}
	prefix := fmt.Sprintf("golara-foundation-%d:", time.Now().UnixNano())
	env := map[string]string{"REDIS_URL": url, "REDIS_PREFIX": prefix}
	app := mustCreate(t, Configure(UseBasePath(t.TempDir())).WithEnvLookup(lookupOf(env)).
		WithRouting(func(r *routing.Router) {
			r.Get("/", func(c *http.Ctx) error { return c.String(200, "ok") }).Middleware("throttle:1,1")
		}).
		WithMiddleware(func(m *Middleware) { m.ThrottleWithRedis() }))
	ctx := context.Background()
	conn, err := app.Redis().Connection()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if keys, _ := conn.Keys(ctx, prefix+"*").Result(); len(keys) > 0 {
			_ = conn.Del(ctx, keys...).Err()
		}
		_ = app.Shutdown(ctx)
	})
	if w := do(app, "GET", "http://localhost/"); w.Code != 200 || w.Header().Get("X-Ratelimit-Remaining") != "0" {
		t.Fatalf("first = %d %v", w.Code, w.Header())
	}
	if w := do(app, "GET", "http://localhost/"); w.Code != 429 {
		t.Errorf("second = %d", w.Code)
	}
	keys, _ := conn.Keys(ctx, prefix+"*").Result()
	if len(keys) != 1 || conn.Type(ctx, keys[0]).Val() != "hash" {
		t.Errorf("redis keys = %v", keys)
	}
	if c, err := app.Redis().Connection("default"); err != nil || c != conn {
		t.Errorf("default connection: %v", err)
	}
	r, err := app.redisThrottle(ctx)
	if err != nil || r != conn {
		t.Errorf("throttle connection = %v", err)
	}
}
