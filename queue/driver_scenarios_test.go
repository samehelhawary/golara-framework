package queue

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// durableEnv is a durable driver under test: its connection on a manager
// with a fake clock.
type durableEnv struct {
	m     *Manager
	c     *Connection
	clk   *fakeClock
	retry time.Duration // the connection's retry_after
}

// newDurableEnv builds a manager whose "durable" connection uses cfg and
// extra drivers, with a fake clock.
func newDurableEnv(t *testing.T, cfg map[string]any, extend func(m *Manager)) durableEnv {
	t.Helper()
	clk := &fakeClock{now: time.Unix(1700000000, 0)}
	m, _ := newTestManager(t, WithClock(clk.Now))
	m.cfg.Connections["durable"] = cfg
	extend(m)
	c, err := m.Connection("durable")
	if err != nil {
		t.Fatal(err)
	}
	retry, _ := cfg["retry_after"].(int)
	return durableEnv{m: m, c: c, clk: clk, retry: time.Duration(retry) * time.Second}
}

func mustPop(t *testing.T, c *Connection, queue string) *Job {
	t.Helper()
	j, err := c.Pop(context.Background(), queue)
	if err != nil {
		t.Fatal(err)
	}
	if j == nil {
		t.Fatal("no job")
	}
	return j
}

func wantNoJob(t *testing.T, c *Connection, queue string) {
	t.Helper()
	j, err := c.Pop(context.Background(), queue)
	if err != nil {
		t.Fatal(err)
	}
	if j != nil {
		t.Fatalf("got job %s, want none", j.ID())
	}
}

func wantSize(t *testing.T, c *Connection, queue string, n int64) {
	t.Helper()
	got, err := c.Size(context.Background(), queue)
	if err != nil {
		t.Fatal(err)
	}
	if got != n {
		t.Fatalf("size = %d, want %d", got, n)
	}
}

func jobValue(t *testing.T, j *Job) string {
	t.Helper()
	h, err := j.handler()
	if err != nil {
		t.Fatal(err)
	}
	return h.(recordJob).Value
}

// runDurableScenarios runs the behaviour every durable driver shares.
func runDurableScenarios(t *testing.T, newEnv func(t *testing.T) durableEnv) {
	ctx := context.Background()

	// Source: QueueDatabaseQueueUnitTest::testPushProperlyPushesJobOntoDatabase,
	// QueueRedisQueueTest::testPushProperlyPushesJobOntoRedis,
	// RedisQueueIntegrationTest::testExpiredJobsArePopped (delete).
	t.Run("push pop delete", func(t *testing.T) {
		e := newEnv(t)
		id, err := e.c.Push(ctx, recordJob{Value: "a"}, "")
		if err != nil || id == "" {
			t.Fatalf("push: %q %v", id, err)
		}
		wantSize(t, e.c, "", 1)
		j := mustPop(t, e.c, "")
		if j.ID() != id || j.Attempts() != 1 || jobValue(t, j) != "a" {
			t.Errorf("job = %s attempts %d, want %s attempts 1", j.ID(), j.Attempts(), id)
		}
		wantNoJob(t, e.c, "")
		wantSize(t, e.c, "", 1) // reserved jobs count
		if err := j.raw.Delete(ctx); err != nil {
			t.Fatal(err)
		}
		wantSize(t, e.c, "", 0)
	})

	// Source: QueueDatabaseQueueUnitTest::testDelayedPushProperlyPushesJobOntoDatabase,
	// RedisQueueIntegrationTest::testDelayedPushProperlyPushesJobOntoRedis.
	t.Run("delayed", func(t *testing.T) {
		e := newEnv(t)
		if _, err := e.c.Later(ctx, 10*time.Second, recordJob{Value: "later"}, ""); err != nil {
			t.Fatal(err)
		}
		wantNoJob(t, e.c, "")
		mon := e.c.driver.(Monitorable)
		if n, _ := mon.DelayedSize(ctx, "default"); n != 1 {
			t.Errorf("delayed size = %d", n)
		}
		e.clk.Add(10 * time.Second)
		if j := mustPop(t, e.c, ""); jobValue(t, j) != "later" {
			t.Error("wrong job")
		}
	})

	// Source: RedisQueueIntegrationTest::testRelease, testReleaseInThePast,
	// QueueDatabaseQueueIntegrationTest::testReleasedJobIsAvailableAgain? (release).
	t.Run("release", func(t *testing.T) {
		e := newEnv(t)
		push(t, e.c, recordJob{Value: "r"})
		j := mustPop(t, e.c, "")
		if err := j.raw.Release(ctx, 5*time.Second); err != nil {
			t.Fatal(err)
		}
		wantNoJob(t, e.c, "")
		wantSize(t, e.c, "", 1)
		e.clk.Add(5 * time.Second)
		j = mustPop(t, e.c, "")
		if j.Attempts() != 2 || jobValue(t, j) != "r" {
			t.Errorf("attempts = %d, want 2", j.Attempts())
		}
		if err := j.raw.Release(ctx, 0); err != nil {
			t.Fatal(err)
		}
		if j = mustPop(t, e.c, ""); j.Attempts() != 3 {
			t.Errorf("attempts = %d, want 3", j.Attempts())
		}
	})

	// A worker that dies mid-job leaves its job reserved: it is handed out
	// again after retry_after.
	// Source: RedisQueueIntegrationTest::testExpiredJobsArePopped,
	// QueueDatabaseQueueIntegrationTest::testPoppingExpiredReservedJobs? (isReservedButExpired).
	t.Run("expired reservation", func(t *testing.T) {
		e := newEnv(t)
		push(t, e.c, recordJob{Value: "crash"})
		first := mustPop(t, e.c, "")
		wantNoJob(t, e.c, "")
		e.clk.Add(e.retry - time.Second)
		wantNoJob(t, e.c, "")
		e.clk.Add(time.Second)
		again := mustPop(t, e.c, "")
		if again.Attempts() != 2 || jobValue(t, again) != "crash" {
			t.Errorf("attempts = %d", again.Attempts())
		}
		_ = first
		if err := again.raw.Delete(ctx); err != nil {
			t.Fatal(err)
		}
		wantSize(t, e.c, "", 0)
	})

	t.Run("queues and order", func(t *testing.T) {
		e := newEnv(t)
		for _, v := range []string{"1", "2", "3"} {
			if _, err := e.c.Push(ctx, recordJob{Value: v}, "a"); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := e.c.Push(ctx, recordJob{Value: "b"}, "b"); err != nil {
			t.Fatal(err)
		}
		wantSize(t, e.c, "a", 3)
		wantSize(t, e.c, "b", 1)
		for _, v := range []string{"1", "2", "3"} {
			if got := jobValue(t, mustPop(t, e.c, "a")); got != v {
				t.Errorf("popped %s, want %s", got, v)
			}
		}
		if got := jobValue(t, mustPop(t, e.c, "b")); got != "b" {
			t.Error(got)
		}
	})

	// Source: QueueDatabaseQueueIntegrationTest::testClear? , RedisQueueIntegrationTest::testClear,
	// testSize? (pending, delayed, reserved sizes).
	t.Run("sizes and clear", func(t *testing.T) {
		e := newEnv(t)
		push(t, e.c, recordJob{Value: "x"}, recordJob{Value: "y"})
		if _, err := e.c.Later(ctx, time.Minute, recordJob{Value: "z"}, ""); err != nil {
			t.Fatal(err)
		}
		mustPop(t, e.c, "")
		mon := e.c.driver.(Monitorable)
		for name, f := range map[string]func(context.Context, string) (int64, error){
			"pending": mon.PendingSize, "delayed": mon.DelayedSize, "reserved": mon.ReservedSize,
		} {
			if n, err := f(ctx, "default"); err != nil || n != 1 {
				t.Errorf("%s = %d %v", name, n, err)
			}
		}
		at, ok, err := mon.OldestPending(ctx, "default")
		if err != nil || !ok || at.Unix() != 1700000000 {
			t.Errorf("oldest pending = %v %v %v", at, ok, err)
		}
		n, err := e.c.driver.(Clearer).Clear(ctx, "default")
		if err != nil || n != 3 {
			t.Errorf("clear = %d %v", n, err)
		}
		wantSize(t, e.c, "", 0)
		if _, ok, _ := mon.OldestPending(ctx, "default"); ok {
			t.Error("oldest pending on an empty queue")
		}
	})

	// The worker runs the jobs and deletes them.
	t.Run("worker", func(t *testing.T) {
		e := newEnv(t)
		var want []string
		for i := range 20 {
			v := fmt.Sprint(i)
			want = append(want, v)
			push(t, e.c, recordJob{Value: v})
		}
		w := NewWorker(e.m, WorkerOptions{Connection: "durable", Concurrency: 4, StopWhenEmpty: true})
		w.Sleep = func(context.Context, time.Duration) {}
		if _, err := w.Run(ctx); err != nil {
			t.Fatal(err)
		}
		got := takeHandled()
		sort.Strings(got)
		sort.Strings(want)
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("handled %v", got)
		}
		wantSize(t, e.c, "", 0)
	})
}

// concurrentPops pops n jobs with several goroutines and fails if a job
// is handed out twice: reservations are exclusive.
func concurrentPops(t *testing.T, c *Connection, n, workers int) {
	t.Helper()
	ctx := context.Background()
	for i := range n {
		if _, err := c.Push(ctx, recordJob{Value: fmt.Sprint(i)}, "conc"); err != nil {
			t.Fatal(err)
		}
	}
	var mu sync.Mutex
	seen := map[string]int{}
	var done atomic.Int64
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			idle := 0
			for done.Load() < int64(n) && idle < 200 {
				j, err := c.Pop(ctx, "conc")
				if err != nil {
					t.Logf("pop: %v", err) // lock contention on SQLite
					time.Sleep(time.Millisecond)
					continue
				}
				if j == nil {
					idle++
					time.Sleep(time.Millisecond)
					continue
				}
				v := jobValue(t, j)
				mu.Lock()
				seen[v]++
				mu.Unlock()
				for {
					if err := j.raw.Delete(ctx); err == nil {
						break
					}
					time.Sleep(time.Millisecond)
				}
				done.Add(1)
			}
		})
	}
	wg.Wait()
	if len(seen) != n {
		t.Errorf("ran %d distinct jobs, want %d", len(seen), n)
	}
	for v, k := range seen {
		if k != 1 {
			t.Errorf("job %s ran %d times", v, k)
		}
	}
}
