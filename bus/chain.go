package bus

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/samehelhawary/golara-framework/concurrency"
	"github.com/samehelhawary/golara-framework/internal/queuekit"
	"github.com/samehelhawary/golara-framework/queue"
)

// The rest of a chain travels in the payload of the job that runs before
// it, in top-level fields named like the source framework's (which keeps
// them inside the serialized command): "chained" (the next jobs, as
// {commandName, command}), "chainConnection", "chainQueue" and
// "chainCatchCallbacks".
const (
	fieldChained         = "chained"
	fieldChainConnection = "chainConnection"
	fieldChainQueue      = "chainQueue"
	fieldChainCatch      = "chainCatchCallbacks"
)

// chainState is the chain part of a payload.
type chainState struct {
	Chained    []jobRef
	Connection string
	Queue      string
	Catch      []jobRef
}

func (s chainState) empty() bool {
	return len(s.Chained) == 0 && s.Connection == "" && s.Queue == "" && len(s.Catch) == 0
}

// apply writes s into p.
func (s chainState) apply(p *queue.Payload) {
	if s.empty() {
		return
	}
	set := func(key string, v any) {
		if b, err := json.Marshal(v); err == nil {
			p.Set(key, b)
		}
	}
	if len(s.Chained) > 0 {
		set(fieldChained, s.Chained)
	}
	if s.Connection != "" {
		set(fieldChainConnection, s.Connection)
	}
	if s.Queue != "" {
		set(fieldChainQueue, s.Queue)
	}
	if len(s.Catch) > 0 {
		set(fieldChainCatch, s.Catch)
	}
}

// readChain reads the chain part of p.
func readChain(p *queue.Payload) (chainState, error) {
	var s chainState
	for _, f := range []struct {
		key string
		dst any
	}{
		{fieldChained, &s.Chained}, {fieldChainConnection, &s.Connection},
		{fieldChainQueue, &s.Queue}, {fieldChainCatch, &s.Catch},
	} {
		if raw, ok := p.Get(f.key); ok {
			if err := json.Unmarshal(raw, f.dst); err != nil {
				return s, fmt.Errorf("bus: payload field %q: %w", f.key, err)
			}
		}
	}
	return s, nil
}

// PendingChain is a chain of jobs being built, the source framework's
// PendingChain: each job is pushed when the one before it succeeded.
type PendingChain struct {
	d          *Dispatcher
	jobs       []queue.Handler
	connection string
	queue      string
	delay      *time.Duration
	catch      []queue.Handler
}

// Chain starts a chain of jobs, dispatched with the dispatcher in ctx (or
// the default one) by Dispatch. A *PendingBatch can be a step: the chain
// goes on when the batch is done.
func Chain(jobs ...queue.Handler) *PendingChain { return (*Dispatcher)(nil).Chain(jobs...) }

// Chain starts a chain of jobs dispatched with d.
func (d *Dispatcher) Chain(jobs ...queue.Handler) *PendingChain {
	return &PendingChain{d: d, jobs: nonNil(jobs)}
}

func nonNil(jobs []queue.Handler) []queue.Handler {
	out := make([]queue.Handler, 0, len(jobs))
	for _, j := range jobs {
		if j != nil {
			out = append(out, j)
		}
	}
	return out
}

// OnConnection pushes the chain's jobs on connection, unless a job has
// its own.
func (c *PendingChain) OnConnection(name string) *PendingChain { c.connection = name; return c }

// OnQueue pushes the chain's jobs on queue, unless a job has its own.
func (c *PendingChain) OnQueue(name string) *PendingChain { c.queue = name; return c }

// Delay delays the first job, unless it has its own delay.
func (c *PendingChain) Delay(d time.Duration) *PendingChain { c.delay = &d; return c }

// Prepend puts jobs before the chain's jobs.
func (c *PendingChain) Prepend(jobs ...queue.Handler) *PendingChain {
	c.jobs = append(nonNil(jobs), c.jobs...)
	return c
}

// Append puts jobs after the chain's jobs.
func (c *PendingChain) Append(jobs ...queue.Handler) *PendingChain {
	c.jobs = append(c.jobs, nonNil(jobs)...)
	return c
}

// Catch adds a callback run when a job of the chain fails for good; it
// finds the error with CallbackError. Callbacks are jobs run in place.
func (c *PendingChain) Catch(cb queue.Handler) *PendingChain {
	c.catch = append(c.catch, cb)
	return c
}

// Jobs returns the chain's jobs.
func (c *PendingChain) Jobs() []queue.Handler { return append([]queue.Handler(nil), c.jobs...) }

// Dispatch pushes the first job, carrying the rest of the chain.
func (c *PendingChain) Dispatch(ctx context.Context) error {
	d := c.d
	if d == nil {
		if d = dispatcherFor(ctx); d == nil {
			return ErrNoDispatcher
		}
	}
	if len(c.jobs) == 0 {
		return nil
	}
	first := prepareNested(c.jobs[0])
	jo := jobOptions(first)
	var o options
	if jo.Connection == "" {
		o.connection = c.connection
	}
	if jo.Queue == "" {
		o.queue = c.queue
	}
	if c.delay != nil && jo.Delay == 0 {
		o.delay = c.delay
	}
	if f := d.fake.Load(); f != nil && f.ShouldFake(first) {
		inheritRoute(first, firstNonEmpty(jo.Connection, c.connection), firstNonEmpty(jo.Queue, c.queue))
		return f.recordChain(c, first, o)
	}
	rest, err := d.refs(c.jobs[1:])
	if err != nil {
		return err
	}
	catch, err := d.refs(c.catch)
	if err != nil {
		return err
	}
	inheritRoute(first, firstNonEmpty(jo.Connection, c.connection), firstNonEmpty(jo.Queue, c.queue))
	st := chainState{Chained: rest, Connection: c.connection, Queue: c.queue, Catch: catch}
	if !st.empty() {
		ctx = kit.WithPayloadEdit(ctx, st.apply)
	}
	return d.dispatch(ctx, first, o)
}

// DispatchIf dispatches the chain when cond is true.
func (c *PendingChain) DispatchIf(ctx context.Context, cond bool) error {
	if !cond {
		return nil
	}
	return c.Dispatch(ctx)
}

// DispatchUnless dispatches the chain when cond is false.
func (c *PendingChain) DispatchUnless(ctx context.Context, cond bool) error {
	return c.DispatchIf(ctx, !cond)
}

// prepareNested turns a pending batch into the job that dispatches it,
// the source framework's ChainedBatch::prepareNestedBatches.
func prepareNested(job queue.Handler) queue.Handler {
	if pb, ok := job.(*PendingBatch); ok {
		return pb.chained()
	}
	return job
}

// refs encodes jobs (pending batches as ChainedBatch).
func (d *Dispatcher) refs(jobs []queue.Handler) ([]jobRef, error) {
	if len(jobs) == 0 {
		return nil, nil
	}
	out := make([]jobRef, len(jobs))
	for i, j := range jobs {
		name, cmd, err := kit.EncodeCommand(d.queues, prepareNested(j))
		if err != nil {
			return nil, err
		}
		out[i] = jobRef{CommandName: name, Command: cmd}
	}
	return out, nil
}

// inheritRoute gives a batch step the chain's connection and queue, as
// the source framework's onConnection and onQueue on the next job do.
func inheritRoute(job queue.Handler, connection, q string) {
	if cb, ok := job.(*ChainedBatch); ok {
		cb.BatchOptions.Connection, cb.BatchOptions.Queue = connection, q
	}
}

// decode builds the job of a reference.
func (d *Dispatcher) decode(r jobRef) (queue.Handler, error) {
	return kit.DecodeCommand(d.queues, r.CommandName, r.Command)
}

// dispatchNext pushes the next job of the chain in p, the source
// framework's Queueable::dispatchNextJobInChain: it gets the rest of the
// chain, and the chain's connection and queue unless it has its own.
func (d *Dispatcher) dispatchNext(ctx context.Context, st chainState) error {
	if len(st.Chained) == 0 {
		return nil
	}
	nextRef := st.Chained[0]
	next, err := d.decode(nextRef)
	if err != nil {
		return err
	}
	jo := jobOptions(next)
	o := options{connection: firstNonEmpty(jo.Connection, st.Connection), queue: firstNonEmpty(jo.Queue, st.Queue)}
	inheritRoute(next, o.connection, o.queue)
	rest := chainState{Chained: st.Chained[1:], Connection: st.Connection, Queue: st.Queue, Catch: st.Catch}
	batchID := nextRef.BatchID
	ctx = kit.WithPayloadEdit(ctx, func(p *queue.Payload) {
		if batchID != "" {
			p.Data.BatchID = &batchID
		}
		rest.apply(p)
	})
	return d.dispatch(ctx, next, o)
}

// jobSucceeded continues the chain and counts the job in its batch.
func (d *Dispatcher) jobSucceeded(ctx context.Context, j *queue.Job) {
	p, err := j.Payload()
	if err != nil {
		return
	}
	// A ChainedBatch hands the rest of its chain to its batch.
	if _, ok := j.Instance().(*ChainedBatch); !ok {
		st, err := readChain(p)
		if err == nil {
			err = d.dispatchNext(ctx, st)
		}
		d.reportQueue(ctx, err)
	}
	d.recordBatch(ctx, j, p, nil, false)
}

// jobMissingModel counts a job deleted for a missing model as a success
// of its batch.
func (d *Dispatcher) jobMissingModel(ctx context.Context, j *queue.Job) {
	if p, err := j.Payload(); err == nil {
		d.recordBatch(ctx, j, p, nil, false)
	}
}

// jobFailed counts the failure in the job's batch and runs the chain's
// catch callbacks.
func (d *Dispatcher) jobFailed(ctx context.Context, j *queue.Job, cause error) {
	p, err := j.Payload()
	if err != nil {
		return
	}
	d.recordBatch(ctx, j, p, cause, true)
	st, err := readChain(p)
	if err != nil {
		d.reportQueue(ctx, err)
		return
	}
	for _, r := range st.Catch {
		d.runCallback(ctx, r, nil, cause)
	}
}

func (d *Dispatcher) recordBatch(ctx context.Context, j *queue.Job, p *queue.Payload, cause error, failed bool) {
	if p.Data.BatchID == nil || *p.Data.BatchID == "" || p.UUID == "" {
		return
	}
	b, err := d.FindBatch(ctx, *p.Data.BatchID)
	if err != nil || b == nil {
		d.reportQueue(ctx, err)
		return
	}
	if failed {
		err = b.RecordFailedJob(ctx, j.UUID(), cause)
	} else {
		err = b.RecordSuccessfulJob(ctx, j.UUID())
	}
	d.reportQueue(ctx, err)
}

func (d *Dispatcher) reportQueue(ctx context.Context, err error) {
	if err != nil {
		d.queues.Report(ctx, err)
	}
}

// chainSupport is the dispatcher's state for chains and batches.
type chainSupport struct {
	repo atomic.Pointer[BatchRepository]
	once sync.Once
}

// installHooks makes d continue chains and count batch jobs run by its
// queue manager's workers.
func (d *Dispatcher) installHooks() {
	kit.SetHooks(d.queues, queuekit.Hooks[*queue.Job]{
		Owner:        d,
		Succeeded:    d.jobSucceeded,
		MissingModel: d.jobMissingModel,
		Failed:       d.jobFailed,
	})
}

// SetBatchRepository stores batches in r (an in-memory repository by
// default).
func (d *Dispatcher) SetBatchRepository(r BatchRepository) { d.chains.repo.Store(&r) }

// batchRepository returns the repository, an in-memory one by default.
func (d *Dispatcher) batchRepository() BatchRepository {
	if f := d.fake.Load(); f != nil {
		return f.repo
	}
	d.chains.once.Do(func() {
		if d.chains.repo.Load() == nil {
			var r BatchRepository = NewMemoryBatchRepository()
			d.chains.repo.CompareAndSwap(nil, &r)
		}
	})
	return *d.chains.repo.Load()
}

// BatchRepository returns the repository batches are stored in.
func (d *Dispatcher) BatchRepository() BatchRepository { return d.batchRepository() }

// FindBatch returns the batch id, or nil.
func (d *Dispatcher) FindBatch(ctx context.Context, id string) (*Batch, error) {
	return d.attach(d.batchRepository().Find(ctx, id))
}

// Batches returns up to limit batches, newest first, those before the
// batch id before only when it is not empty.
func (d *Dispatcher) Batches(ctx context.Context, limit int, before string) ([]*Batch, error) {
	bs, err := d.batchRepository().Get(ctx, limit, before)
	if err != nil {
		return nil, err
	}
	for _, b := range bs {
		_, _ = d.attach(b, nil)
	}
	return bs, nil
}

// attach links a batch read from the repository to d.
func (d *Dispatcher) attach(b *Batch, err error) (*Batch, error) {
	if err != nil || b == nil {
		return nil, err
	}
	b.d = d
	b.repo = d.batchRepository()
	return b, nil
}

// afterResponse runs fn after the response, like DispatchAfterResponse.
func (d *Dispatcher) afterResponse(ctx context.Context, fn func(ctx context.Context)) {
	if d.noAfterResult.Load() {
		fn(ctx)
		return
	}
	concurrency.Defer(ctx, func(ctx context.Context) error {
		fn(ctx)
		return nil
	})
}

// dispatcherFor returns the dispatcher whose hooks run the job in ctx,
// else the dispatcher in ctx, else the default one.
func dispatcherFor(ctx context.Context) *Dispatcher {
	if j := queue.Current(ctx); j != nil {
		if d, ok := kit.HooksOwner(j.Manager()).(*Dispatcher); ok && d != nil {
			return d
		}
	}
	return From(ctx)
}

// ChainedBatch is the job that dispatches a batch which is a step of a
// chain, the source framework's ChainedBatch: the rest of the chain runs
// after the batch (unless it was cancelled), and the chain's catch
// callbacks run when the batch fails without allowing failures.
type ChainedBatch struct {
	Jobs         []chainedBatchItem `json:"jobs"`
	Name         string             `json:"name"`
	BatchOptions BatchOptions       `json:"options"`

	// pending is the batch it was built from, before encoding.
	pending *PendingBatch
}

type chainedBatchItem struct {
	Job   queue.Handler   `json:"-"`
	Chain []queue.Handler `json:"-"`
	Ref   *jobRef         `json:"job,omitempty"`
	Refs  []jobRef        `json:"chain,omitempty"`
}

// chained wraps the pending batch in a ChainedBatch.
func (pb *PendingBatch) chained() *ChainedBatch {
	cb := &ChainedBatch{Name: pb.name, BatchOptions: pb.opts, pending: pb}
	for _, it := range pb.items {
		cb.Jobs = append(cb.Jobs, chainedBatchItem{Job: it.job, Chain: it.chain})
	}
	return cb
}

// Options are the batch's connection and queue.
func (c *ChainedBatch) Options() queue.Options {
	return queue.Options{Connection: c.BatchOptions.Connection, Queue: c.BatchOptions.Queue}
}

// MarshalJSON encodes the batch's jobs and callbacks. It needs the
// dispatcher of the batch (else the default one) to encode them.
func (c *ChainedBatch) MarshalJSON() ([]byte, error) {
	type wire struct {
		Jobs    []chainedBatchItem `json:"jobs"`
		Name    string             `json:"name"`
		Options BatchOptions       `json:"options"`
	}
	w := wire{Jobs: c.Jobs, Name: c.Name, Options: c.BatchOptions}
	if c.pending != nil {
		d := c.pending.d
		if d == nil {
			d = Default()
		}
		if d == nil {
			return nil, ErrNoDispatcher
		}
		opts, err := c.pending.options(d)
		if err != nil {
			return nil, err
		}
		opts.Connection, opts.Queue = c.BatchOptions.Connection, c.BatchOptions.Queue
		w.Options = opts
		w.Jobs = make([]chainedBatchItem, len(c.Jobs))
		for i, it := range c.Jobs {
			if it.Chain != nil {
				refs, err := d.refs(it.Chain)
				if err != nil {
					return nil, err
				}
				w.Jobs[i] = chainedBatchItem{Refs: refs}
				continue
			}
			refs, err := d.refs([]queue.Handler{it.Job})
			if err != nil {
				return nil, err
			}
			w.Jobs[i] = chainedBatchItem{Ref: &refs[0]}
		}
	}
	return json.Marshal(w)
}

// Handle dispatches the batch, with the rest of the chain of the running
// job attached to its end.
func (c *ChainedBatch) Handle(ctx context.Context) error {
	d := dispatcherFor(ctx)
	if d == nil {
		return ErrNoDispatcher
	}
	pb, err := c.toPendingBatch(d)
	if err != nil {
		return err
	}
	var st chainState
	if j := queue.Current(ctx); j != nil {
		if p, err := j.Payload(); err == nil {
			if st, err = readChain(p); err != nil {
				return err
			}
		}
	}
	for _, r := range st.Catch {
		pb.Catch(&chainCatchCallback{Callback: r})
	}
	if len(st.Chained) > 0 {
		pb.Finally(&chainedBatchNext{Chained: st.Chained, Connection: st.Connection, Queue: st.Queue, Catch: st.Catch})
	}
	_, err = pb.Dispatch(ctx)
	return err
}

// toPendingBatch rebuilds the pending batch from the stored jobs. A batch
// that was not encoded (one a fake recorded) is used as it was built; one
// made with the package's NewBatch has no dispatcher yet and takes d.
func (c *ChainedBatch) toPendingBatch(d *Dispatcher) (*PendingBatch, error) {
	if c.pending != nil && (c.pending.d == d || c.pending.d == nil) {
		cp := *c.pending
		cp.d = d
		cp.items = append([]batchItem(nil), c.pending.items...)
		cp.opts.Connection, cp.opts.Queue = c.BatchOptions.Connection, c.BatchOptions.Queue
		return &cp, nil
	}
	pb := d.Batch()
	pb.name = c.Name
	o := c.BatchOptions
	pb.opts = BatchOptions{Connection: o.Connection, Queue: o.Queue, AllowFailures: o.AllowFailures, Values: o.Values}
	for _, it := range c.Jobs {
		switch {
		case it.Ref != nil:
			j, err := d.decode(*it.Ref)
			if err != nil {
				return nil, err
			}
			pb.Add(j)
		case len(it.Refs) > 0:
			jobs := make([]queue.Handler, len(it.Refs))
			for i, r := range it.Refs {
				j, err := d.decode(r)
				if err != nil {
					return nil, err
				}
				jobs[i] = j
			}
			pb.AddChain(jobs...)
		}
	}
	for _, cb := range []struct {
		dst  *[]queue.Handler
		refs []jobRef
	}{
		{&pb.before, o.Before}, {&pb.progress, o.Progress}, {&pb.then, o.Then},
		{&pb.catch, o.Catch}, {&pb.finally, o.Finally}, {&pb.failure, o.Failure},
	} {
		for _, r := range cb.refs {
			h, err := d.decode(r)
			if err != nil {
				return nil, err
			}
			*cb.dst = append(*cb.dst, h)
		}
	}
	return pb, nil
}

// chainCatchCallback runs a chain's catch callback for a batch step,
// unless the batch allows failures.
type chainCatchCallback struct {
	Callback jobRef `json:"callback"`
}

func (c *chainCatchCallback) Handle(ctx context.Context) error {
	b, err := BatchFrom(ctx)
	if err != nil {
		return err
	}
	if b != nil && b.AllowsFailures() {
		return nil
	}
	d := dispatcherFor(ctx)
	if d == nil {
		return ErrNoDispatcher
	}
	d.runCallback(ctx, c.Callback, nil, CallbackError(ctx))
	return nil
}

// chainedBatchNext continues a chain after a batch step, unless the batch
// was cancelled.
type chainedBatchNext struct {
	Chained    []jobRef `json:"chained"`
	Connection string   `json:"chainConnection,omitempty"`
	Queue      string   `json:"chainQueue,omitempty"`
	Catch      []jobRef `json:"chainCatchCallbacks,omitempty"`
}

func (c *chainedBatchNext) Handle(ctx context.Context) error {
	b, err := BatchFrom(ctx)
	if err != nil {
		return err
	}
	if b != nil && b.Cancelled() {
		return nil
	}
	d := dispatcherFor(ctx)
	if d == nil {
		return ErrNoDispatcher
	}
	return d.dispatchNext(ctx, chainState{Chained: c.Chained, Connection: c.Connection, Queue: c.Queue, Catch: c.Catch})
}

// CallbackFunc is a batch or chain callback function: b is the batch (nil
// for chains), err the failure for catch, failure and progress callbacks.
type CallbackFunc func(ctx context.Context, b *Batch, err error) error

var callbackFuncs sync.Map // name → CallbackFunc

// RegisterCallback registers fn under name for Callback; register it in
// every process that runs the batch's jobs (an init function).
func RegisterCallback(name string, fn CallbackFunc) { callbackFuncs.Store(name, fn) }

// Callback returns a callback that runs the function registered under
// name: the source framework's closure callbacks, which Go cannot
// serialize.
func Callback(name string) queue.Handler { return &funcCallback{Name: name} }

// funcCallback runs a registered CallbackFunc.
type funcCallback struct {
	Name string `json:"name"`
}

// ErrUnknownCallback is returned for a callback name that was not
// registered.
var ErrUnknownCallback = errors.New("bus: callback not registered")

func (c *funcCallback) Handle(ctx context.Context) error {
	v, ok := callbackFuncs.Load(c.Name)
	if !ok {
		return fmt.Errorf("%w: %q", ErrUnknownCallback, c.Name)
	}
	b, _ := ctx.Value(callbackKey{}).(*callbackState)
	var batch *Batch
	if b != nil {
		batch = b.batch
	}
	return v.(CallbackFunc)(ctx, batch, CallbackError(ctx))
}

// DisplayName is the callback's name.
func (c *funcCallback) DisplayName() string { return c.Name }

func init() {
	queue.Register[*ChainedBatch]("Golara.Bus.ChainedBatch")
	queue.Register[*chainCatchCallback]("Golara.Bus.ChainCatchCallback")
	queue.Register[*chainedBatchNext]("Golara.Bus.ChainedBatchNext")
	queue.Register[*funcCallback]("Golara.Bus.Callback")
}
