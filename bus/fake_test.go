package bus

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/samehelhawary/golara-framework/queue"
)

// fkTB records the failures an assertion reports.
type fkTB struct {
	*testing.T
	mu   sync.Mutex
	msgs []string
}

func (f *fkTB) Errorf(format string, args ...any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.msgs = append(f.msgs, fmt.Sprintf(format, args...))
}

func (f *fkTB) take() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	m := f.msgs
	f.msgs = nil
	return m
}

func (f *fkTB) passes(fn func()) {
	f.Helper()
	fn()
	if got := f.take(); len(got) > 0 {
		f.T.Errorf("unexpected failures: %q", got)
	}
}

func (f *fkTB) fails(want string, fn func()) {
	f.Helper()
	fn()
	got := f.take()
	for _, m := range got {
		if strings.Contains(m, want) {
			return
		}
	}
	f.T.Errorf("expected a failure containing %q, got %q", want, got)
}

type otherJob struct {
	N int `json:"n"`
}

func (otherJob) Handle(context.Context) error { return nil }

// badJob cannot be encoded.
type badJob struct {
	Fn func() `json:"fn"`
}

func (badJob) Handle(context.Context) error { return nil }

func init() {
	queue.Register[otherJob]("Bus.OtherJob")
	queue.Register[badJob]("Bus.BadJob")
}

func fakeBus(t *testing.T, opts ...FakeOption) (*Dispatcher, *queue.Manager, *BusFake, *fkTB, context.Context) {
	t.Helper()
	d, m, _ := setup(t)
	f := Fake(t, d, opts...)
	return d, m, f, &fkTB{T: t}, WithDispatcher(context.Background(), d)
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// Source: testAssertDispatched, testAssertDispatchedWithClosure, testAssertDispatchedWithCallbackInt,
// testAssertDispatchedWithCallbackFunction, testAssertDispatchedOnce, testAssertDispatchedTimes,
// testAssertDispatchedTimesWithCallbackFunction, testAssertDispatchedWithArrayOfProperties,
// testAssertNotDispatched, testAssertNotDispatchedWithClosure, testAssertDispatchedNow.
func TestBusFakeAssertDispatched(t *testing.T) {
	d, m, f, rec, ctx := fakeBus(t)
	rec.fails("[bus.note] job was not dispatched", func() { AssertDispatched[note](rec, f) })

	must(t, Dispatch(ctx, note{Text: "a"}))
	must(t, d.Dispatch(ctx, note{Text: "b"}, OnQueue("q")))
	must(t, d.DispatchNow(ctx, otherJob{N: 1}))
	must(t, DispatchNow(ctx, otherJob{N: 2}))
	if got := take(); len(got) != 0 {
		t.Errorf("faked jobs ran: %v", got)
	}
	if size(t, m, "memory", "") != 0 || size(t, m, "memory", "q") != 0 {
		t.Errorf("faked jobs were pushed")
	}
	rec.passes(func() {
		AssertDispatched[note](rec, f)
		AssertDispatched(rec, f, func(n note) bool { return n.Text == "b" })
		AssertDispatchedTimes[note](rec, f, 2)
		AssertDispatchedTimes(rec, f, 1, func(n note) bool { return n.Text == "a" })
		AssertDispatchedOnce(rec, f, func(j otherJob) bool { return j.N == 2 })
		AssertNotDispatched(rec, f, func(n note) bool { return n.Text == "z" })
		AssertNotDispatched[queuedNote](rec, f)
	})
	rec.fails("was not dispatched", func() { AssertDispatched(rec, f, func(n note) bool { return n.Text == "z" }) })
	rec.fails("[bus.note] job was pushed 2 times instead of 1 times", func() { AssertDispatchedOnce[note](rec, f) })
	rec.fails("unexpected [bus.note] job was dispatched", func() { AssertNotDispatched[note](rec, f) })
	if got := Dispatched(f, func(n note) bool { return n.Text == "b" }); len(got) != 1 {
		t.Errorf("Dispatched = %v", got)
	}
	if r := f.All(); len(r) != 4 || r[1].Queue != "q" {
		t.Errorf("records = %+v", r)
	}
	if f.Dispatcher() != d {
		t.Errorf("Dispatcher")
	}
}

// Source: testAssertDispatchedSync, testAssertDispatchedSyncClosure, testAssertDispatchedSyncWithCallbackInt,
// testAssertDispatchedSyncWithCallbackFunction, testAssertDispatchedSyncTimes,
// testAssertDispatchedSyncTimesWithCallbackFunction, testAssertNotDispatchedSync,
// testAssertNotDispatchedSyncClosure, testAssertNothingDispatchedWithSyncDispatch.
func TestBusFakeDispatchedSync(t *testing.T) {
	d, _, f, rec, ctx := fakeBus(t)
	rec.passes(func() { f.AssertNothingDispatchedSync(rec) })
	must(t, DispatchSync(ctx, note{Text: "a"}))
	must(t, d.DispatchSync(ctx, note{Text: "b"}))
	rec.passes(func() {
		AssertDispatchedSync[note](rec, f)
		AssertDispatchedSync(rec, f, func(n note) bool { return n.Text == "b" })
		AssertDispatchedSyncTimes[note](rec, f, 2)
		AssertDispatchedSyncTimes(rec, f, 1, func(n note) bool { return n.Text == "a" })
		AssertNotDispatchedSync[otherJob](rec, f)
		AssertNotDispatchedAfterResponse[note](rec, f)
	})
	rec.fails("synchronously pushed 2 times instead of 3", func() { AssertDispatchedSyncTimes[note](rec, f, 3) })
	rec.fails("[bus.otherJob] job was not dispatched synchronously", func() { AssertDispatchedSync[otherJob](rec, f) })
	rec.fails("unexpected [bus.note] job was dispatched synchronously", func() { AssertNotDispatchedSync[note](rec, f) })
	rec.fails("unexpected [bus.note] job was dispatched", func() { AssertNotDispatched[note](rec, f) })
	rec.fails("dispatched synchronously unexpectedly", func() { f.AssertNothingDispatchedSync(rec) })
	rec.fails("dispatched unexpectedly", func() { f.AssertNothingDispatched(rec) })
	if len(DispatchedSync[note](f)) != 2 || len(Dispatched[note](f)) != 0 {
		t.Errorf("sync jobs are recorded apart")
	}
}

// Source: testAssertDispatchedAfterResponse, testAssertDispatchedAfterResponseClosure,
// testAssertDispatchedAfterResponseWithCallbackInt, testAssertDispatchedAfterResponseWithCallbackFunction,
// testAssertDispatchedAfterResponseTimes, testAssertDispatchedAfterResponseTimesWithCallbackFunction,
// testAssertNotDispatchedAfterResponse, testAssertNotDispatchedAfterResponseClosure,
// testAssertNothingDispatchedWithAfterResponseDispatch, testDispatchAfterResponseWithHandler.
func TestBusFakeDispatchedAfterResponse(t *testing.T) {
	d, _, f, rec, ctx := fakeBus(t)
	rec.passes(func() { f.AssertNothingDispatchedAfterResponse(rec) })
	must(t, DispatchAfterResponse(ctx, note{Text: "a"}))
	d.DispatchAfterResponse(ctx, note{Text: "b"})
	if got := take(); len(got) != 0 {
		t.Errorf("faked jobs ran: %v", got)
	}
	rec.passes(func() {
		AssertDispatchedAfterResponse[note](rec, f)
		AssertDispatchedAfterResponse(rec, f, func(n note) bool { return n.Text == "b" })
		AssertDispatchedAfterResponseTimes[note](rec, f, 2)
		AssertDispatchedAfterResponseTimes(rec, f, 1, func(n note) bool { return n.Text == "a" })
		AssertNotDispatchedAfterResponse[otherJob](rec, f)
		AssertNotDispatched[note](rec, f)
	})
	rec.fails("pushed after the response 2 times instead of 1", func() { AssertDispatchedAfterResponseTimes[note](rec, f, 1) })
	rec.fails("[bus.otherJob] job was not dispatched after sending the response", func() { AssertDispatchedAfterResponse[otherJob](rec, f) })
	rec.fails("unexpected [bus.note] job was dispatched after sending the response", func() { AssertNotDispatchedAfterResponse[note](rec, f) })
	rec.fails("after response unexpectedly", func() { f.AssertNothingDispatchedAfterResponse(rec) })
	rec.fails("dispatched unexpectedly", func() { f.AssertNothingDispatched(rec) })
	if len(DispatchedAfterResponse[note](f)) != 2 {
		t.Errorf("DispatchedAfterResponse")
	}

	// An error of a faked after-response dispatch is kept.
	sf := Fake(t, d, SerializeAndRestore())
	d.DispatchAfterResponse(ctx, badJob{Fn: func() {}})
	if len(sf.Errors()) != 1 {
		t.Errorf("errors = %v", sf.Errors())
	}
}

// Source: testAssertNothingDispatched, testAssertNothingChained, testAssertNothingChainedFails,
// testAssertNothingBatched, testAssertNothingPlacedPasses, testAssertNothingPlacedWhenJobBatched,
// testAssertNothingPlacedWhenJobDispatched, testAssertNothingPlacedWhenJobChained,
// testAssertNothingPlacedWhenJobDispatchedNow.
func TestBusFakeNothing(t *testing.T) {
	cases := map[string]func(ctx context.Context, d *Dispatcher) error{
		"dispatched": func(ctx context.Context, _ *Dispatcher) error { return Dispatch(ctx, note{}) },
		"now":        func(ctx context.Context, d *Dispatcher) error { return d.DispatchNow(ctx, note{}) },
		"chained":    func(ctx context.Context, d *Dispatcher) error { return d.Chain(note{}, otherJob{}).Dispatch(ctx) },
		"batched": func(ctx context.Context, d *Dispatcher) error {
			_, err := d.Batch(note{}).Dispatch(ctx)
			return err
		},
	}
	for name, run := range cases {
		t.Run(name, func(t *testing.T) {
			d, _, f, rec, ctx := fakeBus(t)
			rec.passes(func() {
				f.AssertNothingDispatched(rec)
				f.AssertNothingChained(rec)
				f.AssertNothingBatched(rec)
				f.AssertNothingPlaced(rec)
			})
			must(t, run(ctx, d))
			rec.fails("unexpectedly", func() { f.AssertNothingPlaced(rec) })
			if name == "batched" {
				rec.fails("1 batches were dispatched unexpectedly", func() { f.AssertNothingBatched(rec) })
			} else {
				rec.fails("dispatched unexpectedly", func() { f.AssertNothingChained(rec) })
			}
		})
	}
}

// Source: testAssertChained.
func TestBusFakeAssertChained(t *testing.T) {
	d, _, f, rec, ctx := fakeBus(t)
	must(t, d.Chain(note{Text: "first"}, otherJob{N: 1}, otherJob{N: 2}).OnQueue("cq").Dispatch(ctx))
	must(t, d.Chain(otherJob{N: 9}, d.Batch(note{Text: "in"}, otherJob{N: 3}).Name("nested")).Dispatch(ctx))
	must(t, Dispatch(ctx, note{Text: "alone"}))
	// A batch made with the package's NewBatch has no dispatcher yet: the
	// chain's dispatcher dispatches it.
	must(t, Chain(otherJob{N: 8}, NewBatch(note{Text: "pkg"}, otherJob{N: 4}).Name("package")).Dispatch(ctx))

	rec.passes(func() {
		f.AssertChained(rec, otherJob{N: 8}, ChainedBatchWhere(func(b *PendingBatchFake) bool {
			return b.Name() == "package" && len(b.Jobs()) == 2 && b.HasJobs(note{Text: "pkg"}, otherJob{N: 4})
		}))
		f.AssertChained(rec, note{Text: "first"}, otherJob{N: 1}, otherJob{N: 2})
		f.AssertChained(rec, JobOf[note](), JobOf[otherJob](), JobOf[otherJob]())
		f.AssertChained(rec, JobWhere(func(n note) bool { return n.Text == "first" }), JobWhere(func(j otherJob) bool { return j.N == 1 }), otherJob{N: 2})
		f.AssertChained(rec, otherJob{N: 9}, ChainedBatchWhere(func(b *PendingBatchFake) bool {
			return b.Name() == "nested" && b.HasJobs(note{Text: "in"}, otherJob{N: 3})
		}))
		AssertDispatchedWithoutChain(rec, f, func(n note) bool { return n.Text == "alone" })
	})
	rec.fails("expected chain was not dispatched", func() { f.AssertChained(rec, note{Text: "first"}, otherJob{N: 2}, otherJob{N: 1}) })
	rec.fails("expected chain was not dispatched", func() { f.AssertChained(rec, note{Text: "first"}, otherJob{N: 1}) })
	rec.fails("expected chain was not dispatched", func() {
		f.AssertChained(rec, otherJob{N: 9}, ChainedBatchWhere(func(b *PendingBatchFake) bool { return b.Name() == "other" }))
	})
	rec.fails("expected chain was not dispatched", func() {
		f.AssertChained(rec, note{Text: "first"}, ChainedBatchWhere(func(*PendingBatchFake) bool { return true }), otherJob{N: 2})
	})
	rec.fails("expected to be of type bus.note, bus.otherJob chained", func() {
		f.AssertChained(rec, note{Text: "first"}, JobWhere(func(note) bool { return true }), otherJob{N: 2})
	})
	rec.fails("[bus.queuedNote] job was not dispatched", func() { f.AssertChained(rec, JobOf[queuedNote]()) })
	rec.fails("[bus.reportJob] job was not dispatched", func() { f.AssertChained(rec, reportJob{}) })
	rec.fails("can not be empty", func() { f.AssertChained(rec) })
	rec.fails("expected chain was not dispatched", func() { AssertDispatchedWithoutChain(rec, f, func(n note) bool { return n.Text == "first" }) })
	rec.fails("[bus.queuedNote] job was not dispatched", func() { AssertDispatchedWithoutChain[queuedNote](rec, f) })

	if r := Dispatched(f, func(n note) bool { return n.Text == "first" }); len(r) != 1 {
		t.Fatalf("first = %v", r)
	}
	for _, r := range f.All() {
		if n, ok := r.Job.(note); ok && n.Text == "first" && (r.ChainQueue != "cq" || len(r.Chain) != 2) {
			t.Errorf("chain record = %+v", r)
		}
	}
}

// Source: testAssertDispatchedWithIgnoreClass, testDispatchedFakingOnlyGivenJobs,
// testAssertDispatchedWithIgnoreCallback.
func TestBusFakeOnlyAndExcept(t *testing.T) {
	_, m, f, rec, ctx := fakeBus(t, FakeExcept(queue.Type[otherJob]()))
	must(t, Dispatch(ctx, note{Text: "faked"}))
	must(t, Dispatch(ctx, otherJob{N: 1}))
	rec.passes(func() { AssertDispatched[note](rec, f); AssertNotDispatched[otherJob](rec, f) })
	if size(t, m, "memory", "") != 1 {
		t.Errorf("the excepted job should be pushed")
	}

	d2, m2, f2, rec2, ctx2 := fakeBus(t, FakeOnly(queue.Where(func(n note) bool { return n.Text == "only" })))
	must(t, Dispatch(ctx2, note{Text: "only"}))
	must(t, Dispatch(ctx2, note{Text: "real"}))
	must(t, d2.DispatchNow(ctx2, note{Text: "now"}))
	d2.WithoutDispatchingAfterResponses()
	d2.DispatchAfterResponse(ctx2, note{Text: "after"})
	rec2.passes(func() { AssertDispatchedTimes[note](rec2, f2, 1) })
	if got := strings.Join(take(), ","); got != "now,after" {
		t.Errorf("ran = %s", got)
	}
	if size(t, m2, "memory", "") != 1 {
		t.Errorf("the job that is not faked should be pushed")
	}
	f2.Except(queue.Type[note]())
	must(t, Dispatch(ctx2, note{Text: "only"}))
	rec2.passes(func() { AssertDispatchedTimes[note](rec2, f2, 1) })
}

// Source: testCanSerializeAndRestoreCommands, testCanSerializeAndRestoreCommandsInBatch.
func TestBusFakeSerializeAndRestore(t *testing.T) {
	d, _, f, rec, ctx := fakeBus(t, SerializeAndRestore())
	must(t, Dispatch(ctx, note{Text: "kept"}))
	rec.passes(func() { AssertDispatched(rec, f, func(n note) bool { return n.Text == "kept" }) })
	if err := d.Dispatch(ctx, badJob{Fn: func() {}}); err == nil {
		t.Errorf("an unserializable job should fail")
	}
	if err := d.Dispatch(ctx, unregistered{}); err == nil {
		t.Errorf("an unregistered job should fail")
	}
	b, err := d.Batch(note{Text: "in batch"}).Dispatch(ctx)
	must(t, err)
	if b.TotalJobs != 1 {
		t.Errorf("batch = %+v", b)
	}
}

// Source: testItUsesCustomBusRepository, testFindBatch, testDispatchFakeBatch, testBatchesCanBeCancelled,
// testCancelledBatchesHaveImmutableCancelledAtTimestamp, testFinishedBatchesHaveImmutableFinishedAtTimestamp,
// testIncrementFailedJobsInFakeBatch, testDecrementPendingJobsInFakeBatch.
func TestBusFakeBatches(t *testing.T) {
	d, m, f, rec, ctx := fakeBus(t)
	b, err := d.Batch(note{Text: "1"}).AddChain(otherJob{N: 1}, otherJob{N: 2}).
		Name("import").OnQueue("bq").Then(note{Text: "then"}).Dispatch(ctx)
	must(t, err)
	if size(t, m, "memory", "bq") != 0 || len(take()) != 0 {
		t.Errorf("the batch's jobs were pushed")
	}
	if b.Name != "import" || b.TotalJobs != 3 || b.PendingJobs != 3 || b.Options.Queue != "bq" {
		t.Errorf("batch = %+v", b)
	}
	found, err := d.FindBatch(ctx, b.ID)
	must(t, err)
	if found == nil || found.ID != b.ID {
		t.Fatalf("FindBatch = %+v", found)
	}
	if d.BatchRepository() != BatchRepository(f.BatchRepository()) {
		t.Errorf("the fake's repository is used")
	}

	rec.passes(func() {
		f.AssertBatchCount(rec, 1)
		f.AssertBatched(rec, func(pb *PendingBatchFake) bool {
			return pb.Name() == "import" && len(pb.Jobs()) == 3 && pb.Options().Queue == "bq" &&
				pb.Callbacks("then") == 1 && pb.Batch.ID == b.ID && !pb.AfterResponse
		})
	})
	rec.fails("expected batch was not dispatched", func() { f.AssertBatched(rec, func(pb *PendingBatchFake) bool { return pb.Name() == "x" }) })
	rec.fails("expected 2 batches to be dispatched, but found 1", func() { f.AssertBatchCount(rec, 2) })

	// Cancel and finish are kept, and not overwritten.
	must(t, b.Cancel(ctx, nil))
	b, _ = b.Fresh(ctx)
	if !b.Cancelled() || !b.Finished() {
		t.Errorf("cancelled batch = %+v", b)
	}
	at := *b.CancelledAt
	must(t, b.Cancel(ctx, nil))
	b, _ = b.Fresh(ctx)
	if !b.CancelledAt.Equal(at) {
		t.Errorf("cancelled at changed")
	}

	// The job counts.
	fb, err := f.DispatchFakeBatch(ctx, "empty")
	must(t, err)
	if fb.Name != "empty" || fb.TotalJobs != 0 {
		t.Errorf("fake batch = %+v", fb)
	}
	nb, err := d.Batch(note{}, note{}).Dispatch(ctx)
	must(t, err)
	if _, err := nb.IncrementFailedJobs(ctx, "j1"); err != nil {
		t.Fatal(err)
	}
	if _, err := nb.DecrementPendingJobs(ctx, "j2"); err != nil {
		t.Fatal(err)
	}
	nb, _ = nb.Fresh(ctx)
	if nb.FailedJobs != 1 || nb.PendingJobs != 1 {
		t.Errorf("counts = %+v", nb)
	}

	// After response.
	ab, err := d.Batch(note{}).DispatchAfterResponse(ctx)
	must(t, err)
	if ab == nil || !f.Batches()[len(f.Batches())-1].AfterResponse {
		t.Errorf("after-response batch not recorded")
	}
}

// Source: testCanAssertJobsOnPendingBatchFake, testCanAssertJobsOnPendingBatchFakeWithClosures.
func TestPendingBatchFakeHasJobs(t *testing.T) {
	d, _, f, _, ctx := fakeBus(t)
	_, err := d.Batch(note{Text: "a"}).AddChain(otherJob{N: 1}, otherJob{N: 2}).
		Before(note{}).Progress(note{}).Catch(note{}).Finally(note{}).AllowFailures(note{}).Dispatch(ctx)
	must(t, err)
	pb := f.Batches()[0]
	checks := []struct {
		want bool
		jobs []any
	}{
		{true, []any{note{Text: "a"}, []queue.Handler{otherJob{N: 1}, otherJob{N: 2}}}},
		{true, []any{JobOf[note](), []queue.Handler{JobOf[otherJob](), JobWhere(func(j otherJob) bool { return j.N == 2 })}}},
		{false, []any{note{Text: "b"}, []queue.Handler{otherJob{N: 1}, otherJob{N: 2}}}},
		{false, []any{note{Text: "a"}}},
		{false, []any{[]queue.Handler{otherJob{N: 1}}, note{Text: "a"}}},
		{false, []any{note{Text: "a"}, note{Text: "a"}}},
		{false, []any{"note", []queue.Handler{}}},
		{false, []any{note{Text: "a"}, []queue.Handler{otherJob{N: 1}}}},
	}
	for i, c := range checks {
		if got := pb.HasJobs(c.jobs...); got != c.want {
			t.Errorf("check %d: HasJobs = %v", i, got)
		}
	}
	for kind, n := range map[string]int{"before": 1, "progress": 1, "then": 0, "catch": 1, "finally": 1, "failure": 1, "nope": 0} {
		if got := pb.Callbacks(kind); got != n {
			t.Errorf("Callbacks(%s) = %d", kind, got)
		}
	}
	if !pb.Options().AllowFailures {
		t.Errorf("AllowFailures")
	}
}

// The fake stops at the end of the test, and Fake needs a dispatcher.
func TestBusFakeRestoredAndErrors(t *testing.T) {
	d, m, _ := setup(t)
	ctx := WithDispatcher(context.Background(), d)
	t.Run("faked", func(t *testing.T) {
		Fake(t, d)
		must(t, Dispatch(ctx, note{}))
	})
	must(t, Dispatch(ctx, note{}))
	if size(t, m, "memory", "") != 1 {
		t.Errorf("after the test the job should be pushed")
	}

	prev := Default()
	SetDefault(nil)
	defer SetDefault(prev)
	rec := &fkTB{T: t}
	rec.fails("no dispatcher to fake", func() { Fake(rec, nil) })

	// A chain whose stored jobs do not decode fails the faked dispatch.
	f := Fake(t, d)
	bad := kit.WithPayloadEdit(ctx, func(p *queue.Payload) { p.Set("chained", []byte(`[{"commandName":"Nope","command":"{}"}]`)) })
	if err := d.Dispatch(bad, note{}); err == nil {
		t.Errorf("an undecodable chain should fail")
	}
	notJSON := kit.WithPayloadEdit(ctx, func(p *queue.Payload) { p.Set("chained", []byte(`"x"`)) })
	if err := d.Dispatch(notJSON, note{}); err == nil {
		t.Errorf("a malformed chain should fail")
	}
	f.reportErr(nil)
	must(t, JobOf[note]().Handle(ctx))
	f.reportErr(errors.New("x"))
	if len(f.Errors()) != 1 {
		t.Errorf("errors = %v", f.Errors())
	}
}

// unregisteredJob is not a registered queue type: only a faked chain,
// which keeps its jobs in memory, can hold it.
type unregisteredJob struct{ ID int }

func (unregisteredJob) Handle(context.Context) error { return nil }

// Source: testAssertChained (PendingChainFake), testAssertNothingChainedFails.
func TestBusFakePendingChainFake(t *testing.T) {
	_, _, f, rec, ctx := fakeBus(t)
	must(t, f.Chain(unregisteredJob{ID: 123}, unregisteredJob{ID: 456}).Dispatch(ctx))
	must(t, f.Chain(otherJob{N: 1}).OnConnection("c2").OnQueue("q2").DispatchIf(ctx, true))
	must(t, f.Chain(otherJob{N: 2}).DispatchUnless(ctx, true))
	rec.passes(func() {
		f.AssertChained(rec,
			JobWhere(func(j unregisteredJob) bool { return j.ID == 123 }),
			JobWhere(func(j unregisteredJob) bool { return j.ID == 456 }))
		f.AssertChained(rec, unregisteredJob{ID: 123}, unregisteredJob{ID: 456})
		AssertDispatchedWithoutChain(rec, f, func(j otherJob) bool { return j.N == 1 })
		AssertNotDispatched(rec, f, func(j otherJob) bool { return j.N == 2 })
	})
	rec.fails("dispatched unexpectedly", func() { f.AssertNothingDispatched(rec) })
	for _, r := range f.All() {
		if j, ok := r.Job.(otherJob); ok && j.N == 1 && (r.Connection != "c2" || r.Queue != "q2" || r.ChainQueue != "q2") {
			t.Errorf("chain route = %+v", r)
		}
	}

	// Under SerializeAndRestore the steps must be queueable.
	_, _, sf, _, sctx := fakeBus(t, SerializeAndRestore())
	if err := sf.Chain(otherJob{N: 1}, unregisteredJob{ID: 1}).Dispatch(sctx); err == nil {
		t.Errorf("an unregistered chained job should fail to serialize")
	}
	if err := sf.Chain(unregisteredJob{ID: 1}).Dispatch(sctx); err == nil {
		t.Errorf("an unregistered first job should fail to serialize")
	}
	must(t, sf.Chain(otherJob{N: 1}, otherJob{N: 2}).Dispatch(sctx))

	// A first job the fake does not fake dispatches the chain for real.
	_, m, ef, erec, ectx := fakeBus(t, FakeExcept(queue.Type[otherJob]()))
	must(t, ef.Chain(otherJob{N: 5}, otherJob{N: 6}).Dispatch(ectx))
	erec.passes(func() { ef.AssertNothingChained(erec) })
	if n := size(t, m, "memory", ""); n != 1 {
		t.Errorf("the real chain pushed %d jobs, want its first", n)
	}
}

// Source: testFindBatch with a BatchRepositoryFake given to the BusFake.
func TestBusFakeWithBatchRepository(t *testing.T) {
	repo := NewMemoryBatchRepository()
	d, _, f, _, ctx := fakeBus(t, WithBatchRepository(repo), WithBatchRepository(nil))
	if f.BatchRepository() != BatchRepository(repo) {
		t.Fatalf("the given repository is not used")
	}
	b, err := d.Batch(note{Text: "x"}).Dispatch(ctx)
	must(t, err)
	if err := repo.MarkAsFinished(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	found, err := d.FindBatch(ctx, b.ID)
	must(t, err)
	if found == nil || found.FinishedAt == nil {
		t.Errorf("FindBatch = %+v", found)
	}
}
