package queue

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/redis"
)

// --stop-when-empty stops on the first pop that finds no available job,
// as the source framework's worker does (Worker::daemon with
// stopWhenEmpty): a job released with a backoff is not available yet, so
// it stays queued for the next worker.
func TestWorkerStopWhenEmptyLeavesDelayedJobs(t *testing.T) {
	_, d, c, w, clk, _ := workerSetup(t, WorkerOptions{StopWhenEmpty: true, MaxTries: 3, Backoff: []time.Duration{time.Minute}})
	released := record[JobReleasedAfterError](d)
	push(t, c, failingJob{"later"}, recordJob{"a"})
	ctx := context.Background()
	reason, err := w.Run(ctx)
	if err != nil || reason != StopQueueEmpty {
		t.Fatalf("Run = %v %v", reason, err)
	}
	// The available job ran before the worker stopped.
	if got := takeHandled(); len(got) != 1 || got[0] != "a" {
		t.Errorf("handled %v", got)
	}
	if len(released()) != 1 {
		t.Fatalf("released %d times, want 1", len(released()))
	}
	if n, _ := c.Size(ctx, ""); n != 1 {
		t.Fatalf("%d jobs left, want the released one", n)
	}
	// Once the backoff has passed the next run picks it up.
	clk.Add(2 * time.Minute)
	w = NewWorker(c.Manager(), WorkerOptions{Connection: "memory", StopWhenEmpty: true, MaxTries: 3, Backoff: []time.Duration{time.Minute}})
	w.Sleep = func(context.Context, time.Duration) {}
	if _, err := w.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if len(released()) != 2 {
		t.Errorf("released %d times, want 2: the delayed job was not retried", len(released()))
	}
}

type syncRetryJob struct{}

var syncRetryRuns int

func (syncRetryJob) Handle(context.Context) error { syncRetryRuns++; return errors.New("nope") }
func (syncRetryJob) Options() Options {
	return Options{Tries: 3, Backoff: []time.Duration{time.Second}}
}

func init() { Register[syncRetryJob]("Tests.SyncRetryJob") }

// The sync connection runs a job once and returns its error, whatever its
// Tries and Backoff, as the source framework's sync driver does: there is
// no queue to release the job back to.
func TestSyncIgnoresTriesAndBackoff(t *testing.T) {
	m, d := newTestManager(t)
	failed, released := record[JobFailed](d), record[JobReleasedAfterError](d)
	c, _ := m.Connection("sync")
	syncRetryRuns = 0
	_, err := c.Push(context.Background(), syncRetryJob{}, "")
	if err == nil || err.Error() != "nope" {
		t.Fatalf("err = %v", err)
	}
	if syncRetryRuns != 1 || len(failed()) != 1 || len(released()) != 0 {
		t.Errorf("runs = %d, failed = %d, released = %d; want 1, 1, 0", syncRetryRuns, len(failed()), len(released()))
	}
}

// A job that fails on the sync connection is not written to the
// failed-job store, as with the source framework, where only the worker
// command stores failed jobs: Failed runs, JobFailed is dispatched and the
// error goes back to the caller.
func TestSyncFailureIsNotStored(t *testing.T) {
	f := &logFailer{}
	m, d := newTestManager(t, WithFailer(f))
	failed := record[JobFailed](d)
	c, _ := m.Connection("sync")
	before := failedCalls.Load()
	_, err := c.Push(context.Background(), failingJob{"bad"}, "")
	if err == nil || err.Error() != "bad" {
		t.Fatalf("err = %v", err)
	}
	if failedCalls.Load() != before+1 || len(failed()) != 1 {
		t.Errorf("Failed calls = %d, JobFailed = %d; want 1, 1", failedCalls.Load()-before, len(failed()))
	}
	if len(f.logs) != 0 {
		t.Errorf("the failed-job store got %v", f.logs)
	}
}

// A connection whose configuration has no retry_after gets 60 seconds,
// the fallback of the source framework's connectors. The 90 of the
// default configuration is a value of that configuration (see
// foundation's TestQueueRetryAfterDefaults), not the drivers' fallback.
func TestRetryAfterFallback(t *testing.T) {
	m, _ := newTestManager(t)
	db := jobsDB(t, "sqlite", "")
	m.Extend("database", DatabaseDriverFactory(func() DBResolver { return db }))
	m.Extend("redis", RedisDriverFactory(func(string) (*redis.Conn, error) { return nil, fmt.Errorf("down") }))
	m.cfg.Connections["db-bare"] = map[string]any{"driver": "database"}
	m.cfg.Connections["db-set"] = map[string]any{"driver": "database", "retry_after": 90}
	m.cfg.Connections["redis-bare"] = map[string]any{"driver": "redis"}
	m.cfg.Connections["redis-set"] = map[string]any{"driver": "redis", "retry_after": 90}
	for name, want := range map[string]time.Duration{
		"db-bare": 60 * time.Second, "db-set": 90 * time.Second,
		"redis-bare": 60 * time.Second, "redis-set": 90 * time.Second,
	} {
		c, err := m.Connection(name)
		if err != nil {
			t.Fatal(err)
		}
		var got time.Duration
		switch d := c.driver.(type) {
		case *DatabaseDriver:
			got = d.opts.RetryAfter
		case *RedisDriver:
			got = d.opts.RetryAfter
		}
		if got != want {
			t.Errorf("%s: retry_after = %v, want %v", name, got, want)
		}
	}
}
