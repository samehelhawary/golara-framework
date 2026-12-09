package pipeline

import "context"

// Next continues the pipeline with the given value.
type Next[T any] func(ctx context.Context, v T) (T, error)

// Stage is one step of a pipeline. Call next to continue; return without
// calling it to stop the chain.
type Stage[T any] func(ctx context.Context, v T, next Next[T]) (T, error)

// Pipeline holds an ordered list of stages. Build it, then run it with Then
// or ThenReturn. A Pipeline may be run many times; it is not safe to modify
// one while it is running in another goroutine.
type Pipeline[T any] struct {
	stages  []Stage[T]
	finally []func(ctx context.Context, v T, err error)
}

// New returns an empty pipeline.
func New[T any]() *Pipeline[T] { return &Pipeline[T]{} }

// Through replaces the stages with the given ones.
func (p *Pipeline[T]) Through(stages ...Stage[T]) *Pipeline[T] {
	p.stages = append(p.stages[:0:0], stages...)
	return p
}

// Pipe appends stages after the existing ones.
func (p *Pipeline[T]) Pipe(stages ...Stage[T]) *Pipeline[T] {
	p.stages = append(p.stages, stages...)
	return p
}

// When calls fn with the pipeline when cond is true, so stages can be added
// conditionally while keeping the chain fluent.
func (p *Pipeline[T]) When(cond bool, fn func(p *Pipeline[T])) *Pipeline[T] {
	if cond {
		fn(p)
	}
	return p
}

// Unless calls fn with the pipeline when cond is false.
func (p *Pipeline[T]) Unless(cond bool, fn func(p *Pipeline[T])) *Pipeline[T] {
	return p.When(!cond, fn)
}

// Finally registers a callback that runs after the pipeline finishes,
// whether it completed, stopped early, failed, or panicked. It receives the
// value the pipeline started with and the resulting error. Callbacks run in
// the order they were added.
func (p *Pipeline[T]) Finally(fn func(ctx context.Context, v T, err error)) *Pipeline[T] {
	p.finally = append(p.finally, fn)
	return p
}

// Then runs v through the stages and then through destination.
func (p *Pipeline[T]) Then(ctx context.Context, v T, destination Next[T]) (out T, err error) {
	if len(p.finally) > 0 {
		defer func() {
			r := recover()
			for _, fn := range p.finally {
				fn(ctx, v, err)
			}
			if r != nil {
				panic(r)
			}
		}()
	}
	return p.chain(destination)(ctx, v)
}

// ThenReturn runs v through the stages and returns the value the last stage
// passed on.
func (p *Pipeline[T]) ThenReturn(ctx context.Context, v T) (T, error) {
	return p.Then(ctx, v, func(_ context.Context, v T) (T, error) { return v, nil })
}

// chain composes the stages around destination, first stage outermost.
func (p *Pipeline[T]) chain(destination Next[T]) Next[T] {
	next := destination
	for i := len(p.stages) - 1; i >= 0; i-- {
		stage, inner := p.stages[i], next
		next = func(ctx context.Context, v T) (T, error) { return stage(ctx, v, inner) }
	}
	return next
}
