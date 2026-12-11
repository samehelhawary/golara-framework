package cachesession

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/cache"
	"github.com/samehelhawary/golara-framework/redis"
	"github.com/samehelhawary/golara-framework/session"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// Source: CacheBasedSessionHandlerTest::test_validate_id_checks_cache,
// test_read_returns_data_from_cache, test_read_returns_empty_string_if_no_data,
// test_write_stores_data_in_cache, test_destroy_removes_data_from_cache,
// test_gc_returns_zero, test_get_cache_returns_cache_instance. open, close
// and create_sid are PHP session-handler plumbing (➖).
func TestHandler(t *testing.T) {
	store := cache.NewMemory()
	h := New(store, 10)
	clock := chrono.NewFake(time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC))
	ctx := chrono.WithClock(context.Background(), clock)

	if ok, err := h.Exists(ctx, "session_id"); ok || err != nil {
		t.Fatalf("exists before write = %v %v", ok, err)
	}
	if v, err := h.Read(ctx, "some_id"); err != nil || v == nil || len(v) != 0 {
		t.Errorf("missing read = %q %v", v, err)
	}
	if err := h.Write(ctx, "session_id", []byte("session_data")); err != nil {
		t.Fatal(err)
	}
	if ok, _ := h.Exists(ctx, "session_id"); !ok {
		t.Error("exists after write")
	}
	clock.Set(time.Date(2000, 1, 1, 0, 9, 59, 0, time.UTC))
	if v, _ := h.Read(ctx, "session_id"); string(v) != "session_data" {
		t.Errorf("read within ttl = %q", v)
	}
	clock.Set(time.Date(2000, 1, 1, 0, 10, 1, 0, time.UTC))
	if v, _ := h.Read(ctx, "session_id"); len(v) != 0 {
		t.Errorf("read after ttl = %q", v)
	}

	_ = h.Write(ctx, "session_id", []byte("session_data"))
	if err := h.Destroy(ctx, "session_id"); err != nil {
		t.Fatal(err)
	}
	if v, _ := h.Read(ctx, "session_id"); len(v) != 0 {
		t.Errorf("read after destroy = %q", v)
	}
	if n, err := h.GC(ctx, 2*time.Hour); n != 0 || err != nil {
		t.Errorf("gc = %d %v", n, err)
	}
	if h.Store() != Store(store) {
		t.Error("Store() is not the cache store")
	}
}

// Source: SessionManagerTest (cache-based drivers): the drivers resolve
// session.store, else the cache store named after the driver.
func TestRegister(t *testing.T) {
	cfg := session.DefaultConfig()
	cfg.Lifetime = 5
	m := session.NewManager(cfg, nil)
	stores := map[string]*cache.Memory{}
	var seen []string
	Register(m, func(c session.Config, driver, store string) (Store, error) {
		seen = append(seen, driver+"="+store)
		if store == "missing" {
			return nil, errors.New("no store")
		}
		s := cache.NewMemory()
		stores[store] = s
		return s, nil
	})
	h, err := m.Handler("memcached")
	if err != nil {
		t.Fatal(err)
	}
	ch, ok := h.(*Handler)
	if !ok || ch.minutes != 5 || ch.Store() != Store(stores["memcached"]) {
		t.Fatalf("handler = %#v", h)
	}
	for _, d := range []string{"redis", "dynamodb", "apc"} {
		if _, err := m.Handler(d); err != nil {
			t.Errorf("%s: %v", d, err)
		}
	}

	cfg.Store = "missing"
	m2 := session.NewManager(cfg, nil)
	Register(m2, func(c session.Config, driver, store string) (Store, error) {
		seen = append(seen, driver+"="+store)
		return nil, errors.New("no store")
	})
	if _, err := m2.Handler("redis"); err == nil {
		t.Error("resolver error lost")
	}
	if seen[0] != "memcached=memcached" || seen[len(seen)-1] != "redis=missing" {
		t.Errorf("resolved %v", seen)
	}
}

// Integration (GOLARA_REDIS_URL): sessions in a Redis cache store.
func TestRedisIntegration(t *testing.T) {
	url := os.Getenv("GOLARA_REDIS_URL")
	if url == "" {
		t.Skip("set GOLARA_REDIS_URL to run against redis")
	}
	rc, err := redis.ParseConfig(map[string]any{"default": url})
	if err != nil {
		t.Fatal(err)
	}
	rm := redis.NewManager(rc)
	defer func() { _ = rm.Close() }()
	conn, err := rm.Connection()
	if err != nil {
		t.Fatal(err)
	}
	prefix := "golara-test-session-" + time.Now().Format("150405.000000") + ":"
	h := New(cache.NewRedis(conn, nil, prefix), 1)
	ctx := context.Background()
	if err := h.Write(ctx, "abc", []byte("payload")); err != nil {
		t.Fatal(err)
	}
	if v, _ := h.Read(ctx, "abc"); string(v) != "payload" {
		t.Errorf("read = %q", v)
	}
	if ttl := conn.TTL(ctx, prefix+"abc").Val(); ttl <= 0 || ttl > time.Minute {
		t.Errorf("ttl = %v", ttl)
	}
	if err := h.Destroy(ctx, "abc"); err != nil {
		t.Fatal(err)
	}
	if ok, _ := h.Exists(ctx, "abc"); ok {
		t.Error("exists after destroy")
	}
}
