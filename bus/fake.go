package bus

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/samehelhawary/golara-framework/queue"
	"github.com/samehelhawary/golara-framework/support"
)

// TB is the part of testing.TB the fakes and assertions use.
type TB = support.TB

// Selector picks jobs for FakeOnly and FakeExcept: queue.Type[J]() or
// queue.Where(fn).
type Selector = queue.Selector

// DispatchRecord is a dispatch a BusFake recorded.
type DispatchRecord struct {
	Job queue.Handler
	// Chain holds the jobs chained after Job, decoded; nil without a
	// chain. A pending batch in the chain is a *ChainedBatch.
	Chain           []queue.Handler
	ChainConnection string
	ChainQueue      string
	// Connection, Queue and Delay are the dispatch options given.
	Connection string
	Queue      string
	Delay      *time.Duration
}

// BusFake records the jobs, chains and batches dispatched through a
// dispatcher instead of running or queueing them, the source framework's
// BusFake.
type BusFake struct { //nolint:revive // the source framework's name, beside events.EventFake
	d         *Dispatcher
	only      []Selector
	except    []Selector
	serialize bool
	repo      BatchRepository

	mu            sync.Mutex
	dispatched    []DispatchRecord
	sync          []DispatchRecord
	afterResponse []DispatchRecord
	batches       []*PendingBatchFake
	errs          []error
}

// FakeOption configures a BusFake.
type FakeOption func(f *BusFake)

// FakeOnly fakes just the selected jobs; the others are dispatched for
// real (the source framework's Bus::fake([...])).
func FakeOnly(sel ...Selector) FakeOption {
	return func(f *BusFake) { f.only = append(f.only, sel...) }
}

// FakeExcept fakes every job but the selected ones (Bus::fake()->except).
func FakeExcept(sel ...Selector) FakeOption {
	return func(f *BusFake) { f.except = append(f.except, sel...) }
}

// SerializeAndRestore records each job after a round trip through the
// payload codec, so a job that cannot be queued fails its dispatch.
func SerializeAndRestore() FakeOption { return func(f *BusFake) { f.serialize = true } }

// WithBatchRepository stores the fake's batches in r instead of a new
// in-memory repository (the source framework's BusFake constructor
// argument).
func WithBatchRepository(r BatchRepository) FakeOption {
	return func(f *BusFake) {
		if r != nil {
			f.repo = r
		}
	}
}

// Fake makes d (the default dispatcher when nil) record its dispatches
// until the test ends. Batches are stored in an in-memory repository of
// the fake, which FindBatch reads while the fake is installed.
func Fake(t TB, d *Dispatcher, opts ...FakeOption) *BusFake {
	t.Helper()
	if d == nil {
		d = Default()
	}
	f := &BusFake{d: d, repo: NewMemoryBatchRepository()}
	for _, o := range opts {
		o(f)
	}
	if d == nil {
		t.Errorf("bus: no dispatcher to fake (pass one or call bus.SetDefault)")
		return f
	}
	prev := d.fake.Swap(f)
	t.Cleanup(func() { d.fake.Store(prev) })
	return f
}

// Dispatcher returns the faked dispatcher.
func (f *BusFake) Dispatcher() *Dispatcher { return f.d }

// BatchRepository returns the fake's batch repository (the source
// framework's BatchRepositoryFake): an in-memory one unless
// WithBatchRepository gave another.
func (f *BusFake) BatchRepository() BatchRepository { return f.repo }

// PendingChainFake is a chain built on a BusFake (the source framework's
// PendingChainFake): its Dispatch records the first job with the rest
// chained after it, without encoding them, so chained jobs need not be
// registered queue types.
type PendingChainFake struct {
	*PendingChain
	f *BusFake
}

// Chain starts a chain recorded by f when dispatched (Bus::chain on the
// fake).
func (f *BusFake) Chain(jobs ...queue.Handler) *PendingChainFake {
	return &PendingChainFake{PendingChain: f.d.Chain(jobs...), f: f}
}

// Dispatch records the chain, or dispatches it for real when f does not
// fake its first job.
func (c *PendingChainFake) Dispatch(ctx context.Context) error { return c.PendingChain.Dispatch(ctx) }

// DispatchIf records the chain when cond is true.
func (c *PendingChainFake) DispatchIf(ctx context.Context, cond bool) error {
	return c.PendingChain.DispatchIf(ctx, cond)
}

// DispatchUnless records the chain when cond is false.
func (c *PendingChainFake) DispatchUnless(ctx context.Context, cond bool) error {
	return c.PendingChain.DispatchUnless(ctx, cond)
}

// recordChain stores a faked chain dispatch with its jobs in memory: the
// first job, the steps after it (pending batches as *ChainedBatch) and
// the chain's route. Under SerializeAndRestore every job goes through the
// payload codec, as a queued chain would.
func (f *BusFake) recordChain(c *PendingChain, first queue.Handler, o options) error {
	restore := func(h queue.Handler) (queue.Handler, error) {
		if !f.serialize {
			return h, nil
		}
		name, cmd, err := kit.EncodeCommand(f.d.queues, h)
		if err != nil {
			return nil, err
		}
		return kit.DecodeCommand(f.d.queues, name, cmd)
	}
	job, err := restore(first)
	if err != nil {
		return err
	}
	rec := DispatchRecord{Job: job, Connection: o.connection, Queue: o.queue, Delay: o.delay,
		ChainConnection: c.connection, ChainQueue: c.queue}
	for _, j := range c.jobs[1:] {
		step := prepareNested(j)
		inheritRoute(step, c.connection, c.queue)
		if step, err = restore(step); err != nil {
			return err
		}
		rec.Chain = append(rec.Chain, step)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.dispatched = append(f.dispatched, rec)
	return nil
}

// Except adds jobs that are dispatched for real.
func (f *BusFake) Except(sel ...Selector) *BusFake {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.except = append(f.except, sel...)
	return f
}

func matches(sel []Selector, job queue.Handler) bool {
	for _, s := range sel {
		if s(job) {
			return true
		}
	}
	return false
}

// ShouldFake reports whether the fake intercepts job.
func (f *BusFake) ShouldFake(job queue.Handler) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if matches(f.except, job) {
		return false
	}
	return len(f.only) == 0 || matches(f.only, job)
}

type dispatchKind int

const (
	kindDispatched dispatchKind = iota
	kindSync
	kindAfterResponse
)

// record stores a faked dispatch; the chain comes from the payload edit
// a PendingChain put in ctx.
func (f *BusFake) record(ctx context.Context, job queue.Handler, o options, kind dispatchKind) error {
	if f.serialize {
		name, cmd, err := kit.EncodeCommand(f.d.queues, job)
		if err != nil {
			return err
		}
		if job, err = kit.DecodeCommand(f.d.queues, name, cmd); err != nil {
			return err
		}
	}
	rec := DispatchRecord{Job: job, Connection: o.connection, Queue: o.queue, Delay: o.delay}
	p := &queue.Payload{}
	kit.ApplyPayloadEdit(ctx, p)
	st, err := readChain(p)
	if err != nil {
		return err
	}
	for _, r := range st.Chained {
		h, err := f.d.decode(r)
		if err != nil {
			return err
		}
		rec.Chain = append(rec.Chain, h)
	}
	rec.ChainConnection, rec.ChainQueue = st.Connection, st.Queue
	f.mu.Lock()
	defer f.mu.Unlock()
	switch kind {
	case kindSync:
		f.sync = append(f.sync, rec)
	case kindAfterResponse:
		f.afterResponse = append(f.afterResponse, rec)
	default:
		f.dispatched = append(f.dispatched, rec)
	}
	return nil
}

func (f *BusFake) reportErr(err error) {
	if err == nil {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.errs = append(f.errs, err)
}

// Errors returns the errors of faked dispatches that return none
// (DispatchAfterResponse).
func (f *BusFake) Errors() []error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.errs)
}

// PendingBatchFake is a batch a BusFake recorded, the source framework's
// PendingBatchFake.
type PendingBatchFake struct {
	// Pending is the batch as it was built.
	Pending *PendingBatch
	// Batch is the batch stored in the fake's repository.
	Batch *Batch
	// AfterResponse is true for DispatchAfterResponse.
	AfterResponse bool
}

// Name is the batch's name.
func (b *PendingBatchFake) Name() string { return b.Pending.name }

// Jobs returns the batch's jobs, the jobs of its chains included, in
// order.
func (b *PendingBatchFake) Jobs() []queue.Handler {
	var out []queue.Handler
	for _, it := range b.Pending.items {
		if it.chain != nil {
			out = append(out, it.chain...)
		} else {
			out = append(out, it.job)
		}
	}
	return out
}

// Options returns the batch's connection, queue and failure setting.
func (b *PendingBatchFake) Options() BatchOptions { return b.Pending.opts }

// Callbacks counts the batch's callbacks by kind: "before", "progress",
// "then", "catch", "finally" and "failure".
func (b *PendingBatchFake) Callbacks(kind string) int {
	pb := b.Pending
	switch kind {
	case "before":
		return len(pb.before)
	case "progress":
		return len(pb.progress)
	case "then":
		return len(pb.then)
	case "catch":
		return len(pb.catch)
	case "finally":
		return len(pb.finally)
	case "failure":
		return len(pb.failure)
	}
	return 0
}

// HasJobs reports whether the batch holds exactly the expected items in
// order: a job (compared by type and JSON, or a JobOf / JobWhere
// matcher), or a []queue.Handler for a chain.
func (b *PendingBatchFake) HasJobs(expected ...any) bool {
	items := b.Pending.items
	if len(items) != len(expected) {
		return false
	}
	for i, e := range expected {
		it := items[i]
		switch x := e.(type) {
		case []queue.Handler:
			if it.chain == nil || !chainMatches(it.chain, x, nil) {
				return false
			}
		case queue.Handler:
			if it.chain != nil || !jobMatches(it.job, x, nil) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// recordBatch stores a faked batch and returns it, without pushing its
// jobs or running its callbacks.
func (f *BusFake) recordBatch(ctx context.Context, pb *PendingBatch, afterResponse bool) (*Batch, error) {
	opts, err := pb.options(f.d)
	if err != nil {
		return nil, err
	}
	b, err := f.repo.Store(ctx, pb.name, opts)
	if err != nil {
		return nil, err
	}
	if err := f.repo.IncrementTotalJobs(ctx, b.ID, pb.Len()); err != nil {
		return nil, err
	}
	b, err = f.d.attach(f.repo.Find(ctx, b.ID))
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	f.batches = append(f.batches, &PendingBatchFake{Pending: pb, Batch: b, AfterResponse: afterResponse})
	f.mu.Unlock()
	return b, nil
}

// DispatchFakeBatch stores an empty batch named name, for tests of code
// that reads batches (the source framework's dispatchFakeBatch).
func (f *BusFake) DispatchFakeBatch(ctx context.Context, name string) (*Batch, error) {
	return f.d.Batch().Name(name).Dispatch(ctx)
}

// Batches returns the recorded batches.
func (f *BusFake) Batches() []*PendingBatchFake {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.batches)
}

func (f *BusFake) list(kind dispatchKind) []DispatchRecord {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch kind {
	case kindSync:
		return slices.Clone(f.sync)
	case kindAfterResponse:
		return slices.Clone(f.afterResponse)
	}
	return slices.Clone(f.dispatched)
}

// All returns the recorded dispatches (not the sync or after-response
// ones), in order.
func (f *BusFake) All() []DispatchRecord { return f.list(kindDispatched) }

func records[J any](list []DispatchRecord, pred []func(J) bool) []DispatchRecord {
	var out []DispatchRecord
next:
	for _, r := range list {
		j, ok := r.Job.(J)
		if !ok {
			continue
		}
		for _, p := range pred {
			if !p(j) {
				continue next
			}
		}
		out = append(out, r)
	}
	return out
}

func jobs[J any](recs []DispatchRecord) []J {
	out := make([]J, len(recs))
	for i, r := range recs {
		out[i] = r.Job.(J)
	}
	return out
}

// Dispatched returns the dispatched jobs of type J for which every pred
// holds (Dispatch, Bulk, DispatchNow and the first jobs of chains).
func Dispatched[J any](f *BusFake, pred ...func(J) bool) []J {
	return jobs[J](records(f.list(kindDispatched), pred))
}

// DispatchedSync returns the jobs of type J dispatched with DispatchSync.
func DispatchedSync[J any](f *BusFake, pred ...func(J) bool) []J {
	return jobs[J](records(f.list(kindSync), pred))
}

// DispatchedAfterResponse returns the jobs of type J dispatched with
// DispatchAfterResponse.
func DispatchedAfterResponse[J any](f *BusFake, pred ...func(J) bool) []J {
	return jobs[J](records(f.list(kindAfterResponse), pred))
}

func jobName[J any]() string { return fmt.Sprintf("%T", (*J)(nil))[1:] }

func assertSome[J any](t TB, list []DispatchRecord, pred []func(J) bool, what string) {
	t.Helper()
	if len(records(list, pred)) == 0 {
		t.Errorf("bus: the expected [%s] job was not %s", jobName[J](), what)
	}
}

func assertTimes[J any](t TB, list []DispatchRecord, n int, pred []func(J) bool, what string) {
	t.Helper()
	if got := len(records(list, pred)); got != n {
		t.Errorf("bus: the expected [%s] job was %s %d times instead of %d times", jobName[J](), what, got, n)
	}
}

func assertNone[J any](t TB, list []DispatchRecord, pred []func(J) bool, what string) {
	t.Helper()
	if len(records(list, pred)) > 0 {
		t.Errorf("bus: the unexpected [%s] job was %s", jobName[J](), what)
	}
}

// AssertDispatched checks that a job of type J (matching every pred) was
// dispatched.
func AssertDispatched[J any](t TB, f *BusFake, pred ...func(J) bool) {
	t.Helper()
	assertSome(t, f.list(kindDispatched), pred, "dispatched")
}

// AssertDispatchedTimes checks that jobs of type J were dispatched n
// times.
func AssertDispatchedTimes[J any](t TB, f *BusFake, n int, pred ...func(J) bool) {
	t.Helper()
	assertTimes(t, f.list(kindDispatched), n, pred, "pushed")
}

// AssertDispatchedOnce checks that a job of type J was dispatched once.
func AssertDispatchedOnce[J any](t TB, f *BusFake, pred ...func(J) bool) {
	t.Helper()
	AssertDispatchedTimes(t, f, 1, pred...)
}

// AssertNotDispatched checks that no job of type J (matching every pred)
// was dispatched, synchronously or not.
func AssertNotDispatched[J any](t TB, f *BusFake, pred ...func(J) bool) {
	t.Helper()
	assertNone(t, append(f.list(kindDispatched), f.list(kindSync)...), pred, "dispatched")
}

// AssertDispatchedSync checks that a job of type J was dispatched with
// DispatchSync.
func AssertDispatchedSync[J any](t TB, f *BusFake, pred ...func(J) bool) {
	t.Helper()
	assertSome(t, f.list(kindSync), pred, "dispatched synchronously")
}

// AssertDispatchedSyncTimes checks that jobs of type J were dispatched
// with DispatchSync n times.
func AssertDispatchedSyncTimes[J any](t TB, f *BusFake, n int, pred ...func(J) bool) {
	t.Helper()
	assertTimes(t, f.list(kindSync), n, pred, "synchronously pushed")
}

// AssertNotDispatchedSync checks that no job of type J was dispatched
// with DispatchSync.
func AssertNotDispatchedSync[J any](t TB, f *BusFake, pred ...func(J) bool) {
	t.Helper()
	assertNone(t, f.list(kindSync), pred, "dispatched synchronously")
}

// AssertDispatchedAfterResponse checks that a job of type J was
// dispatched with DispatchAfterResponse.
func AssertDispatchedAfterResponse[J any](t TB, f *BusFake, pred ...func(J) bool) {
	t.Helper()
	assertSome(t, f.list(kindAfterResponse), pred, "dispatched after sending the response")
}

// AssertDispatchedAfterResponseTimes checks that jobs of type J were
// dispatched after the response n times.
func AssertDispatchedAfterResponseTimes[J any](t TB, f *BusFake, n int, pred ...func(J) bool) {
	t.Helper()
	assertTimes(t, f.list(kindAfterResponse), n, pred, "pushed after the response")
}

// AssertNotDispatchedAfterResponse checks that no job of type J was
// dispatched after the response.
func AssertNotDispatchedAfterResponse[J any](t TB, f *BusFake, pred ...func(J) bool) {
	t.Helper()
	assertNone(t, f.list(kindAfterResponse), pred, "dispatched after sending the response")
}

func names(list []DispatchRecord) []string {
	out := make([]string, len(list))
	for i, r := range list {
		out[i] = fmt.Sprintf("%T", r.Job)
	}
	return out
}

// AssertNothingDispatched checks that no job was dispatched, in any way.
func (f *BusFake) AssertNothingDispatched(t TB) {
	t.Helper()
	all := append(append(f.list(kindDispatched), f.list(kindSync)...), f.list(kindAfterResponse)...)
	if len(all) > 0 {
		t.Errorf("bus: the following jobs were dispatched unexpectedly: %v", names(all))
	}
}

// AssertNothingDispatchedSync checks that no job was dispatched with
// DispatchSync.
func (f *BusFake) AssertNothingDispatchedSync(t TB) {
	t.Helper()
	if l := f.list(kindSync); len(l) > 0 {
		t.Errorf("bus: the following jobs were dispatched synchronously unexpectedly: %v", names(l))
	}
}

// AssertNothingDispatchedAfterResponse checks that no job was dispatched
// after the response.
func (f *BusFake) AssertNothingDispatchedAfterResponse(t TB) {
	t.Helper()
	if l := f.list(kindAfterResponse); len(l) > 0 {
		t.Errorf("bus: the following jobs were dispatched after response unexpectedly: %v", names(l))
	}
}

// AssertNothingChained checks that nothing was dispatched (the source
// framework's assertNothingChained).
func (f *BusFake) AssertNothingChained(t TB) {
	t.Helper()
	f.AssertNothingDispatched(t)
}

// AssertBatched checks that a recorded batch satisfies fn.
func (f *BusFake) AssertBatched(t TB, fn func(b *PendingBatchFake) bool) {
	t.Helper()
	for _, b := range f.Batches() {
		if fn(b) {
			return
		}
	}
	t.Errorf("bus: the expected batch was not dispatched")
}

// AssertBatchCount checks that n batches were dispatched.
func (f *BusFake) AssertBatchCount(t TB, n int) {
	t.Helper()
	if got := len(f.Batches()); got != n {
		t.Errorf("bus: expected %d batches to be dispatched, but found %d", n, got)
	}
}

// AssertNothingBatched checks that no batch was dispatched.
func (f *BusFake) AssertNothingBatched(t TB) {
	t.Helper()
	if b := f.Batches(); len(b) > 0 {
		t.Errorf("bus: %d batches were dispatched unexpectedly", len(b))
	}
}

// AssertNothingPlaced checks that no job and no batch was dispatched.
func (f *BusFake) AssertNothingPlaced(t TB) {
	t.Helper()
	f.AssertNothingDispatched(t)
	f.AssertNothingBatched(t)
}

// matcher is a chain element that matches jobs by a test instead of by
// value: JobOf, JobWhere and ChainedBatchWhere.
type matcher struct {
	name  string
	match func(h queue.Handler, d *Dispatcher) (bool, error)
}

// Handle makes a matcher usable where a job is expected; it does nothing.
func (matcher) Handle(context.Context) error { return nil }

// JobOf matches any job of type J in AssertChained, HasJobs and the
// queue chain assertions' type form (the source framework's class name).
func JobOf[J any]() queue.Handler {
	return matcher{name: jobName[J](), match: func(h queue.Handler, _ *Dispatcher) (bool, error) {
		_, ok := h.(J)
		return ok, nil
	}}
}

// JobWhere matches a job of type J for which fn holds (the source
// framework's closure in a chain); a job of another type is an error.
func JobWhere[J any](fn func(J) bool) queue.Handler {
	return matcher{name: jobName[J](), match: func(h queue.Handler, _ *Dispatcher) (bool, error) {
		j, ok := h.(J)
		if !ok {
			return false, fmt.Errorf("bus: the chained job was expected to be of type %s, %T chained", jobName[J](), h)
		}
		return fn(j), nil
	}}
}

// ChainedBatchWhere matches a pending batch in a chain for which fn holds
// (the source framework's Bus::chainedBatch).
func ChainedBatchWhere(fn func(b *PendingBatchFake) bool) queue.Handler {
	return matcher{name: "bus.ChainedBatch", match: func(h queue.Handler, d *Dispatcher) (bool, error) {
		cb, ok := h.(*ChainedBatch)
		if !ok {
			return false, nil
		}
		pb, err := cb.toPendingBatch(d)
		if err != nil {
			return false, err
		}
		return fn(&PendingBatchFake{Pending: pb}), nil
	}}
}

// jobMatches compares a recorded job with an expected one: a matcher, or
// a job compared by type and JSON.
func jobMatches(got, want queue.Handler, d *Dispatcher) bool {
	ok, _ := jobMatchesErr(got, want, d)
	return ok
}

func jobMatchesErr(got, want queue.Handler, d *Dispatcher) (bool, error) {
	if m, ok := want.(matcher); ok {
		return m.match(got, d)
	}
	return kit.SameJob(got, want), nil
}

func chainMatches(got, want []queue.Handler, d *Dispatcher) bool {
	ok, _ := chainMatchesErr(got, want, d)
	return ok
}

func chainMatchesErr(got, want []queue.Handler, d *Dispatcher) (bool, error) {
	if len(got) != len(want) {
		return false, nil
	}
	for i := range want {
		ok, err := jobMatchesErr(got[i], want[i], d)
		if err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}

func label(h queue.Handler) string {
	if m, ok := h.(matcher); ok {
		return m.name
	}
	return fmt.Sprintf("%T", h)
}

// AssertChained checks that chain[0] was dispatched with chain[1:]
// chained after it. Elements are jobs (compared by type and JSON), JobOf
// and JobWhere matchers, or ChainedBatchWhere for a batch in the chain.
func (f *BusFake) AssertChained(t TB, chain ...queue.Handler) {
	t.Helper()
	if len(chain) == 0 {
		t.Errorf("bus: the expected chain can not be empty")
		return
	}
	first, rest := chain[0], chain[1:]
	var found bool
	for _, r := range f.list(kindDispatched) {
		ok, err := jobMatchesErr(r.Job, first, f.d)
		if err != nil || !ok {
			continue
		}
		found = true
		ok, err = chainMatchesErr(r.Chain, rest, f.d)
		if err != nil {
			t.Errorf("%v", err)
			return
		}
		if ok {
			return
		}
	}
	if !found {
		t.Errorf("bus: the expected [%s] job was not dispatched", label(first))
		return
	}
	t.Errorf("bus: the expected chain was not dispatched")
}

// AssertDispatchedWithoutChain checks that a job of type J (matching
// every pred) was dispatched without a chain.
func AssertDispatchedWithoutChain[J any](t TB, f *BusFake, pred ...func(J) bool) {
	t.Helper()
	recs := records(f.list(kindDispatched), pred)
	if len(recs) == 0 {
		t.Errorf("bus: the expected [%s] job was not dispatched", jobName[J]())
		return
	}
	for _, r := range recs {
		if len(r.Chain) == 0 {
			return
		}
	}
	t.Errorf("bus: the expected chain was not dispatched")
}
