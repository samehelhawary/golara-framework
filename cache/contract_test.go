package cache

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"
)

// contractScenarios cover the rest of the Store contract, shared by
// every store (CacheArrayStoreTest, CacheFileStoreTest,
// CacheDatabaseStoreTest, RedisStoreTest).
var contractScenarios = map[string]func(t *testing.T, e env){
	// Source: CacheArrayStoreTest::testMultipleItemsCanBeSetAndRetrieved,
	// CacheDatabaseStoreTest::testManyReturnsNullForMissingKeys, RedisStoreTest::testPutMany.
	"many": func(t *testing.T, e env) {
		s, ctx := e.store, e.ctx
		check(t, s.PutMany(ctx, map[string][]byte{"m1": []byte("a"), "m2": []byte("b\x00c")}, time.Second))
		got, err := s.Many(ctx, []string{"m1", "m2", "m3"})
		check(t, err)
		if len(got) != 2 || string(got["m1"]) != "a" || string(got["m2"]) != "b\x00c" {
			t.Errorf("Many = %q", got)
		}
		if _, ok := got["m3"]; ok {
			t.Error("missing key in Many")
		}
		got, err = s.Many(ctx, nil)
		check(t, err)
		if len(got) != 0 {
			t.Errorf("Many(nil) = %v", got)
		}
		check(t, s.PutMany(ctx, map[string][]byte{"m3": []byte("forever")}, 0))
		e.travel(2 * time.Second)
		got, err = s.Many(ctx, []string{"m1", "m2", "m3"})
		check(t, err)
		if len(got) != 1 || string(got["m3"]) != "forever" {
			t.Errorf("Many after expiry = %q", got)
		}
		check(t, s.PutMany(ctx, nil, time.Second))
		for _, k := range []string{"m1", "m2", "m3"} {
			_, _ = s.Forget(ctx, k)
		}
	},
	// Source: CacheArrayStoreTest::testStoreItemForeverProperlyStoresInArray.
	"forever": func(t *testing.T, e env) {
		s, ctx := e.store, e.ctx
		check(t, s.Forever(ctx, "fv", []byte("v")))
		e.travel(2 * time.Second)
		if v, ok, _ := s.Get(ctx, "fv"); !ok || string(v) != "v" {
			t.Errorf("forever = %q %v", v, ok)
		}
		_, _ = s.Forget(ctx, "fv")
	},
	// Source: CacheArrayStoreTest::testValuesCanBeDecremented / testExpiredKeysAreIncrementedLikeNonExistingKeys.
	"decrement": func(t *testing.T, e env) {
		s, ctx := e.store, e.ctx
		_, _ = s.Forget(ctx, "d")
		if n := num(t)(s.Decrement(ctx, "d", 2)); n != -2 {
			t.Errorf("first decrement = %d", n)
		}
		check(t, s.Put(ctx, "d", []byte("10"), time.Second))
		if n := num(t)(s.Decrement(ctx, "d", 3)); n != 7 {
			t.Errorf("decrement = %d", n)
		}
		e.travel(2 * time.Second)
		if n := num(t)(s.Increment(ctx, "d", 1)); n != 1 {
			t.Errorf("increment after expiry = %d", n)
		}
		_, _ = s.Forget(ctx, "d")
	},
	// Source: CacheArrayStoreTest::testTouchExtendsTtl / testTouchDoesNotRestoreExpiredItem,
	// RedisStoreTest::testTouchExtendsTtl.
	"touch": func(t *testing.T, e env) {
		s, ctx := e.store, e.ctx
		_, _ = s.Forget(ctx, "tt")
		want(t, yes(t)(s.Touch(ctx, "tt", time.Minute)), false, "touch missing")
		check(t, s.Put(ctx, "tt", []byte("v"), time.Second))
		want(t, yes(t)(s.Touch(ctx, "tt", 5*time.Second)), true, "touch")
		e.travel(2 * time.Second)
		if _, ok, _ := s.Get(ctx, "tt"); !ok {
			t.Error("touched key expired")
		}
		check(t, s.Put(ctx, "gone", []byte("v"), time.Second))
		e.travel(2 * time.Second)
		want(t, yes(t)(s.Touch(ctx, "gone", time.Minute)), false, "touch expired")
		if _, ok, _ := s.Get(ctx, "gone"); ok {
			t.Error("touch restored an expired key")
		}
		_, _ = s.Forget(ctx, "tt")
	},
	// Source: CacheArrayStoreTest::testValuesGetCastedByIncrementOrDecrement: the
	// counters of PHP-compatible stores ("i:N;") are read too.
	"php counter": func(t *testing.T, e env) {
		s, ctx := e.store, e.ctx
		check(t, s.Put(ctx, "pc", []byte("i:4;"), 0))
		n, err := s.Increment(ctx, "pc", 1)
		if _, isRedis := s.(*Redis); isRedis {
			// INCRBY only reads digits, as with the source's Redis store,
			// which stores numbers raw.
			if err == nil {
				t.Error("redis incremented a serialized value")
			}
		} else if err != nil || n != 5 {
			t.Errorf("increment i:4; = %d %v", n, err)
		}
		_, _ = s.Forget(ctx, "pc")
	},
	"large keys": func(t *testing.T, e env) {
		s, ctx := e.store, e.ctx
		for i := range 20 {
			check(t, s.Put(ctx, "k"+strconv.Itoa(i), []byte(strconv.Itoa(i)), time.Minute))
		}
		got, err := s.Many(ctx, []string{"k0", "k19"})
		check(t, err)
		if string(got["k0"]) != "0" || string(got["k19"]) != "19" {
			t.Errorf("Many = %q", got)
		}
		for i := range 20 {
			_, _ = s.Forget(ctx, "k"+strconv.Itoa(i))
		}
	},
}

// Source: CacheNullStoreTest.
func TestNullStoreContract(t *testing.T) {
	ctx := context.Background()
	n := Null{}
	if got, err := n.Many(ctx, []string{"a"}); err != nil || len(got) != 0 {
		t.Errorf("Many = %v %v", got, err)
	}
	check(t, n.PutMany(ctx, map[string][]byte{"a": nil}, time.Second))
	check(t, n.Forever(ctx, "a", nil))
	check(t, n.Flush(ctx))
	if v, _ := n.Decrement(ctx, "a", 1); v != 0 {
		t.Error("Decrement")
	}
	want(t, yes(t)(n.Touch(ctx, "a", time.Second)), false, "touch")
	if n.TagSet([]string{"a"}) == nil {
		t.Error("TagSet")
	}
}

// Source: CacheDatabaseStoreTest::testFlushRemovesAllItemsFromCache and the
// separate lock table of flushLocks.
func TestDatabaseFlush(t *testing.T) {
	m := dbManager(t, "sqlite", "")
	e := dbEnv(t, m)
	s, ctx := e.store.(*Database), e.ctx
	check(t, s.Put(ctx, "a", []byte("1"), time.Minute))
	want(t, yes(t)(s.Lock("l", time.Minute).Get(ctx)), true, "lock")
	check(t, s.Flush(ctx))
	if _, ok, _ := s.Get(ctx, "a"); ok {
		t.Error("value kept")
	}
	want(t, yes(t)(s.Lock("l", time.Minute).IsLocked(ctx)), true, "flush removed a lock")
	if !s.HasSeparateLockStore() {
		t.Error("separate lock table not reported")
	}
	check(t, s.FlushLocks(ctx))
	want(t, yes(t)(s.Lock("l", time.Minute).IsLocked(ctx)), false, "lock after FlushLocks")
	shared := NewDatabase(m, DatabaseOptions{LockTable: "cache"})
	if shared.HasSeparateLockStore() || !errors.Is(shared.FlushLocks(ctx), ErrLocksShared) {
		t.Error("shared lock table")
	}
	// Integration\Cache\RepositoryTest::testItImplicitlyClearsTtlKeysFromDatabaseCache.
	check(t, s.Put(ctx, FlexibleCreatedKeyPrefix+"fx", []byte("1"), time.Minute))
	check(t, s.Put(ctx, "fx", []byte("v"), time.Minute))
	want(t, yes(t)(s.Forget(ctx, "fx")), true, "forget")
	if _, ok, _ := s.Get(ctx, FlexibleCreatedKeyPrefix+"fx"); ok {
		t.Error("flexible creation time kept")
	}
	// PHP-compatible counters.
	php := NewDatabase(m, DatabaseOptions{PHPValues: true})
	if n := num(t)(php.Increment(ctx, "c", 2)); n != 2 {
		t.Errorf("increment = %d", n)
	}
	if v, _, _ := php.Get(ctx, "c"); string(v) != "i:2;" {
		t.Errorf("php counter = %q", v)
	}
	if n := num(t)(php.Increment(ctx, "c", 1)); n != 3 {
		t.Errorf("increment = %d", n)
	}
	bad := NewDatabase(m, DatabaseOptions{Connection: "nope"})
	for _, fn := range []func() error{
		func() error { _, err := bad.Many(ctx, []string{"a"}); return err },
		func() error { return bad.PutMany(ctx, map[string][]byte{"a": nil}, 0) },
		func() error { _, err := bad.Touch(ctx, "a", 0); return err },
		func() error { return bad.Flush(ctx) },
		func() error { return bad.FlushLocks(ctx) },
	} {
		if fn() == nil {
			t.Error("unknown connection accepted")
		}
	}
}
