package concurrency

import (
	"context"
	stderrors "errors"
	"sync/atomic"

	"golang.org/x/sync/errgroup"

	"github.com/samehelhawary/golara-framework/errors"
)

// Task is a unit of work returning a value.
type Task[T any] func(ctx context.Context) (T, error)

type syncKey struct{}

// WithSync returns a ctx in which the package's functions run their tasks
// one after another, in order, instead of concurrently: the equivalent of
// the source framework's sync driver.
func WithSync(ctx context.Context) context.Context { return context.WithValue(ctx, syncKey{}, true) }

func isSync(ctx context.Context) bool { v, _ := ctx.Value(syncKey{}).(bool); return v }

// call runs fn, turning a panic into a *errors.PanicError.
func call[T any](ctx context.Context, fn Task[T]) (v T, err error) {
	defer errors.Recover(&err)
	return fn(ctx)
}

// group runs n jobs with at most limit at a time (no limit when limit <=
// 0). The first error cancels the others' ctx and is returned.
func group(ctx context.Context, limit, n int, job func(ctx context.Context, i int) error) error {
	if isSync(ctx) {
		for i := 0; i < n; i++ {
			if err := job(ctx, i); err != nil {
				return err
			}
		}
		return nil
	}
	g, gctx := errgroup.WithContext(ctx)
	if limit > 0 {
		g.SetLimit(limit)
	}
	for i := 0; i < n; i++ {
		g.Go(func() error { return job(gctx, i) })
	}
	return g.Wait()
}

// Run runs the tasks concurrently and returns their results in the order
// of the tasks. The first error cancels the other tasks' ctx and is
// returned.
func Run[T any](ctx context.Context, tasks ...Task[T]) ([]T, error) {
	out := make([]T, len(tasks))
	err := group(ctx, 0, len(tasks), func(ctx context.Context, i int) error {
		v, err := call(ctx, tasks[i])
		out[i] = v
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// RunMap runs the tasks concurrently and returns their results under the
// tasks' keys, as the source framework maps results to the input array's
// keys.
func RunMap[K comparable, T any](ctx context.Context, tasks map[K]Task[T]) (map[K]T, error) {
	keys := make([]K, 0, len(tasks))
	for k := range tasks {
		keys = append(keys, k)
	}
	vals := make([]T, len(keys))
	err := group(ctx, 0, len(keys), func(ctx context.Context, i int) error {
		v, err := call(ctx, tasks[keys[i]])
		vals[i] = v
		return err
	})
	if err != nil {
		return nil, err
	}
	out := make(map[K]T, len(keys))
	for i, k := range keys {
		out[k] = vals[i]
	}
	return out, nil
}

// All runs the tasks with at most limit at a time (all at once when limit
// <= 0) and returns the first error, which cancels the other tasks' ctx.
func All(ctx context.Context, limit int, tasks ...func(ctx context.Context) error) error {
	return group(ctx, limit, len(tasks), func(ctx context.Context, i int) error {
		_, err := call(ctx, func(ctx context.Context) (struct{}, error) { return struct{}{}, tasks[i](ctx) })
		return err
	})
}

// Map applies fn to every item with at most limit calls at a time (all at
// once when limit <= 0) and returns the results in the items' order.
func Map[In, Out any](ctx context.Context, limit int, items []In, fn func(ctx context.Context, item In) (Out, error)) ([]Out, error) {
	out := make([]Out, len(items))
	err := group(ctx, limit, len(items), func(ctx context.Context, i int) error {
		v, err := call(ctx, func(ctx context.Context) (Out, error) { return fn(ctx, items[i]) })
		out[i] = v
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Run2 runs two tasks of different result types concurrently.
func Run2[A, B any](ctx context.Context, a Task[A], b Task[B]) (ra A, rb B, err error) {
	err = group(ctx, 0, 2, func(ctx context.Context, i int) (err error) {
		switch i {
		case 0:
			ra, err = call(ctx, a)
		case 1:
			rb, err = call(ctx, b)
		}
		return err
	})
	return ra, rb, err
}

// Run3 runs three tasks of different result types concurrently.
func Run3[A, B, C any](ctx context.Context, a Task[A], b Task[B], c Task[C]) (ra A, rb B, rc C, err error) {
	err = group(ctx, 0, 3, func(ctx context.Context, i int) (err error) {
		switch i {
		case 0:
			ra, err = call(ctx, a)
		case 1:
			rb, err = call(ctx, b)
		case 2:
			rc, err = call(ctx, c)
		}
		return err
	})
	return ra, rb, rc, err
}

// Run4 runs four tasks of different result types concurrently.
func Run4[A, B, C, D any](ctx context.Context, a Task[A], b Task[B], c Task[C], d Task[D]) (ra A, rb B, rc C, rd D, err error) {
	err = group(ctx, 0, 4, func(ctx context.Context, i int) (err error) {
		switch i {
		case 0:
			ra, err = call(ctx, a)
		case 1:
			rb, err = call(ctx, b)
		case 2:
			rc, err = call(ctx, c)
		case 3:
			rd, err = call(ctx, d)
		}
		return err
	})
	return ra, rb, rc, rd, err
}

// Run5 runs five tasks of different result types concurrently.
func Run5[A, B, C, D, E any](ctx context.Context, a Task[A], b Task[B], c Task[C], d Task[D], e Task[E]) (ra A, rb B, rc C, rd D, re E, err error) {
	err = group(ctx, 0, 5, func(ctx context.Context, i int) (err error) {
		switch i {
		case 0:
			ra, err = call(ctx, a)
		case 1:
			rb, err = call(ctx, b)
		case 2:
			rc, err = call(ctx, c)
		case 3:
			rd, err = call(ctx, d)
		case 4:
			re, err = call(ctx, e)
		}
		return err
	})
	return ra, rb, rc, rd, re, err
}

// Deferrer schedules a task to run after the current request or command;
// it reports whether it took the task.
type Deferrer func(ctx context.Context, task func(ctx context.Context) error) bool

var deferrer atomic.Pointer[Deferrer]

// SetDeferrer sets how Defer schedules tasks. The foundation package
// installs the application's Defer (its bounded worker pool, run after
// the response); nil restores the default.
func SetDeferrer(d Deferrer) {
	if d == nil {
		deferrer.Store(nil)
		return
	}
	deferrer.Store(&d)
}

// Defer runs the tasks after the current request or command, through the
// application's Defer when there is an application (see SetDeferrer), and
// otherwise at once on new goroutines. The tasks get a ctx that keeps the
// values of ctx but is never cancelled. Without an application, errors
// and panics are dropped; with one, they are reported.
//
// With a ctx from WithSync the tasks run one after another, in order, and
// a failing task does not stop the later ones. Without an application
// they run at once on the calling goroutine. With one they are still
// deferred, as the source framework's sync driver defers them: they wait
// for the end of the request or command and then run, in order, as a
// single deferred callback on the application's pool, and their failures
// are reported together. To run deferred work before a test asserts, wait
// for the pool (the application's WaitDeferred).
func Defer(ctx context.Context, tasks ...func(ctx context.Context) error) {
	if isSync(ctx) && len(tasks) > 1 {
		tasks = []func(ctx context.Context) error{inOrder(tasks)}
	}
	for _, task := range tasks {
		if d := deferrer.Load(); d != nil && (*d)(ctx, task) {
			continue
		}
		dctx := context.WithoutCancel(ctx)
		if isSync(ctx) {
			_, _ = call(dctx, func(ctx context.Context) (struct{}, error) { return struct{}{}, task(ctx) })
			continue
		}
		go func() {
			_, _ = call(dctx, func(ctx context.Context) (struct{}, error) { return struct{}{}, task(ctx) })
		}()
	}
}

// inOrder returns one task that runs tasks one after another. Every task
// runs, whatever the earlier ones did; errors and panics are joined.
func inOrder(tasks []func(ctx context.Context) error) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		var errs []error
		for _, task := range tasks {
			if _, err := call(ctx, func(ctx context.Context) (struct{}, error) { return struct{}{}, task(ctx) }); err != nil {
				errs = append(errs, err)
			}
		}
		return stderrors.Join(errs...)
	}
}
