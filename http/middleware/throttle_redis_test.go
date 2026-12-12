package middleware

import (
	"context"
	stderrors "errors"
	"fmt"
	stdhttp "net/http"
	"net/http/httptest"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/samehelhawary/golara-framework/cache/ratelimit"
	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/redis"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// redisConn connects to GOLARA_REDIS_URL with a prefix of the test's own.
func redisConn(t *testing.T) *redis.Conn {
	t.Helper()
	url := os.Getenv("GOLARA_REDIS_URL")
	if url == "" {
		t.Skip("set GOLARA_REDIS_URL to run against redis")
	}
	prefix := fmt.Sprintf("golara-test-%s-%d:", t.Name(), time.Now().UnixNano())
	cfg, err := redis.ParseConfig(map[string]any{"options": map[string]any{"prefix": prefix}, "default": url})
	if err != nil {
		t.Fatal(err)
	}
	m := redis.NewManager(cfg)
	c, err := m.Connection()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx := context.Background()
		if keys, _ := c.Keys(ctx, prefix+"*").Result(); len(keys) > 0 {
			_ = c.Del(ctx, keys...).Err()
		}
		_ = m.Close()
	})
	return c
}

func redisThrottle(t *testing.T, opts ...ThrottleOption) (*Throttle, *ratelimit.Limiter, *redis.Conn) {
	c := redisConn(t)
	rl := ratelimit.New(ratelimit.NewMemoryStore())
	opts = append(opts, ThrottleRedis(func(context.Context) (*redis.Conn, error) { return c, nil }))
	return NewThrottle(rl, opts...), rl, c
}

// Source: ThrottleRequestsWithRedisTest::testLockOpensImmediatelyAfterDecay.
func TestThrottleRedisLimitsAndHeaders(t *testing.T) {
	th, _, _ := redisThrottle(t)
	clock := chrono.NewFake(time.Now().Truncate(time.Second))
	m := th.Factory([]string{"2", "1"})
	call := func() *httptest.ResponseRecorder {
		r := withClock(req("GET", "/"), clock)
		r.RemoteAddr = "192.0.2.1:1000"
		return run(t, m, ok, r)
	}
	for i, rem := range []string{"1", "0"} {
		res := call()
		if res.Code != 200 || res.Header().Get("X-RateLimit-Limit") != "2" || res.Header().Get("X-RateLimit-Remaining") != rem {
			t.Fatalf("request %d: %d %v", i+1, res.Code, res.Header())
		}
	}
	start := clock.Now()
	clock.Travel(58 * time.Second)
	res := call()
	h := res.Header()
	if res.Code != 429 || h.Get("X-RateLimit-Limit") != "2" || h.Get("X-RateLimit-Remaining") != "0" || h.Get("Retry-After") != "2" ||
		h.Get("X-RateLimit-Reset") != fmt.Sprint(start.Unix()+60) {
		t.Fatalf("third request: %d %v", res.Code, h)
	}
	clock.Travel(3 * time.Second)
	if res := call(); res.Code != 200 || res.Header().Get("X-RateLimit-Remaining") != "1" {
		t.Errorf("after the window: %d %v", res.Code, res.Header())
	}
}

// Source: ThrottleRequestsWithRedisTest::testItCanThrottleBasedOnResponse,
// testItReturnsRemainingAttemptsHeaderWhenResponseIsNotCounted,
// testItReturnsConfiguredResponseWhenUsingAfterLimit.
func TestThrottleRedisAfterCallback(t *testing.T) {
	th, rl, _ := redisThrottle(t)
	notFound := func(status int) bool { return status == 404 }
	rl.For("throttle-not-found", func(*http.Ctx) []ratelimit.Limit {
		return []ratelimit.Limit{ratelimit.PerMinute(1).After(notFound)}
	})
	rl.For("five", func(*http.Ctx) []ratelimit.Limit {
		return []ratelimit.Limit{ratelimit.PerMinute(5).After(notFound)}
	})
	m := th.Using("throttle-not-found")
	abort := func(*http.Ctx) error { return errors.HTTP(404) }
	for range 3 {
		if res := run(t, m, ok, req("GET", "/")); res.Code != 200 {
			t.Fatalf("uncounted response: %d", res.Code)
		}
	}
	if res := run(t, m, abort, req("GET", "/")); res.Code != 404 {
		t.Fatalf("counted response: %d", res.Code)
	}
	for _, h := range []http.Handler{ok, abort} {
		if res := run(t, m, h, req("GET", "/")); res.Code != 429 {
			t.Errorf("after the limit: %d", res.Code)
		}
	}

	res := run(t, th.Using("five"), ok, req("GET", "/"))
	if res.Code != 200 || res.Header().Get("X-RateLimit-Limit") != "5" || res.Header().Get("X-RateLimit-Remaining") != "5" {
		t.Errorf("uncounted headers: %d %v", res.Code, res.Header())
	}

	rl.For("custom", func(*http.Ctx) []ratelimit.Limit {
		return []ratelimit.Limit{ratelimit.PerMinute(1).After(notFound).Response(func(c *http.Ctx, _ stdhttp.Header) error {
			return c.String(429, "ah ah ah")
		})}
	})
	cm := th.Using("custom")
	if res := run(t, cm, abort, req("GET", "/")); res.Code != 404 {
		t.Errorf("first: %d", res.Code)
	}
	if res := run(t, cm, abort, req("GET", "/")); res.Code != 429 || res.Body.String() != "ah ah ah" {
		t.Errorf("custom response: %d %q", res.Code, res.Body)
	}
}

// Source: ThrottleRequestsWithRedisTest::testConcurrentRequestsCannotExceedTheLimit:
// the window is counted atomically in Redis, so concurrent requests never
// get more than the limit through.
func TestThrottleRedisConcurrent(t *testing.T) {
	th, rl, _ := redisThrottle(t)
	rl.For("concurrent", func(*http.Ctx) []ratelimit.Limit {
		return []ratelimit.Limit{ratelimit.PerMinute(2).By("key")}
	})
	m := th.Using("concurrent")
	var served atomic.Int32
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if res := run(t, m, ok, req("GET", "/")); res.Code == 200 {
				served.Add(1)
			}
		})
	}
	wg.Wait()
	if served.Load() != 2 {
		t.Errorf("served %d, want 2", served.Load())
	}
}

// A connection error stops the request; an After hit error is returned
// with the response.
func TestThrottleRedisErrors(t *testing.T) {
	boom := stderrors.New("no redis")
	th := NewThrottle(ratelimit.New(ratelimit.NewMemoryStore()), ThrottleRedis(func(context.Context) (*redis.Conn, error) { return nil, boom }))
	if res := run(t, th.Factory([]string{"1", "1"}), ok, req("GET", "/")); res.Code != 500 {
		t.Errorf("resolver error: %d", res.Code)
	}

	cfg, _ := redis.ParseConfig(map[string]any{"default": map[string]any{"host": "127.0.0.1", "port": 1, "max_retries": 0, "timeout": 0.2}})
	rm := redis.NewManager(cfg)
	defer func() { _ = rm.Close() }()
	down, _ := rm.Connection()
	th = NewThrottle(ratelimit.New(ratelimit.NewMemoryStore()), ThrottleRedis(func(context.Context) (*redis.Conn, error) { return down, nil }))
	if res := run(t, th.Factory([]string{"1", "1"}), ok, req("GET", "/")); res.Code != 500 {
		t.Errorf("down redis: %d", res.Code)
	}
}

// failAfter fails every command once set.
type failAfter struct{ on *atomic.Bool }

func (f failAfter) DialHook(next goredis.DialHook) goredis.DialHook { return next }
func (f failAfter) ProcessHook(next goredis.ProcessHook) goredis.ProcessHook {
	return func(ctx context.Context, cmd goredis.Cmder) error {
		if f.on.Load() {
			cmd.SetErr(errStore)
			return errStore
		}
		return next(ctx, cmd)
	}
}
func (f failAfter) ProcessPipelineHook(next goredis.ProcessPipelineHook) goredis.ProcessPipelineHook {
	return next
}

// Integration: the After hit fails after the response: the error is
// returned with it.
func TestThrottleRedisAfterHitError(t *testing.T) {
	th, rl, c := redisThrottle(t)
	var on atomic.Bool
	c.AddHook(failAfter{&on})
	rl.For("after", func(*http.Ctx) []ratelimit.Limit {
		return []ratelimit.Limit{ratelimit.PerMinute(1).After(func(int) bool { return true })}
	})
	rec := httptest.NewRecorder()
	ctx := httpKit.Acquire(rec, req("GET", "/"))
	defer httpKit.Release(ctx)
	httpKit.SetRoute(ctx, route{uri: "/"})
	err := th.Using("after")(func(c *http.Ctx) error {
		on.Store(true)
		return c.String(200, "OK")
	})(ctx)
	if !stderrors.Is(err, errStore) {
		t.Errorf("after hit error = %v", err)
	}
}

func BenchmarkThrottleRedis(b *testing.B) {
	url := os.Getenv("GOLARA_REDIS_URL")
	if url == "" {
		b.Skip("set GOLARA_REDIS_URL to run against redis")
	}
	cfg, _ := redis.ParseConfig(map[string]any{"options": map[string]any{"prefix": "golara-bench:"}, "default": url})
	m := redis.NewManager(cfg)
	defer func() { _ = m.Close() }()
	conn, _ := m.Connection()
	th := NewThrottle(ratelimit.New(ratelimit.NewMemoryStore()), ThrottleRedis(func(context.Context) (*redis.Conn, error) { return conn, nil }))
	h := th.With(1<<62, time.Hour, "")(func(c *http.Ctx) error { return c.NoContent(204) })
	r := req("GET", "/api/ping")
	w := &discard{h: stdhttp.Header{}}
	rt := route{uri: "api/ping"}
	b.ReportAllocs()
	for b.Loop() {
		clear(w.h)
		c := httpKit.Acquire(w, r)
		httpKit.SetRoute(c, rt)
		_ = h(c)
		httpKit.Release(c)
	}
}
