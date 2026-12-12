package foundation

import (
	"context"
	stderrors "errors"
	"os"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/foundation/maintenance"
)

func envOf(env map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) { v, ok := env[k]; return v, ok }
}

// Source: MaintenanceModeManager::createCacheDriver; the down and up
// commands go through the cache store named by app.maintenance.store.
func TestMaintenanceCacheDriver(t *testing.T) {
	ctx := context.Background()
	a := mustCreate(t, Configure(UseBasePath(t.TempDir())).inConsole().
		WithEnvLookup(envOf(map[string]string{"APP_MAINTENANCE_DRIVER": "cache", "APP_MAINTENANCE_STORE": "array"})))
	if _, ok := a.MaintenanceMode().(*maintenance.Cache); !ok {
		t.Fatalf("driver = %T", a.MaintenanceMode())
	}
	if out, code := call(t, a, "down --retry=60"); code != 0 {
		t.Fatalf("down: %d %s", code, out)
	}
	store, err := a.Cache().Store("array")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := store.Get(ctx, maintenance.CacheKey); !ok {
		t.Fatal("payload not under illuminate:foundation:down in the array store")
	}
	if !a.IsDownForMaintenance() {
		t.Fatal("not down")
	}
	if out, code := call(t, a, "up"); code != 0 {
		t.Fatalf("up: %d %s", code, out)
	}
	if a.IsDownForMaintenance() {
		t.Fatal("still down")
	}

	// An empty app.maintenance.store means the default cache store; an
	// unknown store is an error.
	b := mustCreate(t, Configure(UseBasePath(t.TempDir())).inConsole().WithEnvLookup(noEnv).
		WithConfig(func(r *config.Repository) error {
			return r.SetMany(map[string]any{"app.maintenance.driver": "cache", "app.maintenance.store": ""})
		}))
	if err := b.MaintenanceMode().Activate(ctx, maintenance.Payload{}); err != nil {
		t.Fatal(err)
	}
	def, _ := b.Cache().Store()
	if _, ok, _ := def.Get(ctx, maintenance.CacheKey); !ok {
		t.Fatal("payload not in the default store")
	}
	c := mustCreate(t, Configure(UseBasePath(t.TempDir())).inConsole().
		WithEnvLookup(envOf(map[string]string{"APP_MAINTENANCE_DRIVER": "cache", "APP_MAINTENANCE_STORE": "nope"})))
	if _, err := c.MaintenanceMode().Active(ctx); err == nil {
		t.Fatal("unknown store: want an error")
	}
}

func TestCacheServicesBeforeRegistration(t *testing.T) {
	a := &App{}
	m := maintenance.NewManager(t.TempDir(), func() string { return "cache" })
	a.extendMaintenance(m)
	mode, err := m.Driver()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mode.Active(context.Background()); !stderrors.Is(err, errNoCache) {
		t.Fatalf("err = %v", err)
	}
	if _, _, err := a.resolveCacheMutexStore(context.Background(), ""); !stderrors.Is(err, errNoCache) {
		t.Fatalf("err = %v", err)
	}
	a.registerCacheLeftovers() // no handler: nothing to do
	a.handler = errors.NewHandler(nil)
	a.registerCacheLeftovers()
	errors.ThrottleUsing(a.handler, func(context.Context, error) errors.Throttle { return errors.PerDay(1) })
	a.handler.Report(context.Background(), stderrors.New("x")) // no limiter: reported, no panic
	if (&isolationMutex{app: a}).shared() {
		t.Fatal("shared without a cache")
	}
}

// The isolation mutex uses the cache when the default store is shared, and
// the file mutex for the array and null stores.
func TestIsolationMutexSelection(t *testing.T) {
	ctx := context.Background()
	a := consoleApp(t)
	m := newIsolationMutex(a)
	if m.shared() {
		t.Fatal("the array store is not shared between processes")
	}
	release, ok, err := m.Acquire(ctx, "framework/command-x", time.Minute)
	if err != nil || !ok {
		t.Fatalf("file Acquire = %v %v", ok, err)
	}
	if !m.file.Held("framework/command-x") {
		t.Fatal("file lock not taken")
	}
	release()

	// The cache mutex locks in the named store (array here).
	cm := m.cache
	cm.UseStore("array")
	release, ok, err = cm.Acquire(ctx, "framework/command-x", time.Minute)
	if err != nil || !ok {
		t.Fatalf("cache Acquire = %v %v", ok, err)
	}
	if held, _ := cm.Exists(ctx, "framework/command-x"); !held {
		t.Fatal("cache lock not taken")
	}
	release()
	if _, _, err := cm.UseStore("nope").Acquire(ctx, "framework/command-x", time.Minute); err == nil {
		t.Fatal("unknown store: want an error")
	}

	b := consoleApp(t, func(b *Builder) {
		b.WithConfig(func(r *config.Repository) error {
			return r.Set("cache.default", "redis")
		})
	})
	if !newIsolationMutex(b).shared() {
		t.Fatal("a redis default store is shared")
	}
}

// --isolated across two applications sharing Redis.
func TestIsolationMutexRedis(t *testing.T) {
	url := os.Getenv("GOLARA_REDIS_URL")
	if url == "" {
		t.Skip("set GOLARA_REDIS_URL to run against redis")
	}
	ctx := context.Background()
	mk := func() *App {
		return consoleApp(t, func(b *Builder) {
			b.WithConfig(func(r *config.Repository) error {
				return r.SetMany(map[string]any{
					"cache.default":          "redis",
					"database.redis.default": map[string]any{"url": url},
					"database.redis.cache":   map[string]any{"url": url},
				})
			})
		})
	}
	a, b := mk(), mk()
	ma, mb := newIsolationMutex(a), newIsolationMutex(b)
	name := "framework/command-isolation-test-" + time.Now().Format("150405.000000000")
	release, ok, err := ma.Acquire(ctx, name, time.Minute)
	if err != nil || !ok {
		t.Fatalf("Acquire = %v %v", ok, err)
	}
	if _, ok, err := mb.Acquire(ctx, name, time.Minute); err != nil || ok {
		t.Fatalf("second server Acquire = %v %v; want held", ok, err)
	}
	release()
	release, ok, err = mb.Acquire(ctx, name, time.Minute)
	if err != nil || !ok {
		t.Fatalf("Acquire after release = %v %v", ok, err)
	}
	release()
}

// errors.ThrottleUsing rate limits count in the application's rate limiter.
func TestExceptionThrottleUsesRateLimiter(t *testing.T) {
	ctx := context.Background()
	a := mustCreate(t, Configure(UseBasePath(t.TempDir())).WithEnvLookup(noEnv).
		WithExceptions(func(h *errors.Handler) {
			h.HashThrottleKeys(false)
			errors.ThrottleUsing(h, func(context.Context, error) errors.Throttle { return errors.PerMinute(1).By("errs") })
		}))
	a.Report(ctx, stderrors.New("one"))
	a.Report(ctx, stderrors.New("two"))
	if n, err := a.RateLimiter().Attempts(ctx, "errs"); err != nil || n != 1 {
		t.Fatalf("attempts = %d %v, want 1", n, err)
	}
}
