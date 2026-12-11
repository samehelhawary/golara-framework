package cache

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/concurrency"
	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// clockCtx returns a context on a fake clock, and the clock.
func clockCtx() (context.Context, *chrono.Fake) {
	clock := chrono.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	return chrono.WithClock(context.Background(), clock), clock
}

// plainStore hides every optional interface of a store: no locks, tags
// or lock flushing.
type plainStore struct{ Store }

// errStore fails every operation.
type errStore struct{ plainStore }

var errBoom = errors.New("boom")

func (errStore) Get(context.Context, string) ([]byte, bool, error) { return nil, false, errBoom }
func (errStore) Many(context.Context, []string) (map[string][]byte, error) {
	return nil, errBoom
}
func (errStore) Put(context.Context, string, []byte, time.Duration) error { return errBoom }
func (errStore) PutMany(context.Context, map[string][]byte, time.Duration) error {
	return errBoom
}
func (errStore) Add(context.Context, string, []byte, time.Duration) (bool, error) {
	return false, errBoom
}
func (errStore) Forget(context.Context, string) (bool, error)            { return false, errBoom }
func (errStore) Increment(context.Context, string, int64) (int64, error) { return 0, errBoom }
func (errStore) Decrement(context.Context, string, int64) (int64, error) { return 0, errBoom }
func (errStore) Forever(context.Context, string, []byte) error           { return errBoom }
func (errStore) Touch(context.Context, string, time.Duration) (bool, error) {
	return false, errBoom
}
func (errStore) Flush(context.Context) error { return errBoom }

func value(ctx context.Context, t *testing.T, r *Repository, key string) (string, bool) {
	t.Helper()
	v, ok, err := r.Get(ctx, key)
	check(t, err)
	return string(v), ok
}

// Source: CacheRepositoryTest.
func TestRepositoryBasics(t *testing.T) {
	ctx, clock := clockCtx()
	r := NewRepository(NewMemory(), WithName("array"))
	if r.Name() != "array" || r.DefaultTTL() != DefaultTTL || r.TagSet() != nil {
		t.Error("accessors")
	}
	if _, ok := r.Codec().(JSONCodec); !ok {
		t.Error("default codec")
	}
	if NewRepository(Null{}, WithDefaultTTL(time.Minute)).DefaultTTL() != time.Minute {
		t.Error("testSettingDefaultCacheTime")
	}

	// testGetReturnsValueFromCache / testDefaultValueIsReturned / testHasMethod / testMissingMethod.
	if _, ok := value(ctx, t, r, "foo"); ok {
		t.Error("missing key found")
	}
	check(t, r.Put(ctx, "foo", []byte("bar"), time.Minute))
	if v, ok := value(ctx, t, r, "foo"); !ok || v != "bar" {
		t.Errorf("Get = %q %v", v, ok)
	}
	want(t, yes(t)(r.Has(ctx, "foo")), true, "has")
	want(t, yes(t)(r.Missing(ctx, "foo")), false, "missing")
	want(t, yes(t)(r.Missing(ctx, "nope")), true, "missing nope")
	if v, err := GetOr(ctx, r, "nope", "default"); err != nil || v != "default" {
		t.Errorf("GetOr = %q %v", v, err)
	}

	// testGetReturnsMultipleValuesFromCacheWhenGivenAnArray / testGettingMultipleValuesFromCache.
	got, err := r.Many(ctx, []string{"foo", "nope"})
	check(t, err)
	if len(got) != 1 || string(got["foo"]) != "bar" {
		t.Errorf("Many = %q", got)
	}

	// Pull.
	v, ok, err := r.Pull(ctx, "foo")
	if err != nil || !ok || string(v) != "bar" {
		t.Errorf("Pull = %q %v %v", v, ok, err)
	}
	want(t, yes(t)(r.Has(ctx, "foo")), false, "has after pull")

	// testPutWithNullTTLRemembersItemForever / testPutWithDatetimeInPastOrZeroSecondsRemovesOldItem.
	check(t, r.Put(ctx, "f", []byte("v"), NoExpiry))
	clock.Travel(1000 * time.Hour)
	if _, ok := value(ctx, t, r, "f"); !ok {
		t.Error("NoExpiry value expired")
	}
	check(t, r.Put(ctx, "f", []byte("v"), 0))
	if _, ok := value(ctx, t, r, "f"); ok {
		t.Error("zero ttl did not remove the key")
	}
	check(t, r.Put(ctx, "f", []byte("v"), time.Minute))
	check(t, r.Put(ctx, "f", []byte("v"), -time.Second))
	if _, ok := value(ctx, t, r, "f"); ok {
		t.Error("past ttl did not remove the key")
	}

	// testPuttingMultipleItemsInCache / testPutManyWithNullTTLRemembersItemsForever.
	check(t, r.PutMany(ctx, map[string][]byte{"a": []byte("1"), "b": []byte("2")}, time.Minute))
	check(t, r.PutMany(ctx, map[string][]byte{"c": []byte("3")}, NoExpiry))
	clock.Travel(2 * time.Minute)
	got, _ = r.Many(ctx, []string{"a", "b", "c"})
	if len(got) != 1 || string(got["c"]) != "3" {
		t.Errorf("after expiry Many = %q", got)
	}
	check(t, r.PutMany(ctx, map[string][]byte{"c": []byte("3")}, 0))
	want(t, yes(t)(r.Has(ctx, "c")), false, "PutMany zero ttl removes")

	// testAddWithNullTTLRemembersItemForever / testAddWithDatetimeInPastOrZeroSecondsReturnsImmediately.
	want(t, yes(t)(r.Add(ctx, "add", []byte("1"), 0)), false, "add zero ttl")
	want(t, yes(t)(r.Add(ctx, "add", []byte("1"), NoExpiry)), true, "add forever")
	want(t, yes(t)(r.Add(ctx, "add", []byte("2"), time.Minute)), false, "add existing")
	want(t, yes(t)(r.Add(ctx, "add2", []byte("2"), time.Minute)), true, "add")

	// Increment / Decrement / Forever.
	if n := num(t)(r.Increment(ctx, "n", 3)); n != 3 {
		t.Errorf("increment = %d", n)
	}
	if n := num(t)(r.Decrement(ctx, "n", 1)); n != 2 {
		t.Errorf("decrement = %d", n)
	}
	check(t, r.Forever(ctx, "fv", []byte("x")))

	// testTouchWithSecondsTtlCorrectlyProxiesToStore / testTouchWithDatetimeInPastOrZeroSecondsRemovesOldItem.
	want(t, yes(t)(r.Touch(ctx, "fv", time.Second)), true, "touch")
	clock.Travel(2 * time.Second)
	want(t, yes(t)(r.Has(ctx, "fv")), false, "touched key expired")
	check(t, r.Forever(ctx, "fv", []byte("x")))
	want(t, yes(t)(r.Touch(ctx, "fv", NoExpiry)), true, "touch forever")
	want(t, yes(t)(r.Touch(ctx, "nope", NoExpiry)), false, "touch missing")
	want(t, yes(t)(r.Touch(ctx, "fv", 0)), true, "touch zero removes")
	want(t, yes(t)(r.Has(ctx, "fv")), false, "after touch zero")

	// testForgettingCacheKey / testRemovingMultipleKeys / testRemovingMultipleKeysFailsIfOneFails.
	want(t, yes(t)(r.ForgetMany(ctx, "add", "add2")), true, "forget many")
	check(t, r.Put(ctx, "a", []byte("1"), time.Minute))
	want(t, yes(t)(r.ForgetMany(ctx, "a", "nope")), false, "forget many with a missing key")

	// testClearingWholeCache.
	check(t, r.Put(ctx, "a", []byte("1"), time.Minute))
	check(t, r.Flush(ctx))
	want(t, yes(t)(r.Has(ctx, "a")), false, "after flush")
	if r.Store() == nil {
		t.Error("Store")
	}
}

// Source: CacheRepositoryTest::testAddWithStoreFailureReturnsFalse and the
// failure events of CacheEventsTest.
func TestRepositoryErrors(t *testing.T) {
	ctx := context.Background()
	r := NewRepository(errStore{})
	for name, fn := range map[string]func() error{
		"get":       func() error { _, _, err := r.Get(ctx, "a"); return err },
		"many":      func() error { _, err := r.Many(ctx, []string{"a"}); return err },
		"pull":      func() error { _, _, err := r.Pull(ctx, "a"); return err },
		"put":       func() error { return r.Put(ctx, "a", nil, time.Minute) },
		"put many":  func() error { return r.PutMany(ctx, map[string][]byte{"a": nil}, time.Minute) },
		"put zero":  func() error { return r.Put(ctx, "a", nil, 0) },
		"forever":   func() error { return r.Forever(ctx, "a", nil) },
		"add":       func() error { _, err := r.Add(ctx, "a", nil, time.Minute); return err },
		"increment": func() error { _, err := r.Increment(ctx, "a", 1); return err },
		"decrement": func() error { _, err := r.Decrement(ctx, "a", 1); return err },
		"touch":     func() error { _, err := r.Touch(ctx, "a", time.Minute); return err },
		"forget":    func() error { _, err := r.Forget(ctx, "a"); return err },
		"forget many": func() error {
			_, err := r.ForgetMany(ctx, "a")
			return err
		},
		"flush":    func() error { return r.Flush(ctx) },
		"remember": func() error { _, err := r.Remember(ctx, "a", time.Minute, nil); return err },
		"flexible": func() error {
			_, err := r.Flexible(ctx, "a", time.Second, time.Minute, nil)
			return err
		},
		"typed get": func() error { _, _, err := Get[int](ctx, r, "a"); return err },
		"typed many": func() error {
			_, err := Many[int](ctx, r, "a")
			return err
		},
		"typed pull":     func() error { _, _, err := Pull[int](ctx, r, "a"); return err },
		"typed put":      func() error { return Put(ctx, r, "a", 1, time.Minute) },
		"typed put many": func() error { return PutMany(ctx, r, map[string]int{"a": 1}, time.Minute) },
		"typed add":      func() error { _, err := Add(ctx, r, "a", 1, time.Minute); return err },
		"typed forever":  func() error { return Forever(ctx, r, "a", 1) },
		"typed remember": func() error {
			_, err := Remember(ctx, r, "a", time.Minute, func(context.Context) (int, error) { return 1, nil })
			return err
		},
		"typed flexible": func() error {
			_, err := Flexible(ctx, r, "a", time.Second, time.Minute, func(context.Context) (int, error) { return 1, nil })
			return err
		},
	} {
		if err := fn(); !errors.Is(err, errBoom) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	// testItThrowsExceptionWhenStoreDoesNotSupportTags / …FlushingLocks / locks.
	if _, err := r.Tags("a"); !errors.Is(err, ErrTagsNotSupported) {
		t.Errorf("Tags = %v", err)
	}
	if err := r.FlushLocks(ctx); !errors.Is(err, ErrFlushLocksNotSupported) {
		t.Errorf("FlushLocks = %v", err)
	}
	if _, err := r.Lock("a", 0); !errors.Is(err, ErrLocksNotSupported) {
		t.Errorf("Lock = %v", err)
	}
	if _, err := r.RestoreLock("a", "o"); !errors.Is(err, ErrLocksNotSupported) {
		t.Errorf("RestoreLock = %v", err)
	}
	if err := r.WithoutOverlapping(ctx, "a", 0, 0, nil); !errors.Is(err, ErrLocksNotSupported) {
		t.Errorf("WithoutOverlapping = %v", err)
	}
	// testNonTaggableRepositoryDoesNotSupportTags / testNonFlushableLockRepositoryDoesNotSupportFlushingLocks.
	if r.SupportsTags() || r.SupportsFlushingLocks() {
		t.Error("plain store reports support")
	}
	if err := r.FlushStaleTags(ctx); err != nil {
		t.Errorf("FlushStaleTags on a plain store = %v", err)
	}
	// Values that do not decode.
	m := NewRepository(NewMemory())
	check(t, m.Put(ctx, "s", []byte(`"x"`), time.Minute))
	if _, _, err := Get[int](ctx, m, "s"); err == nil {
		t.Error("decoded a string as int")
	}
	if _, err := GetOr(ctx, m, "s", 3); err == nil {
		t.Error("GetOr decoded a string as int")
	}
	if _, err := Many[int](ctx, m, "s"); err == nil {
		t.Error("Many decoded a string as int")
	}
	if _, _, err := Pull[int](ctx, m, "s"); err == nil {
		t.Error("Pull decoded a string as int")
	}
	if err := Put(ctx, m, "c", make(chan int), time.Minute); err == nil {
		t.Error("encoded a channel")
	}
	if err := PutMany(ctx, m, map[string]chan int{"c": nil}, time.Minute); err == nil {
		t.Error("encoded a channel")
	}
	if _, err := Add(ctx, m, "c", make(chan int), time.Minute); err == nil {
		t.Error("encoded a channel")
	}
	if err := Forever(ctx, m, "c", make(chan int)); err == nil {
		t.Error("encoded a channel")
	}
	if _, err := Remember(ctx, m, "c", time.Minute, func(context.Context) (chan int, error) { return nil, errBoom }); !errors.Is(err, errBoom) {
		t.Errorf("Remember callback error = %v", err)
	}
}

// Source: CacheRepositoryTest::testFlushLocksDelegatesToStore /
// testFlushableLockRepositorySupportsFlushingLocks / testAtomic*.
func TestRepositoryLocks(t *testing.T) {
	ctx := context.Background()
	r := NewRepository(NewMemory())
	if !r.SupportsFlushingLocks() || !r.SupportsTags() {
		t.Error("memory support")
	}
	l, err := r.Lock("job", time.Minute, "me")
	check(t, err)
	want(t, yes(t)(l.Get(ctx)), true, "get")
	rl, err := r.RestoreLock("job", "me")
	check(t, err)
	want(t, yes(t)(rl.IsOwnedByCurrentProcess(ctx)), true, "restored owner")
	check(t, r.FlushLocks(ctx))
	want(t, yes(t)(l.IsLocked(ctx)), false, "after FlushLocks")

	// testAtomicExecutesCallbackAndReturnsResult / testAtomicThrowsOnLockTimeout.
	ran := false
	check(t, r.WithoutOverlapping(ctx, "atomic", time.Minute, time.Second, func(context.Context) error { ran = true; return nil }))
	if !ran {
		t.Error("callback did not run")
	}
	held, _ := r.Lock("busy", time.Minute)
	want(t, yes(t)(held.Get(ctx)), true, "hold")
	held.BetweenBlockedAttemptsSleepFor(time.Millisecond)
	err = r.WithoutOverlapping(ctx, "busy", time.Minute, 20*time.Millisecond, func(context.Context) error { return nil })
	if !errors.Is(err, ErrLockTimeout) {
		t.Errorf("busy = %v", err)
	}
	// testAtomicPassesOwnerToLock.
	check(t, r.WithoutOverlapping(ctx, "owned", time.Minute, time.Second, func(ctx context.Context) error {
		l, _ := r.RestoreLock("owned", "owner-1")
		want(t, yes(t)(l.IsOwnedByCurrentProcess(ctx)), true, "owner passed")
		return nil
	}, "owner-1"))
}

// recorder collects the cache events of a dispatcher.
type recorder struct {
	mu  sync.Mutex
	got []string
}

func (r *recorder) add(s string) {
	r.mu.Lock()
	r.got = append(r.got, s)
	r.mu.Unlock()
}

func (r *recorder) take() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := strings.Join(r.got, " ")
	r.got = nil
	return s
}

func listenAll(d *events.Dispatcher, rec *recorder) {
	tags := func(t []string) string {
		if len(t) == 0 {
			return ""
		}
		return "[" + strings.Join(t, ",") + "]"
	}
	events.Listen(d, func(_ context.Context, e RetrievingKey) error {
		rec.add("retrieving:" + e.Key + tags(e.Tags))
		return nil
	})
	events.Listen(d, func(_ context.Context, e RetrievingManyKeys) error {
		rec.add("retrievingMany:" + strings.Join(e.Keys, ","))
		return nil
	})
	events.Listen(d, func(_ context.Context, e CacheHit) error {
		rec.add("hit:" + e.Key + "=" + string(e.Value) + tags(e.Tags))
		return nil
	})
	events.Listen(d, func(_ context.Context, e CacheMissed) error { rec.add("missed:" + e.Key + tags(e.Tags)); return nil })
	events.Listen(d, func(_ context.Context, e WritingKey) error {
		rec.add(fmt.Sprintf("writing:%s=%s/%d%s", e.Key, e.Value, e.Seconds, tags(e.Tags)))
		return nil
	})
	events.Listen(d, func(_ context.Context, e WritingManyKeys) error {
		keys := append([]string(nil), e.Keys...)
		sort.Strings(keys)
		rec.add(fmt.Sprintf("writingMany:%s/%d", strings.Join(keys, ","), e.Seconds))
		return nil
	})
	events.Listen(d, func(_ context.Context, e KeyWritten) error {
		rec.add(fmt.Sprintf("written:%s/%d%s", e.Key, e.Seconds, tags(e.Tags)))
		return nil
	})
	events.Listen(d, func(_ context.Context, e KeyWriteFailed) error { rec.add("writeFailed:" + e.Key); return nil })
	events.Listen(d, func(_ context.Context, e ForgettingKey) error {
		rec.add("forgetting:" + e.Key + tags(e.Tags))
		return nil
	})
	events.Listen(d, func(_ context.Context, e KeyForgotten) error {
		rec.add("forgotten:" + e.Key + tags(e.Tags))
		return nil
	})
	events.Listen(d, func(_ context.Context, e KeyForgetFailed) error { rec.add("forgetFailed:" + e.Key); return nil })
	events.Listen(d, func(_ context.Context, e CacheFlushing) error { rec.add("flushing" + tags(e.Tags)); return nil })
	events.Listen(d, func(_ context.Context, e CacheFlushed) error {
		rec.add("flushed:" + e.StoreName + tags(e.Tags))
		return nil
	})
	events.Listen(d, func(_ context.Context, e CacheFlushFailed) error { rec.add("flushFailed"); return nil })
	events.Listen(d, func(_ context.Context, e CacheLocksFlushing) error { rec.add("locksFlushing"); return nil })
	events.Listen(d, func(_ context.Context, e CacheLocksFlushed) error { rec.add("locksFlushed"); return nil })
	events.Listen(d, func(_ context.Context, e CacheLocksFlushFailed) error { rec.add("locksFlushFailed"); return nil })
}

// Source: CacheEventsTest.
func TestRepositoryEvents(t *testing.T) {
	ctx := context.Background()
	d := events.New()
	rec := &recorder{}
	listenAll(d, rec)
	r := NewRepository(NewMemory(), WithName("array"), WithEvents(d))
	steps := []struct {
		name string
		run  func()
		want string
	}{
		// testHasTriggersEvents / testGetTriggersEvents.
		{"get miss", func() { _, _, _ = r.Get(ctx, "foo") }, "retrieving:foo missed:foo"},
		// testPutTriggersEvents.
		{"put", func() { _ = r.Put(ctx, "foo", []byte("bar"), time.Minute) }, "writing:foo=bar/60 written:foo/60"},
		{"has", func() { _, _ = r.Has(ctx, "foo") }, "retrieving:foo hit:foo=bar"},
		// testPullTriggersEvents.
		{"pull", func() { _, _, _ = r.Pull(ctx, "foo") }, "retrieving:foo hit:foo=bar forgetting:foo forgotten:foo"},
		// testForeverTriggersEvents.
		{"forever", func() { _ = r.Forever(ctx, "f", []byte("v")) }, "writing:f=v/0 written:f/0"},
		// testRememberTriggersEvents.
		{"remember", func() {
			_, _ = r.Remember(ctx, "rm", time.Minute, func(context.Context) ([]byte, error) { return []byte("x"), nil })
		}, "retrieving:rm missed:rm writing:rm=x/60 written:rm/60"},
		// testRememberForeverTriggersEvents.
		{"remember forever", func() {
			_, _ = r.RememberForever(ctx, "rf", func(context.Context) ([]byte, error) { return []byte("y"), nil })
		}, "retrieving:rf missed:rf writing:rf=y/0 written:rf/0"},
		{"many", func() { _, _ = r.Many(ctx, []string{"f", "zz"}) }, "retrievingMany:f,zz hit:f=v missed:zz"},
		{"put many", func() { _ = r.PutMany(ctx, map[string][]byte{"p1": nil, "p2": nil}, time.Second) }, "writingMany:p1,p2/1 written:p1/1 written:p2/1"},
		// testForgetTriggersEvents / testForgetDoesTriggerFailedEventOnFailure.
		{"forget", func() { _, _ = r.Forget(ctx, "f") }, "forgetting:f forgotten:f"},
		{"forget missing", func() { _, _ = r.Forget(ctx, "f") }, "forgetting:f forgetFailed:f"},
		// testFlushTriggersEvents / testFlushLocksTriggersEvents.
		{"flush", func() { _ = r.Flush(ctx) }, "flushing flushed:array"},
		{"flush locks", func() { _ = r.FlushLocks(ctx) }, "locksFlushing locksFlushed"},
	}
	for _, s := range steps {
		s.run()
		if got := rec.take(); got != s.want {
			t.Errorf("%s: events %q, want %q", s.name, got, s.want)
		}
	}
	// testPullTriggersEventsUsingTags.
	tagged, err := r.Tags("taylor")
	check(t, err)
	check(t, tagged.Put(ctx, "foo", []byte("bar"), time.Minute))
	_, _, _ = tagged.Pull(ctx, "foo")
	if got := rec.take(); got != "writing:foo=bar/60[taylor] written:foo/60[taylor] retrieving:foo[taylor] hit:foo=bar[taylor] forgetting:foo[taylor] forgotten:foo[taylor]" {
		t.Errorf("tagged events %q", got)
	}
	check(t, tagged.Flush(ctx))
	if got := rec.take(); got != "flushing[taylor] flushed:array[taylor]" {
		t.Errorf("tagged flush events %q", got)
	}

	// testFlushFailureDoesDispatchEvent / testFlushLocksFailureDoesDispatchEvent and write failures.
	bad := NewRepository(errStore{}, WithEvents(d))
	_ = bad.Flush(ctx)
	_ = bad.Put(ctx, "k", nil, time.Minute)
	_ = bad.Forever(ctx, "k", nil)
	_ = bad.PutMany(ctx, map[string][]byte{"m": nil}, time.Minute)
	if got := rec.take(); got != "flushing flushFailed writing:k=/60 writeFailed:k writing:k=/0 writeFailed:k writingMany:m/60 writeFailed:m" {
		t.Errorf("failure events %q", got)
	}
	failingLocks := NewRepository(failingLockFlusher{NewMemory()}, WithEvents(d))
	_ = failingLocks.FlushLocks(ctx)
	if got := rec.take(); got != "locksFlushing locksFlushFailed" {
		t.Errorf("locks failure events %q", got)
	}

	// A listener error is returned.
	d2 := events.New()
	events.Listen(d2, func(context.Context, RetrievingKey) error { return errBoom })
	if _, _, err := NewRepository(NewMemory(), WithEvents(d2)).Get(ctx, "a"); !errors.Is(err, errBoom) {
		t.Errorf("listener error = %v", err)
	}
}

type failingLockFlusher struct{ *Memory }

func (failingLockFlusher) FlushLocks(context.Context) error { return errBoom }

// Remember computes a missing value once for concurrent callers
// (singleflight), an improvement over the source.
func TestRememberSingleflight(t *testing.T) {
	ctx := context.Background()
	r := NewRepository(NewMemory())
	var calls atomic.Int32
	release := make(chan struct{})
	const n = 20
	var wg sync.WaitGroup
	results := make([]int, n)
	started := make(chan struct{}, n)
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			started <- struct{}{}
			v, err := Remember(ctx, r, "slow", time.Minute, func(context.Context) (int, error) {
				calls.Add(1)
				<-release
				return 42, nil
			})
			if err != nil {
				t.Error(err)
			}
			results[i] = v
		}()
	}
	for range n {
		<-started
	}
	time.Sleep(20 * time.Millisecond)
	close(release)
	wg.Wait()
	if c := calls.Load(); c < 1 || c > 2 {
		t.Errorf("fn ran %d times", c)
	}
	for _, v := range results {
		if v != 42 {
			t.Fatalf("results = %v", results)
		}
	}
	// A hit does not call fn.
	v, err := Remember(ctx, r, "slow", time.Minute, func(context.Context) (int, error) { return 0, errBoom })
	if err != nil || v != 42 {
		t.Errorf("hit = %d %v", v, err)
	}
	// A waiter's context ends its wait.
	block := make(chan struct{})
	go func() {
		_, _ = r.Remember(ctx, "blocked", time.Minute, func(context.Context) ([]byte, error) { <-block; return nil, nil })
	}()
	time.Sleep(10 * time.Millisecond)
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := r.Remember(cctx, "blocked", time.Minute, func(context.Context) ([]byte, error) { return nil, nil }); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled waiter = %v", err)
	}
	close(block)
}

// Source: CacheRepositoryTest::testRememberMethodCallsPutAndReturnsDefault /
// testRememberForeverMethodCallsForeverAndReturnsDefault, and typed values.
func TestTypedHelpers(t *testing.T) {
	ctx, clock := clockCtx()
	r := NewRepository(NewMemory())
	type user struct {
		Name string `json:"name"`
		Age  int    `json:"age"`
	}
	check(t, Put(ctx, r, "u", user{"taylor", 30}, time.Minute))
	u, ok, err := Get[user](ctx, r, "u")
	if err != nil || !ok || u.Name != "taylor" || u.Age != 30 {
		t.Errorf("Get[user] = %+v %v %v", u, ok, err)
	}
	if _, ok, _ := Get[user](ctx, r, "missing"); ok {
		t.Error("missing found")
	}
	check(t, PutMany(ctx, r, map[string]int{"a": 1, "b": 2}, time.Minute))
	got, err := Many[int](ctx, r, "a", "b", "c")
	if err != nil || len(got) != 2 || got["a"] != 1 || got["b"] != 2 {
		t.Errorf("Many[int] = %v %v", got, err)
	}
	if added, _ := Add(ctx, r, "a", 5, time.Minute); added {
		t.Error("Add over existing")
	}
	if n := num(t)(r.Increment(ctx, "a", 1)); n != 2 {
		t.Errorf("increment of an encoded int = %d", n)
	}
	n, ok, err := Pull[int](ctx, r, "a")
	if err != nil || !ok || n != 2 {
		t.Errorf("Pull = %d %v %v", n, ok, err)
	}
	if _, ok, _ := Pull[int](ctx, r, "a"); ok {
		t.Error("pulled twice")
	}
	check(t, Forever(ctx, r, "s", "str"))
	if v, _ := GetOr(ctx, r, "s", ""); v != "str" {
		t.Errorf("GetOr = %q", v)
	}
	check(t, Put(ctx, r, "raw", []byte("bytes"), time.Minute))
	if v, _, _ := r.Get(ctx, "raw"); string(v) != "bytes" {
		t.Errorf("[]byte stored as %q", v)
	}
	calls := 0
	fn := func(context.Context) (string, error) { calls++; return "computed", nil }
	for range 2 {
		v, err := Remember(ctx, r, "rm", time.Minute, fn)
		if err != nil || v != "computed" {
			t.Errorf("Remember = %q %v", v, err)
		}
	}
	for range 2 {
		if v, _ := RememberForever(ctx, r, "rf", fn); v != "computed" {
			t.Errorf("RememberForever = %q", v)
		}
		if v, _ := Sear(ctx, r, "sear", fn); v != "computed" {
			t.Errorf("Sear = %q", v)
		}
	}
	if calls != 3 {
		t.Errorf("fn ran %d times", calls)
	}
	clock.Travel(2 * time.Minute)
	_, _ = Remember(ctx, r, "rm", time.Minute, fn)
	if _, ok, _ := r.Get(ctx, "rf"); !ok || calls != 4 {
		t.Errorf("forever value gone or rm not recomputed (calls %d)", calls)
	}
	if v, _ := r.Sear(ctx, "rf", nil); string(v) != `"computed"` {
		t.Errorf("Sear bytes = %q", v)
	}
}

// Source: Integration\Cache\RepositoryTest (flexible).
func TestFlexible(t *testing.T) {
	ctx, clock := clockCtx()
	ctx = concurrency.WithSync(ctx)
	r := NewRepository(NewMemory())
	calls := 0
	fn := func(context.Context) (int, error) { calls++; return calls, nil }

	// testStaleWhileRevalidate: the first call computes.
	v, err := Flexible(ctx, r, "k", 10*time.Second, 20*time.Second, fn)
	if err != nil || v != 1 {
		t.Fatalf("first = %d %v", v, err)
	}
	created, ok, _ := Get[int64](ctx, r, FlexibleCreatedKeyPrefix+"k")
	if !ok || created != clock.Now().Unix() {
		t.Errorf("created = %d %v", created, ok)
	}
	// Fresh: served from the cache.
	clock.Travel(5 * time.Second)
	if v, _ := Flexible(ctx, r, "k", 10*time.Second, 20*time.Second, fn); v != 1 || calls != 1 {
		t.Errorf("fresh = %d (calls %d)", v, calls)
	}
	// Stale: the stale value is served and refreshed after (here at once).
	clock.Travel(6 * time.Second)
	if v, _ := Flexible(ctx, r, "k", 10*time.Second, 20*time.Second, fn); v != 1 {
		t.Errorf("stale = %d", v)
	}
	if calls != 2 {
		t.Errorf("refresh ran %d times", calls-1)
	}
	if v, _ := Flexible(ctx, r, "k", 10*time.Second, 20*time.Second, fn); v != 2 {
		t.Errorf("refreshed = %d", v)
	}
	// Past stale: missing, computed again.
	clock.Travel(21 * time.Second)
	if v, _ := Flexible(ctx, r, "k", 10*time.Second, 20*time.Second, fn); v != 3 {
		t.Errorf("expired = %d", v)
	}

	// The refresh lock: another holder skips the refresh.
	clock.Travel(11 * time.Second)
	held := r.store.(*Memory).Lock("illuminate:cache:flexible:lock:k", time.Minute)
	want(t, yes(t)(held.Get(ctx)), true, "hold refresh lock")
	if v, _ := Flexible(ctx, r, "k", 10*time.Second, 20*time.Second, fn, FlexibleOptions{LockTTL: time.Second, LockOwner: "me"}); v != 3 || calls != 3 {
		t.Errorf("locked refresh = %d (calls %d)", v, calls)
	}
	check(t, held.ForceRelease(ctx))

	// A refresh is skipped when the value changed meanwhile, and runs
	// without a lock on a store without locks.
	plain := NewRepository(plainStore{NewMemory()})
	pv, _ := plain.Flexible(ctx, "p", time.Second, time.Minute, func(context.Context) ([]byte, error) { return []byte("a"), nil })
	clock.Travel(2 * time.Second)
	pv2, _ := plain.Flexible(ctx, "p", time.Second, time.Minute, func(context.Context) ([]byte, error) { return []byte("b"), nil })
	pv3, _, _ := plain.Get(ctx, "p")
	if string(pv) != "a" || string(pv2) != "a" || string(pv3) != "b" {
		t.Errorf("plain flexible = %s %s %s", pv, pv2, pv3)
	}
	// A broken creation time is an error.
	check(t, r.Put(ctx, FlexibleCreatedKeyPrefix+"bad", []byte(`"x"`), time.Minute))
	check(t, r.Put(ctx, "bad", []byte("1"), time.Minute))
	if _, err := r.Flexible(ctx, "bad", time.Second, time.Minute, nil); err == nil {
		t.Error("broken creation time accepted")
	}
	// A failing compute is returned.
	if _, err := Flexible(ctx, r, "fails", time.Second, time.Minute, func(context.Context) (int, error) { return 0, errBoom }); !errors.Is(err, errBoom) {
		t.Errorf("compute error = %v", err)
	}
}

// Flexible refreshes in the background without the sync context; a
// key has one pending refresh at a time in the process.
func TestFlexibleDeferred(t *testing.T) {
	ctx, clock := clockCtx()
	r := NewRepository(NewMemory())
	var calls atomic.Int32
	release := make(chan struct{})
	fn := func(context.Context) ([]byte, error) {
		if calls.Add(1) > 1 {
			<-release
		}
		return []byte("v"), nil
	}
	_, err := r.Flexible(ctx, "k", time.Second, time.Minute, fn)
	check(t, err)
	clock.Travel(2 * time.Second)
	for range 5 {
		if v, err := r.Flexible(ctx, "k", time.Second, time.Minute, fn); err != nil || string(v) != "v" {
			t.Fatalf("stale = %q %v", v, err)
		}
	}
	close(release)
	deadline := time.Now().Add(2 * time.Second)
	for calls.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(10 * time.Millisecond)
	if c := calls.Load(); c != 2 {
		t.Errorf("fn ran %d times, want 2", c)
	}
}
