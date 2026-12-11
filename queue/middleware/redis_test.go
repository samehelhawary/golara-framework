package middleware_test

import (
	"context"
	"crypto/md5" //nolint:gosec // the source framework key hash
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/cache/ratelimit"
	"github.com/samehelhawary/golara-framework/queue"
	"github.com/samehelhawary/golara-framework/queue/middleware"
	"github.com/samehelhawary/golara-framework/redis"
)

// useRedis points the WithRedis middleware at GOLARA_REDIS_URL with a
// prefix of the test's own.
func useRedis(t *testing.T) *redis.Conn {
	t.Helper()
	url := os.Getenv("GOLARA_REDIS_URL")
	if url == "" {
		t.Skip("set GOLARA_REDIS_URL to run against redis")
	}
	prefix := fmt.Sprintf("golara-mw-%s-%d:", t.Name(), time.Now().UnixNano())
	cfg, err := redis.ParseConfig(map[string]any{"options": map[string]any{"prefix": prefix}, "default": url})
	if err != nil {
		t.Fatal(err)
	}
	rm := redis.NewManager(cfg)
	conn, err := rm.Connection()
	if err != nil {
		t.Fatal(err)
	}
	middleware.UseRedis(func(name string) (*redis.Conn, error) { return rm.Connection(name) })
	t.Cleanup(func() {
		middleware.UseRedis(nil)
		ctx := context.Background()
		if keys, _ := conn.Keys(ctx, prefix+"*").Result(); len(keys) > 0 {
			_ = conn.Del(ctx, keys...).Err()
		}
		_ = rm.Close()
	})
	return conn
}

func limiter(t *testing.T, name string, fn middleware.JobLimiter) {
	middleware.For(name, fn)
	t.Cleanup(func() { middleware.Forget(name) })
}

// Source: RateLimitedWithRedisTest::testUnlimitedJobsAreExecuted,
// testRateLimitedJobsAreNotExecutedOnLimitReached,
// testRateLimitedJobsCanBeSkippedOnLimitReached,
// testJobsCanHaveConditionalRateLimits.
func TestRateLimitedWithRedis(t *testing.T) {
	useRedis(t)
	limiter(t, "redis-unlimited", func(context.Context, queue.Handler) []ratelimit.Limit {
		return []ratelimit.Limit{ratelimit.None()}
	})
	limiter(t, "redis-one", func(context.Context, queue.Handler) []ratelimit.Limit {
		return []ratelimit.Limit{ratelimit.PerMinute(1)}
	})

	h := newHarness(t, nil)
	n := h.use([]queue.Middleware{middleware.RateLimitedWithRedis("redis-unlimited")}, nil)
	for range 2 {
		h.push(n)
		_ = h.work()
	}
	if h.ran.Load() != 2 {
		t.Errorf("unlimited ran %d", h.ran.Load())
	}

	h2 := newHarness(t, nil)
	n2 := h2.use([]queue.Middleware{middleware.RateLimitedWithRedis("redis-one")}, nil)
	h2.push(n2)
	h2.push(n2)
	_ = h2.work()
	_ = h2.work()
	r := h2.released()
	if h2.ran.Load() != 1 || len(r) != 1 || r[0].Delay < 61*time.Second || r[0].Delay > 63*time.Second {
		t.Fatalf("ran %d released %+v", h2.ran.Load(), r)
	}

	// Skipped: the job is deleted without running.
	limiter(t, "redis-skip", func(context.Context, queue.Handler) []ratelimit.Limit {
		return []ratelimit.Limit{ratelimit.PerMinute(1)}
	})
	h3 := newHarness(t, nil)
	n3 := h3.use([]queue.Middleware{middleware.RateLimitedWithRedis("redis-skip").DontRelease()}, nil)
	h3.push(n3)
	h3.push(n3)
	_ = h3.work()
	_ = h3.work()
	if h3.ran.Load() != 1 || len(h3.released()) != 0 || h3.size() != 0 {
		t.Errorf("skip: ran %d released %v size %d", h3.ran.Load(), h3.released(), h3.size())
	}

	// Conditional limits: the limiter sees the job; ReleaseAfter wins.
	limiter(t, "redis-admin", func(_ context.Context, job queue.Handler) []ratelimit.Limit {
		if job.(mwJob).N == 1 {
			return []ratelimit.Limit{ratelimit.None()}
		}
		return []ratelimit.Limit{ratelimit.PerMinute(1)}
	})
	h4 := newHarness(t, nil)
	n4 := h4.use([]queue.Middleware{middleware.RateLimitedWithRedis("redis-admin").ReleaseAfter(5 * time.Second)}, nil)
	c, _ := h4.m.Connection()
	for _, admin := range []int{1, 1, 0, 0} {
		if _, err := c.Push(context.Background(), mwJob{Scenario: n4, N: admin}, ""); err != nil {
			t.Fatal(err)
		}
		_ = h4.work()
	}
	if r := h4.released(); h4.ran.Load() != 3 || len(r) != 1 || r[0].Delay != 5*time.Second {
		t.Errorf("conditional: ran %d released %+v", h4.ran.Load(), r)
	}
}

// Source: RateLimitedWithRedisTest::testLimitsAreNotHitWhenAnotherLimitIsReached,
// testLimitsAreNotHitWhenAnotherLimitIsReachedAndJobIsSkipped: every
// limit is checked before any is hit, with the source's keys.
func TestRateLimitedWithRedisKeys(t *testing.T) {
	conn := useRedis(t)
	limiter(t, "redis-two", func(context.Context, queue.Handler) []ratelimit.Limit {
		return []ratelimit.Limit{ratelimit.PerHour(10).By("global"), ratelimit.PerHour(1).By("tenant")}
	})
	for _, release := range []bool{true, false} {
		h := newHarness(t, nil)
		mw := middleware.RateLimitedWithRedis("redis-two").Connection("default")
		if !release {
			mw = mw.DontRelease()
		}
		n := h.use([]queue.Middleware{mw}, nil)
		for range 3 {
			h.push(n)
			_ = h.work()
		}
		if h.ran.Load() != 1 {
			t.Errorf("release %v: ran %d", release, h.ran.Load())
		}
		ctx := context.Background()
		for _, k := range []string{"global", "tenant"} {
			if got := conn.HGet(ctx, conn.Key(md5Hex("redis-two"+k)), "count").Val(); got != "1" {
				t.Errorf("release %v: %s count = %s", release, k, got)
			}
		}
		_ = conn.Del(ctx, conn.Key(md5Hex("redis-twoglobal")), conn.Key(md5Hex("redis-twotenant"))).Err()
	}
}

// Source: ThrottlesExceptionsWithRedisTest::testCircuitIsOpenedForJobErrors,
// testCircuitStaysClosedForSuccessfulJobs, testCircuitResetsAfterSuccess,
// testItCanBackoffUsingException.
func TestThrottlesExceptionsWithRedis(t *testing.T) {
	conn := useRedis(t)
	var fail atomic.Bool
	fail.Store(true)
	h := newHarness(t, nil)
	mw := middleware.ThrottlesExceptionsWithRedis(2, 10*time.Minute).By("circuit").Connection("default").
		BackoffFunc(func(err error) time.Duration {
			if errors.Is(err, errTransient) {
				return 0
			}
			return time.Second
		})
	n := h.use([]queue.Middleware{mw}, func(context.Context, mwJob) error {
		if fail.Load() {
			return errTransient
		}
		return nil
	})
	h.push(n)
	for range 2 {
		if err := h.work(); err != nil {
			t.Fatalf("a throttled error escaped: %v", err)
		}
	}
	for _, r := range h.released() {
		if r.Delay != 0 {
			t.Fatalf("released immediately: %v", r.Delay)
		}
	}
	_ = h.work()
	r := h.released()
	if h.ran.Load() != 2 || len(r) != 3 || r[2].Delay < 9*time.Minute || r[2].Delay > 10*time.Minute {
		t.Fatalf("open circuit: ran %d released %+v", h.ran.Load(), r)
	}
	// The window is the source's DurationLimiter hash.
	if got := conn.HGet(context.Background(), conn.Key("laravel_throttles_exceptions:circuit"), "count").Val(); got != "2" {
		t.Errorf("count = %s", got)
	}

	// Successes keep it closed and reset it.
	h2 := newHarness(t, nil)
	calls := 0
	n2 := h2.use([]queue.Middleware{middleware.ThrottlesExceptionsWithRedis(2, time.Minute).By("reset")}, func(context.Context, mwJob) error {
		calls++
		if calls == 2 {
			return nil
		}
		return errTransient
	})
	h2.push(n2)
	_ = h2.work() // error 1
	_ = h2.work() // success: cleared
	h2.push(n2)
	_ = h2.work() // error 1 again
	_ = h2.work() // runs: without the reset the circuit would be open
	if h2.ran.Load() != 4 {
		t.Errorf("ran %d: the success did not reset the circuit", h2.ran.Load())
	}
}

// ThrottlesExceptionsWithRedis keeps the options of ThrottlesExceptions:
// when, report, delete and fail.
func TestThrottlesExceptionsWithRedisOptions(t *testing.T) {
	useRedis(t)
	other := errors.New("other")
	cases := []struct {
		name string
		mw   *middleware.Throttle
		err  error
		want func(h *harness, err error) bool
	}{
		{"when", middleware.ThrottlesExceptionsWithRedis(1, time.Minute).By("w").When(func(err error) bool { return errors.Is(err, errTransient) }), other,
			func(_ *harness, err error) bool { return errors.Is(err, other) }},
		{"report", middleware.ThrottlesExceptionsWithRedis(1, time.Minute).By("r").Report(), errTransient,
			func(h *harness, err error) bool {
				return err == nil && h.reported.Load() == 1 && len(h.released()) == 1
			}},
		{"delete", middleware.ThrottlesExceptionsWithRedis(1, time.Minute).By("d").DeleteOn(errTransient), errTransient,
			func(h *harness, err error) bool { return err == nil && len(h.released()) == 0 && h.size() == 0 }},
		{"fail", middleware.ThrottlesExceptionsWithRedis(1, time.Minute).By("f").FailOn(errTransient), errTransient,
			func(h *harness, err error) bool { return err == nil && len(h.failed()) == 1 }},
	}
	for _, tc := range cases {
		h := newHarness(t, nil)
		n := h.use([]queue.Middleware{tc.mw}, func(context.Context, mwJob) error { return tc.err })
		h.push(n)
		if err := h.work(); !tc.want(h, err) {
			t.Errorf("%s: released %v failed %v reported %d", tc.name, h.released(), h.failed(), h.reported.Load())
		}
	}
}

// Without UseRedis, or with a broken connection, the middleware fails
// the job with the error.
func TestWithRedisErrors(t *testing.T) {
	middleware.UseRedis(nil)
	limiter(t, "redis-err", func(context.Context, queue.Handler) []ratelimit.Limit {
		return []ratelimit.Limit{ratelimit.PerMinute(1)}
	})
	h := newHarness(t, nil)
	for _, mw := range []queue.Middleware{middleware.RateLimitedWithRedis("redis-err"), middleware.ThrottlesExceptionsWithRedis(1, time.Minute)} {
		n := h.use([]queue.Middleware{mw}, nil)
		h.push(n)
		if err := h.work(); !errors.Is(err, middleware.ErrNoRedis) {
			t.Errorf("%T without redis: %v", mw, err)
		}
	}

	cfg, _ := redis.ParseConfig(map[string]any{"default": map[string]any{"host": "127.0.0.1", "port": 1, "max_retries": 0, "timeout": 0.2}})
	rm := redis.NewManager(cfg)
	t.Cleanup(func() { _ = rm.Close(); middleware.UseRedis(nil) })
	middleware.UseRedis(func(name string) (*redis.Conn, error) { return rm.Connection(name) })
	for _, mw := range []queue.Middleware{middleware.RateLimitedWithRedis("redis-err"), middleware.ThrottlesExceptionsWithRedis(1, time.Minute)} {
		h2 := newHarness(t, nil)
		n := h2.use([]queue.Middleware{mw}, nil)
		h2.push(n)
		if err := h2.work(); err == nil || h2.ran.Load() != 0 {
			t.Errorf("%T with redis down: %v ran %d", mw, err, h2.ran.Load())
		}
	}
}

func md5Hex(s string) string {
	sum := md5.Sum([]byte(s)) //nolint:gosec // the source's key hash
	return hex.EncodeToString(sum[:])
}
