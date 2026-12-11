package ratelimit

import (
	"context"
	stderrors "errors"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/cache"
)

// Source: CacheRateLimiterTest::testTooManyAttemptsReturnTrueIfAlreadyLockedOut,
// testHitProperlyIncrementsAttemptCount, testIncrementProperlyIncrementsAttemptCount,
// testDecrementProperlyDecrementsAttemptCount, testRetriesLeftReturnsCorrectCount,
// testRemainingIsNotNegative, testClearClearsTheCacheKeys,
// testAvailableInReturnsPositiveValues: the limiter over a cache store,
// with the source's keys and values.
func TestCacheStoreCounting(t *testing.T) {
	ctx, clock := fakeCtx()
	c := cache.NewMemory()
	rl := New(NewCacheStore(c))

	hits, err := rl.Hit(ctx, "key", time.Minute)
	if err != nil || hits != 1 {
		t.Fatalf("hit = %d %v", hits, err)
	}
	if v, ok, _ := c.Get(ctx, "key"); !ok || string(v) != "1" {
		t.Errorf("counter = %q %v", v, ok)
	}
	if v, ok, _ := c.Get(ctx, "key:timer"); !ok || string(v) != strconv.FormatInt(epoch.Add(time.Minute).Unix(), 10) {
		t.Errorf("timer = %q %v", v, ok)
	}
	if n, _ := rl.Increment(ctx, "key", time.Minute, 5); n != 6 {
		t.Errorf("increment = %d", n)
	}
	if n, _ := rl.Decrement(ctx, "key", time.Minute, 2); n != 4 {
		t.Errorf("decrement = %d", n)
	}
	if over, _ := rl.TooManyAttempts(ctx, "key", 4); !over {
		t.Error("not locked out at the limit")
	}
	if left, _ := rl.RetriesLeft(ctx, "key", 5); left != 1 {
		t.Errorf("retries left = %d", left)
	}
	if left, _ := rl.Remaining(ctx, "key", 2); left != 0 {
		t.Errorf("remaining = %d", left)
	}
	clock.Travel(20 * time.Second)
	if in, _ := rl.AvailableIn(ctx, "key"); in != 40*time.Second {
		t.Errorf("available in = %v", in)
	}
	if err := rl.Clear(ctx, "key"); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"key", "key:timer"} {
		if _, ok, _ := c.Get(ctx, k); ok {
			t.Errorf("%s left after Clear", k)
		}
	}

	// The window ends with the timer: the next hit starts again at 1.
	_, _ = rl.Hit(ctx, "w", time.Minute)
	_, _ = rl.Hit(ctx, "w", time.Minute)
	clock.Travel(time.Minute)
	if n, _ := rl.Attempts(ctx, "w"); n != 0 {
		t.Errorf("attempts after the window = %d", n)
	}
	if n, _ := rl.Hit(ctx, "w", time.Minute); n != 1 {
		t.Errorf("hit after the window = %d", n)
	}
}

// Source: RateLimiter::tooManyAttempts: a counter whose timer is gone
// belongs to no window and is reset; RateLimiter::increment: a counter
// that expired between add and increment is stored with the window's
// expiry.
func TestCacheStoreOrphans(t *testing.T) {
	ctx, _ := fakeCtx()
	c := cache.NewMemory()
	s := NewCacheStore(c)
	_ = c.Put(ctx, "orphan", []byte("9"), time.Minute)
	if over, _ := New(s).TooManyAttempts(ctx, "orphan", 1); over {
		t.Error("orphan counter limited")
	}
	if _, ok, _ := c.Get(ctx, "orphan"); ok {
		t.Error("orphan counter not reset")
	}

	// Add finds the counter, Increment finds it gone: Put restores the
	// expiry.
	vanishing := &vanishOnIncrement{Memory: cache.NewMemory()}
	vs := NewCacheStore(vanishing)
	_ = vanishing.Put(ctx, "k", []byte("4"), time.Minute)
	if n, _, err := vs.Increment(ctx, "k", 1, time.Minute); n != 1 || err != nil {
		t.Fatalf("increment = %d %v", n, err)
	}
	if !vanishing.put {
		t.Error("counter not stored again")
	}
	if vs.Cache() != Cache(vanishing) {
		t.Error("Cache()")
	}

	// Foreign values count as nothing.
	_ = c.Put(ctx, "f:timer", []byte("soon"), time.Minute)
	if n, at, err := s.Get(ctx, "f"); n != 0 || !at.IsZero() || err != nil {
		t.Errorf("foreign timer = %d %v %v", n, at, err)
	}
	_ = c.Put(ctx, "g:timer", []byte(strconv.FormatInt(epoch.Add(time.Minute).Unix(), 10)), time.Minute)
	_ = c.Put(ctx, "g", []byte("many"), time.Minute)
	if n, _, err := s.Get(ctx, "g"); n != 0 || err != nil {
		t.Errorf("foreign counter = %d %v", n, err)
	}
}

type vanishOnIncrement struct {
	*cache.Memory
	put    bool
	putErr error
}

func (v *vanishOnIncrement) Increment(ctx context.Context, key string, by int64) (int64, error) {
	_, _ = v.Forget(ctx, key)
	return v.Memory.Increment(ctx, key, by)
}

func (v *vanishOnIncrement) Put(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	v.put = true
	if v.putErr != nil {
		return v.putErr
	}
	return v.Memory.Put(ctx, key, value, ttl)
}

// Source: CacheRateLimiterTest::testKeysAreSanitizedFromUnicodeCharacters,
// testKeyIsSanitizedOnlyOnce.
func TestCleanKey(t *testing.T) {
	cases := map[string]string{
		"john":           "john",
		"jôhn":           "john",
		"a&b<c>\"d\"":    "aablcgqdq",
		"john'doe":       "john&#039;doe",
		"x²":             "x&sup2;",
		"€uro":           "euro",
		"bad\xffbyte":    "bad�byte",
		"192.168.0.1|/a": "192.168.0.1|/a",
	}
	for in, want := range cases {
		if got := CleanKey(in); got != want {
			t.Errorf("CleanKey(%q) = %q, want %q", in, got, want)
		}
	}

	ctx, _ := fakeCtx()
	c := cache.NewMemory()
	rl := New(NewCacheStore(c))
	_ = c.Put(ctx, "john", []byte("1"), time.Minute)
	_ = c.Put(ctx, "john:timer", []byte(strconv.FormatInt(epoch.Add(time.Minute).Unix(), 10)), time.Minute)
	if over, _ := rl.TooManyAttempts(ctx, "jôhn", 1); !over {
		t.Error("unicode key not sanitized")
	}
	clean := CleanKey("john'doe")
	_ = c.Put(ctx, clean, []byte("1"), time.Minute)
	_ = c.Put(ctx, clean+":timer", []byte(strconv.FormatInt(epoch.Add(time.Minute).Unix(), 10)), time.Minute)
	if over, _ := rl.TooManyAttempts(ctx, "john'doe", 1); !over {
		t.Error("key sanitized twice")
	}
}

type failCache struct {
	*cache.Memory
	failOn string
	err    error
}

func (f failCache) Get(ctx context.Context, key string) ([]byte, bool, error) {
	if f.failOn == "get" || f.failOn == "get:"+key {
		return nil, false, f.err
	}
	return f.Memory.Get(ctx, key)
}

func (f failCache) Add(ctx context.Context, key string, v []byte, ttl time.Duration) (bool, error) {
	if f.failOn == "add:"+key {
		return false, f.err
	}
	return f.Memory.Add(ctx, key, v, ttl)
}

func (f failCache) Put(ctx context.Context, key string, v []byte, ttl time.Duration) error {
	if f.failOn == "put" {
		return f.err
	}
	return f.Memory.Put(ctx, key, v, ttl)
}

func (f failCache) Increment(ctx context.Context, key string, by int64) (int64, error) {
	if f.failOn == "increment" {
		return 0, f.err
	}
	return f.Memory.Increment(ctx, key, by)
}

func (f failCache) Forget(ctx context.Context, key string) (bool, error) {
	if f.failOn == "forget:"+key {
		return false, f.err
	}
	return f.Memory.Forget(ctx, key)
}

func TestCacheStoreErrors(t *testing.T) {
	boom := stderrors.New("cache down")
	ctx, _ := fakeCtx()
	for _, on := range []string{"add:k:timer", "add:k", "increment", "get:k:timer"} {
		s := NewCacheStore(failCache{cache.NewMemory(), on, boom})
		if _, _, err := s.Increment(ctx, "k", 1, time.Minute); !stderrors.Is(err, boom) {
			t.Errorf("increment with %s failing: %v", on, err)
		}
	}
	// The re-put after a vanished counter fails.
	m := cache.NewMemory()
	_ = m.Put(ctx, "k", []byte("4"), time.Minute)
	if _, _, err := NewCacheStore(&vanishOnIncrement{Memory: m, putErr: boom}).Increment(ctx, "k", 1, time.Minute); !stderrors.Is(err, boom) {
		t.Errorf("failing re-put: %v", err)
	}

	for _, on := range []string{"get:k:timer", "get:k"} {
		m := cache.NewMemory()
		_, _, _ = NewCacheStore(m).Increment(ctx, "k", 1, time.Minute)
		if _, _, err := NewCacheStore(failCache{m, on, boom}).Get(ctx, "k"); !stderrors.Is(err, boom) {
			t.Errorf("get with %s failing: %v", on, err)
		}
	}
	for _, on := range []string{"forget:k", "forget:k:timer"} {
		if err := NewCacheStore(failCache{cache.NewMemory(), on, boom}).Forget(ctx, "k"); !stderrors.Is(err, boom) {
			t.Errorf("forget with %s failing: %v", on, err)
		}
	}
	// An orphan that cannot be removed.
	orphan := cache.NewMemory()
	_ = orphan.Put(ctx, "o", []byte("1"), time.Minute)
	if _, _, err := NewCacheStore(failCache{orphan, "forget:o", boom}).Get(ctx, "o"); !stderrors.Is(err, boom) {
		t.Errorf("orphan forget: %v", err)
	}
}

// Lazy resolves once, retries after an error and is safe for concurrent
// first use.
func TestLazyStore(t *testing.T) {
	boom := stderrors.New("not yet")
	var calls atomic.Int32
	fail := true
	var mu sync.Mutex
	l := Lazy(func() (Store, error) {
		calls.Add(1)
		mu.Lock()
		defer mu.Unlock()
		if fail {
			return nil, boom
		}
		return NewMemoryStore(), nil
	})
	ctx := context.Background()
	if _, _, err := l.Increment(ctx, "k", 1, time.Minute); !stderrors.Is(err, boom) {
		t.Errorf("increment = %v", err)
	}
	if _, _, err := l.Get(ctx, "k"); !stderrors.Is(err, boom) {
		t.Errorf("get = %v", err)
	}
	if err := l.Forget(ctx, "k"); !stderrors.Is(err, boom) {
		t.Errorf("forget = %v", err)
	}
	mu.Lock()
	fail = false
	mu.Unlock()
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { _, _, _ = l.Increment(ctx, "k", 1, time.Minute) })
	}
	wg.Wait()
	if n, _, _ := l.Get(ctx, "k"); n != 8 {
		t.Errorf("hits = %d", n)
	}
	if err := l.Forget(ctx, "k"); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 4 {
		t.Errorf("resolved %d times, want 3 failures and 1 success", calls.Load())
	}
}

func BenchmarkCacheStoreHit(b *testing.B) {
	ctx := context.Background()
	rl := New(NewCacheStore(cache.NewMemory()))
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			_, _ = rl.Hit(ctx, "bench", time.Hour)
		}
	})
}
