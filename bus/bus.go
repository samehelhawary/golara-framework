package bus

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/samehelhawary/golara-framework/concurrency"
	"github.com/samehelhawary/golara-framework/queue"
)

// Pipe wraps every DispatchNow, the source framework's
// Dispatcher::pipeThrough: call next to run the job.
type Pipe func(ctx context.Context, job queue.Handler, next func(ctx context.Context) error) error

// Dispatcher sends jobs to the queue or runs them, the source
// framework's Bus\Dispatcher.
type Dispatcher struct {
	queues        *queue.Manager
	pipes         atomic.Pointer[[]Pipe]
	noAfterResult atomic.Bool
	reportF       func(ctx context.Context, err error)
	chains        chainSupport // chains and batches (chain.go)
	// fake, when set, records dispatches instead (fake.go).
	fake atomic.Pointer[BusFake]
}

// New returns a dispatcher pushing jobs through m.
func New(m *queue.Manager) *Dispatcher {
	d := &Dispatcher{queues: m}
	d.installHooks()
	return d
}

// Queues returns the queue manager.
func (d *Dispatcher) Queues() *queue.Manager { return d.queues }

// ReportTo reports the errors of jobs dispatched after the response.
func (d *Dispatcher) ReportTo(fn func(ctx context.Context, err error)) { d.reportF = fn }

// PipeThrough sets the pipes of DispatchNow.
func (d *Dispatcher) PipeThrough(pipes ...Pipe) *Dispatcher {
	p := append([]Pipe(nil), pipes...)
	d.pipes.Store(&p)
	return d
}

// WithoutDispatchingAfterResponses makes DispatchAfterResponse run jobs
// at once.
func (d *Dispatcher) WithoutDispatchingAfterResponses() { d.noAfterResult.Store(true) }

// WithDispatchingAfterResponses restores DispatchAfterResponse.
func (d *Dispatcher) WithDispatchingAfterResponses() { d.noAfterResult.Store(false) }

// Option configures one dispatch, the source framework's PendingDispatch
// methods.
type Option func(*options)

type options struct {
	connection  string
	queue       string
	delay       *time.Duration
	afterCommit *bool
	key         any
	// sync is DispatchSync: no unique lock is taken, as in the source.
	sync bool
}

// OnConnection pushes the job on connection.
func OnConnection(name string) Option { return func(o *options) { o.connection = name } }

// OnQueue pushes the job on queue.
func OnQueue(name string) Option { return func(o *options) { o.queue = name } }

// Delay makes the job available after d.
func Delay(d time.Duration) Option { return func(o *options) { o.delay = &d } }

// WithoutDelay pushes the job without the delay of its options.
func WithoutDelay() Option { return Delay(0) }

// AfterCommit pushes the job after the database transaction in ctx commits.
func AfterCommit() Option { return func(o *options) { t := true; o.afterCommit = &t } }

// BeforeCommit pushes the job at once, even inside a transaction.
func BeforeCommit() Option { return func(o *options) { f := false; o.afterCommit = &f } }

func build(opts []Option) options {
	var o options
	for _, f := range opts {
		f(&o)
	}
	return o
}

// Dispatch pushes job onto its queue: the connection and queue are the
// options', else the job's own (Options), else its route's, else the
// defaults. On the sync connection the job runs at once and its error is
// returned.
func (d *Dispatcher) Dispatch(ctx context.Context, job queue.Handler, opts ...Option) error {
	return d.dispatch(ctx, job, build(opts))
}

func (d *Dispatcher) dispatch(ctx context.Context, job queue.Handler, o options) error {
	if f := d.fake.Load(); f != nil && f.ShouldFake(job) {
		kind := kindDispatched
		if o.sync {
			kind = kindSync
		}
		return f.record(ctx, job, o, kind)
	}
	if o.sync {
		return d.push(ctx, job, o)
	}
	// A ShouldBeUnique job takes its lock first and is skipped while
	// another holds it; the lock travels in the payload to the worker.
	l, acquired, err := d.queues.AcquireUniqueLock(ctx, job)
	if err != nil || !acquired {
		return err
	}
	if err := d.push(queue.WithUniqueLock(ctx, l), job, o); err != nil {
		if l != nil {
			if rerr := d.queues.ReleaseUniqueLock(ctx, job, l); rerr != nil {
				d.report(ctx, rerr)
			}
		}
		return err
	}
	return nil
}

func (d *Dispatcher) push(ctx context.Context, job queue.Handler, o options) error {
	jo := jobOptions(job)
	routes := d.queues.Routes()
	conn := o.connection
	if conn == "" {
		conn = jo.Connection
	}
	if conn == "" {
		conn = routes.Connection(job, o.queue)
	}
	q := o.queue
	if q == "" {
		q = jo.Queue
	}
	if q == "" {
		q = routes.Queue(job)
	}
	c, err := d.queues.Connection(conn)
	if err != nil {
		return err
	}
	po := queue.PushOptions{Queue: q, AfterCommit: o.afterCommit, Key: o.key}
	if o.delay != nil {
		po.Delay = *o.delay
		if po.Delay == 0 {
			// WithoutDelay: a negative delay is "none" for PushJob.
			po.Delay = -1
		}
	}
	_, err = c.PushJob(ctx, job, po)
	return err
}

func jobOptions(job queue.Handler) queue.Options {
	if c, ok := job.(queue.Configurable); ok {
		return c.Options()
	}
	return queue.Options{}
}

// DispatchSync runs job at once on the sync connection: encoded, decoded
// and failed like a queued job, with its error returned.
func (d *Dispatcher) DispatchSync(ctx context.Context, job queue.Handler, opts ...Option) error {
	o := build(opts)
	o.connection = "sync"
	o.sync = true
	return d.dispatch(ctx, job, o)
}

// DispatchNow runs job's Handle at once through the pipes, without the
// queue: no payload, no events, no retries.
func (d *Dispatcher) DispatchNow(ctx context.Context, job queue.Handler) error {
	if f := d.fake.Load(); f != nil && f.ShouldFake(job) {
		return f.record(ctx, job, options{}, kindDispatched)
	}
	var pipes []Pipe
	if p := d.pipes.Load(); p != nil {
		pipes = *p
	}
	var next func(i int) func(context.Context) error
	next = func(i int) func(context.Context) error {
		if i == len(pipes) {
			return job.Handle
		}
		return func(ctx context.Context) error { return pipes[i](ctx, job, next(i+1)) }
	}
	return next(0)(ctx)
}

// DispatchIf dispatches job when cond is true.
func (d *Dispatcher) DispatchIf(ctx context.Context, cond bool, job queue.Handler, opts ...Option) error {
	if !cond {
		return nil
	}
	return d.Dispatch(ctx, job, opts...)
}

// DispatchUnless dispatches job when cond is false.
func (d *Dispatcher) DispatchUnless(ctx context.Context, cond bool, job queue.Handler, opts ...Option) error {
	return d.DispatchIf(ctx, !cond, job, opts...)
}

// DispatchAfterResponse runs job on the sync connection after the
// response (or command), through concurrency.Defer; errors are reported.
// After WithoutDispatchingAfterResponses it runs at once.
func (d *Dispatcher) DispatchAfterResponse(ctx context.Context, job queue.Handler, opts ...Option) {
	if f := d.fake.Load(); f != nil && f.ShouldFake(job) {
		f.reportErr(f.record(ctx, job, build(opts), kindAfterResponse))
		return
	}
	// A unique job takes its lock now, as the source's PendingDispatch.
	l, acquired, err := d.queues.AcquireUniqueLock(ctx, job)
	if err != nil || !acquired {
		d.report(ctx, err)
		return
	}
	run := func(ctx context.Context) {
		d.report(ctx, d.DispatchSync(queue.WithUniqueLock(ctx, l), job, opts...))
	}
	if d.noAfterResult.Load() {
		run(ctx)
		return
	}
	concurrency.Defer(ctx, func(ctx context.Context) error {
		run(ctx)
		return nil
	})
}

func (d *Dispatcher) report(ctx context.Context, err error) {
	if err == nil {
		return
	}
	if d.reportF != nil {
		d.reportF(ctx, err)
	}
}

// Bulk dispatches jobs, each on its own connection and queue.
func (d *Dispatcher) Bulk(ctx context.Context, jobs []queue.Handler, opts ...Option) error {
	o := build(opts)
	var errs []error
	for _, j := range jobs {
		if err := d.dispatch(ctx, j, o); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

var def atomic.Pointer[Dispatcher]

// SetDefault makes d the default dispatcher of the package functions; the
// application sets it at boot. It is process-wide: not for parallel tests.
func SetDefault(d *Dispatcher) { def.Store(d) }

// Use is SetDefault.
//
// Deprecated: use SetDefault, as in log/slog. Use will be removed in 1.0.
func Use(d *Dispatcher) { SetDefault(d) }

// Default returns the default dispatcher, or nil.
func Default() *Dispatcher { return def.Load() }

type ctxKey struct{}

// WithDispatcher returns ctx carrying d for the package functions.
func WithDispatcher(ctx context.Context, d *Dispatcher) context.Context {
	return context.WithValue(ctx, ctxKey{}, d)
}

// ErrNoDispatcher is returned by the package functions without a
// dispatcher in ctx or a default one.
var ErrNoDispatcher = errors.New("bus: no dispatcher (boot the application or call bus.Use)")

// From returns the dispatcher in ctx, else the default one.
func From(ctx context.Context) *Dispatcher {
	if d, ok := ctx.Value(ctxKey{}).(*Dispatcher); ok && d != nil {
		return d
	}
	return Default()
}

// Dispatch dispatches job with the dispatcher in ctx or the default one;
// J's registration is found without a search.
func Dispatch[J queue.Handler](ctx context.Context, job J, opts ...Option) error {
	d := From(ctx)
	if d == nil {
		return ErrNoDispatcher
	}
	o := build(opts)
	o.key = queue.KeyFor[J]()
	return d.dispatch(ctx, job, o)
}

// DispatchSync runs job at once on the sync connection.
func DispatchSync[J queue.Handler](ctx context.Context, job J, opts ...Option) error {
	d := From(ctx)
	if d == nil {
		return ErrNoDispatcher
	}
	o := build(opts)
	o.connection, o.sync, o.key = "sync", true, queue.KeyFor[J]()
	return d.dispatch(ctx, job, o)
}

// DispatchNow runs job's Handle at once through the pipes.
func DispatchNow(ctx context.Context, job queue.Handler) error {
	d := From(ctx)
	if d == nil {
		return job.Handle(ctx)
	}
	return d.DispatchNow(ctx, job)
}

// DispatchIf dispatches job when cond is true.
func DispatchIf[J queue.Handler](ctx context.Context, cond bool, job J, opts ...Option) error {
	if !cond {
		return nil
	}
	return Dispatch(ctx, job, opts...)
}

// DispatchUnless dispatches job when cond is false.
func DispatchUnless[J queue.Handler](ctx context.Context, cond bool, job J, opts ...Option) error {
	return DispatchIf(ctx, !cond, job, opts...)
}

// DispatchAfterResponse runs job on the sync connection after the
// response.
func DispatchAfterResponse(ctx context.Context, job queue.Handler, opts ...Option) error {
	d := From(ctx)
	if d == nil {
		return ErrNoDispatcher
	}
	d.DispatchAfterResponse(ctx, job, opts...)
	return nil
}
