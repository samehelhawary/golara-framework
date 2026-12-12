package ratelimit

import (
	"context"
	stderrors "errors"
	"math"
	stdhttp "net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/internal/httpkit"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

var httpKit = httpkit.Load[*http.Ctx, http.RouteInfo, http.Session]()

var epoch = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func fakeCtx() (context.Context, *chrono.Fake) {
	f := chrono.NewFake(epoch)
	return chrono.WithClock(context.Background(), f), f
}

func TestLimitConstructors(t *testing.T) {
	cases := []struct {
		l     Limit
		max   int
		decay time.Duration
	}{
		{PerSecond(5), 5, time.Second},
		{PerSecond(5, 3), 5, 3 * time.Second},
		{PerMinute(60), 60, time.Minute},
		{PerMinute(60, 2), 60, 2 * time.Minute},
		{PerMinutes(5, 10), 10, 5 * time.Minute},
		{PerHour(100), 100, time.Hour},
		{PerHour(100, 2), 100, 2 * time.Hour},
		{PerDay(1000), 1000, 24 * time.Hour},
		{PerDay(1000, 7), 1000, 7 * 24 * time.Hour},
		{NewLimit("k", 3, 10*time.Second), 3, 10 * time.Second},
	}
	for i, tc := range cases {
		if tc.l.MaxAttempts != tc.max || tc.l.Decay != tc.decay || tc.l.Unlimited() {
			t.Errorf("case %d: got %+v", i, tc.l)
		}
	}
	n := None()
	if !n.Unlimited() || n.MaxAttempts != math.MaxInt {
		t.Errorf("None = %+v", n)
	}
}

func TestLimitBuilders(t *testing.T) {
	base := PerMinute(10)
	l := base.By("user:1").After(func(s int) bool { return s >= 400 }).
		Response(func(c *http.Ctx, h stdhttp.Header) error { return nil })
	if base.Key != "" || base.AfterFunc != nil {
		t.Fatal("builders must not modify the receiver")
	}
	if l.Key != "user:1" || l.AfterFunc == nil || l.ResponseFunc == nil || !l.AfterFunc(422) {
		t.Fatalf("builders: %+v", l)
	}
	if got := l.FallbackKey(); got != "user:1:attempts:10:decay:60" {
		t.Errorf("FallbackKey = %q", got)
	}
	if got := PerSecond(3).FallbackKey(); got != "attempts:3:decay:1" {
		t.Errorf("FallbackKey without key = %q", got)
	}
}

func TestLimiterCounting(t *testing.T) {
	ctx, clock := fakeCtx()
	rl := New(NewMemoryStore())
	if rl.Store() == nil {
		t.Fatal("Store is nil")
	}
	for i := 1; i <= 3; i++ {
		n, err := rl.Hit(ctx, "k", time.Minute)
		if err != nil || n != i {
			t.Fatalf("hit %d = %d, %v", i, n, err)
		}
	}
	if n, _ := rl.Attempts(ctx, "k"); n != 3 {
		t.Errorf("Attempts = %d", n)
	}
	if r, _ := rl.Remaining(ctx, "k", 5); r != 2 {
		t.Errorf("Remaining = %d", r)
	}
	if r, _ := rl.RetriesLeft(ctx, "k", 2); r != 0 {
		t.Errorf("RetriesLeft never goes negative, got %d", r)
	}
	if tm, _ := rl.TooManyAttempts(ctx, "k", 3); !tm {
		t.Error("TooManyAttempts at limit should be true")
	}
	if tm, _ := rl.TooManyAttempts(ctx, "k", 4); tm {
		t.Error("TooManyAttempts below limit should be false")
	}
	if d, _ := rl.AvailableIn(ctx, "k"); d != time.Minute {
		t.Errorf("AvailableIn = %v", d)
	}
	clock.Travel(20*time.Second + 500*time.Millisecond)
	if d, _ := rl.AvailableIn(ctx, "k"); d != 40*time.Second {
		t.Errorf("AvailableIn rounds up to whole seconds, got %v", d)
	}
	if n, _ := rl.Decrement(ctx, "k", time.Minute, 2); n != 1 {
		t.Errorf("Decrement = %d", n)
	}
	if n, _ := rl.Increment(ctx, "k", time.Minute, 5); n != 6 {
		t.Errorf("Increment = %d", n)
	}
	// The window ends 60s after the first hit, whatever happened since.
	clock.Travel(40 * time.Second)
	if n, _ := rl.Attempts(ctx, "k"); n != 0 {
		t.Errorf("expired window still counts %d", n)
	}
	if d, _ := rl.AvailableIn(ctx, "k"); d != 0 {
		t.Errorf("AvailableIn after expiry = %v", d)
	}
	if tm, _ := rl.TooManyAttempts(ctx, "k", 1); tm {
		t.Error("expired window must not limit")
	}
	if n, _ := rl.Hit(ctx, "k", time.Minute); n != 1 {
		t.Errorf("hit after expiry starts a new window, got %d", n)
	}
}

func TestLimiterResetAndClear(t *testing.T) {
	ctx, _ := fakeCtx()
	rl := New(NewMemoryStore())
	_, _ = rl.Hit(ctx, "a", time.Minute)
	_, _ = rl.Hit(ctx, "b", time.Minute)
	if err := rl.ResetAttempts(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	if err := rl.Clear(ctx, "b"); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"a", "b"} {
		if n, _ := rl.Attempts(ctx, k); n != 0 {
			t.Errorf("%s still has %d attempts", k, n)
		}
	}
}

func TestAttempt(t *testing.T) {
	ctx, _ := fakeCtx()
	rl := New(NewMemoryStore())
	calls := 0
	boom := stderrors.New("boom")
	for i := range 3 {
		ran, err := rl.Attempt(ctx, "send", 2, time.Minute, func() error {
			calls++
			if calls == 2 {
				return boom
			}
			return nil
		})
		switch i {
		case 0:
			if !ran || err != nil {
				t.Errorf("attempt 1: %v %v", ran, err)
			}
		case 1:
			if !ran || !stderrors.Is(err, boom) {
				t.Errorf("attempt 2 should run and return the callback error: %v %v", ran, err)
			}
		case 2:
			if ran || err != nil {
				t.Errorf("attempt 3 should be limited: %v %v", ran, err)
			}
		}
	}
	if calls != 2 {
		t.Errorf("callback ran %d times", calls)
	}
}

type failStore struct{ err error }

func (f failStore) Increment(context.Context, string, int, time.Duration) (int, time.Time, error) {
	return 0, time.Time{}, f.err
}
func (f failStore) Get(context.Context, string) (int, time.Time, error) {
	return 0, time.Time{}, f.err
}
func (f failStore) Forget(context.Context, string) error { return f.err }

func TestStoreErrorsPropagate(t *testing.T) {
	boom := stderrors.New("store down")
	rl := New(failStore{boom})
	ctx := context.Background()
	if _, err := rl.TooManyAttempts(ctx, "k", 1); !stderrors.Is(err, boom) {
		t.Error("TooManyAttempts")
	}
	if ran, err := rl.Attempt(ctx, "k", 1, time.Second, func() error { return nil }); ran || !stderrors.Is(err, boom) {
		t.Error("Attempt")
	}
	if _, err := rl.AvailableIn(ctx, "k"); !stderrors.Is(err, boom) {
		t.Error("AvailableIn")
	}
	if _, err := rl.Remaining(ctx, "k", 1); !stderrors.Is(err, boom) {
		t.Error("Remaining")
	}

	// A store that reads but cannot write: fn runs, the hit error is returned.
	rl = New(hitFails{NewMemoryStore(), boom})
	if ran, err := rl.Attempt(ctx, "k", 1, time.Second, func() error { return nil }); !ran || !stderrors.Is(err, boom) {
		t.Errorf("Attempt with failing hit: %v %v", ran, err)
	}
}

type hitFails struct {
	*MemoryStore
	err error
}

func (h hitFails) Increment(context.Context, string, int, time.Duration) (int, time.Time, error) {
	return 0, time.Time{}, h.err
}

func TestNamedLimiters(t *testing.T) {
	rl := New(NewMemoryStore())
	if _, ok := rl.Limiter("api"); ok {
		t.Fatal("unknown limiter found")
	}
	rl.For("api", func(c *http.Ctx) []Limit {
		return []Limit{PerMinute(60).By("x"), PerDay(1000).By("x"), PerSecond(1).By("y")}
	})
	rl.For("nil", nil)
	if _, ok := rl.Limiter("nil"); ok {
		t.Error("nil limiter should not resolve")
	}
	fn, ok := rl.Limiter("api")
	if !ok {
		t.Fatal("api limiter missing")
	}
	c := httpKit.Acquire(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
	defer httpKit.Release(c)
	got := fn(c)
	want := []string{"x:attempts:60:decay:60", "x:attempts:1000:decay:86400", "y"}
	for i, l := range got {
		if l.Key != want[i] {
			t.Errorf("limit %d key = %q, want %q", i, l.Key, want[i])
		}
	}
	rl.For("one", func(*http.Ctx) []Limit { return []Limit{PerMinute(1).By("z")} })
	one, _ := rl.Limiter("one")
	if got := one(c); len(got) != 1 || got[0].Key != "z" {
		t.Errorf("single limit = %+v", got)
	}
}

func TestMemoryStoreSweepsExpired(t *testing.T) {
	ctx, clock := fakeCtx()
	s := NewMemoryStore()
	for i := range 4096 {
		_, _, _ = s.Increment(ctx, "old"+strconv.Itoa(i), 1, time.Second)
	}
	clock.Travel(2 * time.Second)
	for i := range 4096 {
		_, _, _ = s.Increment(ctx, "new"+strconv.Itoa(i), 1, time.Minute)
	}
	if n := s.Len(); n >= 6000 {
		t.Errorf("expired windows were not swept: %d", n)
	}
}

func TestMemoryStoreConcurrent(t *testing.T) {
	ctx := context.Background()
	s := NewMemoryStore()
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			for range 1000 {
				_, _, _ = s.Increment(ctx, "shared", 1, time.Hour)
			}
		})
	}
	wg.Wait()
	if n, _, _ := s.Get(ctx, "shared"); n != 16000 {
		t.Errorf("hits = %d, want 16000", n)
	}
}

func BenchmarkLimiterHit(b *testing.B) {
	ctx := context.Background()
	rl := New(NewMemoryStore())
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			_, _ = rl.Hit(ctx, "bench", time.Hour)
		}
	})
}
