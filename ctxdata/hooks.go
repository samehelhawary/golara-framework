package ctxdata

import (
	"context"
	"sync"
)

// Entry is one context value, as Export returns them and Import takes
// them: in insertion order.
type Entry struct {
	Key   string
	Value any
}

// hooks are the dehydrating and hydrated callbacks.
var hooks struct {
	mu          sync.RWMutex
	dehydrating []func(ctx context.Context) context.Context
	hydrated    []func(ctx context.Context) context.Context
}

// Dehydrating registers fn to run when the context is dehydrated for a
// queued job (the source framework's Context::dehydrating): fn receives
// a ctx holding the data and returns the ctx whose data is carried. What
// fn adds or forgets changes only the carried data, not the caller's
// context. Callbacks are process-wide: register them at boot, not in
// parallel tests.
func Dehydrating(fn func(ctx context.Context) context.Context) {
	hooks.mu.Lock()
	hooks.dehydrating = append(hooks.dehydrating, fn)
	hooks.mu.Unlock()
}

// Hydrated registers fn to run after the context is hydrated from a
// queued job (the source framework's Context::hydrated): fn receives the
// ctx holding the restored data and returns the ctx the job runs with.
// Callbacks are process-wide: register them at boot, not in parallel
// tests.
func Hydrated(fn func(ctx context.Context) context.Context) {
	hooks.mu.Lock()
	hooks.hydrated = append(hooks.hydrated, fn)
	hooks.mu.Unlock()
}

// ResetHooks removes the Dehydrating and Hydrated callbacks, for tests.
func ResetHooks() {
	hooks.mu.Lock()
	hooks.dehydrating, hooks.hydrated = nil, nil
	hooks.mu.Unlock()
}

func runHooks(ctx context.Context, dehydrating bool) context.Context {
	hooks.mu.RLock()
	fns := hooks.hydrated
	if dehydrating {
		fns = hooks.dehydrating
	}
	hooks.mu.RUnlock()
	for _, fn := range fns {
		if next := fn(ctx); next != nil {
			ctx = next
		}
	}
	return ctx
}

// Export returns the visible and hidden data to carry into a queued job,
// after the Dehydrating callbacks ran on a copy (the source framework's
// dehydrate). It returns nil slices when there is no data.
func Export(ctx context.Context) (data, hidden []Entry) {
	s := load(runHooks(ctx, true))
	return entries(s.vis), entries(s.hid)
}

func entries(es []entry) []Entry {
	if len(es) == 0 {
		return nil
	}
	out := make([]Entry, len(es))
	for i, e := range es {
		out[i] = Entry{e.key, e.val}
	}
	return out
}

// Import returns ctx with its data replaced by data and hidden, then
// runs the Hydrated callbacks (the source framework's hydrate, which
// flushes the context first). Nil slices hydrate an empty context, and
// the callbacks still run.
func Import(ctx context.Context, data, hidden []Entry) context.Context {
	s := &store{}
	for _, e := range data {
		s.vis = set(s.vis, e.Key, e.Value)
	}
	for _, e := range hidden {
		s.hid = set(s.hid, e.Key, e.Value)
	}
	return runHooks(with(ctx, s), false)
}
