package queue_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/bus"
	"github.com/samehelhawary/golara-framework/cache"
	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/schema"
	"github.com/samehelhawary/golara-framework/queue"
	"github.com/samehelhawary/golara-framework/redis"
)

// The load test runs a mixed workload through several workers at once on
// the memory, database (SQLite) and redis drivers: plain jobs that fail,
// panic, release themselves or time out on their first attempt, jobs that
// always fail, unique jobs dispatched three times, chains and batches. It
// checks that every job ran (at least once), that none was lost, that
// failures were stored once, that chains ran in order and batches
// finished, and that no goroutine outlived the workers. It is meant for
// the race detector: GOLARA_QUEUE_LOAD=1 go test -race -run Load ./queue/.

// load is the state of one load run: the jobs read it through loadRun.
type load struct {
	runs     []atomic.Int32 // attempts per plain job
	done     []atomic.Bool  // plain jobs that succeeded
	unique   []atomic.Int32 // runs per unique id
	chainsMu sync.Mutex
	chains   map[int][]int // steps run per chain
	batch    []atomic.Int32
	thens    atomic.Int32
	failed   atomic.Int32
	reported atomic.Int32 // unexpected errors the worker reported
	acks     atomic.Int32 // deletes that failed: their jobs stay reserved
}

// loadSetup is a driver under load: its connection, its drivers and the
// worker goroutines it gets.
type loadSetup struct {
	conn    map[string]any
	extend  func(*queue.Manager)
	n       int
	workers int // workers, of 16 goroutines each unless perWorker is set
	per     int
}

var loadRun atomic.Pointer[load]

// Plain job modes, by ID modulo 100.
func loadMode(id int) string {
	switch r := id % 100; {
	case r < 8:
		return "fail-once"
	case r < 13:
		return "panic-once"
	case r < 18:
		return "release-once"
	case r < 19:
		return "timeout-once"
	case r < 21:
		return "fail-always"
	}
	return "ok"
}

type loadJob struct {
	ID int `json:"id"`
}

func (j loadJob) Options() queue.Options {
	o := queue.Options{Tries: 3}
	if loadMode(j.ID) == "timeout-once" {
		o.Timeout = 200 * time.Millisecond
	}
	return o
}

func (j loadJob) Handle(ctx context.Context) error {
	l := loadRun.Load()
	attempt := l.runs[j.ID].Add(1)
	switch loadMode(j.ID) {
	case "fail-once":
		if attempt == 1 {
			return errors.New("first attempt fails")
		}
	case "panic-once":
		if attempt == 1 {
			panic("first attempt panics")
		}
	case "release-once":
		if attempt == 1 {
			return queue.Current(ctx).Release(ctx, 0)
		}
	case "timeout-once":
		if attempt == 1 {
			<-ctx.Done()
			return ctx.Err()
		}
	case "fail-always":
		return errors.New("always fails")
	}
	l.done[j.ID].Store(true)
	return nil
}

type loadUnique struct {
	ID int `json:"id"`
}

func (loadUnique) ShouldBeUnique()    {}
func (j loadUnique) UniqueID() string { return fmt.Sprint(j.ID) }
func (j loadUnique) Handle(context.Context) error {
	loadRun.Load().unique[j.ID].Add(1)
	return nil
}

type loadStep struct {
	Chain int `json:"chain"`
	Step  int `json:"step"`
}

func (j loadStep) Handle(context.Context) error {
	l := loadRun.Load()
	l.chainsMu.Lock()
	l.chains[j.Chain] = append(l.chains[j.Chain], j.Step)
	l.chainsMu.Unlock()
	return nil
}

type loadItem struct {
	Batch int `json:"batch"`
}

func (j loadItem) Handle(context.Context) error {
	loadRun.Load().batch[j.Batch].Add(1)
	return nil
}

// loadFailer counts the stored failures.
type loadFailer struct{}

func (loadFailer) Log(context.Context, string, string, []byte, error) (string, error) {
	loadRun.Load().failed.Add(1)
	return "", nil
}

func init() {
	queue.Register[loadJob]("Load.Job")
	queue.Register[loadUnique]("Load.Unique")
	queue.Register[loadStep]("Load.Step")
	queue.Register[loadItem]("Load.Item")
	bus.RegisterCallback("load.then", func(context.Context, *bus.Batch, error) error {
		loadRun.Load().thens.Add(1)
		return nil
	})
}

// loadSize is the number of plain jobs: smaller under the race detector,
// which slows everything down about tenfold.
func loadSize() int {
	if raceEnabled {
		return 10_000
	}
	return 50_000
}

func TestLoad(t *testing.T) {
	if os.Getenv("GOLARA_QUEUE_LOAD") == "" {
		t.Skip("set GOLARA_QUEUE_LOAD=1 to run the queue load test")
	}
	t.Run("memory", func(t *testing.T) {
		runLoad(t, loadSetup{conn: map[string]any{"driver": "memory"}, n: loadSize()})
	})
	t.Run("database", func(t *testing.T) {
		db := loadSQLite(t)
		// SQLite has one writer at a time: more goroutines only wait on its
		// lock, and a fifth of the jobs keeps the run short.
		runLoad(t, loadSetup{conn: map[string]any{"driver": "database", "retry_after": 90}, n: loadSize() / 5, workers: 3, per: 4,
			extend: func(m *queue.Manager) {
				m.Extend("database", queue.DatabaseDriverFactory(func() queue.DBResolver { return db }))
			}})
	})
	t.Run("redis", func(t *testing.T) {
		url := os.Getenv("GOLARA_REDIS_URL")
		if url == "" {
			t.Skip("set GOLARA_REDIS_URL to run against redis")
		}
		prefix := fmt.Sprintf("golara-load-%d-", time.Now().UnixNano())
		cfg, err := redis.ParseConfig(map[string]any{
			"options": map[string]any{"prefix": prefix},
			"default": map[string]any{"url": url},
		})
		if err != nil {
			t.Fatal(err)
		}
		rm := redis.NewManager(cfg)
		t.Cleanup(func() {
			conn, _ := rm.Connection()
			if keys, _ := conn.Keys(context.Background(), prefix+"*").Result(); len(keys) > 0 {
				conn.Del(context.Background(), keys...)
			}
			_ = rm.Close()
		})
		runLoad(t, loadSetup{conn: map[string]any{"driver": "redis", "retry_after": 90}, n: loadSize(),
			extend: func(m *queue.Manager) {
				m.Extend("redis", queue.RedisDriverFactory(func(name string) (*redis.Conn, error) { return rm.Connection(name) }))
			}})
	})
}

func loadSQLite(t *testing.T) *database.Manager {
	t.Helper()
	file := filepath.Join(t.TempDir(), "jobs.sqlite")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := database.ParseConnectionConfig("sqlite", map[string]any{"driver": "sqlite", "database": file,
		"busy_timeout": 10000, "journal_mode": "wal", "transaction_mode": "IMMEDIATE"})
	if err != nil {
		t.Fatal(err)
	}
	db := database.NewManager(database.Config{Default: "sqlite", Connections: map[string]database.ConnectionConfig{"sqlite": cfg}})
	t.Cleanup(func() { _ = db.Close() })
	conn, err := db.Connection()
	if err != nil {
		t.Fatal(err)
	}
	if err := schema.For(conn).Create(context.Background(), "jobs", queue.Columns); err != nil {
		t.Fatal(err)
	}
	return db
}

func runLoad(t *testing.T, ls loadSetup) {
	n := ls.n
	if ls.workers == 0 {
		ls.workers, ls.per = 3, 16
	}
	before := runtime.NumGoroutine()
	chains, batches, uniques := n/100, n/200, n/100
	const steps, items = 3, 10
	l := &load{
		runs: make([]atomic.Int32, n), done: make([]atomic.Bool, n),
		unique: make([]atomic.Int32, uniques), chains: map[int][]int{},
		batch: make([]atomic.Int32, batches),
	}
	loadRun.Store(l)
	m := queue.NewManager(queue.Config{Default: "load", Connections: map[string]map[string]any{"load": ls.conn}},
		queue.WithFailer(loadFailer{}),
		queue.WithCache(func() (cache.LockStore, error) { return cache.NewMemory(), nil }),
		queue.WithReporter(func(_ context.Context, err error) {
			// The jobs' own errors are expected; anything else is logged.
			msg := err.Error()
			if strings.Contains(msg, "delete:") {
				l.acks.Add(1)
				return
			}
			for _, want := range []string{"first attempt fails", "always fails", "first attempt panics", "TimeoutExceeded", "timed out", "max attempts", "MaxAttempts", "attempted too many times"} {
				if strings.Contains(msg, want) {
					return
				}
			}
			if l.reported.Add(1) <= 20 {
				t.Logf("reported: %v", err)
			}
		}))
	if ls.extend != nil {
		ls.extend(m)
	}
	d := bus.New(m)
	d.UseBatchRepository(bus.NewMemoryBatchRepository())
	ctx := context.Background()
	c, err := m.Connection()
	if err != nil {
		t.Fatal(err)
	}

	// Dispatch everything before the workers start, from 32 goroutines.
	start := time.Now()
	var wg sync.WaitGroup
	var next atomic.Int64
	for range 32 {
		wg.Go(func() {
			for i := int(next.Add(1)) - 1; i < n; i = int(next.Add(1)) - 1 {
				if _, err := c.Push(ctx, loadJob{ID: i}, ""); err != nil {
					t.Error(err)
					return
				}
			}
		})
	}
	wg.Wait()
	for i := range uniques {
		for range 3 { // the second and third are skipped: the first holds the lock
			if err := d.Dispatch(ctx, loadUnique{ID: i}); err != nil {
				t.Fatal(err)
			}
		}
	}
	for i := range chains {
		jobs := make([]queue.Handler, steps)
		for s := range steps {
			jobs[s] = loadStep{Chain: i, Step: s}
		}
		if err := d.Chain(jobs...).Dispatch(ctx); err != nil {
			t.Fatal(err)
		}
	}
	for i := range batches {
		jobs := make([]queue.Handler, items)
		for k := range jobs {
			jobs[k] = loadItem{Batch: i}
		}
		if _, err := d.Batch(jobs...).Then(bus.Callback("load.then")).Dispatch(ctx); err != nil {
			t.Fatal(err)
		}
	}
	dispatched := time.Since(start)

	// Several workers share the queue.
	runCtx, stop := context.WithCancel(ctx)
	var workers sync.WaitGroup
	for range ls.workers {
		workers.Go(func() {
			w := queue.NewWorker(m, queue.WorkerOptions{Connection: "load", Concurrency: ls.per, Sleep: 5 * time.Millisecond})
			if _, err := w.Run(runCtx); err != nil {
				t.Error(err)
			}
		})
	}
	failing := 0
	for i := range n {
		if loadMode(i) == "fail-always" {
			failing++
		}
	}
	complete := func() bool {
		for i := range n {
			if loadMode(i) != "fail-always" && !l.done[i].Load() {
				return false
			}
		}
		for i := range uniques {
			if l.unique[i].Load() == 0 {
				return false
			}
		}
		l.chainsMu.Lock()
		ran := len(l.chains)
		finished := true
		for _, s := range l.chains {
			if len(s) < steps {
				finished = false
			}
		}
		l.chainsMu.Unlock()
		return ran == chains && finished && int(l.thens.Load()) >= batches && int(l.failed.Load()) >= failing
	}
	deadline := time.Now().Add(5 * time.Minute)
	for !complete() && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	worked := time.Since(start) - dispatched
	stop()
	workers.Wait()

	total := n + uniques + chains*steps + batches*(items+1)
	t.Logf("%d plain jobs, %d unique ids, %d chains, %d batches (~%d jobs): dispatched in %v, worked in %v",
		n, uniques, chains, batches, total, dispatched.Round(time.Millisecond), worked.Round(time.Millisecond))
	if !complete() {
		missing := 0
		for i := range n {
			if loadMode(i) != "fail-always" && !l.done[i].Load() {
				if missing++; missing <= 5 {
					t.Logf("job %d (%s) not done after %d runs", i, loadMode(i), l.runs[i].Load())
				}
			}
		}
		l.chainsMu.Lock()
		ran := len(l.chains)
		l.chainsMu.Unlock()
		size, _ := c.Size(ctx, "")
		t.Fatalf("the load did not complete in 5 minutes: %d jobs not done, %d/%d chains, %d/%d batches, %d/%d failures, queue size %d, %d failed deletes",
			missing, ran, chains, l.thens.Load(), batches, l.failed.Load(), failing, size, l.acks.Load())
	}
	for i := range n {
		r := l.runs[i].Load()
		switch mode := loadMode(i); {
		case mode == "fail-always" && r != 3:
			t.Errorf("job %d (%s) ran %d times, want 3", i, mode, r)
		case mode == "ok" && r < 1, mode != "ok" && mode != "fail-always" && r < 2:
			t.Errorf("job %d (%s) ran %d times", i, mode, r)
		}
	}
	if got := int(l.failed.Load()); got != failing {
		t.Errorf("%d failures stored, want %d", got, failing)
	}
	for i := range uniques {
		if r := l.unique[i].Load(); r != 1 {
			t.Errorf("unique %d ran %d times, want 1", i, r)
		}
	}
	l.chainsMu.Lock()
	for i, s := range l.chains {
		if !slices.Equal(s, []int{0, 1, 2}) {
			t.Errorf("chain %d ran %v", i, s)
		}
	}
	l.chainsMu.Unlock()
	for i := range batches {
		if r := l.batch[i].Load(); r != items {
			t.Errorf("batch %d ran %d items, want %d", i, r, items)
		}
	}
	// Nothing is left on the queue, but the jobs whose acknowledging
	// delete failed (reported; SQLite can stay locked past its
	// busy_timeout): they stay reserved until retry_after and then run
	// again, as in the source framework.
	if size, err := c.Size(ctx, ""); err != nil || size != int64(l.acks.Load()) {
		t.Errorf("queue size %d, %v; %d failed deletes: jobs left over", size, err, l.acks.Load())
	}
	if r := l.reported.Load(); r > 0 {
		t.Logf("%d other errors reported (pops that found the database busy are retried)", r)
	}
	if err := m.Close(); err != nil {
		t.Error(err)
	}

	// The workers' goroutines are gone (the database and redis clients
	// close in cleanups, after this check: their pools are idle).
	var after int
	for range 100 {
		if after = runtime.NumGoroutine(); after <= before+8 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	buf := make([]byte, 1<<20)
	t.Errorf("goroutines: %d before, %d after\n%s", before, after, buf[:runtime.Stack(buf, true)])
}
