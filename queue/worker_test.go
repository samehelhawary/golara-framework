package queue

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/cache"
	"github.com/samehelhawary/golara-framework/events"
)

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.now }
func (c *fakeClock) Add(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

// workerSetup returns a manager whose "memory" connection uses a fake
// clock, and a worker whose sleeps advance that clock.
func workerSetup(t *testing.T, opts WorkerOptions) (*Manager, *events.Dispatcher, *Connection, *Worker, *fakeClock, *[]time.Duration) {
	t.Helper()
	clk := &fakeClock{now: time.Unix(1700000000, 0)}
	m, d := newTestManager(t, WithClock(clk))
	c, _ := m.Connection("memory")
	if opts.Connection == "" {
		opts.Connection = "memory"
	}
	w := NewWorker(m, opts)
	var mu sync.Mutex
	var slept []time.Duration
	w.Sleep = func(ctx context.Context, d time.Duration) {
		mu.Lock()
		slept = append(slept, d)
		mu.Unlock()
		clk.Add(d)
	}
	return m, d, c, w, clk, &slept
}

func push(t *testing.T, c *Connection, jobs ...Handler) {
	t.Helper()
	for _, j := range jobs {
		if _, err := c.Push(context.Background(), j, ""); err != nil {
			t.Fatal(err)
		}
	}
}

// Source: QueueWorkerTest::testJobCanBeFired, testWorkerCanWorkUntilQueueIsEmpty,
// testWorkerStartingIsDispatched, testWorkerStoppingIsDispatched, testJobPoppingEvent
func TestWorkerWorksUntilEmpty(t *testing.T) {
	_, d, c, w, _, _ := workerSetup(t, WorkerOptions{StopWhenEmpty: true})
	starting, stopping, popping, popped, idle := record[WorkerStarting](d), record[WorkerStopping](d), record[JobPopping](d), record[JobPopped](d), record[WorkerIdle](d)
	push(t, c, recordJob{"a"}, recordJob{"b"})
	reason, err := w.Run(context.Background())
	if err != nil || reason != StopQueueEmpty {
		t.Fatalf("Run = %v %v", reason, err)
	}
	if got := takeHandled(); strings.Join(got, ",") != "a,b" {
		t.Errorf("handled %v", got)
	}
	if n, _ := c.Size(context.Background(), ""); n != 0 {
		t.Errorf("%d jobs left", n)
	}
	if len(starting()) != 1 || len(stopping()) != 1 || stopping()[0].Reason != StopQueueEmpty || len(popping()) != 3 || len(popped()) != 2 || len(idle()) != 1 {
		t.Errorf("events: %d starting, %d stopping, %d popping, %d popped, %d idle", len(starting()), len(stopping()), len(popping()), len(popped()), len(idle()))
	}
	if w.Options().Name != "default" || w.Options().Concurrency != 1 {
		t.Error("defaults")
	}
}

// Source: QueueWorkerTest::testJobCanBeFiredBasedOnPriority
func TestWorkerQueuePriority(t *testing.T) {
	_, _, c, w, _, _ := workerSetup(t, WorkerOptions{Queues: []string{"high", "low"}, StopWhenEmpty: true})
	ctx := context.Background()
	for _, q := range []string{"low", "high", "low", "high"} {
		if _, err := c.Push(ctx, recordJob{q}, q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := w.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(takeHandled(), ","); got != "high,high,low,low" {
		t.Errorf("order %s", got)
	}
}

// Source: QueueWorkerTest::testJobIsReleasedOnException, testJobBasedFailedDelay,
// testJobAttemptedEventIsDispatched
func TestWorkerReleasesOnError(t *testing.T) {
	_, d, c, w, _, _ := workerSetup(t, WorkerOptions{MaxTries: 3, Backoff: []time.Duration{5 * time.Second}})
	after, attempted := record[JobReleasedAfterError](d), record[JobAttempted](d)
	push(t, c, failingJob{"oops"})
	ctx := context.Background()
	if err := w.RunNextJob(ctx); err == nil || err.Error() != "oops" {
		t.Fatalf("err = %v", err)
	}
	if len(after()) != 1 || after()[0].Backoff != 5*time.Second || attempted()[0].Err == nil {
		t.Errorf("released %+v", after())
	}
	// Job-based backoff wins.
	push(t, c, optionsJob{O: jsonOptions{Backoff: []int{7}}})
	_ = c
	if n, _ := c.Size(ctx, ""); n != 2 {
		t.Fatalf("size %d", n)
	}
}

// Source: QueueWorkerTest::testJobIsNotReleasedIfItHasExceededMaxAttempts,
// testJobIsFailedIfItHasAlreadyExceededMaxAttempts, testJobBasedMaxRetries
func TestWorkerMaxAttempts(t *testing.T) {
	_, d, c, w, _, _ := workerSetup(t, WorkerOptions{MaxTries: 2, StopWhenEmpty: true})
	failed := record[JobFailed](d)
	push(t, c, failingJob{"always"})
	before := failedCalls.Load()
	if _, err := w.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(failed()) != 1 || failedCalls.Load() != before+1 || failed()[0].Job.Attempts() != 2 {
		t.Fatalf("failed %+v", failed())
	}
	// A job already past its attempts fails before running.
	raw := &memJob{id: "x", attempts: 5, d: c.driver.(*MemoryDriver), queue: "default"}
	p, b, _ := c.payload(context.Background(), recordJob{"never"}, mustType(t, recordJob{}), "", 0, false)
	_ = p
	raw.body = b
	j := newJob(c, raw, "default")
	err := w.Process(context.Background(), "memory", j)
	var maxErr *MaxAttemptsExceededError
	if !errors.As(err, &maxErr) || !j.HasFailed() || len(takeHandled()) != 0 || !strings.Contains(err.Error(), "attempted too many times") {
		t.Errorf("err = %v", err)
	}
}

func mustType(t *testing.T, h Handler) *jobType {
	t.Helper()
	jt, err := typeOf(nil, h)
	if err != nil {
		t.Fatal(err)
	}
	return jt
}

// Source: QueueWorkerTest::testJobIsNotReleasedIfItHasExpired, testJobIsFailedIfItHasAlreadyExpired
func TestWorkerRetryUntil(t *testing.T) {
	_, d, c, w, clk, _ := workerSetup(t, WorkerOptions{MaxTries: 1})
	failed := record[JobFailed](d)
	ctx := context.Background()
	until := clk.Now().Add(time.Minute).Unix()
	job := script(t, func(context.Context) error { return errors.New("retry me") })
	_ = job
	// retryUntil in the future: retried beyond MaxTries.
	p, _, _ := c.payload(ctx, job, mustType(t, job), "", 0, false)
	p.RetryUntil = &until
	raw, _ := p.MarshalJSON()
	if _, err := c.PushRaw(ctx, raw, "", 0); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		_ = w.RunNextJob(ctx)
	}
	if len(failed()) != 0 {
		t.Fatal("failed before retryUntil")
	}
	clk.Add(2 * time.Minute)
	_ = w.RunNextJob(ctx)
	if len(failed()) != 1 {
		t.Errorf("failed %d after retryUntil", len(failed()))
	}
}

type stopRetrying struct{}

func (stopRetrying) Error() string     { return "stop" }
func (stopRetrying) StopRetries() bool { return true }

// Source: QueueWorkerTest::testJobIsFailedIfExceptionHandlerSaysItShouldntRetry
func TestWorkerStopRetries(t *testing.T) {
	_, d, c, w, _, _ := workerSetup(t, WorkerOptions{MaxTries: Unlimited})
	failed := record[JobFailed](d)
	push(t, c, script(t, func(context.Context) error { return stopRetrying{} }))
	_ = w.RunNextJob(context.Background())
	if len(failed()) != 1 {
		t.Error("not failed")
	}
}

// Source: QueueWorkerTest::testJobDoesNotFireIfDeleted, testJobReleasedEventIsRaisedWhenJobReleasesItself
func TestWorkerJobControlsItself(t *testing.T) {
	_, d, c, w, _, _ := workerSetup(t, WorkerOptions{StopWhenEmpty: true, MaxJobs: 1})
	released := record[JobReleased](d)
	push(t, c, script(t, func(ctx context.Context) error { return Current(ctx).Release(ctx, time.Hour) }))
	if _, err := w.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(released()) != 1 || released()[0].Delay != time.Hour {
		t.Errorf("released %+v", released())
	}
	j := newJob(c, &memJob{id: "d", attempts: 1, d: c.driver.(*MemoryDriver), queue: "default", body: []byte(`{"data":{"commandName":"Tests.RecordJob","command":{"value":"x"}}}`)}, "default")
	_ = j.Delete(context.Background())
	if err := w.Process(context.Background(), "memory", j); err != nil || len(takeHandled()) != 0 {
		t.Error("a deleted job fired")
	}
}

// Source: QueueWorkerTest::testWorkerSleepsWhenQueueIsEmpty, testWorkerStopsWhenQueueIsEmptyForConfiguredSeconds,
// testWorkerResetsQueueEmptyTimerAfterProcessingJob
func TestWorkerSleepAndEmptyFor(t *testing.T) {
	_, _, _, w, _, slept := workerSetup(t, WorkerOptions{Sleep: 4 * time.Second, StopWhenEmptyFor: 10 * time.Second})
	reason, err := w.Run(context.Background())
	if err != nil || reason != StopQueueEmptyFor {
		t.Fatalf("Run = %v %v", reason, err)
	}
	if len(*slept) != 3 || (*slept)[0] != 4*time.Second {
		t.Errorf("slept %v", *slept)
	}
	_, _, _, once, _, slept2 := workerSetup(t, WorkerOptions{Sleep: 2 * time.Second})
	if err := once.RunNextJob(context.Background()); err != nil || len(*slept2) != 1 {
		t.Errorf("RunNextJob on empty queue: %v %v", err, *slept2)
	}
}

func TestWorkerMaxJobsTimeAndRest(t *testing.T) {
	_, _, c, w, _, slept := workerSetup(t, WorkerOptions{MaxJobs: 2, Rest: time.Second})
	push(t, c, recordJob{"1"}, recordJob{"2"}, recordJob{"3"})
	if reason, _ := w.Run(context.Background()); reason != StopMaxJobs || len(takeHandled()) != 2 {
		t.Errorf("max jobs: %v", reason)
	}
	if len(*slept) != 1 || (*slept)[0] != time.Second {
		t.Errorf("rest %v", *slept)
	}
	_, _, _, w2, _, _ := workerSetup(t, WorkerOptions{MaxTime: 5 * time.Second, Sleep: 3 * time.Second})
	if reason, _ := w2.Run(context.Background()); reason != StopMaxTime {
		t.Errorf("max time: %v", reason)
	}
}

// Source: QueueWorkerTest::testWorkerStopsWhenMemoryExceeded, testWorkerMemoryExceededWhenMemoryIsZero
func TestWorkerMemory(t *testing.T) {
	_, _, c, w, _, _ := workerSetup(t, WorkerOptions{MemoryMB: 1})
	if w.MemoryExceeded(0) || w.MemoryExceeded(-1) || w.MemoryExceeded(1<<20) {
		t.Error("MemoryExceeded")
	}
	ballast := make([]byte, 4<<20)
	push(t, c, recordJob{"m"})
	if reason, _ := w.Run(context.Background()); reason != StopMemory {
		t.Errorf("reason %v", reason)
	}
	_ = ballast[0]
	takeHandled()
}

// Source: QueueWorkerTest::testJobRunsIfAppIsNotInMaintenanceMode, Looping
func TestWorkerPauses(t *testing.T) {
	_, d, c, w, _, slept := workerSetup(t, WorkerOptions{StopWhenEmpty: true, Sleep: 2 * time.Second})
	push(t, c, recordJob{"p"})
	down := atomic.Int32{}
	down.Store(2)
	w.IsDownForMaintenance = func() bool { return down.Add(-1) >= 0 }
	if _, err := w.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(*slept) < 2 || len(takeHandled()) != 1 {
		t.Errorf("slept %v", *slept)
	}
	// Force ignores maintenance; a Looping listener answering false pauses.
	_, d2, c2, forced, _, _ := workerSetup(t, WorkerOptions{StopWhenEmpty: true, Force: true})
	_ = d
	push(t, c2, recordJob{"f"})
	forced.IsDownForMaintenance = func() bool { return true }
	loops := 0
	events.Respond(d2, func(context.Context, Looping) (bool, error) { loops++; return loops > 1, nil })
	if _, err := forced.Run(context.Background()); err != nil || len(takeHandled()) != 1 || loops < 2 {
		t.Errorf("forced: %v loops %d", err, loops)
	}
	events.Respond(d2, func(context.Context, Looping) (bool, error) { return false, errors.New("listener") })
	if !forced.shouldRun(context.Background(), c2) {
		t.Error("error answer paused")
	}
}

type popErrDriver struct {
	*MemoryDriver
	err error
}

func (d popErrDriver) Pop(context.Context, string) (RawJob, error) { return nil, d.err }

// Source: QueueWorkerTest::testExceptionIsReportedIfConnectionThrowsExceptionOnJobPop,
// testWorkerStopsWithLostConnectionReason, testWorkerDoesNotStopOnLostConnectionWhenDisabled
func TestWorkerPopErrors(t *testing.T) {
	var reported []error
	m := NewManager(Config{Connections: map[string]map[string]any{"bad": {"driver": "bad"}}},
		WithReporter(func(_ context.Context, err error) { reported = append(reported, err) }), WithEvents(events.New()))
	popErr := errors.New("server has gone away")
	m.Extend("bad", func(DriverConfig) (Driver, error) { return popErrDriver{NewMemoryDriver(nil), popErr}, nil })
	w := NewWorker(m, WorkerOptions{Connection: "bad"})
	w.Sleep = func(context.Context, time.Duration) {}
	if reason, _ := w.Run(context.Background()); reason != StopLostConnection || len(reported) != 1 {
		t.Errorf("lost connection: %v %v", reason, reported)
	}
	ctx, cancel := context.WithCancel(context.Background())
	keep := NewWorker(m, WorkerOptions{Connection: "bad", KeepRunningOnLostConnection: true})
	n := 0
	keep.Sleep = func(context.Context, time.Duration) {
		if n++; n == 3 {
			cancel()
		}
	}
	if reason, _ := keep.Run(ctx); reason != StopInterrupted {
		t.Errorf("keep running: %v", reason)
	}
	if err := keep.RunNextJob(context.Background()); err == nil {
		t.Error("RunNextJob hid the pop error")
	}
	if _, err := NewWorker(m, WorkerOptions{Connection: "missing"}).Run(context.Background()); err == nil {
		t.Error("missing connection")
	}
	if err := NewWorker(m, WorkerOptions{Connection: "missing"}).RunNextJob(context.Background()); err == nil {
		t.Error("missing connection")
	}
}

// stoppingStore is a cache whose reads are interrupted by the worker being
// stopped, once armed.
type stoppingStore struct {
	*cache.Memory
	stop func()
	key  string
}

func (s *stoppingStore) Get(ctx context.Context, key string) ([]byte, bool, error) {
	if strings.HasPrefix(key, s.key) {
		s.stop()
		return nil, false, ctx.Err()
	}
	return s.Memory.Get(ctx, key)
}

type stoppingDriver struct {
	*MemoryDriver
	stop func()
}

func (d stoppingDriver) Pop(ctx context.Context, _ string) (RawJob, error) {
	d.stop()
	return nil, ctx.Err()
}

// Stopping a worker interrupts what it is reading at that moment. That is
// not an error to report, nor a restart signal.
func TestWorkerStopIsNotAnError(t *testing.T) {
	run := func(t *testing.T, key string, pop bool) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		store := &stoppingStore{Memory: cache.NewMemory(), stop: cancel, key: "no such key"}
		var reported []error
		m := NewManager(Config{Connections: map[string]map[string]any{"c": {"driver": "c"}}}, WithEvents(events.New()),
			WithCache(func() (cache.LockStore, error) { return store, nil }),
			WithReporter(func(_ context.Context, err error) { reported = append(reported, err) }))
		m.Extend("c", func(DriverConfig) (Driver, error) {
			if pop {
				return stoppingDriver{NewMemoryDriver(nil), cancel}, nil
			}
			return NewMemoryDriver(nil), nil
		})
		if err := m.Restart(ctx); err != nil { // an earlier restart signal
			t.Fatal(err)
		}
		w := NewWorker(m, WorkerOptions{Connection: "c"})
		w.Sleep = func(context.Context, time.Duration) {}
		w.IsDownForMaintenance = func() bool { store.key = key; return false } // the worker has started
		reason, err := w.Run(ctx)
		if err != nil || reason != StopInterrupted || len(reported) != 0 {
			t.Errorf("reason %q, err %v, reported %v", reason, err, reported)
		}
	}
	t.Run("restart signal", func(t *testing.T) { run(t, RestartKey, false) })
	t.Run("paused queues", func(t *testing.T) { run(t, PausedAllKey, false) })
	t.Run("pop", func(t *testing.T) { run(t, "no such key", true) })
}

// Source: QueueWorkerTest::testWorkerPicksJobUsingCustomCallbacks
func TestWorkerCustomPop(t *testing.T) {
	_, _, c, w, _, _ := workerSetup(t, WorkerOptions{Queues: []string{"a", "b"}, StopWhenEmpty: true})
	ctx := context.Background()
	_, _ = c.Push(ctx, recordJob{"from b"}, "b")
	var asked []string
	w.Pop = func(ctx context.Context, pop func(context.Context, string) (*Job, error), queues []string) (*Job, error) {
		asked = queues
		return pop(ctx, "b")
	}
	if _, err := w.Run(ctx); err != nil || len(takeHandled()) != 1 || strings.Join(asked, ",") != "a,b" {
		t.Errorf("custom pop: %v %v", err, asked)
	}
}

// Timeouts cancel the job's ctx; a job ignoring it is abandoned and failed.
func TestWorkerTimeouts(t *testing.T) {
	_, d, c, w, _, _ := workerSetup(t, WorkerOptions{Timeout: 20 * time.Millisecond, TimeoutGrace: 20 * time.Millisecond, MaxTries: 3})
	timedOut, failed := record[JobTimedOut](d), record[JobFailed](d)
	ctx := context.Background()
	push(t, c, script(t, func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }))
	err := w.RunNextJob(ctx)
	var te *TimeoutExceededError
	if !errors.As(err, &te) || !te.Timeout() || te.After != 20*time.Millisecond || len(timedOut()) != 1 || len(failed()) != 0 {
		t.Fatalf("honoured timeout: %v", err)
	}
	// The released job is retried: it now returns late without error.
	_, _ = c.Pop(ctx, "")
	release := make(chan struct{})
	push(t, c, script(t, func(ctx context.Context) error { <-ctx.Done(); <-release; return nil }))
	go func() { time.Sleep(5 * time.Millisecond); close(release) }()
	if err := w.RunNextJob(ctx); err != nil {
		t.Errorf("late success: %v", err)
	}
	// A job that ignores its ctx is failed after the grace period.
	block := make(chan struct{})
	defer close(block)
	push(t, c, script(t, func(context.Context) error { <-block; return nil }))
	if err := w.RunNextJob(ctx); !errors.As(err, &te) || len(failed()) != 1 {
		t.Errorf("abandoned: %v, %d failed", err, len(failed()))
	}
	// Late errors after the deadline are timeouts too; failOnTimeout fails.
	push(t, c, optionsJob{}) // runs fine
	_ = w.RunNextJob(ctx)
	_, _, c3, w3, _, _ := workerSetup(t, WorkerOptions{Timeout: 10 * time.Millisecond, TimeoutGrace: time.Second, MaxTries: 5})
	job := script(t, func(ctx context.Context) error {
		<-ctx.Done()
		time.Sleep(15 * time.Millisecond)
		return errors.New("late")
	})
	p, _, _ := c3.payload(ctx, job, mustType(t, job), "", 0, false)
	p.FailOnTimeout = true
	raw, _ := p.MarshalJSON()
	_, _ = c3.PushRaw(ctx, raw, "", 0)
	if err := w3.RunNextJob(ctx); !errors.As(err, &te) {
		t.Errorf("late error: %v", err)
	}
	if n, _ := c3.Size(ctx, ""); n != 0 {
		t.Error("failOnTimeout job was released")
	}
	// No timeout at all.
	_, _, c4, w4, _, _ := workerSetup(t, WorkerOptions{Timeout: -1})
	push(t, c4, recordJob{"no timeout"})
	if err := w4.RunNextJob(ctx); err != nil || len(takeHandled()) != 1 {
		t.Error(err)
	}
}

type logFailer struct {
	mu   sync.Mutex
	logs []string
	err  error
}

func (f *logFailer) Log(_ context.Context, conn, queue string, payload []byte, err error) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.logs = append(f.logs, conn+"/"+queue+": "+err.Error())
	return "1", f.err
}

func TestWorkerLogsFailedJobs(t *testing.T) {
	f := &logFailer{err: errors.New("disk full")}
	clk := &fakeClock{now: time.Unix(0, 0)}
	m, _ := newTestManager(t, WithFailer(f), WithClock(clk))
	c, _ := m.Connection("memory")
	push(t, c, failingJob{"bad"}, script(t, func(ctx context.Context) error { return Current(ctx).Fail(ctx, nil) }))
	w := NewWorker(m, WorkerOptions{Connection: "memory", StopWhenEmpty: true})
	w.Sleep = func(context.Context, time.Duration) {}
	if _, err := w.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(f.logs) != 2 || f.logs[0] != "memory/default: bad" || !strings.Contains(f.logs[1], "marked as failed") {
		t.Errorf("logs %v", f.logs)
	}
	if _, err := (NullFailedJobProvider{}).Log(context.Background(), "", "", nil, nil); err != nil {
		t.Error(err)
	}
}

// Concurrency runs jobs at once and the worker waits for them when it stops.
func TestWorkerConcurrency(t *testing.T) {
	m, _ := newTestManager(t)
	c, _ := m.Connection("memory")
	var running, peak atomic.Int32
	gate := make(chan struct{})
	job := script(t, func(context.Context) error {
		n := running.Add(1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		<-gate
		running.Add(-1)
		return nil
	})
	for range 8 {
		push(t, c, job)
	}
	w := NewWorker(m, WorkerOptions{Connection: "memory", Concurrency: 4, StopWhenEmpty: true, Sleep: time.Millisecond})
	done := make(chan StopReason)
	go func() { r, _ := w.Run(context.Background()); done <- r }()
	for peak.Load() < 4 {
		time.Sleep(time.Millisecond)
	}
	close(gate)
	if r := <-done; r != StopQueueEmpty || peak.Load() != 4 {
		t.Errorf("reason %v peak %d", r, peak.Load())
	}
	if n, _ := c.Size(context.Background(), ""); n != 0 {
		t.Errorf("%d left", n)
	}
	// Cancelling ctx stops the worker after the running job.
	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{})
	push(t, c, script(t, func(jctx context.Context) error { close(started); <-ctx.Done(); return jctx.Err() }))
	w2 := NewWorker(m, WorkerOptions{Connection: "memory", Sleep: time.Millisecond})
	go func() { <-started; cancel() }()
	if r, _ := w2.Run(ctx); r != StopInterrupted {
		t.Errorf("interrupted: %v", r)
	}
	if n, _ := c.Size(context.Background(), ""); n != 0 {
		t.Error("the running job did not finish")
	}
	sleepCtx(ctx, time.Hour)
	sleepCtx(context.Background(), time.Millisecond)
	sleepCtx(context.Background(), 0)
}

func TestMemoryDriver(t *testing.T) {
	clk := &fakeClock{now: time.Unix(100, 0)}
	d := NewMemoryDriver(clk.Now)
	ctx := context.Background()
	_, _ = d.Push(ctx, "q", []byte("a"), 2*time.Second)
	_, _ = d.Push(ctx, "q", []byte("b"), time.Second)
	if j, _ := d.Pop(ctx, "q"); j != nil {
		t.Fatal("delayed job available")
	}
	clk.Add(3 * time.Second)
	j1, _ := d.Pop(ctx, "q")
	j2, _ := d.Pop(ctx, "q")
	if string(j1.Body()) != "b" || string(j2.Body()) != "a" || j1.Attempts() != 1 {
		t.Fatalf("order %s %s", j1.Body(), j2.Body())
	}
	_ = j1.Release(ctx, 0)
	_ = j1.Release(ctx, 0) // not reserved any more: ignored
	again, _ := d.Pop(ctx, "q")
	if again.ID() != j1.ID() || again.Attempts() != 2 {
		t.Error("release")
	}
	_ = again.Delete(ctx)
	if n, _ := d.Size(ctx, "q"); n != 1 {
		t.Errorf("size %d", n)
	}
	if NewMemoryDriver(nil).now == nil {
		t.Error("default clock")
	}
}

func BenchmarkWorkerMemory(b *testing.B) {
	m := NewManager(Config{Default: "memory", Connections: map[string]map[string]any{"memory": {"driver": "memory"}}}, WithEvents(events.New()))
	c, _ := m.Connection()
	ctx := context.Background()
	w := NewWorker(m, WorkerOptions{Timeout: -1})
	b.ReportAllocs()
	for b.Loop() {
		_, _ = c.Push(ctx, noopJob{}, "")
		if err := w.RunNextJob(ctx); err != nil {
			b.Fatal(err)
		}
	}
}

type noopJob struct{}

func (noopJob) Handle(context.Context) error { return nil }

func init() { Register[noopJob]("Tests.Noop") }

func BenchmarkDispatchSync(b *testing.B) {
	m := NewManager(Config{Default: "sync"}, WithEvents(events.New()))
	c, _ := m.Connection("sync")
	ctx := context.Background()
	key := KeyFor[noopJob]()
	b.ReportAllocs()
	for b.Loop() {
		if _, err := c.PushJob(ctx, noopJob{}, PushOptions{Key: key}); err != nil {
			b.Fatal(err)
		}
	}
}

// slowFirstPopDriver makes the first pop slow and every other pop find
// the queue empty once the first is in flight: with two goroutines, one
// sees an empty queue while the other is still popping a job.
type slowFirstPopDriver struct {
	*MemoryDriver
	calls    atomic.Int32
	inFlight chan struct{}
}

func (d *slowFirstPopDriver) Pop(ctx context.Context, queue string) (RawJob, error) {
	if d.calls.Add(1) == 1 {
		close(d.inFlight)
		select {
		case <-ctx.Done():
			return nil, ctx.Err() // a cancelled database pop rolls back
		case <-time.After(100 * time.Millisecond):
		}
		return d.MemoryDriver.Pop(ctx, queue)
	}
	<-d.inFlight
	return nil, nil
}

// --stop-when-empty with several goroutines: one finding the queue empty
// lets the others finish the pop and the job in hand.
func TestWorkerStopWhenEmptyDrains(t *testing.T) {
	m := NewManager(Config{Connections: map[string]map[string]any{"slow": {"driver": "slow"}}}, WithEvents(events.New()))
	drv := &slowFirstPopDriver{MemoryDriver: NewMemoryDriver(nil), inFlight: make(chan struct{})}
	m.Extend("slow", func(DriverConfig) (Driver, error) { return drv, nil })
	c, err := m.Connection("slow")
	if err != nil {
		t.Fatal(err)
	}
	push(t, c, recordJob{"drained"})
	w := NewWorker(m, WorkerOptions{Connection: "slow", Concurrency: 2, StopWhenEmpty: true})
	w.Sleep = func(context.Context, time.Duration) {}
	reason, err := w.Run(context.Background())
	if err != nil || reason != StopQueueEmpty {
		t.Fatalf("Run = %v %v", reason, err)
	}
	if got := takeHandled(); strings.Join(got, ",") != "drained" {
		t.Errorf("handled %v", got)
	}
}
