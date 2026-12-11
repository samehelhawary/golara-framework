package memcached

import (
	"context"
	"errors"
	"os"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/cache"
	"github.com/samehelhawary/golara-framework/session/cachesession"
)

// Source: CacheMemcachedConnectorTest::testServersAreAddedCorrectly.
func TestConfigServers(t *testing.T) {
	c, err := ConfigFrom(map[string]any{
		"servers": []any{
			map[string]any{"host": "a", "port": 11211, "weight": 100},
			map[string]any{"host": "b", "port": "11212", "weight": 200},
		},
		"timeout":        250,
		"max_idle_conns": 8,
		"persistent_id":  "p", // ignored, testServersAreAddedCorrectlyWithPersistentConnection
		"options":        map[string]any{"14": 2000},
	})
	if err != nil {
		t.Fatal(err)
	}
	if c.Timeout != 250*time.Millisecond || c.MaxIdleConns != 8 {
		t.Fatalf("config = %+v", c)
	}
	got := c.addresses()
	want := []string{"a:11211", "b:11212", "b:11212"}
	if !slices.Equal(got, want) {
		t.Fatalf("addresses = %v, want %v (weights 100:200)", got, want)
	}
}

func TestConfigDefaults(t *testing.T) {
	c, err := ConfigFrom(map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if got := c.addresses(); !slices.Equal(got, []string{"127.0.0.1:11211"}) {
		t.Fatalf("addresses = %v", got)
	}
	c, err = ConfigFrom(map[string]any{"servers": []map[string]any{{"host": "/tmp/mc.sock"}, {}}, "prefix": "p:"})
	if err != nil {
		t.Fatal(err)
	}
	if got := c.addresses(); !slices.Equal(got, []string{"/tmp/mc.sock", "127.0.0.1:11211"}) || c.Prefix != "p:" {
		t.Fatalf("addresses = %v prefix %q", got, c.Prefix)
	}
	if _, err := NewClient(c); err != nil {
		t.Fatal(err)
	}
}

// Source: CacheMemcachedConnectorTest::testServersAreAddedCorrectlyWithSaslCredentials
// (SASL is not available in the Go client: an error, not silence).
func TestConfigErrors(t *testing.T) {
	if _, err := ConfigFrom(map[string]any{"sasl": []any{"user", "pass"}}); !errors.Is(err, ErrSASLUnsupported) {
		t.Fatalf("sasl err = %v", err)
	}
	if _, err := ConfigFrom(map[string]any{"sasl": []string{"", ""}}); err != nil {
		t.Fatalf("empty sasl err = %v", err) // array_filter drops empty credentials
	}
	if _, err := ConfigFrom(map[string]any{"servers": "x"}); err == nil {
		t.Fatal("servers string: no error")
	}
	if _, err := ConfigFrom(map[string]any{"servers": []any{"x"}}); err == nil {
		t.Fatal("server string: no error")
	}
	m := cache.NewManager(cache.Config{Default: "mc", Stores: map[string]map[string]any{
		"mc": {"driver": "memcached", "sasl": []any{"u", "p"}},
	}}, nil, nil)
	Register(m)
	if _, err := m.Store("mc"); !errors.Is(err, ErrSASLUnsupported) {
		t.Fatalf("store err = %v", err)
	}
}

func TestExpirations(t *testing.T) {
	s := New(nil, "")
	now := time.Unix(1_700_000_000, 0)
	s.SetNow(func() time.Time { return now })
	// Source: CacheMemcachedStoreTest::testSetMethodProperlyCallsMemcache
	// (an absolute timestamp) and testStoreItemForeverProperlyCallsMemcached (0).
	if got := s.expiration(time.Minute); got != int32(now.Unix()+60) {
		t.Fatalf("expiration = %d", got)
	}
	if got := s.expiration(1500 * time.Millisecond); got != int32(now.Unix()+2) {
		t.Fatalf("expiration rounds up: %d", got)
	}
	if s.expiration(0) != 0 || s.expiration(-time.Second) != 0 {
		t.Fatal("no expiry is 0")
	}
	if clamp32(1<<40) != int32(^uint32(0)>>1) {
		t.Fatal("clamp")
	}
	// Source: testLockAcquireProperlyCallsMemcache, …WithShortDuration, …WithoutExpiration.
	l := locks{s}
	if got := l.lockExpiration(11 * 24 * time.Hour); got != int32(now.Unix()+11*24*3600) {
		t.Fatalf("long lock = %d", got)
	}
	if got := l.lockExpiration(10 * time.Second); got != 10 {
		t.Fatalf("short lock = %d", got)
	}
	if got := l.lockExpiration(0); got != 0 {
		t.Fatalf("no expiry lock = %d", got)
	}
}

// integration returns a store on GOLARA_MEMCACHED_ADDR with a fresh
// prefix, or skips.
func integration(t *testing.T) *Store {
	t.Helper()
	addr := os.Getenv("GOLARA_MEMCACHED_ADDR")
	if addr == "" {
		t.Skip("set GOLARA_MEMCACHED_ADDR (docker compose up -d memcached) to run")
	}
	host, port := addr, 11211
	for i := len(addr) - 1; i >= 0; i-- {
		if addr[i] == ':' {
			host = addr[:i]
			port, _ = strconv.Atoi(addr[i+1:])
			break
		}
	}
	m := cache.NewManager(cache.Config{Default: "mc", Prefix: "golara-test-" + strconv.FormatInt(time.Now().UnixNano(), 36) + ":", Stores: map[string]map[string]any{
		"mc": {"driver": "memcached", "servers": []any{map[string]any{"host": host, "port": port, "weight": 100}}},
	}}, nil, nil)
	Register(m)
	ls, err := m.Store("mc")
	if err != nil {
		t.Fatal(err)
	}
	s := ls.(*Store)
	t.Cleanup(func() { _ = s.Close() })
	return s
}

// Source: CacheMemcachedStoreTest (get, getMulti, set, forever, forget,
// touch, increment, decrement, prefix), run against a server.
func TestStore(t *testing.T) {
	s := integration(t)
	ctx := context.Background()
	if s.Client() == nil || s.Prefix() == "" {
		t.Fatal("accessors")
	}
	if _, ok, err := s.Get(ctx, "missing"); ok || err != nil { // testGetReturnsNullWhenNotFound
		t.Fatalf("missing: %v %v", ok, err)
	}
	if err := s.Put(ctx, "a", []byte("1"), time.Minute); err != nil {
		t.Fatal(err)
	}
	if v, ok, _ := s.Get(ctx, "a"); !ok || string(v) != "1" { // testMemcacheValueIsReturned
		t.Fatalf("get = %q %v", v, ok)
	}
	if err := s.PutMany(ctx, map[string][]byte{"b": []byte("2"), "c": []byte("3")}, time.Minute); err != nil {
		t.Fatal(err)
	}
	many, err := s.Many(ctx, []string{"a", "b", "c", "nope"}) // testMemcacheGetMultiValuesAreReturnedWithCorrectKeys
	if err != nil || len(many) != 3 || string(many["c"]) != "3" {
		t.Fatalf("many = %v %v", many, err)
	}
	if ok, err := s.Add(ctx, "a", []byte("x"), time.Minute); ok || err != nil {
		t.Fatalf("add existing = %v %v", ok, err)
	}
	if ok, err := s.Add(ctx, "d", []byte("4"), time.Minute); !ok || err != nil {
		t.Fatalf("add new = %v %v", ok, err)
	}
	if err := s.Forever(ctx, "f", []byte("v")); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.Touch(ctx, "f", time.Minute); !ok || err != nil { // testTouchMethodProperlyCallsMemcache
		t.Fatalf("touch = %v %v", ok, err)
	}
	if ok, _ := s.Touch(ctx, "nope", time.Minute); ok {
		t.Fatal("touch missing")
	}
	if ok, err := s.Forget(ctx, "f"); !ok || err != nil { // testForgetMethodProperlyCallsMemcache
		t.Fatalf("forget = %v %v", ok, err)
	}
	if ok, _ := s.Forget(ctx, "f"); ok {
		t.Fatal("forget twice")
	}
	// testIncrementMethodProperlyCallsMemcache / testDecrementMethodProperlyCallsMemcache.
	if n, err := s.Increment(ctx, "n", 5); n != 5 || err != nil {
		t.Fatalf("incr missing = %d %v", n, err)
	}
	if n, _ := s.Increment(ctx, "n", 2); n != 7 {
		t.Fatalf("incr = %d", n)
	}
	if n, _ := s.Increment(ctx, "n", -3); n != 4 {
		t.Fatalf("incr negative = %d", n)
	}
	if n, _ := s.Decrement(ctx, "n", 10); n != 0 {
		t.Fatalf("decr floors at 0: %d", n)
	}
	if n, _ := s.Decrement(ctx, "n", -2); n != 2 {
		t.Fatalf("decr negative = %d", n)
	}
	if n, _ := s.Decrement(ctx, "fresh", 1); n != 0 {
		t.Fatalf("decr missing = %d", n)
	}
	if _, err := s.Increment(ctx, "a", 1); err != nil {
		t.Fatalf("incr numeric string: %v", err)
	}
	_ = s.Put(ctx, "word", []byte("abc"), time.Minute)
	if _, err := s.Increment(ctx, "word", 1); !errors.Is(err, cache.ErrNotInteger) {
		t.Fatalf("incr word = %v", err)
	}
	if err := s.Put(ctx, "bad key", []byte("x"), time.Minute); err == nil {
		t.Fatal("malformed key: no error")
	}
	if _, _, err := s.Get(ctx, "bad key"); err == nil {
		t.Fatal("malformed get: no error")
	}
	// Expiry: a one-second ttl is gone after two seconds.
	_ = s.Put(ctx, "short", []byte("x"), time.Second)
	time.Sleep(2100 * time.Millisecond)
	if _, ok, _ := s.Get(ctx, "short"); ok {
		t.Fatal("expired value still there")
	}
}

// Source: MemcachedTaggedCacheTest.
func TestTags(t *testing.T) {
	s := integration(t)
	ctx := context.Background()
	m := cache.NewManager(cache.Config{Default: "x"}, nil, nil)
	m.Set("x", s)
	r, err := m.Repository("x")
	if err != nil {
		t.Fatal(err)
	}
	people, err := r.Tags("people", "artists")
	if err != nil {
		t.Fatal(err)
	}
	if err := people.Put(ctx, "name", []byte("Sally"), time.Minute); err != nil {
		t.Fatal(err)
	}
	if v, ok, _ := people.Get(ctx, "name"); !ok || string(v) != "Sally" { // testMemcachedCanStoreAndRetrieveTaggedCacheItems
		t.Fatalf("tagged get = %q %v", v, ok)
	}
	artists, err := r.Tags("artists")
	if err != nil {
		t.Fatal(err)
	}
	if err := artists.Flush(ctx); err != nil { // testMemcachedCanStoreAndFlushTaggedCacheItems
		t.Fatal(err)
	}
	if _, ok, _ := people.Get(ctx, "name"); ok {
		t.Fatal("tag flush kept the value")
	}
}

// Source: MemcachedCacheLockTest.
func TestLocks(t *testing.T) {
	s := integration(t)
	ctx := context.Background()
	l := s.Lock("foo", 10*time.Second)
	if ok, err := l.Get(ctx); !ok || err != nil { // testMemcachedLocksCanBeAcquiredAndReleased
		t.Fatalf("get = %v %v", ok, err)
	}
	if ok, _ := s.Lock("foo", 10*time.Second).Get(ctx); ok {
		t.Fatal("second owner acquired")
	}
	if locked, _ := l.IsLocked(ctx); !locked { // testIsLocked
		t.Fatal("not locked")
	}
	restored := s.RestoreLock("foo", l.Owner())                    // testMemcachedLocksCanBeReleasedUsingOwnerToken
	if owned, _ := restored.IsOwnedByCurrentProcess(ctx); !owned { // testOwnerStatusCanBeCheckedAfterRestoringLock
		t.Fatal("restored lock not owned")
	}
	if owned, _ := s.RestoreLock("foo", "other").IsOwnedByCurrentProcess(ctx); owned { // testOtherOwnerDoesNotOwnLockAfterRestore
		t.Fatal("other owner owns")
	}
	if ok, _ := s.Lock("foo", 0, "other").Release(ctx); ok { // testConcurrentMemcachedLocksAreReleasedSafely
		t.Fatal("other owner released")
	}
	// testLockRefreshProperlyCallsMemcache
	if ok, err := l.Refresh(ctx, 20*time.Second); !ok || err != nil {
		t.Fatalf("refresh = %v %v", ok, err)
	}
	if ok, _ := s.Lock("foo", 0, "other").Refresh(ctx); ok {
		t.Fatal("other owner refreshed")
	}
	if ok, err := restored.Release(ctx); !ok || err != nil {
		t.Fatalf("release = %v %v", ok, err)
	}
	if ok, _ := restored.Release(ctx); ok { // testReleaseReturnsFalseWhenNotFound
		t.Fatal("released twice")
	}
	if ok, _ := s.Lock("foo", 0).Refresh(ctx); ok {
		t.Fatal("refreshed a free lock")
	}
	if locked, _ := l.IsLocked(ctx); locked { // testIsLockedReturnsFalseWhenNotFound
		t.Fatal("still locked")
	}
	// testMemcachedLocksCanBlockForSeconds / testLocksThrowTimeoutIfBlockExpires.
	held := s.Lock("bar", 10*time.Second)
	_, _ = held.Get(ctx)
	waiter := s.Lock("bar", 10*time.Second).BetweenBlockedAttemptsSleepFor(50 * time.Millisecond)
	if err := waiter.Block(ctx, 200*time.Millisecond); !errors.Is(err, cache.ErrLockTimeout) {
		t.Fatalf("block = %v", err)
	}
	if err := held.ForceRelease(ctx); err != nil {
		t.Fatal(err)
	}
	if err := held.ForceRelease(ctx); err != nil {
		t.Fatalf("force release missing: %v", err)
	}
	if err := waiter.Block(ctx, time.Second); err != nil {
		t.Fatal(err)
	}
	// testLocksCanRunCallbacks.
	ran := false
	ok, err := cache.WithLock(ctx, s.Lock("baz", 10*time.Second), func(context.Context) error { ran = true; return nil })
	if !ok || err != nil || !ran {
		t.Fatalf("with lock = %v %v %v", ok, err, ran)
	}
	// Only one of many concurrent owners acquires the lock.
	var won atomic.Int32
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			if ok, _ := s.Lock("race", 10*time.Second).Get(ctx); ok {
				won.Add(1)
			}
		})
	}
	wg.Wait()
	if won.Load() != 1 {
		t.Fatalf("%d owners acquired the lock", won.Load())
	}
}

// The memcached session driver is the cache-based handler over this
// store (SessionManager::createMemcachedDriver).
func TestSessionHandler(t *testing.T) {
	s := integration(t)
	ctx := context.Background()
	h := cachesession.New(s, 120)
	if err := h.Write(ctx, "sid", []byte("payload")); err != nil {
		t.Fatal(err)
	}
	if v, err := h.Read(ctx, "sid"); err != nil || string(v) != "payload" {
		t.Fatalf("read = %q %v", v, err)
	}
	if err := h.Destroy(ctx, "sid"); err != nil {
		t.Fatal(err)
	}
	if v, _ := h.Read(ctx, "sid"); len(v) != 0 {
		t.Fatalf("read after destroy = %q", v)
	}
}

// Source: CacheMemcachedStoreTest::testFlushesCached. Runs last: it empties
// the server.
func TestZFlush(t *testing.T) {
	s := integration(t)
	ctx := context.Background()
	_ = s.Put(ctx, "k", []byte("v"), time.Minute)
	if err := s.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.Get(ctx, "k"); ok {
		t.Fatal("flush kept the value")
	}
}
