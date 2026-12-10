package middleware_test

import (
	"context"
	"errors"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/cache"
	"github.com/samehelhawary/golara-framework/cache/ratelimit"
	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/queue"
	"github.com/samehelhawary/golara-framework/queue/middleware"
	"github.com/samehelhawary/golara-framework/redis"
)

// mwJob runs the middleware of its scenario, then the scenario's handler.
type mwJob struct {
	Scenario string `json:"scenario"`
	N        int    `json:"n"`
}

type scenario struct {
	mws    []queue.Middleware
	handle func(ctx context.Context, j mwJob) error
}

var scenarios sync.Map // name → *scenario

func (j mwJob) Middleware() []queue.Middleware {
	s, _ := scenarios.Load(j.Scenario)
	return s.(*scenario).mws
}

func (j mwJob) Handle(ctx context.Context) error {
	s, _ := scenarios.Load(j.Scenario)
	if h := s.(*scenario).handle; h != nil {
		return h(ctx, j)
	}
	return nil
}

func init() { queue.Register[mwJob]("MwTests.Job") }

type harness struct {
	t        *testing.T
	m        *queue.Manager
	store    cache.LockStore
	ran      atomic.Int32
	released func() []queue.JobReleased
	failed   func() []queue.JobFailed
	reported atomic.Int32
}

func record[E any](d *events.Dispatcher) func() []E {
	var mu sync.Mutex
	var got []E
	events.Listen(d, func(_ context.Context, e E) error {
		mu.Lock()
		got = append(got, e)
		mu.Unlock()
		return nil
	})
	return func() []E {
		mu.Lock()
		defer mu.Unlock()
		return append([]E(nil), got...)
	}
}

func newHarness(t *testing.T, store cache.LockStore) *harness {
	t.Helper()
	if store == nil {
		store = cache.NewMemory()
	}
	h := &harness{t: t, store: store}
	d := events.New()
	h.m = queue.NewManager(queue.Config{Default: "memory", Connections: map[string]map[string]any{
		"memory": {"driver": "memory"},
	}}, queue.WithEvents(d), queue.WithCache(func() (cache.LockStore, error) { return store, nil }),
		queue.WithReporter(func(_ context.Context, err error) { h.reported.Add(1); t.Logf("reported: %v", err) }))
	h.released = record[queue.JobReleased](d)
	h.failed = record[queue.JobFailed](d)
	return h
}

// use registers a scenario for this test.
func (h *harness) use(mws []queue.Middleware, handle func(ctx context.Context, j mwJob) error) string {
	name := h.t.Name()
	scenarios.Store(name, &scenario{mws: mws, handle: func(ctx context.Context, j mwJob) error {
		h.ran.Add(1)
		if handle != nil {
			return handle(ctx, j)
		}
		return nil
	}})
	h.t.Cleanup(func() { scenarios.Delete(name) })
	return name
}

func (h *harness) push(name string) {
	h.t.Helper()
	c, err := h.m.Connection()
	if err != nil {
		h.t.Fatal(err)
	}
	if _, err := c.Push(context.Background(), mwJob{Scenario: name}, ""); err != nil {
		h.t.Fatal(err)
	}
}

func (h *harness) work() error {
	w := queue.NewWorker(h.m, queue.WorkerOptions{Sleep: time.Nanosecond, MaxTries: queue.Unlimited})
	return w.RunNextJob(context.Background())
}

func (h *harness) size() int64 {
	c, _ := h.m.Connection()
	n, _ := c.Size(context.Background(), "")
	return n
}

func TestWithoutOverlapping(t *testing.T) {
	// Source: WithoutOverlappingJobsTest::testNonOverlappingJobsAreExecuted,
	// testLockIsReleasedOnJobExceptions, testOverlappingJobsAreReleased
	h := newHarness(t, nil)
	mw := middleware.WithoutOverlapping("k").ReleaseAfter(5 * time.Second)
	var locked bool
	name := h.use([]queue.Middleware{mw}, func(ctx context.Context, j mwJob) error {
		job := queue.Current(ctx)
		locked, _ = h.store.Lock(mw.LockKey(job), 0).IsLocked(ctx)
		return errors.New("boom")
	})
	h.push(name)
	if err := h.work(); err == nil {
		t.Fatal("job error lost")
	}
	if h.ran.Load() != 1 || !locked {
		t.Fatalf("ran %d, locked while running %v", h.ran.Load(), locked)
	}
	// The lock was released despite the error: hold it now from outside.
	key := "laravel-queue-overlap:MwTests.Job:k"
	other := h.store.Lock(key, 0)
	if ok, _ := other.Get(context.Background()); !ok {
		t.Fatal("lock kept after the job")
	}
	_ = h.work()
	if h.ran.Load() != 1 {
		t.Fatal("ran while another held the lock")
	}
	r := h.released()
	if len(r) == 0 || r[len(r)-1].Delay != 5*time.Second {
		t.Fatalf("released %+v", r)
	}
}

func TestWithoutOverlappingDontRelease(t *testing.T) {
	// Source: WithoutOverlappingJobsTest::testOverlappingJobsCanBeSkipped
	h := newHarness(t, nil)
	mw := middleware.WithoutOverlapping("k").DontRelease().ExpireAfter(time.Minute).WithPrefix("p:").Shared()
	name := h.use([]queue.Middleware{mw}, nil)
	if ok, _ := h.store.Lock("p:k", 0).Get(context.Background()); !ok {
		t.Fatal("setup")
	}
	h.push(name)
	_ = h.work()
	if h.ran.Load() != 0 || h.size() != 0 || len(h.released()) != 0 {
		t.Errorf("ran %d, size %d, released %v", h.ran.Load(), h.size(), h.released())
	}
}

func TestWithoutOverlappingKeys(t *testing.T) {
	// Source: WithoutOverlappingJobsTest::testGetLock,
	// testGetLockUsesDisplayNameWhenAvailable (registered name here)
	h := newHarness(t, nil)
	var keys []string
	name := h.use(nil, func(ctx context.Context, _ mwJob) error {
		job := queue.Current(ctx)
		keys = append(keys, middleware.WithoutOverlapping("key").LockKey(job),
			middleware.WithoutOverlapping("key").Shared().LockKey(job),
			middleware.WithoutOverlapping("key").WithPrefix("prefix:").LockKey(job))
		return nil
	})
	h.push(name)
	_ = h.work()
	want := []string{"laravel-queue-overlap:MwTests.Job:key", "laravel-queue-overlap:key", "prefix:MwTests.Job:key"}
	for i := range want {
		if i >= len(keys) || keys[i] != want[i] {
			t.Fatalf("keys %v", keys)
		}
	}
}

func TestMiddlewareWithoutCache(t *testing.T) {
	d := events.New()
	m := queue.NewManager(queue.Config{Default: "memory", Connections: map[string]map[string]any{"memory": {"driver": "memory"}}},
		queue.WithEvents(d))
	h := &harness{t: t, m: m}
	for _, mw := range []queue.Middleware{middleware.WithoutOverlapping("x"), middleware.ThrottlesExceptions(1, time.Minute)} {
		name := h.use([]queue.Middleware{mw}, nil)
		h.push(name)
		if err := h.work(); !errors.Is(err, queue.ErrNoCache) {
			t.Errorf("%T: %v", mw, err)
		}
	}
	middleware.For("nocache", func(context.Context, queue.Handler) []ratelimit.Limit {
		return []ratelimit.Limit{ratelimit.PerMinute(1)}
	})
	t.Cleanup(func() { middleware.Forget("nocache") })
	name := h.use([]queue.Middleware{middleware.RateLimited("nocache")}, nil)
	h.push(name)
	if err := h.work(); !errors.Is(err, queue.ErrNoCache) {
		t.Errorf("rate limited: %v", err)
	}
}

func TestRateLimited(t *testing.T) {
	// Source: RateLimitedTest::testRateLimitedJobsAreNotExecutedOnLimitReached,
	// testUnlimitedJobsAreExecuted, testJobsCanHaveConditionalRateLimits
	h := newHarness(t, nil)
	var seen []queue.Handler
	middleware.For("one-per-minute", func(_ context.Context, job queue.Handler) []ratelimit.Limit {
		seen = append(seen, job)
		return []ratelimit.Limit{ratelimit.PerMinute(1).By("all")}
	})
	middleware.For("unlimited", func(context.Context, queue.Handler) []ratelimit.Limit {
		return []ratelimit.Limit{ratelimit.None()}
	})
	t.Cleanup(func() { middleware.Forget("one-per-minute"); middleware.Forget("unlimited") })
	name := h.use([]queue.Middleware{middleware.RateLimited("one-per-minute")}, nil)
	h.push(name)
	h.push(name)
	_ = h.work()
	_ = h.work()
	if h.ran.Load() != 1 {
		t.Fatalf("ran %d", h.ran.Load())
	}
	r := h.released()
	if len(r) != 1 || r[0].Delay < 60*time.Second || r[0].Delay > 63*time.Second {
		t.Fatalf("released %+v", r)
	}
	if len(seen) != 2 || seen[0].(mwJob).Scenario != name {
		t.Errorf("limiter saw %v", seen)
	}
	// A name without a limiter, and unlimited limits, do not limit.
	h2 := newHarness(t, nil)
	n2 := h2.use([]queue.Middleware{middleware.RateLimited("unknown"), middleware.RateLimited("unlimited")}, nil)
	for range 3 {
		h2.push(n2)
		_ = h2.work()
	}
	if h2.ran.Load() != 3 {
		t.Errorf("unlimited ran %d", h2.ran.Load())
	}
}

func TestRateLimitedReleaseOptions(t *testing.T) {
	// Source: RateLimitedTest::testRateLimitedJobsCanBeSkippedOnLimitReached,
	// testJobsCanHaveConditionalRateLimits (releaseAfter)
	middleware.For("two", func(context.Context, queue.Handler) []ratelimit.Limit {
		return []ratelimit.Limit{ratelimit.PerHour(1).By("a"), ratelimit.PerHour(5).By("b")}
	})
	t.Cleanup(func() { middleware.Forget("two") })
	h := newHarness(t, nil)
	name := h.use([]queue.Middleware{middleware.RateLimited("two").ReleaseAfter(7 * time.Second)}, nil)
	h.push(name)
	h.push(name)
	_ = h.work()
	_ = h.work()
	if r := h.released(); h.ran.Load() != 1 || len(r) != 1 || r[0].Delay != 7*time.Second {
		t.Fatalf("ran %d released %+v", h.ran.Load(), r)
	}
	h2 := newHarness(t, nil)
	n2 := h2.use([]queue.Middleware{middleware.RateLimited("two").DontRelease()}, nil)
	h2.push(n2)
	h2.push(n2)
	_ = h2.work()
	_ = h2.work()
	if h2.ran.Load() != 1 || len(h2.released()) != 0 || h2.size() != 0 {
		t.Errorf("ran %d released %v size %d", h2.ran.Load(), h2.released(), h2.size())
	}
}

var errTransient = errors.New("transient")

func TestThrottlesExceptions(t *testing.T) {
	// Source: ThrottlesExceptionsTest::testCircuitIsOpenedForJobErrors,
	// testCircuitStaysClosedForSuccessfulJobs, testCircuitResetsAfterSuccess
	h := newHarness(t, nil)
	fail := atomic.Bool{}
	fail.Store(true)
	mw := middleware.ThrottlesExceptions(2, 10*time.Minute).Backoff(0)
	name := h.use([]queue.Middleware{mw}, func(context.Context, mwJob) error {
		if fail.Load() {
			return errTransient
		}
		return nil
	})
	h.push(name)
	for range 2 {
		if err := h.work(); err != nil {
			t.Fatalf("a throttled error escaped: %v", err)
		}
	}
	if h.ran.Load() != 2 {
		t.Fatalf("ran %d", h.ran.Load())
	}
	for _, r := range h.released() {
		if r.Delay != 0 {
			t.Fatalf("backoff %v", r.Delay)
		}
	}
	// The circuit is open: the job is released without running.
	fail.Store(false)
	_ = h.work()
	r := h.released()
	if h.ran.Load() != 2 || r[len(r)-1].Delay < 10*time.Minute {
		t.Fatalf("ran %d released %+v", h.ran.Load(), r[len(r)-1])
	}
	// A success closes it again.
	h2 := newHarness(t, nil)
	calls := 0
	n2 := h2.use([]queue.Middleware{middleware.ThrottlesExceptions(2, time.Minute).By("shared")}, func(context.Context, mwJob) error {
		calls++
		if calls == 2 {
			return nil
		}
		return errTransient
	})
	h2.push(n2)
	_ = h2.work() // error 1
	_ = h2.work() // success: the counter resets and the job is done
	h2.push(n2)
	_ = h2.work() // error 1 again
	_ = h2.work() // runs: without the reset this would be the third error
	if h2.ran.Load() != 4 {
		t.Errorf("ran %d: the success did not reset the counter", h2.ran.Load())
	}
}

func TestThrottlesExceptionsOptions(t *testing.T) {
	// Source: ThrottlesExceptionsTest::testCircuitRespectsWhen,
	// testDeleteWhen, testFailWhen, testReportingExceptions, testByJob
	errOther := errors.New("other")
	errGone := errors.New("gone")
	errFatal := errors.New("fatal")
	cases := []struct {
		name  string
		mw    *middleware.Throttle
		err   error
		check func(t *testing.T, h *harness, err error)
	}{
		{"when", middleware.ThrottlesExceptions(1, time.Minute).When(func(err error) bool { return errors.Is(err, errTransient) }), errOther,
			func(t *testing.T, h *harness, err error) {
				if !errors.Is(err, errOther) {
					t.Errorf("unthrottled error swallowed: %v", err)
				}
			}},
		{"delete", middleware.ThrottlesExceptions(1, time.Minute).DeleteOn(errGone), errGone,
			func(t *testing.T, h *harness, err error) {
				if err != nil || h.size() != 0 || len(h.released()) != 0 {
					t.Errorf("err %v size %d released %v", err, h.size(), h.released())
				}
			}},
		{"fail", middleware.ThrottlesExceptions(1, time.Minute).FailOn(errFatal), errFatal,
			func(t *testing.T, h *harness, err error) {
				if len(h.failed()) != 1 || h.size() != 0 {
					t.Errorf("failed %v size %d", h.failed(), h.size())
				}
			}},
		{"report", middleware.ThrottlesExceptions(1, time.Minute).ByJob().Report().BackoffFunc(func(error) time.Duration { return 3 * time.Second }), errTransient,
			func(t *testing.T, h *harness, err error) {
				if h.reported.Load() != 1 {
					t.Errorf("reported %d", h.reported.Load())
				}
				if r := h.released(); len(r) != 1 || r[0].Delay != 3*time.Second {
					t.Errorf("released %+v", r)
				}
			}},
		{"report filter", middleware.ThrottlesExceptions(1, time.Minute).WithPrefix("x:").Report(func(err error) bool { return false }), errTransient,
			func(t *testing.T, h *harness, err error) {
				if h.reported.Load() != 0 {
					t.Errorf("reported %d", h.reported.Load())
				}
			}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t, nil)
			name := h.use([]queue.Middleware{c.mw}, func(context.Context, mwJob) error { return c.err })
			h.push(name)
			c.check(t, h, h.work())
		})
	}
}

func TestSkipAndRelease(t *testing.T) {
	// Source: SkipTest (Skip::when / Skip::unless), ReleaseTest
	for _, c := range []struct {
		name     string
		mw       queue.Middleware
		ran      int32
		released bool
	}{
		{"skip when", middleware.SkipWhen(true), 0, false},
		{"skip when false", middleware.SkipWhen(false), 1, false},
		{"skip unless", middleware.SkipUnless(false), 0, false},
		{"skip func", middleware.SkipWhenFunc(func() bool { return true }), 0, false},
		{"release when", middleware.ReleaseWhen(true, time.Second), 0, true},
		{"release unless", middleware.ReleaseUnless(true, time.Second), 1, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t, nil)
			name := h.use([]queue.Middleware{c.mw}, nil)
			h.push(name)
			_ = h.work()
			if h.ran.Load() != c.ran || (len(h.released()) == 1) != c.released {
				t.Errorf("ran %d released %v", h.ran.Load(), h.released())
			}
			if !c.released && h.size() != 0 {
				t.Errorf("job left on the queue")
			}
		})
	}
}

func TestFailOnException(t *testing.T) {
	// Source: FailOnExceptionTest::testFailsTheJobWhenTheExceptionMatches
	errFatal := errors.New("fatal")
	for _, c := range []struct {
		name   string
		mw     queue.Middleware
		err    error
		failed int
	}{
		{"match", middleware.FailOnErrors(errFatal), errFatal, 1},
		{"no match", middleware.FailOnErrors(errFatal), errTransient, 0},
		{"func", middleware.FailOnException(func(err error, job *queue.Job) bool { return job.Attempts() == 1 }), errTransient, 1},
		{"success", middleware.FailOnErrors(errFatal), nil, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t, nil)
			name := h.use([]queue.Middleware{c.mw}, func(context.Context, mwJob) error { return c.err })
			h.push(name)
			err := h.work()
			if !errors.Is(err, c.err) || len(h.failed()) != c.failed {
				t.Errorf("err %v failed %d", err, len(h.failed()))
			}
		})
	}
}

// failingStore fails every call, to cover the error paths.
type failingStore struct{ cache.LockStore }

var errStore = errors.New("store down")

func (failingStore) Get(context.Context, string) ([]byte, bool, error) { return nil, false, errStore }
func (failingStore) Add(context.Context, string, []byte, time.Duration) (bool, error) {
	return false, errStore
}
func (failingStore) Forget(context.Context, string) (bool, error) { return false, errStore }

func TestMiddlewareStoreErrors(t *testing.T) {
	middleware.For("errs", func(context.Context, queue.Handler) []ratelimit.Limit {
		return []ratelimit.Limit{ratelimit.PerMinute(1)}
	})
	t.Cleanup(func() { middleware.Forget("errs") })
	for _, mw := range []queue.Middleware{
		middleware.RateLimited("errs"),
		middleware.ThrottlesExceptions(1, time.Minute),
	} {
		h := newHarness(t, failingStore{cache.NewMemory()})
		name := h.use([]queue.Middleware{mw}, nil)
		h.push(name)
		if err := h.work(); !errors.Is(err, errStore) {
			t.Errorf("%T: %v", mw, err)
		}
	}
}

// TestRedisMiddleware runs the lock and counter middleware on a redis
// store, shared as between workers (GOLARA_REDIS_URL).
func TestRedisMiddleware(t *testing.T) {
	url := os.Getenv("GOLARA_REDIS_URL")
	if url == "" {
		t.Skip("set GOLARA_REDIS_URL to run against redis")
	}
	cfg, err := redis.ParseConfig(map[string]any{"default": map[string]any{"url": url}})
	if err != nil {
		t.Fatal(err)
	}
	rm := redis.NewManager(cfg)
	t.Cleanup(func() { _ = rm.Close() })
	conn, err := rm.Connection()
	if err != nil {
		t.Fatal(err)
	}
	prefix := "golara-mw-test-" + time.Now().Format("150405.000000") + ":"
	store := cache.NewRedis(conn, conn, prefix)
	middleware.For("redis", func(context.Context, queue.Handler) []ratelimit.Limit {
		return []ratelimit.Limit{ratelimit.PerMinute(1).By("r")}
	})
	t.Cleanup(func() { middleware.Forget("redis") })
	h := newHarness(t, store)
	name := h.use([]queue.Middleware{middleware.WithoutOverlapping("r"), middleware.RateLimited("redis")}, nil)
	h.push(name)
	h.push(name)
	_ = h.work()
	_ = h.work()
	if h.ran.Load() != 1 || len(h.released()) != 1 {
		t.Errorf("ran %d released %v", h.ran.Load(), h.released())
	}
	h2 := newHarness(t, store)
	n2 := h2.use([]queue.Middleware{middleware.ThrottlesExceptions(1, time.Minute).By(prefix)}, func(context.Context, mwJob) error { return errTransient })
	h2.push(n2)
	_ = h2.work()
	_ = h2.work()
	if h2.ran.Load() != 1 {
		t.Errorf("throttled ran %d", h2.ran.Load())
	}
}
