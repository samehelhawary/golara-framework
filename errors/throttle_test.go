package errors

import (
	"context"
	stderrors "errors"
	"strings"
	"sync"
	"testing"
	"time"
)

type runtimeErr struct{ msg string }

func (e *runtimeErr) Error() string { return e.msg }

// countingLimiter wraps a RateLimiter and counts Attempt calls, as the source
// tests' RateLimiter subclasses do.
type countingLimiter struct {
	mu        sync.Mutex
	inner     RateLimiter
	attempted int
	keys      []string
	err       error
}

func (c *countingLimiter) Attempt(ctx context.Context, key string, maxAttempts int, decay time.Duration, fn func() error) (bool, error) {
	c.mu.Lock()
	c.attempted++
	c.keys = append(c.keys, key)
	c.mu.Unlock()
	if c.err != nil {
		return false, c.err
	}
	return c.inner.Attempt(ctx, key, maxAttempts, decay, fn)
}

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) set(t time.Time) {
	c.mu.Lock()
	c.now = t
	c.mu.Unlock()
}

func memoryLimiterAt(c *fakeClock) *memoryLimiter {
	return &memoryLimiter{hits: map[string]memoryWindow{}, now: c.Now}
}

func reportN(h *Handler, n int, err func(i int) error) {
	for i := range n {
		h.Report(context.Background(), err(i))
	}
}

// Source: tests/Foundation/FoundationExceptionsHandlerTest.php
// testItDoesNotThrottleExceptionsByDefault, …WhenNullReturned,
// …WhenUnlimitedLimit.
func TestThrottleUsingDefaultsToUnlimited(t *testing.T) {
	for name, fn := range map[string]func(context.Context, error) Throttle{
		"no callback": nil,
		"null":        func(context.Context, error) Throttle { return Throttle{} },
		"unlimited":   func(context.Context, error) Throttle { return Unlimited() },
	} {
		rec := &recorder{}
		h := NewHandler(rec)
		if fn != nil {
			ThrottleUsing(h, fn)
		}
		reportN(h, 10, func(int) error { return stderrors.New("boom") })
		if rec.count() != 10 {
			t.Errorf("%s: reported %d, want 10", name, rec.count())
		}
	}
}

// Source: testItCanSampleExceptionsByClass.
func TestThrottleUsingSamplesByType(t *testing.T) {
	rec := &recorder{}
	h := NewHandler(rec)
	seq := []bool{true, false, false, false, false, true, false, false, false, false}
	var mu sync.Mutex
	ThrottleUsing(h, func(context.Context, *runtimeErr) Throttle {
		return Lottery(func() bool {
			mu.Lock()
			defer mu.Unlock()
			r := seq[0]
			seq = seq[1:]
			return r
		})
	})
	var runtime, base int
	Report(h, func(_ context.Context, err error) bool {
		if _, ok := AsType[*runtimeErr](err); ok {
			runtime++
		} else {
			base++
		}
		return false
	})
	for i := range 10 {
		h.Report(context.Background(), stderrors.New("Exception"))
		h.Report(context.Background(), &runtimeErr{msg: "RuntimeException " + string(rune('0'+i))})
	}
	if base != 10 || runtime != 2 {
		t.Fatalf("base=%d runtime=%d, want 10 and 2", base, runtime)
	}
}

// The first callback with a decision wins; others are not asked.
func TestThrottleUsingFirstDecisionWins(t *testing.T) {
	rec := &recorder{}
	h := NewHandler(rec)
	ThrottleUsing(h, func(context.Context, *runtimeErr) Throttle { return Throttle{} })
	ThrottleUsing(h, func(context.Context, error) Throttle { return Lottery(func() bool { return false }) })
	ThrottleUsing(h, func(context.Context, error) Throttle { return Unlimited() })
	h.Report(context.Background(), &runtimeErr{"x"})
	if rec.count() != 0 {
		t.Fatal("second callback's lottery should have dropped the report")
	}
	h2 := NewHandler(rec)
	ThrottleUsing(h2, func(context.Context, error) Throttle { return Lottery(nil) })
	h2.Report(context.Background(), &runtimeErr{"x"})
	if rec.count() != 0 {
		t.Fatal("a lottery without a function never wins")
	}
}

func TestOdds(t *testing.T) {
	if Odds(0, 10).win() || Odds(1, 0).win() {
		t.Fatal("zero chances must never win")
	}
	if !Odds(10, 10).win() {
		t.Fatal("certain odds must win")
	}
}

// Source: testItRescuesExceptionsWhileThrottlingAndReports.
func TestThrottleUsingPanicReports(t *testing.T) {
	rec := &recorder{}
	h := NewHandler(rec)
	ThrottleUsing(h, func(context.Context, error) Throttle {
		panic("Something went wrong in the throttle method.")
	})
	h.Report(context.Background(), stderrors.New("Something in the app went wrong."))
	if rec.count() != 1 || rec.entries[0].msg != "Something in the app went wrong." {
		t.Fatalf("entries = %+v", rec.entries)
	}
}

// Source: testItRescuesExceptionsIfThereIsAnIssueResolvingTheRateLimiter.
func TestThrottleUsingLimiterResolveErrorReports(t *testing.T) {
	rec := &recorder{}
	h := NewHandler(rec)
	ThrottleUsing(h, func(context.Context, error) Throttle { return PerDay(1) })
	resolved := false
	h.UseRateLimiter(func() (RateLimiter, error) {
		resolved = true
		return nil, stderrors.New("Error resolving rate limiter.")
	})
	h.Report(context.Background(), stderrors.New("Something in the app went wrong."))
	if !resolved || rec.count() != 1 {
		t.Fatalf("resolved=%v reported=%d", resolved, rec.count())
	}
}

// Source: testItRescuesExceptionsIfThereIsAnIssueWithTheRateLimiter.
func TestThrottleUsingLimiterErrorReports(t *testing.T) {
	rec := &recorder{}
	h := NewHandler(rec)
	ThrottleUsing(h, func(context.Context, error) Throttle { return PerDay(1) })
	l := &countingLimiter{err: stderrors.New("Unable to connect to Redis.")}
	h.UseRateLimiter(func() (RateLimiter, error) { return l, nil })
	h.Report(context.Background(), stderrors.New("Something in the app went wrong."))
	if l.attempted != 1 || rec.count() != 1 {
		t.Fatalf("attempted=%d reported=%d", l.attempted, rec.count())
	}
}

// Source: testItCanRateLimitExceptions.
func TestThrottleUsingRateLimits(t *testing.T) {
	rec := &recorder{}
	h := NewHandler(rec)
	ThrottleUsing(h, func(context.Context, error) Throttle { return PerMinute(7) })
	clock := &fakeClock{now: time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)}
	l := &countingLimiter{inner: memoryLimiterAt(clock)}
	h.UseRateLimiter(func() (RateLimiter, error) { return l, nil })
	err := func(int) error { return stderrors.New("Something in the app went wrong.") }

	reportN(h, 100, err)
	if l.attempted != 100 || rec.count() != 7 {
		t.Fatalf("attempted=%d reported=%d, want 100 and 7", l.attempted, rec.count())
	}
	clock.set(clock.Now().Add(time.Minute))
	reportN(h, 100, err)
	if l.attempted != 200 || rec.count() != 14 {
		t.Fatalf("attempted=%d reported=%d, want 200 and 14", l.attempted, rec.count())
	}
	// The key is the prefix and the error's type, hashed to 32 hex digits.
	if k := l.keys[0]; len(k) != 32 || strings.Contains(k, ":") {
		t.Fatalf("key = %q, want a 128-bit hex hash", k)
	}
}

// Source: testRateLimitExpiresOnBoundary.
func TestThrottleUsingRateLimitBoundary(t *testing.T) {
	rec := &recorder{}
	h := NewHandler(rec)
	ThrottleUsing(h, func(context.Context, error) Throttle { return PerMinute(1) })
	clock := &fakeClock{}
	l := &countingLimiter{inner: memoryLimiterAt(clock)}
	h.UseRateLimiter(func() (RateLimiter, error) { return l, nil })
	at := func(s string) {
		tm, err := time.Parse("2006-01-02 15:04:05.000", s)
		if err != nil {
			t.Fatal(err)
		}
		clock.set(tm)
	}
	at("2000-01-01 00:00:00.000")
	h.Report(context.Background(), stderrors.New("Something in the app went wrong 1."))
	at("2000-01-01 00:00:59.999")
	h.Report(context.Background(), stderrors.New("Something in the app went wrong 1."))
	if l.attempted != 2 || rec.count() != 1 {
		t.Fatalf("attempted=%d reported=%d, want 2 and 1", l.attempted, rec.count())
	}
	at("2000-01-01 00:01:00.000")
	h.Report(context.Background(), stderrors.New("Something in the app went wrong 2."))
	at("2000-01-01 00:01:59.999")
	h.Report(context.Background(), stderrors.New("Something in the app went wrong 2."))
	if l.attempted != 4 || rec.count() != 2 || rec.entries[1].msg != "Something in the app went wrong 2." {
		t.Fatalf("attempted=%d reported=%d", l.attempted, rec.count())
	}
}

// Keys: By overrides the default; HashThrottleKeys(false) keeps them readable.
func TestThrottleKeys(t *testing.T) {
	h := NewHandler(&recorder{})
	h.HashThrottleKeys(false)
	l := &countingLimiter{inner: memoryLimiterAt(&fakeClock{})}
	h.UseRateLimiter(func() (RateLimiter, error) { return l, nil })
	ThrottleUsing(h, func(context.Context, *runtimeErr) Throttle { return PerHour(1).By("custom") })
	ThrottleUsing(h, func(context.Context, error) Throttle { return PerSecond(1) })
	h.Report(context.Background(), &runtimeErr{"x"})
	h.Report(context.Background(), &customErr{"y"})
	want := []string{"custom", ThrottleKeyPrefix + "*errors.customErr"}
	if len(l.keys) != 2 || l.keys[0] != want[0] || l.keys[1] != want[1] {
		t.Fatalf("keys = %v, want %v", l.keys, want)
	}
}

// Without UseRateLimiter, limits are counted in memory.
func TestThrottleUsingDefaultLimiter(t *testing.T) {
	rec := &recorder{}
	h := NewHandler(rec)
	ThrottleUsing(h, func(context.Context, error) Throttle { return RateLimit(3, time.Hour) })
	reportN(h, 10, func(int) error { return stderrors.New("x") })
	if rec.count() != 3 {
		t.Fatalf("reported %d, want 3", rec.count())
	}
}

func TestMemoryLimiterPrunesExpired(t *testing.T) {
	clock := &fakeClock{now: time.Unix(0, 0)}
	l := memoryLimiterAt(clock)
	for i := range 1024 {
		_, _ = l.Attempt(context.Background(), string(rune(i+256)), 1, time.Second, func() error { return nil })
	}
	clock.set(clock.Now().Add(time.Minute))
	_, _ = l.Attempt(context.Background(), "new", 1, time.Second, func() error { return nil })
	if len(l.hits) != 1 {
		t.Fatalf("hits = %d, want 1 after pruning", len(l.hits))
	}
}
