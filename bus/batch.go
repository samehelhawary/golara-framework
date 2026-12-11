package bus

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	golaraerrors "github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/queue"
)

// The source framework's batch events, dispatched through the queue
// manager's event dispatcher.
type (
	// BatchDispatched is dispatched after a batch and its jobs were stored.
	BatchDispatched struct{ Batch *Batch }
	// BatchStarted is dispatched when the first job of a batch finished.
	BatchStarted struct{ Batch *Batch }
	// BatchFinished is dispatched when no job of the batch is pending.
	BatchFinished struct{ Batch *Batch }
	// BatchCanceled is dispatched when a batch is cancelled; Err is the
	// failure that cancelled it, if any.
	BatchCanceled struct {
		Batch *Batch
		Err   error
	}
)

// jobRef is a job stored as a payload stores its command: the chained
// jobs of a chain and the callbacks of batches and chains.
type jobRef struct {
	CommandName string          `json:"commandName"`
	Command     json.RawMessage `json:"command"`
	// BatchID is set on the chained jobs of a chain inside a batch.
	BatchID string `json:"batchId,omitempty"`
}

// BatchOptions are a batch's settings and callbacks, the source
// framework's batch options. Callbacks are jobs (registered types, or
// queue.Call functions) stored like chained jobs and run in place, not
// queued: the source framework stores serialized closures, which Go
// cannot serialize.
type BatchOptions struct {
	Connection    string                     `json:"connection,omitempty"`
	Queue         string                     `json:"queue,omitempty"`
	AllowFailures bool                       `json:"allowFailures,omitempty"`
	Before        []jobRef                   `json:"before,omitempty"`
	Progress      []jobRef                   `json:"progress,omitempty"`
	Then          []jobRef                   `json:"then,omitempty"`
	Catch         []jobRef                   `json:"catch,omitempty"`
	Finally       []jobRef                   `json:"finally,omitempty"`
	Failure       []jobRef                   `json:"failure,omitempty"`
	Values        map[string]json.RawMessage `json:"values,omitempty"`
}

// Value decodes the option key set with PendingBatch.WithOption into v
// and reports whether it is set.
func (o BatchOptions) Value(key string, v any) (bool, error) {
	raw, ok := o.Values[key]
	if !ok {
		return false, nil
	}
	return true, json.Unmarshal(raw, v)
}

// UpdatedBatchJobCounts are a batch's counters after a job was recorded.
type UpdatedBatchJobCounts struct {
	PendingJobs int
	FailedJobs  int
}

// AllJobsHaveRanExactlyOnce reports whether every pending job ran once.
func (c UpdatedBatchJobCounts) AllJobsHaveRanExactlyOnce() bool {
	return c.PendingJobs-c.FailedJobs == 0
}

// Batch is a stored batch of jobs, the source framework's Bus\Batch. Get
// one from PendingBatch.Dispatch, Dispatcher.FindBatch or, in a job or a
// callback, BatchFrom.
type Batch struct {
	ID           string
	Name         string
	TotalJobs    int
	PendingJobs  int
	FailedJobs   int
	FailedJobIDs []string
	Options      BatchOptions
	CreatedAt    time.Time
	CancelledAt  *time.Time
	FinishedAt   *time.Time

	repo BatchRepository
	d    *Dispatcher
}

// Fresh reads the batch again.
func (b *Batch) Fresh(ctx context.Context) (*Batch, error) {
	return b.d.attach(b.repo.Find(ctx, b.ID))
}

// freshOrSelf is Fresh, or b when it cannot be read.
func (b *Batch) freshOrSelf(ctx context.Context) *Batch {
	if f, err := b.Fresh(ctx); err == nil && f != nil {
		return f
	}
	return b
}

// Add adds jobs to the batch and pushes them.
func (b *Batch) Add(ctx context.Context, jobs ...queue.Handler) (*Batch, error) {
	items := make([]batchItem, len(jobs))
	for i, j := range jobs {
		items[i] = batchItem{job: j}
	}
	return b.add(ctx, items)
}

// AddChain adds a chain of jobs to the batch: each job of the chain
// counts, and runs after the previous one.
func (b *Batch) AddChain(ctx context.Context, jobs ...queue.Handler) (*Batch, error) {
	if len(jobs) == 0 {
		return b.Fresh(ctx)
	}
	return b.add(ctx, []batchItem{{chain: jobs}})
}

// add is the source framework's Batch::add.
func (b *Batch) add(ctx context.Context, items []batchItem) (*Batch, error) {
	type push struct {
		job  queue.Handler
		edit func(*queue.Payload)
		q    string
	}
	var (
		pushes []push
		count  int
	)
	id := b.ID
	for _, it := range items {
		if it.chain == nil {
			count++
			pushes = append(pushes, push{
				job:  it.job,
				edit: func(p *queue.Payload) { p.Data.BatchID = &id },
				q:    firstNonEmpty(b.Options.Queue, jobOptions(it.job).Queue),
			})
			continue
		}
		count += len(it.chain)
		first := prepareNested(it.chain[0])
		rest, err := b.d.refs(it.chain[1:])
		if err != nil {
			return nil, err
		}
		for i := range rest {
			rest[i].BatchID = id
		}
		st := chainState{Chained: rest, Connection: b.Options.Connection, Queue: b.Options.Queue}
		pushes = append(pushes, push{
			job: first,
			edit: func(p *queue.Payload) {
				p.Data.BatchID = &id
				st.apply(p)
			},
			q: firstNonEmpty(b.Options.Queue, jobOptions(first).Queue),
		})
	}
	err := b.repo.Transaction(ctx, func(ctx context.Context) error {
		if err := b.repo.IncrementTotalJobs(ctx, id, count); err != nil {
			return err
		}
		conn, err := b.d.queues.Connection(connectionArg(b.Options.Connection)...)
		if err != nil {
			return err
		}
		for _, p := range pushes {
			if _, err := conn.PushJob(queue.WithPayloadEdit(ctx, p.edit), p.job, queue.PushOptions{Queue: p.q}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return b.Fresh(ctx)
}

func connectionArg(name string) []string {
	if name == "" {
		return nil
	}
	return []string{name}
}

func firstNonEmpty(s ...string) string {
	for _, v := range s {
		if v != "" {
			return v
		}
	}
	return ""
}

// ProcessedJobs counts the jobs that ran.
func (b *Batch) ProcessedJobs() int { return b.TotalJobs - b.PendingJobs }

// Progress is the percentage of processed jobs, 0 to 100.
func (b *Batch) Progress() int {
	if b.TotalJobs <= 0 {
		return 0
	}
	return int(math.Round(float64(b.ProcessedJobs()) / float64(b.TotalJobs) * 100))
}

// RecordSuccessfulJob records that the job jobID (its UUID) succeeded and
// runs the progress, then and finally callbacks that are due.
func (b *Batch) RecordSuccessfulJob(ctx context.Context, jobID string) error {
	counts, err := b.DecrementPendingJobs(ctx, jobID)
	if err != nil {
		return err
	}
	if b.isFirstJobProcessed(counts) {
		queue.Emit(ctx, b.d.queues, BatchStarted{Batch: b})
	}
	if b.HasProgressCallbacks() {
		b.invokeCallbacks(ctx, b.Options.Progress, nil)
	}
	if counts.PendingJobs == 0 {
		if err := b.repo.MarkAsFinished(ctx, b.ID); err != nil {
			return err
		}
		queue.Emit(ctx, b.d.queues, BatchFinished{Batch: b.freshOrSelf(ctx)})
	}
	if counts.PendingJobs == 0 && b.HasThenCallbacks() {
		b.invokeCallbacks(ctx, b.Options.Then, nil)
	}
	if counts.AllJobsHaveRanExactlyOnce() && b.HasFinallyCallbacks() {
		b.invokeCallbacks(ctx, b.Options.Finally, nil)
	}
	return nil
}

// DecrementPendingJobs records a successful job in the repository.
func (b *Batch) DecrementPendingJobs(ctx context.Context, jobID string) (UpdatedBatchJobCounts, error) {
	return b.repo.DecrementPendingJobs(ctx, b.ID, jobID)
}

// RecordFailedJob records that the job jobID failed with cause: the batch
// is cancelled on its first failure unless it allows failures, and the
// progress, failure, catch and finally callbacks that are due run.
func (b *Batch) RecordFailedJob(ctx context.Context, jobID string, cause error) error {
	counts, err := b.IncrementFailedJobs(ctx, jobID)
	if err != nil {
		return err
	}
	if b.isFirstJobProcessed(counts) {
		queue.Emit(ctx, b.d.queues, BatchStarted{Batch: b})
	}
	if counts.FailedJobs == 1 && !b.AllowsFailures() {
		if err := b.Cancel(ctx, cause); err != nil {
			return err
		}
	}
	if b.AllowsFailures() {
		if b.HasProgressCallbacks() {
			b.invokeCallbacks(ctx, b.Options.Progress, cause)
		}
		if b.HasFailureCallbacks() {
			b.invokeCallbacks(ctx, b.Options.Failure, cause)
		}
	}
	if counts.FailedJobs == 1 && b.HasCatchCallbacks() {
		b.invokeCallbacks(ctx, b.Options.Catch, cause)
	}
	if counts.AllJobsHaveRanExactlyOnce() && b.HasFinallyCallbacks() {
		b.invokeCallbacks(ctx, b.Options.Finally, nil)
	}
	return nil
}

// IncrementFailedJobs records a failed job in the repository.
func (b *Batch) IncrementFailedJobs(ctx context.Context, jobID string) (UpdatedBatchJobCounts, error) {
	return b.repo.IncrementFailedJobs(ctx, b.ID, jobID)
}

func (b *Batch) isFirstJobProcessed(c UpdatedBatchJobCounts) bool {
	return b.TotalJobs-c.PendingJobs+c.FailedJobs == 1
}

// Finished reports whether every job ran (or the batch was cancelled).
func (b *Batch) Finished() bool { return b.FinishedAt != nil }

// Cancelled reports whether the batch was cancelled.
func (b *Batch) Cancelled() bool { return b.CancelledAt != nil }

// Canceled is Cancelled.
func (b *Batch) Canceled() bool { return b.Cancelled() }

// AllowsFailures reports whether the batch goes on after a failed job.
func (b *Batch) AllowsFailures() bool { return b.Options.AllowFailures }

// HasFailures reports whether a job of the batch failed.
func (b *Batch) HasFailures() bool { return b.FailedJobs > 0 }

// HasProgressCallbacks reports whether the batch has progress callbacks.
func (b *Batch) HasProgressCallbacks() bool { return len(b.Options.Progress) > 0 }

// HasThenCallbacks reports whether the batch has then callbacks.
func (b *Batch) HasThenCallbacks() bool { return len(b.Options.Then) > 0 }

// HasCatchCallbacks reports whether the batch has catch callbacks.
func (b *Batch) HasCatchCallbacks() bool { return len(b.Options.Catch) > 0 }

// HasFailureCallbacks reports whether the batch has failure callbacks.
func (b *Batch) HasFailureCallbacks() bool { return len(b.Options.Failure) > 0 }

// HasFinallyCallbacks reports whether the batch has finally callbacks.
func (b *Batch) HasFinallyCallbacks() bool { return len(b.Options.Finally) > 0 }

// Cancel cancels the batch: its jobs that use SkipIfBatchCancelled, or
// check Cancelled, stop running.
func (b *Batch) Cancel(ctx context.Context, cause error) error {
	if err := b.repo.Cancel(ctx, b.ID); err != nil {
		return err
	}
	queue.Emit(ctx, b.d.queues, BatchCanceled{Batch: b.freshOrSelf(ctx), Err: cause})
	return nil
}

// Delete removes the batch from the repository.
func (b *Batch) Delete(ctx context.Context) error { return b.repo.Delete(ctx, b.ID) }

// invokeCallbacks runs callbacks with the batch as read now: errors and
// panics are reported, as the source framework reports exceptions.
func (b *Batch) invokeCallbacks(ctx context.Context, refs []jobRef, cause error) {
	batch := b.freshOrSelf(ctx)
	for _, r := range refs {
		b.d.runCallback(ctx, r, batch, cause)
	}
}

// batchJSON is the source framework's Batch::toArray.
type batchJSON struct {
	ID            string       `json:"id"`
	Name          string       `json:"name"`
	TotalJobs     int          `json:"totalJobs"`
	PendingJobs   int          `json:"pendingJobs"`
	ProcessedJobs int          `json:"processedJobs"`
	Progress      int          `json:"progress"`
	FailedJobs    int          `json:"failedJobs"`
	Options       BatchOptions `json:"options"`
	CreatedAt     string       `json:"createdAt"`
	CancelledAt   *string      `json:"cancelledAt"`
	FinishedAt    *string      `json:"finishedAt"`
}

// carbonJSON is how the source framework's dates encode in JSON.
const carbonJSON = "2006-01-02T15:04:05.000000Z"

func jsonTime(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.UTC().Format(carbonJSON)
	return &s
}

// MarshalJSON writes the source framework's Batch::toArray shape.
func (b *Batch) MarshalJSON() ([]byte, error) {
	return json.Marshal(batchJSON{
		ID: b.ID, Name: b.Name, TotalJobs: b.TotalJobs, PendingJobs: b.PendingJobs,
		ProcessedJobs: b.ProcessedJobs(), Progress: b.Progress(), FailedJobs: b.FailedJobs,
		Options: b.Options, CreatedAt: *jsonTime(&b.CreatedAt),
		CancelledAt: jsonTime(b.CancelledAt), FinishedAt: jsonTime(b.FinishedAt),
	})
}

// batchItem is a job of a pending batch, or a chain of jobs.
type batchItem struct {
	job   queue.Handler
	chain []queue.Handler
}

// PendingBatch is a batch being built, the source framework's
// PendingBatch. Build one with NewBatch or Dispatcher.Batch; it is itself a
// job, so a pending batch can be a step of a chain.
type PendingBatch struct {
	d     *Dispatcher
	name  string
	items []batchItem
	opts  BatchOptions
	// callbacks, encoded at dispatch
	before, progress, then, catch, finally, failure []queue.Handler
}

// NewBatch starts a batch of jobs, dispatched with the dispatcher in ctx
// (or the default one) by Dispatch: the source framework's Bus::batch.
func NewBatch(jobs ...queue.Handler) *PendingBatch { return (*Dispatcher)(nil).Batch(jobs...) }

// Batch starts a batch of jobs dispatched with d.
func (d *Dispatcher) Batch(jobs ...queue.Handler) *PendingBatch {
	pb := &PendingBatch{d: d}
	return pb.Add(jobs...)
}

// Add adds jobs.
func (pb *PendingBatch) Add(jobs ...queue.Handler) *PendingBatch {
	for _, j := range jobs {
		if j != nil {
			pb.items = append(pb.items, batchItem{job: j})
		}
	}
	return pb
}

// AddChain adds a chain of jobs, run one after the other.
func (pb *PendingBatch) AddChain(jobs ...queue.Handler) *PendingBatch {
	if len(jobs) > 0 {
		pb.items = append(pb.items, batchItem{chain: append([]queue.Handler(nil), jobs...)})
	}
	return pb
}

// Before adds a callback run when the batch is stored, before its jobs
// are pushed.
func (pb *PendingBatch) Before(cb queue.Handler) *PendingBatch {
	pb.before = append(pb.before, cb)
	return pb
}

// Progress adds a callback run after each job.
func (pb *PendingBatch) Progress(cb queue.Handler) *PendingBatch {
	pb.progress = append(pb.progress, cb)
	return pb
}

// Then adds a callback run when every job succeeded.
func (pb *PendingBatch) Then(cb queue.Handler) *PendingBatch {
	pb.then = append(pb.then, cb)
	return pb
}

// Catch adds a callback run on the first failed job.
func (pb *PendingBatch) Catch(cb queue.Handler) *PendingBatch {
	pb.catch = append(pb.catch, cb)
	return pb
}

// Finally adds a callback run when every job ran, failed or not.
func (pb *PendingBatch) Finally(cb queue.Handler) *PendingBatch {
	pb.finally = append(pb.finally, cb)
	return pb
}

// AllowFailures lets the batch go on when jobs fail; callbacks run on
// each failure.
func (pb *PendingBatch) AllowFailures(callbacks ...queue.Handler) *PendingBatch {
	pb.opts.AllowFailures = true
	pb.failure = append(pb.failure, callbacks...)
	return pb
}

// AllowsFailures reports whether the batch allows failures.
func (pb *PendingBatch) AllowsFailures() bool { return pb.opts.AllowFailures }

// Name names the batch.
func (pb *PendingBatch) Name(name string) *PendingBatch { pb.name = name; return pb }

// OnConnection pushes the batch's jobs on connection.
func (pb *PendingBatch) OnConnection(name string) *PendingBatch {
	pb.opts.Connection = name
	return pb
}

// OnQueue pushes the batch's jobs on queue.
func (pb *PendingBatch) OnQueue(name string) *PendingBatch { pb.opts.Queue = name; return pb }

// Connection is the batch's connection ("" for the default).
func (pb *PendingBatch) Connection() string { return pb.opts.Connection }

// Queue is the batch's queue ("" for the jobs' own).
func (pb *PendingBatch) Queue() string { return pb.opts.Queue }

// WithOption stores value, encoded as JSON, in the batch's options.
func (pb *PendingBatch) WithOption(key string, value any) *PendingBatch {
	b, err := json.Marshal(value)
	if err != nil {
		b = []byte("null")
	}
	if pb.opts.Values == nil {
		pb.opts.Values = map[string]json.RawMessage{}
	}
	pb.opts.Values[key] = b
	return pb
}

// Len counts the batch's jobs, those of its chains included.
func (pb *PendingBatch) Len() int {
	n := 0
	for _, it := range pb.items {
		if it.chain != nil {
			n += len(it.chain)
		} else {
			n++
		}
	}
	return n
}

// Handle dispatches the batch: a pending batch in a chain runs as a
// ChainedBatch, which also continues the chain.
func (pb *PendingBatch) Handle(ctx context.Context) error {
	_, err := pb.Dispatch(ctx)
	return err
}

func (pb *PendingBatch) dispatcher(ctx context.Context) (*Dispatcher, error) {
	if pb.d != nil {
		return pb.d, nil
	}
	if d := dispatcherFor(ctx); d != nil {
		return d, nil
	}
	return nil, ErrNoDispatcher
}

// Dispatch stores the batch, runs its Before callbacks and pushes its
// jobs; the batch is deleted again when a push fails.
func (pb *PendingBatch) Dispatch(ctx context.Context) (*Batch, error) {
	d, err := pb.dispatcher(ctx)
	if err != nil {
		return nil, err
	}
	if f := d.fake.Load(); f != nil {
		return f.recordBatch(ctx, pb, false)
	}
	b, err := pb.store(ctx, d)
	if err != nil {
		return nil, err
	}
	added, err := b.add(ctx, pb.items)
	if err != nil {
		if derr := b.repo.Delete(ctx, b.ID); derr != nil {
			err = errors.Join(err, derr)
		}
		return nil, err
	}
	queue.Emit(ctx, d.queues, BatchDispatched{Batch: added})
	return added, nil
}

// DispatchIf dispatches the batch when cond is true; nil otherwise.
func (pb *PendingBatch) DispatchIf(ctx context.Context, cond bool) (*Batch, error) {
	if !cond {
		return nil, nil
	}
	return pb.Dispatch(ctx)
}

// DispatchUnless dispatches the batch when cond is false.
func (pb *PendingBatch) DispatchUnless(ctx context.Context, cond bool) (*Batch, error) {
	return pb.DispatchIf(ctx, !cond)
}

// DispatchAfterResponse stores the batch now and pushes its jobs after
// the response (or command), through concurrency.Defer like
// Dispatcher.DispatchAfterResponse; push errors are reported.
func (pb *PendingBatch) DispatchAfterResponse(ctx context.Context) (*Batch, error) {
	d, err := pb.dispatcher(ctx)
	if err != nil {
		return nil, err
	}
	if f := d.fake.Load(); f != nil {
		return f.recordBatch(ctx, pb, true)
	}
	b, err := pb.store(ctx, d)
	if err != nil {
		return nil, err
	}
	d.afterResponse(ctx, func(ctx context.Context) {
		added, err := b.add(ctx, pb.items)
		if err != nil {
			if derr := b.Delete(ctx); derr != nil {
				err = errors.Join(err, derr)
			}
			d.report(ctx, err)
			return
		}
		queue.Emit(ctx, d.queues, BatchDispatched{Batch: added})
	})
	return b, nil
}

// options encodes the callbacks.
func (pb *PendingBatch) options(d *Dispatcher) (BatchOptions, error) {
	o := pb.opts
	var err error
	for _, c := range []struct {
		dst *[]jobRef
		src []queue.Handler
	}{
		{&o.Before, pb.before}, {&o.Progress, pb.progress}, {&o.Then, pb.then},
		{&o.Catch, pb.catch}, {&o.Finally, pb.finally}, {&o.Failure, pb.failure},
	} {
		if *c.dst, err = d.refs(c.src); err != nil {
			return o, err
		}
	}
	return o, nil
}

// store is the source framework's PendingBatch::store.
func (pb *PendingBatch) store(ctx context.Context, d *Dispatcher) (*Batch, error) {
	opts, err := pb.options(d)
	if err != nil {
		return nil, err
	}
	b, err := d.attach(d.batchRepository().Store(ctx, pb.name, opts))
	if err != nil {
		return nil, err
	}
	if b == nil {
		return nil, errors.New("bus: the batch repository did not return the stored batch")
	}
	for _, r := range opts.Before {
		d.runCallback(ctx, r, b, nil)
	}
	return b, nil
}

// callbackState is what a callback finds in its ctx.
type callbackState struct {
	batch *Batch
	err   error
}

type callbackKey struct{}

// runCallback runs a stored callback in place with batch and cause in its
// ctx; errors and panics are reported.
func (d *Dispatcher) runCallback(ctx context.Context, r jobRef, batch *Batch, cause error) {
	h, err := d.queues.DecodeCommand(r.CommandName, r.Command)
	if err != nil {
		d.queues.Report(ctx, fmt.Errorf("bus: callback %q: %w", r.CommandName, err))
		return
	}
	cctx := context.WithValue(WithDispatcher(ctx, d), callbackKey{}, &callbackState{batch: batch, err: cause})
	if err := runRecovered(cctx, h); err != nil {
		d.queues.Report(ctx, err)
	}
}

func runRecovered(ctx context.Context, h queue.Handler) (err error) {
	defer golaraerrors.Recover(&err)
	return h.Handle(ctx)
}

// CallbackError returns the error a catch, failure or progress callback,
// or a chain's catch callback, runs for; nil otherwise.
func CallbackError(ctx context.Context) error {
	if c, ok := ctx.Value(callbackKey{}).(*callbackState); ok {
		return c.err
	}
	return nil
}

// BatchFrom returns the batch of a batch callback, or of the job running
// in ctx (the source framework's Batchable::batch); nil when there is
// none.
func BatchFrom(ctx context.Context) (*Batch, error) {
	if c, ok := ctx.Value(callbackKey{}).(*callbackState); ok && c.batch != nil {
		return c.batch, nil
	}
	j := queue.Current(ctx)
	if j == nil {
		return nil, nil
	}
	p, err := j.Payload()
	if err != nil || p.Data.BatchID == nil || *p.Data.BatchID == "" {
		return nil, err
	}
	d := dispatcherFor(ctx)
	if d == nil {
		return nil, ErrNoDispatcher
	}
	return d.FindBatch(ctx, *p.Data.BatchID)
}

// Batching reports whether the job running in ctx belongs to a batch that
// is neither finished nor cancelled, the source framework's
// Batchable::batching.
func Batching(ctx context.Context) bool {
	b, err := BatchFrom(ctx)
	return err == nil && b != nil && !b.Finished() && !b.Cancelled()
}
