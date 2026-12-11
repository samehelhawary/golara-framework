package queue

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/redis"
)

// Source: RedisQueueIntegrationTest on a cluster. The queue's scripts
// touch queues:<name>, :delayed, :reserved and :notify together, so on a
// Redis Cluster the queue name must carry a hash tag ("{default}"), as
// the source documents; an untagged name fails with CROSSSLOT.
//
//	GOLARA_REDIS_CLUSTER_ADDRS=redis-cluster:7000,redis-cluster:7001,redis-cluster:7002
func TestRedisDriverCluster(t *testing.T) {
	addrs := os.Getenv("GOLARA_REDIS_CLUSTER_ADDRS")
	if addrs == "" {
		t.Skip("set GOLARA_REDIS_CLUSTER_ADDRS to run against a redis cluster")
	}
	nodes := []any{}
	for _, a := range strings.Split(addrs, ",") {
		nodes = append(nodes, "tcp://"+a)
	}
	cfg, err := redis.ParseConfig(map[string]any{
		"options":  map[string]any{"cluster": "redis", "prefix": fmt.Sprintf("golara-queue-cluster-%d-", time.Now().UnixNano())},
		"clusters": map[string]any{"default": nodes},
	})
	if err != nil {
		t.Fatal(err)
	}
	m := redis.NewManager(cfg)
	t.Cleanup(func() { _ = m.Close() })
	d := NewRedisDriver(func(context.Context) (*redis.Conn, error) { return m.Connection() }, RedisOptions{RetryAfter: time.Minute})
	ctx := context.Background()
	q := "{default}"

	if _, err := d.Push(ctx, q, []byte(`{"uuid":"a","attempts":0}`), 0); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Push(ctx, q, []byte(`{"uuid":"b","attempts":0}`), time.Hour); err != nil {
		t.Fatal(err)
	}
	if n, err := d.Size(ctx, q); err != nil || n != 2 {
		t.Fatalf("size = %d, %v", n, err)
	}
	j, err := d.Pop(ctx, q)
	if err != nil || j == nil {
		t.Fatalf("pop = %v, %v", j, err)
	}
	if !strings.Contains(string(j.Body()), `"uuid":"a"`) || j.Attempts() != 1 {
		t.Errorf("job = %s, attempts %d", j.Body(), j.Attempts())
	}
	if err := j.Release(ctx, 0); err != nil {
		t.Fatal(err)
	}
	j, err = d.Pop(ctx, q)
	if err != nil || j == nil || j.Attempts() != 2 {
		t.Fatalf("pop after release = %v, %v", j, err)
	}
	if err := j.Delete(ctx); err != nil {
		t.Fatal(err)
	}
	if n, err := d.Clear(ctx, q); err != nil || n != 1 {
		t.Errorf("clear = %d, %v", n, err)
	}

	// Without a hash tag the queue's keys hash to different slots.
	_, err = d.Push(ctx, "untagged", []byte(`{"uuid":"c"}`), 0)
	if err == nil || !strings.Contains(err.Error(), "CROSSSLOT") {
		t.Errorf("untagged push = %v", err)
	}
}
