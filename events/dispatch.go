package events

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
)

// DispatchTo dispatches e to the listeners of d: E's own listeners, then
// named and wildcard listeners of its name, then interface listeners.
// The first error stops the dispatch and is returned; ErrStop stops it
// without an error.
func DispatchTo[E any](ctx context.Context, d *Dispatcher, e E) error {
	_, err := dispatchT(ctx, d, e, false)
	return err
}

// Dispatch dispatches e through the dispatcher of ctx, or the default one.
func Dispatch[E any](ctx context.Context, e E) error {
	return DispatchTo(ctx, From(ctx), e)
}

// Until dispatches e and returns the first non-nil response of a
// listener registered with Respond or RespondName; the listeners after it
// do not run. found is false when no listener responded. A response that
// is not an R is an error.
func Until[R, E any](ctx context.Context, d *Dispatcher, e E) (r R, found bool, err error) {
	resp, err := dispatchT(ctx, d, e, true)
	return response[R](resp, err)
}

// DispatchName dispatches a named event to the listeners of the name and
// the matching wildcard listeners.
func (d *Dispatcher) DispatchName(ctx context.Context, name string, payload any) error {
	_, err := d.dispatchName(ctx, name, payload, false)
	return err
}

// UntilName dispatches a named event and returns the first non-nil
// response (see Until).
func UntilName[R any](ctx context.Context, d *Dispatcher, name string, payload any) (r R, found bool, err error) {
	resp, err := d.dispatchName(ctx, name, payload, true)
	return response[R](resp, err)
}

// DispatchName dispatches a named event through the dispatcher of ctx, or
// the default one.
func DispatchName(ctx context.Context, name string, payload any) error {
	return From(ctx).DispatchName(ctx, name, payload)
}

// Dispatch dispatches an event whose static type is not known (any or an
// interface). It finds the event's listeners by trying every registered
// event type, so DispatchTo is faster.
func (d *Dispatcher) Dispatch(ctx context.Context, e any) error {
	_, err := d.dispatchValue(ctx, e, nil, true, false)
	return err
}

func response[R any](resp any, err error) (r R, found bool, _ error) {
	if err != nil || resp == nil {
		return r, false, err
	}
	v, ok := resp.(R)
	if !ok {
		return r, true, fmt.Errorf("events: response %T is not a %T", resp, r)
	}
	return v, true, nil
}

func dispatchT[E any](ctx context.Context, d *Dispatcher, e E, halt bool) (any, error) {
	if isInterface[E]() {
		return d.dispatchValue(ctx, any(e), nil, true, halt)
	}
	t := d.tab.Load()
	g := t.typed[typeKey[E]()]
	if t.dynamic() || d.fake.Load() != nil || d.deferring.Load() > 0 || (g != nil && g.afterCommit) || broadcasts[E](d) {
		return d.dispatchValue(ctx, any(e), g, false, halt)
	}
	if g == nil {
		return nil, nil
	}
	resp, _, err := runGroup(ctx, g.entries, e, halt)
	return resp, err
}

// runGroup calls typed listeners in order. stop reports that a listener
// stopped the dispatch (an error, ErrStop or a halting response).
func runGroup[E any](ctx context.Context, entries []entry, e E, halt bool) (resp any, stop bool, err error) {
	for _, en := range entries {
		var r any
		switch f := en.fn.(type) {
		case func(context.Context, E) error:
			err = f(ctx, e)
		case func(context.Context, E) (any, error):
			r, err = f(ctx, e)
		}
		if err != nil {
			if errors.Is(err, ErrStop) {
				return nil, true, nil
			}
			return nil, true, err
		}
		if halt && !isNilResponse(r) {
			return r, true, nil
		}
	}
	return nil, false, nil
}

func runGroupAny[E any](ctx context.Context, entries []entry, ev any, halt bool) (any, bool, bool, error) {
	e, ok := ev.(E)
	if !ok {
		return nil, false, false, nil
	}
	resp, stop, err := runGroup(ctx, entries, e, halt)
	return resp, true, stop, err
}

// nameOf is the name named and wildcard listeners see a typed event under.
func nameOf(ev any) string {
	if n, ok := ev.(Named); ok {
		return n.EventName()
	}
	return label(ev)
}

// dispatchValue is the general path: fakes, deferral, after-commit events,
// and named, wildcard and interface listeners. g is the event's group when
// known; lookup asks to find it among all groups.
func (d *Dispatcher) dispatchValue(ctx context.Context, ev any, g *group, lookup, halt bool) (any, error) {
	name := ""
	nameFn := func() string {
		if name == "" {
			name = nameOf(ev)
		}
		return name
	}
	if f := d.fake.Load(); f != nil && f.fakes(ev, nameFn) {
		record := func(context.Context) { f.record(nameFn(), ev) }
		if _, ok := ev.(ShouldDispatchAfterCommit); ok {
			runAfterCommit(ctx, record)
		} else {
			record(ctx)
		}
		return nil, nil
	}
	if d.deferred(ctx, ev, nameFn, func(ctx context.Context) error {
		_, err := d.dispatchValue(ctx, ev, g, lookup, halt)
		return err
	}) {
		return nil, nil
	}
	if _, ok := ev.(ShouldDispatchAfterCommit); ok && !inCommit(ctx) {
		runAfterCommit(ctx, func(ctx context.Context) {
			_, err := d.invoke(withCommit(ctx), ev, g, lookup, halt, nameFn)
			d.reportErr(ctx, err)
		})
		return nil, nil
	}
	return d.invoke(ctx, ev, g, lookup, halt, nameFn)
}

func (d *Dispatcher) invoke(ctx context.Context, ev any, g *group, lookup, halt bool, nameFn func() string) (any, error) {
	// As in the source framework, a broadcast event is handed to
	// broadcasting before its listeners run.
	if h := d.broadcast.Load(); h != nil && h.match(ev) {
		if err := h.fn(ctx, ev); err != nil {
			return nil, err
		}
	}
	t := d.tab.Load()
	if g == nil && lookup {
		for _, cand := range t.typed {
			resp, matched, stop, err := cand.run(ctx, cand.entries, ev, halt)
			if matched {
				if stop {
					return resp, err
				}
				break
			}
		}
	} else if g != nil {
		if resp, _, stop, err := g.run(ctx, g.entries, ev, halt); stop {
			return resp, err
		}
	}
	if len(t.named) > 0 || len(t.wildcards) > 0 {
		if resp, stop, err := runNamed(ctx, t, nameFn(), ev, halt); stop {
			return resp, err
		}
	}
	for _, e := range t.ifaces {
		resp, matched, err := e.iface(ctx, ev)
		if !matched {
			continue
		}
		if resp, stop, err := outcome(resp, err, halt); stop {
			return resp, err
		}
	}
	return nil, nil
}

func outcome(resp any, err error, halt bool) (any, bool, error) {
	if err != nil {
		if errors.Is(err, ErrStop) {
			return nil, true, nil
		}
		return nil, true, err
	}
	if halt && !isNilResponse(resp) {
		return resp, true, nil
	}
	return nil, false, nil
}

func runNamed(ctx context.Context, t *table, name string, payload any, halt bool) (any, bool, error) {
	for _, e := range t.named[name] {
		r, err := e.named(ctx, name, payload)
		if resp, stop, err := outcome(r, err, halt); stop {
			return resp, true, err
		}
	}
	for _, e := range t.wildcards {
		if !Match(e.pattern, name) {
			continue
		}
		r, err := e.named(ctx, name, payload)
		if resp, stop, err := outcome(r, err, halt); stop {
			return resp, true, err
		}
	}
	return nil, false, nil
}

func (d *Dispatcher) dispatchName(ctx context.Context, name string, payload any, halt bool) (any, error) {
	nameFn := func() string { return name }
	if f := d.fake.Load(); f != nil && f.fakes(nil, nameFn) {
		f.record(name, payload)
		return nil, nil
	}
	if d.deferred(ctx, nil, nameFn, func(ctx context.Context) error {
		_, err := d.dispatchName(ctx, name, payload, halt)
		return err
	}) {
		return nil, nil
	}
	resp, _, err := runNamed(ctx, d.tab.Load(), name, payload, halt)
	return resp, err
}

type commitKey struct{}

// inCommit reports whether ctx is the dispatch of an after-commit event
// that already waited for the commit.
func inCommit(ctx context.Context) bool { return ctx.Value(commitKey{}) != nil }

func withCommit(ctx context.Context) context.Context {
	return context.WithValue(ctx, commitKey{}, true)
}

// Push queues a named event payload for Flush.
func (d *Dispatcher) Push(name string, payload any) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.pushed[name] = append(d.pushed[name], payload)
}

// Flush dispatches the payloads pushed for name. As in the source
// framework they stay pushed until ForgetPushed.
func (d *Dispatcher) Flush(ctx context.Context, name string) error {
	d.mu.Lock()
	payloads := append([]any(nil), d.pushed[name]...)
	d.mu.Unlock()
	for _, p := range payloads {
		if err := d.DispatchName(ctx, name, p); err != nil {
			return err
		}
	}
	return nil
}

// ForgetPushed drops every pushed payload.
func (d *Dispatcher) ForgetPushed() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.pushed = map[string][]any{}
}

type dispatcherKey struct{}

var def atomic.Pointer[Dispatcher]

func init() { def.Store(New()) }

// SetDefault makes d the default dispatcher of the package functions; the
// application sets it at boot. It is process-wide: not for parallel tests.
func SetDefault(d *Dispatcher) {
	if d == nil {
		d = New()
	}
	def.Store(d)
}

// Use is SetDefault.
//
// Deprecated: use SetDefault, as in log/slog. Use will be removed in 1.0.
func Use(d *Dispatcher) { SetDefault(d) }

// Default returns the default dispatcher.
func Default() *Dispatcher { return def.Load() }

// WithDispatcher returns ctx carrying d for the package functions.
func WithDispatcher(ctx context.Context, d *Dispatcher) context.Context {
	return context.WithValue(ctx, dispatcherKey{}, d)
}

// From returns the dispatcher in ctx, else the default one.
func From(ctx context.Context) *Dispatcher {
	if ctx != nil {
		if d, ok := ctx.Value(dispatcherKey{}).(*Dispatcher); ok && d != nil {
			return d
		}
	}
	return Default()
}
