package cache

import (
	"context"
	"errors"
	"testing"
	"time"
)

// env is one store under test. travel makes time pass: a fake clock for
// the memory and database stores, real time for Redis.
type env struct {
	store  LockStore
	ctx    context.Context
	travel func(d time.Duration)
	// block makes Block tests fast: a fake sleeper or a short real wait.
	blockSleep time.Duration
}

// yes and num unwrap (value, error) results, failing the test on error.
func yes(t *testing.T) func(bool, error) bool {
	return func(v bool, err error) bool {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func num(t *testing.T) func(int64, error) int64 {
	return func(v int64, err error) int64 {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func want(t *testing.T, got, expected bool, what string) {
	t.Helper()
	if got != expected {
		t.Errorf("%s = %v, want %v", what, got, expected)
	}
}

// lockScenarios port the lock tests shared by the source framework's
// stores: CacheArrayStoreTest, RedisCacheLockTest and DatabaseLockTest.
var lockScenarios = map[string]func(t *testing.T, e env){
	// Source: RedisCacheLockTest::testRedisLocksCanBeAcquiredAndReleased,
	// CacheArrayStoreTest::testCannotAcquireLockTwice / testCanAcquireLockAfterRelease,
	// DatabaseLockTest::testLockCanBeAcquired.
	"acquire and release": func(t *testing.T, e env) {
		s, ctx := e.store, e.ctx
		check(t, s.Lock("foo", 0).ForceRelease(ctx))
		want(t, yes(t)(s.Lock("foo", 10*time.Second).Get(ctx)), true, "first get")
		want(t, yes(t)(s.Lock("foo", 10*time.Second).Get(ctx)), false, "second get")
		check(t, s.Lock("foo", 0).ForceRelease(ctx))
		l := s.Lock("foo", 10*time.Second)
		want(t, yes(t)(l.Get(ctx)), true, "get after force release")
		want(t, yes(t)(s.Lock("foo", 10*time.Second).Get(ctx)), false, "get while held")
		want(t, yes(t)(l.Release(ctx)), true, "release")
		want(t, yes(t)(s.Lock("foo", 10*time.Second).Get(ctx)), true, "get after release")
		check(t, s.Lock("foo", 0).ForceRelease(ctx))
	},
	// Source: Lock::get($callback): the callback runs and the lock is released.
	"get with callback": func(t *testing.T, e env) {
		s, ctx := e.store, e.ctx
		ran := false
		ok, err := WithLock(ctx, s.Lock("cb", 10*time.Second), func(context.Context) error { ran = true; return nil })
		check(t, err)
		want(t, ok && ran, true, "callback ran")
		want(t, yes(t)(s.Lock("cb", 0).IsLocked(ctx)), false, "locked after callback")
		held := s.Lock("cb", 10*time.Second)
		want(t, yes(t)(held.Get(ctx)), true, "get")
		ran = false
		ok, err = WithLock(ctx, s.Lock("cb", 10*time.Second), func(context.Context) error { ran = true; return nil })
		check(t, err)
		want(t, ok || ran, false, "callback ran while held")
		check(t, held.ForceRelease(ctx))
	},
	// Source: RedisCacheLockTest::testRedisLocksCanBlockForSeconds.
	"block for seconds": func(t *testing.T, e env) {
		s, ctx := e.store, e.ctx
		check(t, s.Lock("foo", 0).ForceRelease(ctx))
		l := s.Lock("foo", 10*time.Second).BetweenBlockedAttemptsSleepFor(e.blockSleep)
		check(t, l.Block(ctx, time.Second))
		other := s.Lock("foo", 10*time.Second).BetweenBlockedAttemptsSleepFor(e.blockSleep)
		if err := other.Block(ctx, 3*e.blockSleep); !errors.Is(err, ErrLockTimeout) {
			t.Errorf("block on a held lock = %v, want ErrLockTimeout", err)
		}
		check(t, l.ForceRelease(ctx))
		ran := false
		check(t, BlockWith(ctx, other, time.Second, func(context.Context) error { ran = true; return nil }))
		want(t, ran, true, "callback ran")
		want(t, yes(t)(other.IsLocked(ctx)), false, "locked after BlockWith")
	},
	// Source: RedisCacheLockTest::testRedisLocksWithFailedBlockCallbackAreReleased.
	"failed block callback releases": func(t *testing.T, e env) {
		s, ctx := e.store, e.ctx
		boom := errors.New("boom")
		err := BlockWith(ctx, s.Lock("fail", 10*time.Second), time.Second, func(context.Context) error { return boom })
		if !errors.Is(err, boom) {
			t.Fatalf("err = %v", err)
		}
		want(t, yes(t)(s.Lock("fail", 10*time.Second).Get(ctx)), true, "get after failed callback")
		check(t, s.Lock("fail", 0).ForceRelease(ctx))
	},
	// Source: RedisCacheLockTest::testRedisLocksCanBeReleasedUsingOwnerToken.
	"release with owner token": func(t *testing.T, e env) {
		s, ctx := e.store, e.ctx
		first := s.Lock("foo", 10*time.Second)
		want(t, yes(t)(first.Get(ctx)), true, "get")
		owner := first.Owner()
		second := s.RestoreLock("foo", owner)
		want(t, yes(t)(second.Release(ctx)), true, "restored release")
		want(t, yes(t)(s.Lock("foo", 0).Get(ctx)), true, "get after restored release")
		check(t, s.Lock("foo", 0).ForceRelease(ctx))
	},
	// Source: CacheArrayStoreTest::testOwnerStatusCanBeCheckedAfterRestoringLock,
	// testOtherOwnerDoesNotOwnLockAfterRestore, testRestoringNonExistingLockDoesNotOwnAnything.
	"owner status after restore": func(t *testing.T, e env) {
		s, ctx := e.store, e.ctx
		l := s.Lock("foo", 10*time.Second)
		want(t, yes(t)(l.Get(ctx)), true, "get")
		owner := l.Owner()
		want(t, yes(t)(s.RestoreLock("foo", owner).IsOwnedByCurrentProcess(ctx)), true, "restored owner")
		want(t, yes(t)(s.RestoreLock("foo", "other").IsOwnedByCurrentProcess(ctx)), false, "other owner")
		want(t, yes(t)(l.IsOwnedBy(ctx, owner)), true, "IsOwnedBy")
		check(t, l.ForceRelease(ctx))
		restored := s.RestoreLock("missing", "owner")
		want(t, yes(t)(restored.IsOwnedByCurrentProcess(ctx)), false, "owns missing")
		want(t, yes(t)(restored.Release(ctx)), false, "release missing")
	},
	// Source: RedisCacheLockTest::testIsLocked, DatabaseLockTest::testIsLocked.
	"is locked": func(t *testing.T, e env) {
		s, ctx := e.store, e.ctx
		l := s.Lock("foo", 10*time.Second)
		want(t, yes(t)(l.IsLocked(ctx)), false, "before")
		want(t, yes(t)(l.Get(ctx)), true, "get")
		want(t, yes(t)(s.Lock("foo", 0).IsLocked(ctx)), true, "held")
		_, err := l.Release(ctx)
		check(t, err)
		want(t, yes(t)(l.IsLocked(ctx)), false, "after release")
	},
	// Source: CacheArrayStoreTest::testAnotherOwnerCannotReleaseLock,
	// testAnotherOwnerCanForceReleaseALock, testReleasingLockAfterAlreadyForceReleasedByAnotherOwnerFails.
	"other owners": func(t *testing.T, e env) {
		s, ctx := e.store, e.ctx
		l := s.Lock("foo", 10*time.Second)
		want(t, yes(t)(l.Get(ctx)), true, "get")
		other := s.Lock("foo", 10*time.Second)
		want(t, yes(t)(other.Release(ctx)), false, "other release")
		check(t, other.ForceRelease(ctx))
		want(t, yes(t)(l.Release(ctx)), false, "release after force release")
		want(t, yes(t)(other.Get(ctx)), true, "other get")
		check(t, other.ForceRelease(ctx))
	},
	// Source: CacheArrayStoreTest::testCanAcquireLockAgainAfterExpiry,
	// DatabaseLockTest::testExpiredLockCanBeRetrieved / testExpiredLockIsNotLocked,
	// RedisCacheLockTest::testConcurrentRedisLocksAreReleasedSafely.
	"expiry": func(t *testing.T, e env) {
		s, ctx := e.store, e.ctx
		first := s.Lock("exp", time.Second)
		want(t, yes(t)(first.Get(ctx)), true, "get")
		e.travel(2 * time.Second)
		want(t, yes(t)(first.IsLocked(ctx)), false, "locked after expiry")
		second := s.Lock("exp", 10*time.Second)
		want(t, yes(t)(second.Get(ctx)), true, "get after expiry")
		want(t, yes(t)(first.Release(ctx)), false, "expired owner releases")
		want(t, yes(t)(second.IsOwnedByCurrentProcess(ctx)), true, "second still owns")
		check(t, second.ForceRelease(ctx))
	},
	// Source: CacheArrayStoreTest::testLockWithNoExpirationNeverExpires.
	"no expiration": func(t *testing.T, e env) {
		s, ctx := e.store, e.ctx
		l := s.Lock("forever", 0)
		want(t, yes(t)(l.Get(ctx)), true, "get")
		e.travel(2 * time.Second)
		want(t, yes(t)(s.Lock("forever", 0).Get(ctx)), false, "get later")
		check(t, l.ForceRelease(ctx))
	},
	// Source: RedisCacheLockTest::testRedisLockCanBeRefreshed / testRedisLockCannotBeRefreshedByAnotherOwner,
	// DatabaseLockTest::testExpiredLockCannotBeRefreshedByPreviousOwner,
	// RedisCacheLockTest::testRedisLockRefreshWithDefaultSeconds.
	"refresh": func(t *testing.T, e env) {
		s, ctx := e.store, e.ctx
		l := s.Lock("ref", 2*time.Second)
		want(t, yes(t)(l.Get(ctx)), true, "get")
		want(t, yes(t)(s.Lock("ref", 2*time.Second).Refresh(ctx)), false, "other refresh")
		e.travel(time.Second + 200*time.Millisecond)
		// A refresh that leaves the expiration unchanged reports false on
		// MySQL, which counts changed rows, as in the source; the ttls here
		// always move it.
		want(t, yes(t)(l.Refresh(ctx, 5*time.Second)), true, "refresh")
		e.travel(time.Second + 200*time.Millisecond)
		want(t, yes(t)(l.IsOwnedByCurrentProcess(ctx)), true, "owned after refresh")
		want(t, yes(t)(l.Refresh(ctx)), true, "refresh with the lock's ttl")
		e.travel(3 * time.Second)
		want(t, yes(t)(l.Refresh(ctx)), false, "refresh after expiry")
		check(t, l.ForceRelease(ctx))
	},
}

// storeScenarios port the value tests the stores share
// (CacheArrayStoreTest, CacheDatabaseStoreTest, RedisStoreTest).
var storeScenarios = map[string]func(t *testing.T, e env){
	// Source: CacheArrayStoreTest::testItemsCanBeSetAndRetrieved / testItemsCanBeRemoved.
	"put get forget": func(t *testing.T, e env) {
		s, ctx := e.store, e.ctx
		_, err := s.Forget(ctx, "foo")
		check(t, err)
		if _, ok, err := s.Get(ctx, "foo"); err != nil || ok {
			t.Fatalf("missing key: %v %v", ok, err)
		}
		check(t, s.Put(ctx, "foo", []byte("bar"), 10*time.Second))
		v, ok, err := s.Get(ctx, "foo")
		if err != nil || !ok || string(v) != "bar" {
			t.Fatalf("Get = %q %v %v", v, ok, err)
		}
		check(t, s.Put(ctx, "foo", []byte("baz\x00bin"), 10*time.Second))
		v, _, _ = s.Get(ctx, "foo")
		if string(v) != "baz\x00bin" {
			t.Errorf("binary value = %q", v)
		}
		check(t, s.Put(ctx, "foo", []byte("base64:x"), 0))
		v, _, _ = s.Get(ctx, "foo")
		if string(v) != "base64:x" {
			t.Errorf("prefixed value = %q", v)
		}
		want(t, yes(t)(s.Forget(ctx, "foo")), true, "forget")
		want(t, yes(t)(s.Forget(ctx, "foo")), false, "forget missing")
	},
	// Source: CacheArrayStoreTest::testItemsCanExpire / testStoreItemForeverProperlyStoresInArray.
	"expiry": func(t *testing.T, e env) {
		s, ctx := e.store, e.ctx
		check(t, s.Put(ctx, "short", []byte("v"), time.Second))
		check(t, s.Put(ctx, "forever", []byte("v"), 0))
		e.travel(2 * time.Second)
		if _, ok, _ := s.Get(ctx, "short"); ok {
			t.Error("expired value found")
		}
		if _, ok, _ := s.Get(ctx, "forever"); !ok {
			t.Error("forever value gone")
		}
		_, _ = s.Forget(ctx, "forever")
	},
	// Source: the stores' add (CacheDatabaseStoreTest::testAddReturnsFalseIfItemExists…).
	"add": func(t *testing.T, e env) {
		s, ctx := e.store, e.ctx
		_, _ = s.Forget(ctx, "added")
		want(t, yes(t)(s.Add(ctx, "added", []byte("1"), time.Second)), true, "add")
		want(t, yes(t)(s.Add(ctx, "added", []byte("2"), time.Second)), false, "add existing")
		v, _, _ := s.Get(ctx, "added")
		if string(v) != "1" {
			t.Errorf("value = %q", v)
		}
		e.travel(2 * time.Second)
		want(t, yes(t)(s.Add(ctx, "added", []byte("3"), 0)), true, "add after expiry")
		want(t, yes(t)(s.Add(ctx, "added", []byte("4"), 0)), false, "add forever existing")
		_, _ = s.Forget(ctx, "added")
	},
	// Source: CacheArrayStoreTest::testValuesCanBeIncremented / testNonExistingKeysCanBeIncremented /
	// testIncrementNonNumericValues / testValuesCanBeDecremented.
	"increment": func(t *testing.T, e env) {
		s, ctx := e.store, e.ctx
		_, _ = s.Forget(ctx, "n")
		if n := num(t)(s.Increment(ctx, "n", 1)); n != 1 {
			t.Errorf("first increment = %d", n)
		}
		if n := num(t)(s.Increment(ctx, "n", 5)); n != 6 {
			t.Errorf("increment = %d", n)
		}
		if n := num(t)(s.Increment(ctx, "n", -2)); n != 4 {
			t.Errorf("decrement = %d", n)
		}
		check(t, s.Put(ctx, "n", []byte("x"), 0))
		if _, err := s.Increment(ctx, "n", 1); !errors.Is(err, ErrNotInteger) {
			t.Errorf("non-numeric err = %v", err)
		}
		_, _ = s.Forget(ctx, "n")
	},
}

func runScenarios(t *testing.T, newEnv func(t *testing.T) env) {
	for name, fn := range lockScenarios {
		t.Run("lock/"+name, func(t *testing.T) { fn(t, newEnv(t)) })
	}
	for name, fn := range storeScenarios {
		t.Run("store/"+name, func(t *testing.T) { fn(t, newEnv(t)) })
	}
	for name, fn := range contractScenarios {
		t.Run("contract/"+name, func(t *testing.T) { fn(t, newEnv(t)) })
	}
}
