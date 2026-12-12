package foundation

import (
	"context"
	stderrors "errors"
	"fmt"
	"runtime"
	"slices"
	"sync"

	"github.com/samehelhawary/golara-framework/errors"
)

// Terminating registers a callback for Terminate. Callbacks run in
// registration order. It is safe for concurrent use.
func (a *App) Terminating(fn func(ctx context.Context) error) {
	a.termMu.Lock()
	a.terminating = append(a.terminating, fn)
	a.termMu.Unlock()
}

// Terminate runs the terminating callbacks in order. Every callback runs even
// when an earlier one fails; the errors are joined.
func (a *App) Terminate(ctx context.Context) error {
	a.termMu.Lock()
	fns := slices.Clone(a.terminating)
	a.termMu.Unlock()
	var errs []error
	for _, fn := range fns {
		if err := fn(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	return stderrors.Join(errs...)
}

// Shutdown stops the application: it runs Terminate, waits for deferred
// callbacks to finish (or for ctx to end), and closes the logger. Only the
// first call does the work; later calls return the first result.
func (a *App) Shutdown(ctx context.Context) error {
	a.shutdown.Do(func() {
		var errs []error
		if err := a.Terminate(ctx); err != nil {
			errs = append(errs, err)
		}
		if err := a.deferPool.close(ctx); err != nil {
			errs = append(errs, err)
		}
		if a.db != nil {
			if err := a.db.Close(); err != nil {
				errs = append(errs, fmt.Errorf("foundation: close database: %w", err))
			}
		}
		if a.redis != nil {
			if err := a.redis.Close(); err != nil {
				errs = append(errs, fmt.Errorf("foundation: close redis: %w", err))
			}
		}
		if a.logCloser != nil {
			if err := a.logCloser.Close(); err != nil {
				errs = append(errs, fmt.Errorf("foundation: close logger: %w", err))
			}
		}
		a.shutErr = stderrors.Join(errs...)
	})
	return a.shutErr
}

// DeferOption configures a deferred callback.
type DeferOption func(*deferred)

// DeferName names a deferred callback. A later callback with the same name
// replaces the earlier one, and App.ForgetDeferred removes it by name.
func DeferName(name string) DeferOption { return func(d *deferred) { d.name = name } }

// DeferAlways runs the callback even when the request or command failed.
func DeferAlways() DeferOption { return func(d *deferred) { d.always = true } }

type deferred struct {
	fn     func(ctx context.Context) error
	ctx    context.Context
	name   string
	always bool
}

// deferredSet collects the callbacks deferred while one request or command
// runs, the equivalent of the source framework's DeferredCallbackCollection.
// Create one with App.withDeferred and run it with App.flush.
type deferredSet struct {
	mu    sync.Mutex
	items []*deferred
}

// forget removes the callbacks with the given name.
func (d *deferredSet) forget(name string) {
	d.mu.Lock()
	d.items = slices.DeleteFunc(d.items, func(x *deferred) bool { return x.name == name })
	d.mu.Unlock()
}

// len returns the number of collected callbacks.
func (d *deferredSet) len() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.items)
}

func (d *deferredSet) add(x *deferred) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if x.name != "" {
		// A named callback replaces an earlier one with the same name; the
		// latest registration wins, as in the source framework.
		d.items = slices.DeleteFunc(d.items, func(y *deferred) bool { return y.name == x.name })
	}
	d.items = append(d.items, x)
}

func (d *deferredSet) take() []*deferred {
	d.mu.Lock()
	defer d.mu.Unlock()
	items := d.items
	d.items = nil
	return items
}

type deferredKey struct{}

// withDeferred returns a ctx that collects deferred callbacks instead of
// running them, and the collection. A request or command calls it at the
// start and App.flush at the end.
func (a *App) withDeferred(ctx context.Context) (context.Context, *deferredSet) {
	d := &deferredSet{}
	return context.WithValue(ctx, deferredKey{}, d), d
}

// Defer schedules fn to run after the current request or command, the
// equivalent of the source framework's defer() helper.
//
// When ctx carries a collection (see withDeferred) fn is added to it and runs
// when the collection is flushed. Otherwise fn is queued right away. Either
// way fn runs on the application's bounded worker pool with a ctx that keeps
// the values of ctx but is never cancelled. A returned error or a panic is
// reported to the error handler.
func (a *App) Defer(ctx context.Context, fn func(ctx context.Context) error, opts ...DeferOption) {
	x := &deferred{fn: fn, ctx: context.WithoutCancel(ctx)}
	for _, o := range opts {
		o(x)
	}
	if d, ok := ctx.Value(deferredKey{}).(*deferredSet); ok && d != nil {
		d.add(x)
		return
	}
	a.deferPool.submit(x)
}

// ForgetDeferred removes the callbacks named name (see DeferName) that the
// current request or command has deferred and not yet run. Outside a
// request or command it does nothing: those callbacks are already queued.
func (a *App) ForgetDeferred(ctx context.Context, name string) {
	if d, ok := ctx.Value(deferredKey{}).(*deferredSet); ok && d != nil {
		d.forget(name)
	}
}

// flush runs the callbacks collected in d. When failed is true (the request
// or command failed) only the callbacks marked DeferAlways run, as in the
// source framework. flush does not wait for the callbacks to finish.
func (a *App) flush(d *deferredSet, failed bool) {
	for _, x := range d.take() {
		if failed && !x.always {
			continue
		}
		a.deferPool.submit(x)
	}
}

// WaitDeferred blocks until every queued deferred callback has finished, or
// until ctx ends. It is meant for tests and for graceful shutdown.
func (a *App) WaitDeferred(ctx context.Context) error { return a.deferPool.wait(ctx) }

// deferPool runs deferred callbacks with bounded concurrency.
type deferPool struct {
	app    *App
	sem    chan struct{}
	mu     sync.Mutex
	wg     sync.WaitGroup
	closed bool
}

func newDeferPool(workers int, app *App) *deferPool {
	if workers <= 0 {
		workers = runtime.GOMAXPROCS(0)
	}
	return &deferPool{app: app, sem: make(chan struct{}, workers)}
}

func (p *deferPool) submit(x *deferred) {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		// After shutdown there is no pool left to wait for the work, so it
		// runs synchronously rather than being lost.
		p.run(x)
		return
	}
	p.wg.Add(1)
	p.mu.Unlock()
	go func() {
		defer p.wg.Done()
		p.sem <- struct{}{}
		defer func() { <-p.sem }()
		p.run(x)
	}()
}

func (p *deferPool) run(x *deferred) {
	// Callbacks deferred from inside a deferred callback are queued directly,
	// not into the request's collection, which has already been flushed.
	ctx := context.WithValue(x.ctx, deferredKey{}, (*deferredSet)(nil))
	err := func() (err error) {
		defer errors.Recover(&err)
		return x.fn(ctx)
	}()
	if err != nil && p.app.handler != nil {
		p.app.handler.Report(ctx, err)
	}
}

func (p *deferPool) wait(ctx context.Context) error {
	done := make(chan struct{})
	go func() {
		p.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("foundation: waiting for deferred callbacks: %w", ctx.Err())
	}
}

// close stops accepting work (later callbacks run synchronously) and waits
// for the queued callbacks.
func (p *deferPool) close(ctx context.Context) error {
	p.mu.Lock()
	p.closed = true
	p.mu.Unlock()
	return p.wait(ctx)
}
