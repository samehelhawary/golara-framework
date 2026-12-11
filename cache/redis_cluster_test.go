package cache

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/redis"
)

// clusterConn connects to the compose redis-cluster service
// (GOLARA_REDIS_CLUSTER_ADDRS=redis-cluster:7000,redis-cluster:7001,redis-cluster:7002,
// on the compose network) or skips.
func clusterConn(t *testing.T) *redis.Conn {
	t.Helper()
	addrs := os.Getenv("GOLARA_REDIS_CLUSTER_ADDRS")
	if addrs == "" {
		t.Skip("set GOLARA_REDIS_CLUSTER_ADDRS to run against a redis cluster")
	}
	nodes := []any{}
	for _, a := range strings.Split(addrs, ",") {
		nodes = append(nodes, "tcp://"+a)
	}
	cfg, err := redis.ParseConfig(map[string]any{
		"options":  map[string]any{"cluster": "redis", "prefix": fmt.Sprintf("golara-cache-cluster-%d-", time.Now().UnixNano())},
		"clusters": map[string]any{"default": nodes},
	})
	if err != nil {
		t.Fatal(err)
	}
	m := redis.NewManager(cfg)
	t.Cleanup(func() { _ = m.Close() })
	c, err := m.Connection()
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// Source: RedisCacheIntegrationTest and RedisStoreTest against a cluster
// connection: single-key commands route by slot; many and putMany avoid
// cross-slot commands; locks and tags work.
func TestRedisClusterStore(t *testing.T) {
	conn := clusterConn(t)
	ctx := context.Background()
	s := NewRedis(conn, nil, "")
	r := NewRepository(s)

	values := map[string][]byte{}
	keys := []string{}
	for i := range 10 {
		k := fmt.Sprintf("key-%d", i)
		values[k] = []byte(fmt.Sprint(i))
		keys = append(keys, k)
	}
	check(t, r.PutMany(ctx, values, time.Minute))
	got, err := r.Many(ctx, append(keys, "missing"))
	check(t, err)
	if len(got) != 10 || string(got["key-3"]) != "3" {
		t.Errorf("many = %q", got)
	}
	want(t, yes(t)(r.Add(ctx, "added", []byte("1"), time.Minute)), true, "add")
	want(t, yes(t)(r.Add(ctx, "added", []byte("2"), time.Minute)), false, "add again")
	if n := num(t)(r.Increment(ctx, "counter", 3)); n != 3 {
		t.Errorf("increment = %d", n)
	}
	check(t, r.Forever(ctx, "forever", []byte("x")))
	want(t, yes(t)(r.Forget(ctx, "forever")), true, "forget")

	// Locks: one owner at a time, released by the owner only.
	l, err := r.Lock("cluster-lock", time.Minute)
	check(t, err)
	l2, err := r.Lock("cluster-lock", time.Minute)
	check(t, err)
	want(t, yes(t)(l.Get(ctx)), true, "lock")
	want(t, yes(t)(l2.Get(ctx)), false, "second lock")
	want(t, yes(t)(l.Release(ctx)), true, "release")

	// Tags: entries sets and tagged values live in different slots; each
	// command touches one key, and flushing a tag deletes its entries.
	tagged, err := r.Tags("people", "votes")
	check(t, err)
	check(t, tagged.Put(ctx, "name", []byte("Sally"), time.Minute))
	check(t, tagged.PutMany(ctx, map[string][]byte{"a": []byte("1"), "b": []byte("2")}, time.Minute))
	tg, err := tagged.Many(ctx, []string{"name", "a", "b"})
	check(t, err)
	if len(tg) != 3 {
		t.Errorf("tagged many = %q", tg)
	}
	people, _ := r.Tags("people")
	check(t, people.Flush(ctx))
	if v, ok, _ := tagged.Get(ctx, "name"); ok {
		t.Errorf("tagged value survived the flush: %q", v)
	}
	check(t, s.FlushStaleTags(ctx))

	// Flush reaches every master, not one node.
	check(t, r.Flush(ctx))
	got, err = r.Many(ctx, keys)
	check(t, err)
	if len(got) != 0 {
		t.Errorf("after flush = %q", got)
	}
}
