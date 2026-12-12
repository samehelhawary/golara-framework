package bus

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/queue"
)

// batchAware is a Batchable job: it reads its batch from ctx.
type batchAware struct {
	Action string `json:"action"`
}

func (j batchAware) Handle(ctx context.Context) error {
	b, err := BatchFrom(ctx)
	if err != nil {
		return err
	}
	if b == nil {
		record("no-batch")
		return nil
	}
	record("in-batch:" + j.Action)
	switch j.Action {
	case "add":
		_, err = b.Add(ctx, note{"added"})
	case "add-chain":
		_, err = b.AddChain(ctx, note{"c1"}, note{"c2"})
	case "cancel":
		err = b.Cancel(ctx, nil)
	case "batching":
		if Batching(ctx) {
			record("batching")
		}
	}
	return err
}

func record(s string) { mu.Lock(); seen = append(seen, s); mu.Unlock() }

func init() {
	queue.Register[batchAware]("Bus.BatchAware")
	RegisterCallback("test.record", func(_ context.Context, b *Batch, err error) error {
		s := "cb"
		if b != nil {
			s += ":batch"
		}
		if err != nil {
			s += ":" + err.Error()
		}
		record(s)
		return nil
	})
	for _, name := range []string{"then", "catch", "finally", "progress", "before", "failure", "chain-catch"} {
		RegisterCallback("test."+name, func(_ context.Context, b *Batch, err error) error {
			s := name
			if b != nil {
				s += ":" + b.Name
			}
			if err != nil {
				s += ":" + err.Error()
			}
			record(s)
			return nil
		})
	}
	RegisterCallback("test.boom", func(context.Context, *Batch, error) error { return errors.New("boom") })
}

// batchEnv is a dispatcher over sync and memory connections with an
// in-memory batch repository, recording the batch events.
type batchEnv struct {
	d      *Dispatcher
	m      *queue.Manager
	mu     sync.Mutex
	events []string
	queued []queue.JobQueued
	errs   []error
}

func newBatchEnv(t *testing.T, repo BatchRepository, conns ...map[string]map[string]any) *batchEnv {
	t.Helper()
	take()
	e := &batchEnv{}
	ev := events.New()
	connections := map[string]map[string]any{
		"sync":   {"driver": "sync"},
		"memory": {"driver": "memory"},
		"other":  {"driver": "memory"},
	}
	for _, c := range conns {
		for k, v := range c {
			connections[k] = v
		}
	}
	m := queue.NewManager(queue.Config{Default: "memory", Connections: connections}, queue.WithEvents(ev),
		queue.WithReporter(func(_ context.Context, err error) {
			e.mu.Lock()
			e.errs = append(e.errs, err)
			e.mu.Unlock()
		}))
	add := func(s string) { e.mu.Lock(); e.events = append(e.events, s); e.mu.Unlock() }
	events.Listen(ev, func(_ context.Context, x BatchDispatched) error { add("dispatched:" + x.Batch.Name); return nil })
	events.Listen(ev, func(_ context.Context, x BatchStarted) error { add("started:" + x.Batch.Name); return nil })
	events.Listen(ev, func(_ context.Context, x BatchFinished) error { add("finished:" + x.Batch.Name); return nil })
	events.Listen(ev, func(_ context.Context, x BatchCanceled) error { add("canceled:" + x.Batch.Name); return nil })
	events.Listen(ev, func(_ context.Context, x queue.JobQueued) error {
		e.mu.Lock()
		e.queued = append(e.queued, x)
		e.mu.Unlock()
		return nil
	})
	e.d, e.m = New(m), m
	if repo != nil {
		e.d.UseBatchRepository(repo)
	}
	t.Cleanup(func() { _ = m.Close() })
	return e
}

func (e *batchEnv) takeEvents() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := e.events
	e.events = nil
	return s
}

func (e *batchEnv) work(t *testing.T, conn string, queues ...string) {
	t.Helper()
	if len(queues) == 0 {
		queues = []string{"default"}
	}
	w := queue.NewWorker(e.m, queue.WorkerOptions{Connection: conn, Queues: queues, StopWhenEmpty: true, Sleep: time.Millisecond, Timeout: -1})
	if _, err := w.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func eq(t *testing.T, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// Source: JobChainingTest::testJobsCanBeChainedOnSuccess,
// testJobsCanBeChainedOnSuccessUsingPendingChain, testChainCanBeAppended,
// testChainCanBePrepended (the rest of the chain is in the payload).
func TestChainRunsInOrder(t *testing.T) {
	e := newBatchEnv(t, nil)
	ctx := context.Background()
	if err := e.d.Chain(note{"a"}, note{"b"}).Append(note{"c"}).Prepend(note{"0"}).Dispatch(ctx); err != nil {
		t.Fatal(err)
	}
	if len(e.queued) != 1 {
		t.Fatalf("queued %d jobs, want the first only", len(e.queued))
	}
	raw, ok := e.queued[0].Payload.Get("chained")
	if !ok {
		t.Fatal("no chained field")
	}
	var refs []map[string]any
	if err := json.Unmarshal(raw, &refs); err != nil || len(refs) != 3 || refs[0]["commandName"] != "Bus.Note" {
		t.Fatalf("chained = %s", raw)
	}
	e.work(t, "memory")
	eq(t, take(), []string{"0", "a", "b", "c"})
}

// Source: JobChainingTest::testJobsCanBeChainedOnSuccessWithSeveralJobs
// (sync), testChainJobsUseSameConfig, testChainJobsUseOwnConfig,
// testChainRemovesFalsy, testJobsAreChainedWhenDispatchUnlessIsFalse,
// testJobsAreNotChainedWhenDispatchIfIsFalse.
func TestChainSyncAndRouting(t *testing.T) {
	e := newBatchEnv(t, nil)
	ctx := context.Background()
	if err := Chain(note{"s1"}, note{"s2"}).OnConnection("sync").Dispatch(ctx); err == nil {
		t.Fatal("no default dispatcher: want an error")
	}
	SetDefault(e.d)
	t.Cleanup(func() { SetDefault(nil) })
	if err := Chain(note{"s1"}, note{"s2"}).OnConnection("sync").Dispatch(ctx); err != nil {
		t.Fatal(err)
	}
	eq(t, take(), []string{"s1", "s2"})

	if err := e.d.Chain(note{"q1"}, queuedNote{note: note{"q2"}, Q: "own"}, note{"q3"}).
		OnConnection("other").OnQueue("chainq").Delay(0).Dispatch(ctx); err != nil {
		t.Fatal(err)
	}
	e.work(t, "other", "chainq", "own")
	eq(t, take(), []string{"q1", "q2", "q3"})
	var qs []string
	for _, q := range e.queued {
		if q.Connection == "other" {
			qs = append(qs, q.Queue)
		}
	}
	eq(t, qs, []string{"chainq", "own", "chainq"})

	// Empty and conditional chains.
	if err := e.d.Chain().Dispatch(ctx); err != nil {
		t.Fatal(err)
	}
	if err := e.d.Chain(note{"x"}).DispatchIf(ctx, false); err != nil {
		t.Fatal(err)
	}
	if err := e.d.Chain(note{"y"}).OnConnection("sync").DispatchUnless(ctx, false); err != nil {
		t.Fatal(err)
	}
	eq(t, take(), []string{"y"})
	if got := len(e.d.Chain(note{"a"}, nil).Jobs()); got != 1 {
		t.Errorf("Jobs = %d", got)
	}
}

// Source: JobChainingTest::testSecondJobIsNotFiredIfFirstFailed,
// testCatchCallbackIsCalledOnFailure.
func TestChainStopsOnFailureAndCatches(t *testing.T) {
	e := newBatchEnv(t, nil)
	ctx := context.Background()
	if err := e.d.Chain(note{"a"}, note{"fail"}, note{"never"}).Catch(Callback("test.chain-catch")).Dispatch(ctx); err != nil {
		t.Fatal(err)
	}
	e.work(t, "memory")
	eq(t, take(), []string{"a", "fail", "chain-catch:failed note"})

	// An unregistered callback is reported, not run.
	if err := e.d.Chain(note{"fail"}).Catch(Callback("nope")).Dispatch(ctx); err != nil {
		t.Fatal(err)
	}
	e.work(t, "memory")
	eq(t, take(), []string{"fail"})
	if !slices.ContainsFunc(e.errs, func(err error) bool { return errors.Is(err, ErrUnknownCallback) }) {
		t.Errorf("errs = %v", e.errs)
	}
	if err := e.d.Chain(note{"a"}, unregistered{}).Dispatch(ctx); err == nil {
		t.Error("unregistered chained job: want an error")
	}
}

// Source: BusBatchTest::test_jobs_can_be_added_to_the_batch,
// test_successful_jobs_can_be_recorded, test_batch_started_event_is_dispatched,
// test_batch_finished_event_is_dispatched, test_batch_state_can_be_inspected,
// test_batch_can_be_deleted; BusPendingBatchTest::test_batch_before_event_is_called.
func TestBatchSucceeds(t *testing.T) {
	e := newBatchEnv(t, nil)
	ctx := context.Background()
	b, err := e.d.Batch(note{"a"}, note{"b"}).Add(batchAware{}).Name("orders").
		Before(Callback("test.before")).Progress(Callback("test.progress")).
		Then(Callback("test.then")).Catch(Callback("test.catch")).Finally(Callback("test.finally")).
		WithOption("tenant", 7).Dispatch(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if b.TotalJobs != 3 || b.PendingJobs != 3 || b.Name != "orders" || b.ID == "" || b.Finished() {
		t.Fatalf("batch = %+v", b)
	}
	var tenant int
	if ok, err := b.Options.Value("tenant", &tenant); !ok || err != nil || tenant != 7 {
		t.Errorf("option = %v %v %d", ok, err, tenant)
	}
	if ok, _ := b.Options.Value("none", &tenant); ok {
		t.Error("unset option found")
	}
	eq(t, take(), []string{"before:orders"})
	eq(t, e.takeEvents(), []string{"dispatched:orders"})
	for _, q := range e.queued {
		if q.Payload.Data.BatchID == nil || *q.Payload.Data.BatchID != b.ID {
			t.Fatalf("job without batch id: %+v", q.Payload.Data)
		}
	}
	e.work(t, "memory")
	eq(t, take(), []string{"a", "progress:orders", "b", "progress:orders", "in-batch:", "progress:orders", "then:orders", "finally:orders"})
	eq(t, e.takeEvents(), []string{"started:orders", "finished:orders"})
	b, err = b.Fresh(ctx)
	if err != nil || !b.Finished() || b.PendingJobs != 0 || b.ProcessedJobs() != 3 || b.Progress() != 100 || b.HasFailures() {
		t.Fatalf("fresh = %+v %v", b, err)
	}
	found, _ := e.d.Batches(ctx, 10, "")
	if len(found) != 1 || found[0].ID != b.ID {
		t.Errorf("Batches = %v", found)
	}
	if err := b.Delete(ctx); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.d.FindBatch(ctx, b.ID); got != nil {
		t.Error("deleted batch found")
	}
}

// Source: BusBatchTest::test_failed_jobs_can_be_recorded_while_not_allowing_failures,
// test_failed_jobs_can_be_recorded_while_allowing_failures,
// test_failure_callbacks_execute_correctly, test_batch_cancelled_event_is_dispatched.
func TestBatchFailures(t *testing.T) {
	ctx := context.Background()
	t.Run("cancels", func(t *testing.T) {
		e := newBatchEnv(t, nil)
		b, err := e.d.Batch(note{"fail"}, note{"b"}).Name("n").Catch(Callback("test.catch")).
			Then(Callback("test.then")).Finally(Callback("test.finally")).Dispatch(ctx)
		if err != nil {
			t.Fatal(err)
		}
		e.work(t, "memory")
		// finally runs once every job ran, as in the source.
		eq(t, take(), []string{"fail", "catch:n:failed note", "b", "finally:n"})
		eq(t, e.takeEvents(), []string{"dispatched:n", "started:n", "canceled:n"})
		b, _ = b.Fresh(ctx)
		if !b.Cancelled() || !b.Canceled() || !b.Finished() || b.FailedJobs != 1 || len(b.FailedJobIDs) != 1 || b.PendingJobs != 1 {
			t.Fatalf("batch = %+v", b)
		}
	})
	t.Run("allowed", func(t *testing.T) {
		e := newBatchEnv(t, nil)
		pb := e.d.Batch(note{"fail"}, note{"b"}).Name("n").AllowFailures(Callback("test.failure")).
			Progress(Callback("test.progress")).Catch(Callback("test.catch")).Then(Callback("test.then")).
			Finally(Callback("test.finally"))
		if !pb.AllowsFailures() || pb.Len() != 2 {
			t.Fatal("pending batch state")
		}
		b, err := pb.Dispatch(ctx)
		if err != nil {
			t.Fatal(err)
		}
		e.work(t, "memory")
		eq(t, take(), []string{"fail", "progress:n:failed note", "failure:n:failed note", "catch:n:failed note", "b", "progress:n", "finally:n"})
		b, _ = b.Fresh(ctx)
		if b.Cancelled() || b.Finished() || b.FailedJobs != 1 || b.PendingJobs != 1 || !b.HasFailures() {
			t.Fatalf("batch = %+v", b)
		}
	})
	t.Run("callback errors are reported", func(t *testing.T) {
		e := newBatchEnv(t, nil)
		if _, err := e.d.Batch(note{"a"}).Then(Callback("test.boom")).Dispatch(ctx); err != nil {
			t.Fatal(err)
		}
		e.work(t, "memory")
		if len(e.errs) == 0 || e.errs[0].Error() != "boom" {
			t.Errorf("errs = %v", e.errs)
		}
		take()
	})
}

// Source: BusBatchTest::test_chain_can_be_added_to_batch,
// test_batch_can_be_cancelled; BusBatchableTest (the batch from ctx).
func TestBatchChainsAndBatchable(t *testing.T) {
	e := newBatchEnv(t, nil)
	ctx := context.Background()
	b, err := e.d.Batch(batchAware{"add"}).AddChain(note{"x"}, note{"y"}).AddChain().Name("c").Dispatch(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if b.TotalJobs != 3 {
		t.Fatalf("total = %d", b.TotalJobs)
	}
	e.work(t, "memory")
	if got := take(); !slices.Equal(got, []string{"in-batch:add", "x", "added", "y"}) && !slices.Equal(got, []string{"in-batch:add", "x", "y", "added"}) {
		t.Fatalf("ran %q", got)
	}
	b, _ = b.Fresh(ctx)
	if b.TotalJobs != 4 || !b.Finished() {
		t.Fatalf("batch = %+v", b)
	}
	if _, err := b.AddChain(ctx); err != nil {
		t.Fatal(err)
	}

	// Add a chain from a job; batching; cancel.
	b, _ = e.d.Batch(batchAware{"add-chain"}, batchAware{"batching"}).Dispatch(ctx)
	e.work(t, "memory")
	eq(t, take(), []string{"in-batch:add-chain", "in-batch:batching", "batching", "c1", "c2"})
	b, _ = b.Fresh(ctx)
	if b.TotalJobs != 4 || b.PendingJobs != 0 {
		t.Fatalf("batch = %+v", b)
	}
	b, _ = e.d.Batch(batchAware{"cancel"}).Dispatch(ctx)
	e.work(t, "memory")
	take()
	if b, _ = b.Fresh(ctx); !b.Cancelled() {
		t.Error("not cancelled")
	}

	// Outside a batch.
	if err := e.d.Dispatch(ctx, batchAware{}); err != nil {
		t.Fatal(err)
	}
	e.work(t, "memory")
	eq(t, take(), []string{"no-batch"})
	if got, err := BatchFrom(ctx); got != nil || err != nil || Batching(ctx) || CallbackError(ctx) != nil {
		t.Error("batch outside a job")
	}
}

// Source: BusPendingBatchTest::test_batch_is_deleted_from_storage_if_exception_thrown_during_batching,
// test_batch_is_not_dispatched_when_dispatchif_is_false,
// test_batch_is_dispatched_when_dispatchunless_is_false.
func TestPendingBatchDispatchVariants(t *testing.T) {
	e := newBatchEnv(t, nil)
	ctx := context.Background()
	if b, err := e.d.Batch(note{"a"}).DispatchIf(ctx, false); b != nil || err != nil {
		t.Fatal("dispatched")
	}
	b, err := e.d.Batch(note{"a"}).OnConnection("sync").DispatchUnless(ctx, false)
	if err != nil || b == nil {
		t.Fatal(err)
	}
	eq(t, take(), []string{"a"})
	if pb := e.d.Batch().OnConnection("other").OnQueue("q"); pb.Connection() != "other" || pb.Queue() != "q" {
		t.Error("connection and queue")
	}

	// A failed push deletes the batch.
	if _, err := e.d.Batch(note{"a"}).OnConnection("missing").Dispatch(ctx); err == nil {
		t.Fatal("unknown connection: want an error")
	}
	if all, _ := e.d.Batches(ctx, 0, ""); len(all) != 1 {
		t.Errorf("batches = %d", len(all))
	}
	if _, err := e.d.Batch(unregistered{}).Then(unregistered{}).Dispatch(ctx); err == nil {
		t.Error("unregistered callback: want an error")
	}
	if _, err := NewBatch(note{"a"}).Dispatch(ctx); !errors.Is(err, ErrNoDispatcher) {
		t.Errorf("no dispatcher: %v", err)
	}

	// After the response: the push runs at once without a deferred runner.
	e.d.WithoutDispatchingAfterResponses()
	var reported []error
	e.d.ReportTo(func(_ context.Context, err error) { reported = append(reported, err) })
	if _, err := e.d.Batch(note{"late"}).OnConnection("sync").DispatchAfterResponse(ctx); err != nil {
		t.Fatal(err)
	}
	eq(t, take(), []string{"late"})
	if _, err := e.d.Batch(note{"late"}).OnConnection("missing").DispatchAfterResponse(ctx); err != nil {
		t.Fatal(err)
	}
	if len(reported) == 0 {
		t.Error("push error not reported")
	}
}

// Source: JobChainingTest::testBatchCanBeAddedToChain,
// testChainBatchChain, testBatchCatchCallbacks,
// testChainBatchFailureAllowed, testChainBatchFailureNotAllowed.
func TestChainOfBatches(t *testing.T) {
	ctx := context.Background()
	t.Run("success", func(t *testing.T) {
		e := newBatchEnv(t, nil)
		err := e.d.Chain(note{"a"}, e.d.Batch(note{"b1"}, note{"b2"}).Name("step").Then(Callback("test.then")),
			note{"c"}).Catch(Callback("test.chain-catch")).Dispatch(ctx)
		if err != nil {
			t.Fatal(err)
		}
		e.work(t, "memory")
		eq(t, take(), []string{"a", "b1", "b2", "then:step", "c"})
	})
	t.Run("first step", func(t *testing.T) {
		e := newBatchEnv(t, nil)
		SetDefault(e.d)
		t.Cleanup(func() { SetDefault(nil) })
		if err := Chain(NewBatch(note{"b1"}).AddChain(note{"x"}, note{"y"}), note{"c"}).Dispatch(ctx); err != nil {
			t.Fatal(err)
		}
		e.work(t, "memory")
		eq(t, take(), []string{"b1", "x", "y", "c"})
	})
	t.Run("failure not allowed", func(t *testing.T) {
		e := newBatchEnv(t, nil)
		err := e.d.Chain(note{"a"}, e.d.Batch(note{"fail"}, note{"b2"}), note{"never"}).
			Catch(Callback("test.chain-catch")).Dispatch(ctx)
		if err != nil {
			t.Fatal(err)
		}
		e.work(t, "memory")
		eq(t, take(), []string{"a", "fail", "chain-catch:failed note", "b2"})
	})
	t.Run("failure allowed", func(t *testing.T) {
		e := newBatchEnv(t, nil)
		err := e.d.Chain(e.d.Batch(note{"fail"}, note{"b2"}).AllowFailures(), note{"c"}).
			Catch(Callback("test.chain-catch")).Dispatch(ctx)
		if err != nil {
			t.Fatal(err)
		}
		e.work(t, "memory")
		eq(t, take(), []string{"fail", "b2", "c"})
	})
}

// Source: BusBatchTest::test_processed_jobs_can_be_calculated; Batch::toArray.
func TestBatchJSON(t *testing.T) {
	created := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	b := &Batch{ID: "id", Name: "n", TotalJobs: 4, PendingJobs: 1, FailedJobs: 1, CreatedAt: created, FinishedAt: &created}
	raw, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"id":"id","name":"n","totalJobs":4,"pendingJobs":1,"processedJobs":3,"progress":75,"failedJobs":1,` +
		`"options":{},"createdAt":"2026-01-02T03:04:05.000000Z","cancelledAt":null,"finishedAt":"2026-01-02T03:04:05.000000Z"}`
	if string(raw) != want {
		t.Errorf("json\n got %s\nwant %s", raw, want)
	}
	if (&Batch{}).Progress() != 0 {
		t.Error("progress of an empty batch")
	}
	if !(UpdatedBatchJobCounts{PendingJobs: 2, FailedJobs: 2}).AllJobsHaveRanExactlyOnce() {
		t.Error("AllJobsHaveRanExactlyOnce")
	}
}
