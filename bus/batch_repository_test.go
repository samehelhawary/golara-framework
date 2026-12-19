package bus

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/schema"
	"github.com/samehelhawary/golara-framework/queue"
	"github.com/samehelhawary/golara-framework/redis"

	"github.com/samehelhawary/golara-framework/internal/dbtest"
)

type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *fakeClock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// repoContract runs the repository behavior both repositories share.
// Source: DatabaseBatchRepository and BusBatchTest (the counters),
// PruneBatchesCommandTest::testAllowPruningAllUnfinishedBatches,
// testAllowPruningAllCancelledBatches.
func repoContract(t *testing.T, repo PrunableBatchRepository, clk *fakeClock) {
	ctx := context.Background()
	opts := BatchOptions{Queue: "q", AllowFailures: true}
	a, err := repo.Store(ctx, "first", opts)
	if err != nil {
		t.Fatal(err)
	}
	if a.Name != "first" || a.TotalJobs != 0 || a.Options.Queue != "q" || !a.Options.AllowFailures ||
		len(a.FailedJobIDs) != 0 || a.FailedJobIDs == nil || !a.CreatedAt.Equal(clk.now().Truncate(time.Second)) {
		t.Fatalf("stored = %+v", a)
	}
	clk.add(time.Second)
	time.Sleep(time.Millisecond) // ordered UUIDs have a 100µs resolution
	b, _ := repo.Store(ctx, "second", BatchOptions{})
	if err := repo.IncrementTotalJobs(ctx, a.ID, 3); err != nil {
		t.Fatal(err)
	}
	c, err := repo.IncrementFailedJobs(ctx, a.ID, "j1")
	if err != nil || c != (UpdatedBatchJobCounts{PendingJobs: 3, FailedJobs: 1}) {
		t.Fatalf("failed: %+v %v", c, err)
	}
	if c, _ = repo.IncrementFailedJobs(ctx, a.ID, "j2"); c.FailedJobs != 2 {
		t.Fatalf("failed again: %+v", c)
	}
	// A retried job that succeeds leaves the failed ids.
	if c, _ = repo.DecrementPendingJobs(ctx, a.ID, "j1"); c != (UpdatedBatchJobCounts{PendingJobs: 2, FailedJobs: 2}) {
		t.Fatalf("succeeded: %+v", c)
	}
	got, err := repo.Find(ctx, a.ID)
	if err != nil || got.TotalJobs != 3 || got.PendingJobs != 2 || got.FailedJobs != 2 || len(got.FailedJobIDs) != 1 || got.FailedJobIDs[0] != "j2" {
		t.Fatalf("found = %+v %v", got, err)
	}
	if missing, err := repo.Find(ctx, "missing"); missing != nil || err != nil {
		t.Fatalf("missing = %v %v", missing, err)
	}

	list, err := repo.Get(ctx, 10, "")
	if err != nil || len(list) != 2 || list[0].ID != b.ID || list[1].ID != a.ID {
		t.Fatalf("get = %v %v", list, err)
	}
	if list, _ = repo.Get(ctx, 1, ""); len(list) != 1 || list[0].ID != b.ID {
		t.Fatal("limit")
	}
	if list, _ = repo.Get(ctx, 10, b.ID); len(list) != 1 || list[0].ID != a.ID {
		t.Fatal("before")
	}

	if err := repo.MarkAsFinished(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ = repo.Find(ctx, a.ID); got.FinishedAt == nil || got.Cancelled() {
		t.Fatal("not finished")
	}
	if err := repo.Cancel(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ = repo.Find(ctx, b.ID); !got.Cancelled() || !got.Finished() {
		t.Fatal("not cancelled")
	}
	unfinished, _ := repo.Store(ctx, "unfinished", BatchOptions{})
	err = repo.Transaction(ctx, func(ctx context.Context) error { return repo.IncrementTotalJobs(ctx, unfinished.ID, 1) })
	if err != nil {
		t.Fatal(err)
	}

	clk.add(48 * time.Hour)
	before := clk.now().Add(-24 * time.Hour)
	if n, err := repo.PruneUnfinished(ctx, before); err != nil || n != 1 {
		t.Fatalf("prune unfinished = %d %v", n, err)
	}
	if n, err := repo.PruneCancelled(ctx, before); err != nil || n != 1 {
		t.Fatalf("prune cancelled = %d %v", n, err)
	}
	if n, err := repo.Prune(ctx, before); err != nil || n != 1 {
		t.Fatalf("prune = %d %v", n, err)
	}
	if list, _ = repo.Get(ctx, 0, ""); len(list) != 0 {
		t.Fatalf("left %d batches", len(list))
	}
	d, _ := repo.Store(ctx, "deleted", BatchOptions{})
	if err := repo.Delete(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ = repo.Find(ctx, d.ID); got != nil {
		t.Fatal("deleted batch found")
	}
}

func TestMemoryBatchRepository(t *testing.T) {
	clk := &fakeClock{t: time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)}
	repoContract(t, NewMemoryBatchRepository().WithClock(clk.now), clk)
	if r := NewMemoryBatchRepository().WithClock(nil); r.now == nil {
		t.Error("nil clock")
	}
}

// batchesDB returns a database manager with a fresh job_batches table:
// SQLite in a temporary file, or url.
func batchesDB(t *testing.T, driver, url string) *database.Manager {
	t.Helper()
	raw := map[string]any{"url": url}
	if driver == "sqlite" {
		file := filepath.Join(t.TempDir(), "batches.sqlite")
		if err := os.WriteFile(file, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		// SQLite has one writer at a time. The tests check what concurrent
		// writers leave behind, not how long one may wait for its turn, so
		// a slow disk must not fail them: wait long, and do not wait for
		// the disk on every commit.
		raw = map[string]any{"driver": "sqlite", "database": file, "busy_timeout": 60000, "journal_mode": "wal",
			"synchronous": "normal", "transaction_mode": "IMMEDIATE"}
	}
	cfg, err := database.ParseConnectionConfig(driver, raw)
	if err != nil {
		t.Fatal(err)
	}
	m := database.NewManager(database.Config{Default: driver, Connections: map[string]database.ConnectionConfig{driver: cfg}})
	t.Cleanup(func() { _ = m.Close() })
	conn, err := m.Connection()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	s := schema.For(conn)
	if err := s.DropIfExists(ctx, "job_batches"); err != nil {
		t.Fatal(err)
	}
	if err := s.Create(ctx, "job_batches", BatchesColumns); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.DropIfExists(context.Background(), "job_batches") })
	return m
}

func dbRepoScenarios(t *testing.T, driver, url string) {
	t.Run("contract", func(t *testing.T) {
		clk := &fakeClock{t: time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)}
		repoContract(t, NewDatabaseBatchRepository(batchesDB(t, driver, url), "", "job_batches").WithClock(clk.now).WithClock(nil).WithClock(clk.now), clk)
	})
	// Concurrent workers record jobs atomically (lockForUpdate).
	t.Run("concurrent counters", func(t *testing.T) {
		repo := NewDatabaseBatchRepository(batchesDB(t, driver, url), driver, "job_batches")
		ctx := context.Background()
		b, err := repo.Store(ctx, "", BatchOptions{})
		if err != nil {
			t.Fatal(err)
		}
		const n = 20
		if err := repo.IncrementTotalJobs(ctx, b.ID, n); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		errs := make(chan error, n)
		for i := range n {
			wg.Add(1)
			go func() {
				defer wg.Done()
				var err error
				if i%4 == 0 {
					_, err = repo.IncrementFailedJobs(ctx, b.ID, fmt.Sprint(i))
				} else {
					_, err = repo.DecrementPendingJobs(ctx, b.ID, fmt.Sprint(i))
				}
				errs <- err
			}()
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Fatal(err)
			}
		}
		got, _ := repo.Find(ctx, b.ID)
		if got.PendingJobs != n-15 || got.FailedJobs != 5 || len(got.FailedJobIDs) != 5 {
			t.Fatalf("counters = %+v", got)
		}
	})
	// End to end: a batch on the database repository.
	t.Run("batch", func(t *testing.T) {
		e := newBatchEnv(t, NewDatabaseBatchRepository(batchesDB(t, driver, url), "", "job_batches"))
		ctx := context.Background()
		b, err := e.d.Batch(note{"a"}, note{"fail"}).AddChain(note{"x"}, note{"y"}).AllowFailures().
			Then(Callback("test.then")).Finally(Callback("test.finally")).Name("db").Dispatch(ctx)
		if err != nil {
			t.Fatal(err)
		}
		e.work(t, "memory")
		eq(t, take(), []string{"a", "fail", "x", "y", "finally:db"})
		b, _ = b.Fresh(ctx)
		if b.TotalJobs != 4 || b.PendingJobs != 1 || b.FailedJobs != 1 || b.Options.Finally == nil {
			t.Fatalf("batch = %+v", b)
		}
	})
	t.Run("errors", func(t *testing.T) {
		repo := NewDatabaseBatchRepository(batchesDB(t, driver, url), "missing", "job_batches")
		ctx := context.Background()
		if _, err := repo.Store(ctx, "", BatchOptions{}); err == nil {
			t.Error("unknown connection")
		}
		for _, err := range []error{
			repo.IncrementTotalJobs(ctx, "x", 1), repo.MarkAsFinished(ctx, "x"), repo.Cancel(ctx, "x"),
			repo.Delete(ctx, "x"), repo.Transaction(ctx, func(context.Context) error { return nil }),
		} {
			if err == nil {
				t.Error("unknown connection: want an error")
			}
		}
		if _, err := repo.Get(ctx, 1, ""); err == nil {
			t.Error("get")
		}
		if _, err := repo.Find(ctx, "x"); err == nil {
			t.Error("find")
		}
		if _, err := repo.DecrementPendingJobs(ctx, "x", "j"); err == nil {
			t.Error("decrement")
		}
		if _, err := repo.Prune(ctx, time.Now()); err == nil {
			t.Error("prune")
		}
	})
}

func TestDatabaseBatchRepositorySQLite(t *testing.T) { dbRepoScenarios(t, "sqlite", "") }

// The integration tests run against the docker compose services with
// GOLARA_DB_INTEGRATION=1 (see the database package).
func TestDatabaseBatchRepositoryIntegration(t *testing.T) {
	if os.Getenv("GOLARA_DB_INTEGRATION") == "" {
		t.Skip("set GOLARA_DB_INTEGRATION=1 to run against docker compose")
	}
	urls := map[string]string{
		"pgsql":   dbtest.URL("pgsql", "postgres://golara:secret@127.0.0.1:5432/golara?sslmode=disable"),
		"mysql":   dbtest.URL("mysql", "mysql://root@127.0.0.1:3306/golara"),
		"mariadb": dbtest.URL("mariadb", "mariadb://root@127.0.0.1:3307/golara"),
	}
	for driver, url := range urls {
		t.Run(driver, func(t *testing.T) { dbRepoScenarios(t, driver, url) })
	}
}

func TestDBValues(t *testing.T) {
	if dbInt([]byte("7")) != 7 || dbInt("8") != 8 || dbInt(int32(9)) != 9 || dbInt(10) != 10 || dbInt(11.0) != 11 || dbInt(nil) != 0 {
		t.Error("dbInt")
	}
	if dbStr(nil) != "" || dbStr([]byte("a")) != "a" || dbStr(3) != "3" {
		t.Error("dbStr")
	}
	if dbBytes(3) != nil || dbTime(nil) != nil {
		t.Error("dbBytes, dbTime")
	}
}

// TestRedisChainsAndBatches runs chains and batches through the redis
// driver (GOLARA_REDIS_URL), the payloads making the round trip.
// Source: JobChainingTest::testBatchInChainUsesCorrectQueue (the batch
// step takes the chain's connection).
func TestRedisChainsAndBatches(t *testing.T) {
	url := os.Getenv("GOLARA_REDIS_URL")
	if url == "" {
		t.Skip("set GOLARA_REDIS_URL to run against redis")
	}
	prefix := fmt.Sprintf("golara-test-bus-%d-", time.Now().UnixNano())
	cfg, err := redis.ParseConfig(map[string]any{
		"options": map[string]any{"prefix": prefix},
		"default": map[string]any{"url": url},
	})
	if err != nil {
		t.Fatal(err)
	}
	rm := redis.NewManager(cfg)
	ctx := context.Background()
	t.Cleanup(func() {
		if conn, err := rm.Connection(); err == nil {
			if keys, _ := conn.Keys(ctx, prefix+"*").Result(); len(keys) > 0 {
				conn.Del(ctx, keys...)
			}
		}
		_ = rm.Close()
	})
	e := newBatchEnv(t, nil, map[string]map[string]any{"redis": {"driver": "redis", "connection": "default", "retry_after": 90}})
	e.m.Extend("redis", queue.RedisDriverFactory(func(name string) (*redis.Conn, error) { return rm.Connection(name) }))

	if err := e.d.Chain(note{"a"}, e.d.Batch(note{"b1"}, note{"b2"}).Then(Callback("test.then")), note{"c"}).
		OnConnection("redis").Dispatch(ctx); err != nil {
		t.Fatal(err)
	}
	e.work(t, "redis")
	eq(t, take(), []string{"a", "b1", "b2", "then:", "c"})

	b, err := e.d.Batch(note{"fail"}, batchAware{"add"}).OnConnection("redis").Catch(Callback("test.catch")).Name("r").Dispatch(ctx)
	if err != nil {
		t.Fatal(err)
	}
	e.work(t, "redis")
	eq(t, take(), []string{"fail", "catch:r:failed note", "in-batch:add", "added"})
	if b, _ = b.Fresh(ctx); !b.Cancelled() || b.TotalJobs != 3 || b.PendingJobs != 1 {
		t.Fatalf("batch = %+v", b)
	}
}
