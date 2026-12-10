package cache

import (
	"context"
	"os"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/samehelhawary/golara-framework/redis"
)

// redisManager connects to GOLARA_REDIS_URL (e.g. redis://localhost:6379/15,
// docker compose up -d redis) or skips.
func redisManager(t *testing.T) *redis.Manager {
	t.Helper()
	url := os.Getenv("GOLARA_REDIS_URL")
	if url == "" {
		t.Skip("set GOLARA_REDIS_URL to run against redis")
	}
	cfg, err := redis.ParseConfig(map[string]any{
		"options": map[string]any{"prefix": "golara-test-database-"},
		"default": map[string]any{"url": url},
		"locks":   map[string]any{"url": url, "prefix": "golara-test-locks-"},
	})
	if err != nil {
		t.Fatal(err)
	}
	m := redis.NewManager(cfg)
	t.Cleanup(func() { _ = m.Close() })
	conn, err := m.Connection()
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.Ping(context.Background()).Err(); err != nil {
		t.Fatalf("redis: %v", err)
	}
	return m
}

func redisEnv(t *testing.T, s *Redis) env {
	return env{
		store:      s,
		ctx:        context.Background(),
		travel:     time.Sleep,
		blockSleep: 50 * time.Millisecond,
	}
}

func TestRedisStore(t *testing.T) {
	m := redisManager(t)
	conn, _ := m.Connection()
	runScenarios(t, func(t *testing.T) env { return redisEnv(t, NewRedis(conn, nil, "golara-cache-")) })
}

func TestRedisKeys(t *testing.T) {
	m := redisManager(t)
	ctx := context.Background()
	conn, _ := m.Connection()
	locks, _ := m.Connection("locks")
	s := NewRedis(conn, locks, "golara-cache-")
	if s.Connection() != conn {
		t.Error("Connection")
	}
	// The source's key names: connection prefix, cache prefix, key.
	check(t, s.Put(ctx, "k", []byte("v"), time.Minute))
	ttl, err := conn.TTL(ctx, "golara-test-database-golara-cache-k").Result()
	check(t, err)
	if ttl <= 0 || ttl > time.Minute {
		t.Errorf("ttl = %v", ttl)
	}
	// Source: RedisCacheLockTest::testRedisLockCanHaveASeparateConnection.
	l := s.Lock("job", time.Minute)
	want(t, yes(t)(l.Get(ctx)), true, "get")
	owner, err := conn.Get(ctx, "golara-test-locks-golara-cache-job").Result()
	check(t, err)
	if owner != l.Owner() {
		t.Errorf("lock value = %q, want the owner", owner)
	}
	check(t, l.ForceRelease(ctx))
	_, _ = s.Forget(ctx, "k")

	// Source: RedisCacheLockTest::testRedisLockRefreshWithZeroSecondsRemovesExpirationWithoutReleasingLock.
	l = s.Lock("persist", time.Minute)
	want(t, yes(t)(l.Get(ctx)), true, "get")
	want(t, yes(t)(l.Refresh(ctx, 0)), true, "refresh to 0")
	ttl, err = conn.TTL(ctx, "golara-test-locks-golara-cache-persist").Result()
	check(t, err)
	if ttl != -1 {
		t.Errorf("ttl after refresh(0) = %v, want none", ttl)
	}
	check(t, l.ForceRelease(ctx))

	// Errors from a closed connection surface.
	closed := redis.NewConn("closed", "", goredis.NewClient(&goredis.Options{Addr: "127.0.0.1:1", MaxRetries: -1, DialTimeout: 100 * time.Millisecond}))
	bad := NewRedis(closed, nil, "")
	for _, fn := range []func() error{
		func() error { _, _, err := bad.Get(ctx, "a"); return err },
		func() error { return bad.Put(ctx, "a", nil, 0) },
		func() error { _, err := bad.Add(ctx, "a", nil, time.Second); return err },
		func() error { _, err := bad.Forget(ctx, "a"); return err },
		func() error { _, err := bad.Increment(ctx, "a", 1); return err },
		func() error { _, err := bad.Lock("a", 0).Release(ctx); return err },
		func() error { _, err := bad.Lock("a", 0).IsLocked(ctx); return err },
		func() error { _, err := bad.Lock("a", 0).Refresh(ctx); return err },
	} {
		if fn() == nil {
			t.Error("closed connection accepted")
		}
	}
}

func TestTruthy(t *testing.T) {
	for v, want := range map[any]bool{int64(1): true, int64(0): false, "OK": true, "": false, "0": false, true: true, false: false} {
		if truthy(v) != want {
			t.Errorf("truthy(%v)", v)
		}
	}
	if !truthy([]any{}) || truthy(nil) {
		t.Error("truthy of other values")
	}
}
