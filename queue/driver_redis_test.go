package queue

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/redis"
)

// queueRedis connects to GOLARA_REDIS_URL (e.g. redis://localhost:6379/15,
// docker compose up -d redis) or skips. Keys carry a per-test prefix.
func queueRedis(t testing.TB) (*redis.Manager, string) {
	t.Helper()
	url := os.Getenv("GOLARA_REDIS_URL")
	if url == "" {
		t.Skip("set GOLARA_REDIS_URL to run against redis")
	}
	prefix := fmt.Sprintf("golara-test-queue-%d-", time.Now().UnixNano())
	cfg, err := redis.ParseConfig(map[string]any{
		"options": map[string]any{"prefix": prefix},
		"default": map[string]any{"url": url},
	})
	if err != nil {
		t.Fatal(err)
	}
	m := redis.NewManager(cfg)
	conn, err := m.Connection()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := conn.Ping(ctx).Err(); err != nil {
		t.Fatalf("redis: %v", err)
	}
	t.Cleanup(func() {
		keys, _ := conn.Keys(ctx, prefix+"*").Result()
		if len(keys) > 0 {
			conn.Del(ctx, keys...)
		}
		_ = m.Close()
	})
	return m, prefix
}

func redisEnv(t *testing.T, rm *redis.Manager, extra map[string]any) durableEnv {
	t.Helper()
	// Each test starts from empty queues.
	conn, err := rm.Connection()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if keys, _ := conn.Keys(ctx, conn.Prefix()+"*").Result(); len(keys) > 0 {
		conn.Del(ctx, keys...)
	}
	cfg := map[string]any{"driver": "redis", "connection": "default", "retry_after": 90}
	for k, v := range extra {
		cfg[k] = v
	}
	return newDurableEnv(t, cfg, func(m *Manager) {
		m.Extend("redis", RedisDriverFactory(func(name string) (*redis.Conn, error) { return rm.Connection(name) }))
	})
}

func TestRedisDriver(t *testing.T) {
	rm, prefix := queueRedis(t)
	runDurableScenarios(t, func(t *testing.T) durableEnv { return redisEnv(t, rm, nil) })
	t.Run("concurrent pops", func(t *testing.T) {
		e := redisEnv(t, rm, nil)
		e.clk.now = time.Now() // real time: other goroutines race the clock
		concurrentPops(t, e.c, 300, 8)
		_, _ = e.c.driver.(Clearer).Clear(context.Background(), "conc")
	})
	ctx := context.Background()
	conn, _ := rm.Connection()

	// A grouped pop reserves each job on its own, with its own expiry, as
	// single pops do; jobs reserved for a worker that never runs them
	// come back after retry_after.
	t.Run("grouped pops", func(t *testing.T) {
		e := redisEnv(t, rm, nil)
		for i := range 5 {
			if _, err := e.c.Push(ctx, recordJob{Value: string(rune('a' + i))}, "grp"); err != nil {
				t.Fatal(err)
			}
		}
		d := e.c.driver.(*RedisDriver)
		key := prefix + "queues:grp"
		got, err := d.popMany(ctx, key, 3)
		if err != nil || len(got) != 3 {
			t.Fatalf("popMany = %v, %v", got, err)
		}
		reserved, _ := conn.ZRangeWithScores(ctx, key+":reserved", 0, -1).Result()
		if len(reserved) != 3 {
			t.Fatalf("reserved = %v", reserved)
		}
		for _, r := range reserved {
			if r.Score != float64(e.clk.now.Add(90*time.Second).Unix()) {
				t.Errorf("expiry %v", r.Score)
			}
		}
		for _, p := range got {
			if !strings.HasSuffix(p.job, `"attempts":0}`) || !strings.HasSuffix(p.reserved, `"attempts":1}`) {
				t.Errorf("pair %q / %q", p.job, p.reserved)
			}
		}
		if n, _ := conn.LLen(ctx, key).Result(); n != 2 {
			t.Errorf("left %d", n)
		}
		if n, _ := conn.LLen(ctx, key+":notify").Result(); n != 2 {
			t.Errorf("notify %d", n)
		}
		// The three are never run: after retry_after they are handed out
		// again, with their attempts counted.
		e.clk.now = e.clk.now.Add(91 * time.Second)
		again, err := d.popMany(ctx, key, 10)
		if err != nil || len(again) != 5 {
			t.Fatalf("again = %d, %v", len(again), err)
		}
		retried := 0
		for _, p := range again {
			if strings.HasSuffix(p.reserved, `"attempts":2}`) {
				retried++
			}
		}
		if retried != 3 {
			t.Errorf("%d jobs came back", retried)
		}
		// Concurrent deletes share ZREMs and remove every job.
		var wg sync.WaitGroup
		for _, p := range again {
			wg.Go(func() {
				j := &redisJob{d: d, c: conn, key: key, reserved: p.reserved}
				if err := j.Delete(ctx); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		if n, _ := conn.ZCard(ctx, key+":reserved").Result(); n != 0 {
			t.Errorf("reserved after deletes = %d", n)
		}
	})

	// The keys and payloads are the source framework's.
	// Source: QueueRedisQueueTest::testPushProperlyPushesJobOntoRedis,
	// testDelayedPushProperlyPushesJobOntoRedis, RedisQueueIntegrationTest::testPopProperlyPopsJobOffOfRedis.
	t.Run("layout", func(t *testing.T) {
		e := redisEnv(t, rm, nil)
		id, err := e.c.Push(ctx, recordJob{Value: "k"}, "mail")
		if err != nil || len(id) != 32 {
			t.Fatalf("id %q %v", id, err)
		}
		list, err := conn.LRange(ctx, prefix+"queues:mail", 0, -1).Result()
		if err != nil || len(list) != 1 {
			t.Fatalf("list %v %v", list, err)
		}
		if !strings.HasSuffix(list[0], `,"id":"`+id+`","attempts":0}`) {
			t.Errorf("payload = %s", list[0])
		}
		if n, _ := conn.LLen(ctx, prefix+"queues:mail:notify").Result(); n != 1 {
			t.Errorf("notify = %d", n)
		}
		j := mustPop(t, e.c, "mail")
		reserved, _ := conn.ZRangeWithScores(ctx, prefix+"queues:mail:reserved", 0, -1).Result()
		if len(reserved) != 1 || reserved[0].Score != 1700000090 ||
			reserved[0].Member != strings.TrimSuffix(list[0], `0}`)+`1}` {
			t.Errorf("reserved = %v", reserved)
		}
		if j.ID() != id || string(j.raw.Body()) != list[0] || j.raw.(*redisJob).Reserved() != reserved[0].Member {
			t.Error("job fields")
		}
		if n, _ := conn.LLen(ctx, prefix+"queues:mail:notify").Result(); n != 0 {
			t.Errorf("notify after pop = %d", n)
		}
		if _, err := e.c.Later(ctx, time.Minute, recordJob{Value: "d"}, "mail"); err != nil {
			t.Fatal(err)
		}
		delayed, _ := conn.ZRangeWithScores(ctx, prefix+"queues:mail:delayed", 0, -1).Result()
		if len(delayed) != 1 || delayed[0].Score != 1700000060 {
			t.Errorf("delayed = %v", delayed)
		}
		// A released job goes to the delayed set as it was reserved.
		if err := j.raw.Release(ctx, 5*time.Second); err != nil {
			t.Fatal(err)
		}
		delayed, _ = conn.ZRangeWithScores(ctx, prefix+"queues:mail:delayed", 0, -1).Result()
		if len(delayed) != 2 || delayed[0].Member != reserved[0].Member || delayed[0].Score != 1700000005 {
			t.Errorf("released = %v", delayed)
		}
	})

	// Empty arrays and key order survive a retry: the pop script
	// increments the attempts in place.
	t.Run("payload kept verbatim", func(t *testing.T) {
		e := redisEnv(t, rm, nil)
		raw := []byte(`{"uuid":"u","displayName":"Tests.RecordJob","job":"golara","maxTries":null,"data":{"commandName":"Tests.RecordJob","command":{"value":"v","list":[],"path":"a/b"}},"id":"abc","attempts":4}`)
		if _, err := e.c.PushRaw(ctx, raw, "", 0); err != nil {
			t.Fatal(err)
		}
		j := mustPop(t, e.c, "")
		want := bytes.Replace(raw, []byte(`"attempts":4}`), []byte(`"attempts":5}`), 1)
		if j.raw.(*redisJob).Reserved() != string(want) || j.Attempts() != 5 || j.ID() != "abc" {
			t.Errorf("reserved = %s attempts %d", j.raw.(*redisJob).Reserved(), j.Attempts())
		}
		// Other payloads go through cjson, as in the source framework.
		if _, err := e.c.PushRaw(ctx, []byte(`{"attempts":1,"id":"x","n":[]}`), "", 0); err != nil {
			t.Fatal(err)
		}
		j = mustPop(t, e.c, "")
		if r := j.raw.(*redisJob).Reserved(); !strings.Contains(r, `"attempts":2`) || j.Attempts() != 2 || j.ID() != "x" {
			t.Errorf("cjson reserved = %s", r)
		}
	})

	// A payload produced by the source framework pops, and a PHP worker
	// could pop what Go pushed (same keys and fields).
	t.Run("php payload", func(t *testing.T) {
		e := redisEnv(t, rm, nil)
		raw, err := os.ReadFile("testdata/php_payload.json")
		if err != nil {
			t.Fatal(err)
		}
		raw = bytes.TrimSpace(raw)
		id, err := e.c.PushRaw(ctx, raw, "", 0)
		if err != nil || id != "R2xLm0YbJ0" {
			t.Fatalf("id %q %v", id, err)
		}
		j := mustPop(t, e.c, "")
		p, err := j.Payload()
		if err != nil || !p.IsPHP() || j.Attempts() != 1 {
			t.Fatalf("payload %v attempts %d", err, j.Attempts())
		}
		if _, err := DecodePayload([]byte(j.raw.(*redisJob).Reserved())); err != nil {
			t.Error(err)
		}
	})

	// Source: RedisQueueIntegrationTest::testBlockingPop, testBlockingPopProperlyPopsJobOffOfRedis.
	t.Run("block for", func(t *testing.T) {
		e := redisEnv(t, rm, map[string]any{"block_for": 2})
		e.clk.now = time.Now()
		go func() {
			time.Sleep(200 * time.Millisecond)
			push(t, e.c, recordJob{Value: "late"})
		}()
		start := time.Now()
		j, err := e.c.Pop(ctx, "")
		if err != nil || j == nil || jobValue(t, j) != "late" {
			t.Fatalf("pop = %v %v", j, err)
		}
		if time.Since(start) > 1500*time.Millisecond {
			t.Errorf("waited %v", time.Since(start))
		}
		// Nothing arrives: Pop returns after block_for.
		start = time.Now()
		if j, err := e.c.Pop(ctx, ""); err != nil || j != nil {
			t.Fatalf("empty pop = %v %v", j, err)
		}
		if d := time.Since(start); d < time.Second {
			t.Errorf("returned after %v", d)
		}
		// A canceled ctx stops waiting (block_for 0 waits until then).
		e0 := redisEnv(t, rm, map[string]any{"block_for": 0})
		cctx, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
		defer cancel()
		if j, err := e0.c.Pop(cctx, ""); j != nil || err != nil {
			t.Errorf("canceled pop = %v %v", j, err)
		}
	})

	// Source: RedisQueue::migrate with retry_after null.
	t.Run("no retry after", func(t *testing.T) {
		e := redisEnv(t, rm, map[string]any{"retry_after": nil})
		push(t, e.c, recordJob{Value: "n"})
		mustPop(t, e.c, "")
		e.clk.Add(24 * time.Hour)
		wantNoJob(t, e.c, "")
	})

	// The scripts are reloaded when Redis lost them.
	t.Run("noscript", func(t *testing.T) {
		e := redisEnv(t, rm, nil)
		push(t, e.c, recordJob{Value: "s"})
		if err := conn.ScriptFlush(ctx).Err(); err != nil {
			t.Fatal(err)
		}
		if j := mustPop(t, e.c, ""); jobValue(t, j) != "s" {
			t.Error("wrong job")
		}
	})

	// Source: RedisQueueIntegrationTest::testMigrateMoreThan100Jobs.
	t.Run("migrate more than 100", func(t *testing.T) {
		e := redisEnv(t, rm, nil)
		for i := range 150 {
			if _, err := e.c.Later(ctx, time.Second, recordJob{Value: fmt.Sprint(i)}, "many"); err != nil {
				t.Fatal(err)
			}
		}
		e.clk.Add(time.Second)
		// Same-score members leave the sorted set in member order, as in
		// the source: every job is migrated, in no particular order.
		seen := map[string]bool{}
		for range 150 {
			seen[jobValue(t, mustPop(t, e.c, "many"))] = true
		}
		if len(seen) != 150 {
			t.Errorf("distinct jobs = %d", len(seen))
		}
		wantNoJob(t, e.c, "many")
		if n, _ := conn.LLen(ctx, prefix+"queues:many:notify").Result(); n != 0 {
			t.Errorf("notify = %d", n)
		}
	})

	// Source: RedisQueueIntegrationTest::testPayloadHooksAreAppliedToTheQueuedPayload.
	t.Run("payload hooks", func(t *testing.T) {
		e := redisEnv(t, rm, nil)
		e.m.CreatePayloadUsing(func(context.Context, string, string, *Payload) ([]Field, error) {
			return []Field{{Key: "custom", Value: []byte(`{"n":[]}`)}}, nil
		})
		push(t, e.c, recordJob{Value: "h"})
		j := mustPop(t, e.c, "")
		p, err := j.Payload()
		if err != nil {
			t.Fatal(err)
		}
		if v, ok := p.Get("custom"); !ok || string(v) != `{"n":[]}` {
			t.Errorf("custom = %s", v)
		}
		if r := j.raw.(*redisJob).Reserved(); !strings.Contains(r, `"custom":{"n":[]}`) || !strings.HasSuffix(r, `"attempts":1}`) {
			t.Errorf("reserved = %s", r)
		}
	})

	// Source: RedisQueue::migrateExpiredJobs.
	t.Run("migrate", func(t *testing.T) {
		e := redisEnv(t, rm, nil)
		if _, err := e.c.Later(ctx, time.Second, recordJob{Value: "m"}, "mig"); err != nil {
			t.Fatal(err)
		}
		e.clk.Add(time.Second)
		moved, err := e.c.driver.(*RedisDriver).MigrateExpiredJobs(ctx, "queues:mig:delayed", "queues:mig")
		if err != nil || len(moved) != 1 {
			t.Fatalf("moved %v %v", moved, err)
		}
		if n, _ := e.c.driver.(Monitorable).PendingSize(ctx, "mig"); n != 1 {
			t.Errorf("pending = %d", n)
		}
	})
}

func TestRedisPayloadFields(t *testing.T) {
	for _, c := range []struct {
		in       string
		id       string
		attempts int
	}{
		{`{"a":1,"id":"abc","attempts":3}`, "abc", 3},
		{`{"attempts":2,"id":"x","n":{"id":"y","attempts":9}}`, "x", 2},
		{`{"data":{"x":",\"id\":\"no\""},"id":5,"attempts":"1"}`, "5", 1},
		{`{"id":"q\"x","attempts":1}`, `q"x`, 1},
		{`not json`, "", 0},
		{`{"id":null}`, "", 0},
		{`{"id":true,"attempts":1}`, "true", 1},
	} {
		id, n := redisPayloadFields([]byte(c.in))
		if id != c.id || n != c.attempts {
			t.Errorf("redisPayloadFields(%s) = %q %d, want %q %d", c.in, id, n, c.id, c.attempts)
		}
	}
}

func TestRedisDriverFactory(t *testing.T) {
	m, _ := newTestManager(t)
	var asked string
	m.Extend("redis", RedisDriverFactory(func(name string) (*redis.Conn, error) {
		asked = name
		return nil, fmt.Errorf("down")
	}))
	m.cfg.Connections["r"] = map[string]any{"driver": "redis", "connection": "queues", "retry_after": nil, "block_for": 5}
	c, err := m.Connection("r")
	if err != nil {
		t.Fatal(err)
	}
	d := c.driver.(*RedisDriver)
	if !d.opts.NoRetryAfter || d.opts.BlockFor == nil || *d.opts.BlockFor != 5*time.Second || d.opts.MigrationBatchSize != -1 {
		t.Errorf("options = %+v", d.opts)
	}
	ctx := context.Background()
	if _, err := c.Push(ctx, recordJob{}, ""); err == nil || asked != "queues" {
		t.Errorf("push on a failing connection: %v (asked %q)", err, asked)
	}
	for _, f := range []func() error{
		func() error { _, err := c.Pop(ctx, ""); return err },
		func() error { _, err := c.Size(ctx, ""); return err },
		func() error { _, err := d.PendingSize(ctx, ""); return err },
		func() error { _, err := d.DelayedSize(ctx, ""); return err },
		func() error { _, err := d.ReservedSize(ctx, ""); return err },
		func() error { _, err := d.Clear(ctx, ""); return err },
		func() error { _, _, err := d.OldestPending(ctx, ""); return err },
		func() error { _, err := d.MigrateExpiredJobs(ctx, "a", "b"); return err },
	} {
		if f() == nil {
			t.Error("no error from a failing connection")
		}
	}
	d2 := NewRedisDriver(nil, RedisOptions{})
	if d2.opts.RetryAfter != time.Minute || d2.opts.Now == nil {
		t.Errorf("defaults = %+v", d2.opts)
	}
}

// BenchmarkRedisPushPop pushes, pops and deletes one job per operation.
func BenchmarkRedisPushPop(b *testing.B) {
	rm, _ := queueRedis(b)
	m := NewManager(Config{Default: "redis", Connections: map[string]map[string]any{
		"redis": {"driver": "redis", "retry_after": 90},
	}})
	m.Extend("redis", RedisDriverFactory(func(name string) (*redis.Conn, error) { return rm.Connection(name) }))
	c, err := m.Connection()
	if err != nil {
		b.Fatal(err)
	}
	ctx := context.Background()
	b.ReportAllocs()
	for b.Loop() {
		if _, err := c.Push(ctx, recordJob{Value: "x"}, "bench"); err != nil {
			b.Fatal(err)
		}
		j, err := c.Pop(ctx, "bench")
		if err != nil || j == nil {
			b.Fatal(j, err)
		}
		if err := j.raw.Delete(ctx); err != nil {
			b.Fatal(err)
		}
	}
}

// throughputJob does nothing: the throughput benchmark measures the queue.
type throughputJob struct {
	N int `json:"n"`
}

var throughputRuns atomic.Int64

func (throughputJob) Handle(context.Context) error { throughputRuns.Add(1); return nil }

func init() { Register[throughputJob]("Tests.ThroughputJob") }

// BenchmarkRedisWorkerThroughput pushes b.N no-op jobs, then runs a
// worker until the queue is empty, reporting jobs per second of the
// drain (the Phase 6 exit criterion: at least 20k on one node).
// GOLARA_QUEUE_CONCURRENCY sets the worker's concurrency (64).
func BenchmarkRedisWorkerThroughput(b *testing.B) {
	rm, _ := queueRedis(b)
	m := NewManager(Config{Default: "redis", Connections: map[string]map[string]any{
		"redis": {"driver": "redis", "retry_after": 90},
	}}, WithReporter(func(_ context.Context, err error) { b.Log(err) }))
	m.Extend("redis", RedisDriverFactory(func(name string) (*redis.Conn, error) { return rm.Connection(name) }))
	c, err := m.Connection()
	if err != nil {
		b.Fatal(err)
	}
	conc := 64
	if v := os.Getenv("GOLARA_QUEUE_CONCURRENCY"); v != "" {
		_, _ = fmt.Sscan(v, &conc)
	}
	ctx := context.Background()
	n := max(b.N, 20000)
	b.StopTimer()
	var wg sync.WaitGroup
	var next atomic.Int64
	for range 32 {
		wg.Go(func() {
			for i := next.Add(1); i <= int64(n); i = next.Add(1) {
				if _, err := c.Push(ctx, throughputJob{N: int(i)}, "throughput"); err != nil {
					b.Error(err)
					return
				}
			}
		})
	}
	wg.Wait()
	throughputRuns.Store(0)
	w := NewWorker(m, WorkerOptions{Connection: "redis", Queues: []string{"throughput"}, Concurrency: conc, StopWhenEmpty: true, Sleep: time.Millisecond})
	b.StartTimer()
	start := time.Now()
	if _, err := w.Run(ctx); err != nil {
		b.Fatal(err)
	}
	elapsed := time.Since(start)
	b.StopTimer()
	if got := throughputRuns.Load(); got != int64(n) {
		b.Errorf("ran %d jobs, want %d", got, n)
	}
	b.ReportMetric(float64(n)/elapsed.Seconds(), "jobs/s")
}
