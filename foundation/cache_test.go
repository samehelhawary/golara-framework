package foundation

import (
	"context"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/cache"
	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/redis"
)

func TestCacheAndRedisWiring(t *testing.T) {
	env := map[string]string{"APP_NAME": "Shop App", "REDIS_PREFIX": "shop:", "REDIS_CACHE_DB": "3"}
	app := mustCreate(t, Configure(UseBasePath(t.TempDir())).
		WithEnvLookup(func(k string) (string, bool) { v, ok := env[k]; return v, ok }))
	ctx := context.Background()
	t.Cleanup(func() { _ = app.Shutdown(ctx) })

	// The source's defaults: prefixes from the app name, two connections.
	if p := app.Cache().Prefix(); p != "shop-app-cache-" {
		t.Errorf("cache prefix = %q", p)
	}
	rc := app.Redis().Config()
	if rc.Connections["cache"].Database != 3 || rc.Connections["default"].Prefix != "shop:" || rc.Connections["default"].MaxRetries != 3 {
		t.Errorf("redis config = %+v", rc.Connections)
	}
	if len(app.Redis().Connections()) != 0 {
		t.Error("redis connected at boot")
	}
	// The default store is array: locks work without any service.
	l, err := app.Cache().Lock("job", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := l.Get(ctx); !ok || err != nil {
		t.Errorf("lock = %v %v", ok, err)
	}
	if s, err := app.Cache().Store("database"); err != nil {
		t.Errorf("database store: %v", err)
	} else if _, ok := s.(*cache.Database); !ok {
		t.Errorf("database store = %T", s)
	}
	if m, err := container.Make[*cache.Manager](app.Container()); err != nil || m != app.Cache() {
		t.Errorf("container cache = %v %v", m, err)
	}
	if m, err := container.Make[*redis.Manager](app.Container()); err != nil || m != app.Redis() {
		t.Errorf("container redis = %v %v", m, err)
	}
	// Opening a connection, then shutting down, closes it.
	if _, err := app.Redis().Connection("cache"); err != nil {
		t.Fatal(err)
	}
	if err := app.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	if len(app.Redis().Connections()) != 0 {
		t.Error("redis connections open after shutdown")
	}
}

func TestCacheWiringErrors(t *testing.T) {
	_, err := Configure(UseBasePath(t.TempDir())).WithEnvLookup(noEnv).
		WithConfig(func(r *config.Repository) error { return r.Set("database.redis.default", 5) }).Create()
	if err == nil {
		t.Error("a malformed redis connection was accepted")
	}
}
