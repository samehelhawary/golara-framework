package redis

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"
)

// clusterIntegration connects to the compose redis-cluster service
// through the manager's "clusters" configuration:
//
//	GOLARA_REDIS_CLUSTER_ADDRS=redis-cluster:7000,redis-cluster:7001,redis-cluster:7002
//
// (the nodes announce the hostname redis-cluster, so run on the compose
// network; see docker-compose.yml).
func clusterIntegration(t *testing.T) *Conn {
	t.Helper()
	addrs := os.Getenv("GOLARA_REDIS_CLUSTER_ADDRS")
	if addrs == "" {
		t.Skip("set GOLARA_REDIS_CLUSTER_ADDRS to run against a redis cluster")
	}
	nodes := []any{}
	for _, a := range strings.Split(addrs, ",") {
		nodes = append(nodes, "tcp://"+a)
	}
	prefix := fmt.Sprintf("golara-cluster-%d-", time.Now().UnixNano())
	cfg, err := ParseConfig(map[string]any{
		"options":  map[string]any{"cluster": "redis", "prefix": prefix},
		"clusters": map[string]any{"default": nodes},
	})
	if err != nil {
		t.Fatal(err)
	}
	m := NewManager(cfg)
	c, err := m.Connection()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })
	if !c.IsCluster() {
		t.Fatal("not a cluster connection")
	}
	return c
}

// Source: RedisConnectionTest (cluster connections): commands, keys that
// hash to different slots, pipelines and same-slot transactions.
func TestClusterIntegration(t *testing.T) {
	c := clusterIntegration(t)
	ctx := context.Background()
	cc := c.UniversalClient.(*goredis.ClusterClient)

	// Keys spread over the masters; each command is routed to its slot.
	slots := map[int64]bool{}
	for i := range 20 {
		k := c.Key(fmt.Sprintf("k%d", i))
		if err := c.Set(ctx, k, i, time.Minute).Err(); err != nil {
			t.Fatal(err)
		}
		s, err := cc.ClusterKeySlot(ctx, k).Result()
		if err != nil {
			t.Fatal(err)
		}
		slots[s/5461] = true
	}
	if len(slots) < 2 {
		t.Errorf("keys landed on %d masters", len(slots))
	}
	if v, _ := c.Get(ctx, c.Key("k7")).Int(); v != 7 {
		t.Errorf("get = %d", v)
	}

	// A plain pipeline is split per node.
	cmds, err := c.Pipelined(ctx, func(p goredis.Pipeliner) error {
		for i := range 20 {
			p.Get(ctx, c.Key(fmt.Sprintf("k%d", i)))
		}
		return nil
	})
	if err != nil || len(cmds) != 20 {
		t.Fatalf("pipeline = %d, %v", len(cmds), err)
	}

	// Multi-key commands need one slot: hash tags put keys together;
	// without them the cluster refuses with CROSSSLOT.
	tagged := []string{c.Key("{user:1}:a"), c.Key("{user:1}:b")}
	if err := c.MSet(ctx, tagged[0], "a", tagged[1], "b").Err(); err != nil {
		t.Fatalf("hash-tagged mset: %v", err)
	}
	if !HasHashTag(tagged[0]) {
		t.Error("hash tag not detected")
	}
	if _, err := c.TxPipelined(ctx, func(p goredis.Pipeliner) error {
		p.Incr(ctx, c.Key("{tx}n"))
		p.Incr(ctx, c.Key("{tx}n"))
		return nil
	}); err != nil {
		t.Fatalf("same-slot transaction: %v", err)
	}
	if n, _ := c.Get(ctx, c.Key("{tx}n")).Int(); n != 2 {
		t.Errorf("tx counter = %d", n)
	}
	err = c.MSet(ctx, c.Key("x1"), "1", c.Key("x2"), "2", c.Key("x3"), "3", c.Key("x4"), "4").Err()
	if err == nil || !strings.Contains(err.Error(), "CROSSSLOT") {
		t.Errorf("cross-slot mset = %v", err)
	}
}

// Source: DurationLimiterTest, ConcurrentLimiterTest on a cluster: the
// throttle keeps one key; the funnel's slots share the name's hash tag.
func TestClusterLimitersIntegration(t *testing.T) {
	c := clusterIntegration(t)
	ctx := context.Background()

	var ran atomic.Int32
	for range 3 {
		_ = c.Throttle("cluster-throttle").Allow(2).Every(time.Minute).Then(ctx, func(context.Context) error {
			ran.Add(1)
			return nil
		}, func(error) error { return nil })
	}
	if ran.Load() != 2 {
		t.Errorf("throttle ran %d times", ran.Load())
	}

	l := NewConcurrencyLimiter(c, "cluster-funnel", 2, time.Minute)
	for _, s := range l.Slots() {
		if !strings.HasPrefix(s, "{cluster-funnel}") {
			t.Errorf("slot %q has no hash tag", s)
		}
	}
	ran.Store(0)
	err := c.Funnel("cluster-funnel").Limit(2).ReleaseAfter(time.Minute).Then(ctx, func(context.Context) error {
		ran.Add(1)
		return nil
	})
	if err != nil || ran.Load() != 1 {
		t.Errorf("funnel = %v, ran %d", err, ran.Load())
	}
	// Two holders fill the funnel; a third times out.
	s1, err1 := l.Acquire(ctx, "a")
	s2, err2 := l.Acquire(ctx, "b")
	if err1 != nil || err2 != nil || s1 == "" || s2 == "" {
		t.Fatalf("acquire = %q %v, %q %v", s1, err1, s2, err2)
	}
	err = c.Funnel("cluster-funnel").Limit(2).ReleaseAfter(time.Minute).Block(200*time.Millisecond).Then(ctx, func(context.Context) error { return nil })
	if !errors.Is(err, ErrLimiterTimeout) {
		t.Errorf("full funnel = %v", err)
	}
	_ = l.Release(ctx, s1, "a")
	_ = l.Release(ctx, s2, "b")
}

// Source: RedisConnectorTest / predis replication=sentinel: the
// connection asks the sentinels for the master of the service:
//
//	GOLARA_REDIS_SENTINEL_ADDRS=redis-sentinel:26379 (GOLARA_REDIS_SENTINEL_SERVICE, mymaster)
func TestSentinelIntegration(t *testing.T) {
	addrs := os.Getenv("GOLARA_REDIS_SENTINEL_ADDRS")
	if addrs == "" {
		t.Skip("set GOLARA_REDIS_SENTINEL_ADDRS to run against redis sentinel")
	}
	service := os.Getenv("GOLARA_REDIS_SENTINEL_SERVICE")
	if service == "" {
		service = "mymaster"
	}
	sentinels := []any{}
	for _, a := range strings.Split(addrs, ",") {
		sentinels = append(sentinels, "tcp://"+a)
	}
	prefix := fmt.Sprintf("golara-sentinel-%d-", time.Now().UnixNano())
	cfg, err := ParseConfig(map[string]any{
		"options": map[string]any{"replication": "sentinel", "service": service, "prefix": prefix},
		"default": sentinels,
	})
	if err != nil {
		t.Fatal(err)
	}
	m := NewManager(cfg)
	t.Cleanup(func() { _ = m.Close() })
	c, err := m.Connection()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := c.Set(ctx, c.Key("k"), "v", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	if v, _ := c.Get(ctx, c.Key("k")).Result(); v != "v" {
		t.Errorf("get = %q", v)
	}
	role, err := c.Do(ctx, "ROLE").Slice()
	if err != nil || len(role) == 0 || role[0] != "master" {
		t.Errorf("role = %v, %v", role, err)
	}
	if err := c.Del(ctx, c.Key("k")).Err(); err != nil {
		t.Error(err)
	}
}
