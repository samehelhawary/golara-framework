package cache

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/redis"
)

// Source: CacheRedisTaggedCacheTest, RedisCacheIntegrationTest, RedisStoreTest (tags).
func TestRedisTags(t *testing.T) {
	m := redisManager(t)
	ctx := context.Background()
	conn, _ := m.Connection()
	s := NewRedis(conn, nil, "golara-tags-")
	r := NewRepository(s)
	full := func(k string) string { return "golara-test-database-golara-tags-" + k }
	t.Cleanup(func() {
		keys, _ := conn.Keys(ctx, full("*")).Result()
		if len(keys) > 0 {
			conn.Del(ctx, keys...)
		}
	})

	tagged, err := r.Tags("people", "votes")
	check(t, err)
	ns, _ := tagged.TagSet().Namespace(ctx)
	if ns != "tag:people:entries|tag:votes:entries" {
		t.Errorf("namespace = %q", ns)
	}
	key := taggedKey(ns, "name")

	// testTagEntriesCanBeStoredForever / put with a ttl: scored by expiration.
	check(t, tagged.Put(ctx, "name", []byte("Sally"), time.Minute))
	score, err := conn.ZScore(ctx, full("tag:people:entries"), key).Result()
	check(t, err)
	if now := time.Now().Unix(); int64(score) < now+59 || int64(score) > now+61 {
		t.Errorf("score = %v", score)
	}
	check(t, tagged.Forever(ctx, "age", []byte("30")))
	if s, _ := conn.ZScore(ctx, full("tag:votes:entries"), taggedKey(ns, "age")).Result(); s != -1 {
		t.Errorf("forever score = %v", s)
	}
	// testTagEntriesCanBeIncremented: NX keeps an existing score.
	if n := num(t)(tagged.Increment(ctx, "count", 2)); n != 2 {
		t.Errorf("increment = %d", n)
	}
	if n := num(t)(tagged.Decrement(ctx, "count", 1)); n != 1 {
		t.Errorf("decrement = %d", n)
	}
	if s, _ := conn.ZScore(ctx, full("tag:people:entries"), taggedKey(ns, "count")).Result(); s != -1 {
		t.Errorf("increment score = %v", s)
	}
	want(t, yes(t)(tagged.Add(ctx, "added", []byte("1"), time.Minute)), true, "tagged add")
	want(t, yes(t)(tagged.Add(ctx, "forever-added", []byte("1"), NoExpiry)), true, "tagged add forever")
	want(t, yes(t)(tagged.Touch(ctx, "added", 2*time.Minute)), true, "tagged touch")
	if s, _ := conn.ZScore(ctx, full("tag:people:entries"), taggedKey(ns, "added")).Result(); int64(s) < time.Now().Unix()+100 {
		t.Errorf("touched score = %v", s)
	}
	check(t, tagged.PutMany(ctx, map[string][]byte{"m1": []byte("a"), "m2": []byte("b")}, time.Minute))

	// CacheRedisTaggedCacheReadTest: many through a pipeline.
	got, err := tagged.Many(ctx, []string{"name", "age", "m1", "nope"})
	check(t, err)
	if len(got) != 3 || string(got["name"]) != "Sally" || string(got["m1"]) != "a" {
		t.Errorf("tagged Many = %q", got)
	}
	got, _ = tagged.Many(ctx, []string{"name"})
	if string(got["name"]) != "Sally" {
		t.Errorf("tagged Many one = %q", got)
	}

	// A value under one tag only survives flushing another.
	people, _ := r.Tags("people")
	check(t, people.Put(ctx, "only", []byte("x"), time.Minute))
	other, _ := r.Tags("other")
	check(t, other.Put(ctx, "kept", []byte("y"), time.Minute))

	// testTagsCanBeFlushed: the keys go, and leave the tag sets.
	votes, _ := r.Tags("votes")
	check(t, votes.Flush(ctx))
	if n, _ := conn.Exists(ctx, full(key)).Result(); n != 0 {
		t.Error("tagged key kept")
	}
	if _, ok := value(ctx, t, tagged, "name"); ok {
		t.Error("value of the flushed tag kept")
	}
	if n, _ := conn.ZCard(ctx, full("tag:votes:entries")).Result(); n != 0 {
		t.Errorf("%d entries left in the flushed tag", n)
	}
	// "only" was tagged people (with the people namespace), not votes.
	if v, _ := value(ctx, t, people, "only"); v != "x" {
		t.Error("value of another tag set flushed")
	}
	if v, _ := value(ctx, t, other, "kept"); v != "y" {
		t.Error("value of another tag flushed")
	}

	// testTaggedValuesStoredManyForeverCanBeFlushed.
	many, _ := r.Tags("many")
	check(t, many.PutMany(ctx, map[string][]byte{"f1": []byte("1"), "f2": []byte("2")}, NoExpiry))
	check(t, many.Flush(ctx))
	if got, _ := many.Many(ctx, []string{"f1", "f2"}); len(got) != 0 {
		t.Errorf("forever values after flush = %q", got)
	}

	// testStaleEntriesCanBeFlushed (flushStaleTags).
	stale, _ := r.Tags("stale")
	check(t, stale.Put(ctx, "short", []byte("v"), time.Second))
	check(t, stale.Forever(ctx, "long", []byte("v")))
	time.Sleep(2100 * time.Millisecond)
	check(t, r.FlushStaleTags(ctx))
	if n, _ := conn.ZCard(ctx, full("tag:stale:entries")).Result(); n != 1 {
		t.Errorf("%d entries after pruning, want 1", n)
	}
	check(t, stale.TagSet().Reset(ctx))
	if n, _ := conn.Exists(ctx, full("tag:stale:entries")).Result(); n != 0 {
		t.Error("tag set kept after Reset")
	}

	// Entries callback errors surface.
	ts := s.TagSet([]string{"people"}).(*RedisTagSet)
	if err := ts.Entries(ctx, func([]string) error { return errBoom }); !errors.Is(err, errBoom) {
		t.Errorf("entries err = %v", err)
	}
}

// Source: RedisStoreTest (many, putMany, touch, flush, flushLocks).
func TestRedisStoreExtras(t *testing.T) {
	m := redisManager(t)
	ctx := context.Background()
	conn, _ := m.Connection()
	locks, _ := m.Connection("locks")
	s := NewRedis(conn, locks, "golara-extra-")
	if s.LockConnection() != locks || s.Prefix() != "golara-extra-" || !s.HasSeparateLockStore() {
		t.Error("accessors")
	}
	if NewRedis(conn, nil, "").HasSeparateLockStore() {
		t.Error("shared lock connection reported separate")
	}
	if err := NewRedis(conn, nil, "").FlushLocks(ctx); !errors.Is(err, ErrLocksShared) {
		t.Errorf("FlushLocks shared = %v", err)
	}
	check(t, s.Put(ctx, "p", []byte("v"), time.Minute))
	want(t, yes(t)(s.Touch(ctx, "p", 0)), true, "persist")
	if ttl, _ := conn.TTL(ctx, "golara-test-database-golara-extra-p").Result(); ttl != -1 {
		t.Errorf("ttl after touch 0 = %v", ttl)
	}
	_, _ = s.Forget(ctx, "p")
	got, err := s.manyViaPipeline(ctx, []string{"nope1", "nope2"})
	check(t, err)
	if len(got) != 0 {
		t.Errorf("pipeline many = %v", got)
	}

	// Flush is FLUSHDB: run it on a database of its own.
	url := os.Getenv("GOLARA_REDIS_URL")
	cfg, err := redis.ParseConfig(map[string]any{
		"default": map[string]any{"url": url[:strings.LastIndex(url, "/")] + "/13"},
		"locks":   map[string]any{"url": url[:strings.LastIndex(url, "/")] + "/12"},
	})
	check(t, err)
	own := redis.NewManager(cfg)
	t.Cleanup(func() { _ = own.Close() })
	c13, _ := own.Connection()
	c12, _ := own.Connection("locks")
	fs := NewRedis(c13, c12, "f-")
	check(t, fs.Put(ctx, "a", []byte("1"), 0))
	want(t, yes(t)(fs.Lock("l", time.Minute).Get(ctx)), true, "lock")
	check(t, fs.Flush(ctx))
	if _, ok, _ := fs.Get(ctx, "a"); ok {
		t.Error("flush kept a value")
	}
	want(t, yes(t)(fs.Lock("l", time.Minute).IsLocked(ctx)), true, "flush removed a lock")
	// testFlushLocksDoesNotAffectNonLockKeys.
	check(t, fs.Put(ctx, "kept", []byte("1"), 0))
	check(t, fs.FlushLocks(ctx))
	want(t, yes(t)(fs.Lock("l", time.Minute).IsLocked(ctx)), false, "lock after FlushLocks")
	if _, ok, _ := fs.Get(ctx, "kept"); !ok {
		t.Error("FlushLocks removed a value")
	}
	check(t, fs.Flush(ctx))
}

// Redis values written with the PHP codec are the source framework's:
// numbers raw, strings serialized.
func TestRedisPHPValues(t *testing.T) {
	m := redisManager(t)
	ctx := context.Background()
	conn, _ := m.Connection()
	r := NewRepository(NewRedis(conn, nil, "golara-php-"), WithCodec(PHPCodec{RawNumbers: true}))
	check(t, Put(ctx, r, "n", 5, time.Minute))
	check(t, Put(ctx, r, "s", "hello", time.Minute))
	if v, _ := conn.Get(ctx, "golara-test-database-golara-php-n").Result(); v != "5" {
		t.Errorf("number = %q", v)
	}
	if v, _ := conn.Get(ctx, "golara-test-database-golara-php-s").Result(); v != `s:5:"hello";` {
		t.Errorf("string = %q", v)
	}
	if n := num(t)(r.Increment(ctx, "n", 1)); n != 6 {
		t.Errorf("increment = %d", n)
	}
	if n, _, _ := Get[int](ctx, r, "n"); n != 6 {
		t.Errorf("Get = %d", n)
	}
	_, _ = r.ForgetMany(ctx, "n", "s")
}
