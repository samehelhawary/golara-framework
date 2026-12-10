package events

import (
	"context"
	"sync"
)

// Selector picks events by type or name, for Defer and Fake.
type Selector struct {
	match func(ev any, name func() string) bool
}

// Type selects events of type E (implementing E, for an interface type).
func Type[E any]() Selector {
	return Selector{match: func(ev any, _ func() string) bool {
		_, ok := ev.(E)
		return ok
	}}
}

// Name selects events by name, or by a wildcard pattern ("orders.*").
// Typed events are matched under their name (see Named).
func Name(pattern string) Selector {
	return Selector{match: func(_ any, name func() string) bool { return Match(pattern, name()) }}
}

// Where selects typed events of type E for which fn returns true.
func Where[E any](fn func(E) bool) Selector {
	return Selector{match: func(ev any, _ func() string) bool {
		e, ok := ev.(E)
		return ok && fn(e)
	}}
}

func matchAny(sel []Selector, ev any, name func() string) bool {
	for _, s := range sel {
		if s.match(ev, name) {
			return true
		}
	}
	return false
}

type deferKey struct{}

// deferral is the state of one Defer call, carried in ctx.
type deferral struct {
	d     *Dispatcher
	off   bool // replaying: nothing is deferred
	only  []Selector
	outer *deferral
	mu    sync.Mutex
	queue []func() error
}

func (x *deferral) nearest(d *Dispatcher) *deferral {
	for ; x != nil; x = x.outer {
		if x.d == d {
			return x
		}
	}
	return nil
}

// Defer runs fn and holds back the events it dispatches through d with
// the ctx it receives, then dispatches them in order once fn returns. With
// selectors only the matching events are held back. When fn fails the
// held events are dropped and its error returned; otherwise the first
// error of a held event's listeners is. A nested Defer replaces
// the outer one's selection and dispatches its events when it returns.
func (d *Dispatcher) Defer(ctx context.Context, fn func(ctx context.Context) error, only ...Selector) error {
	outer, _ := ctx.Value(deferKey{}).(*deferral)
	x := &deferral{d: d, only: only, outer: outer}
	d.deferring.Add(1)
	err := func() error {
		defer d.deferring.Add(-1)
		return fn(context.WithValue(ctx, deferKey{}, x))
	}()
	x.mu.Lock()
	queue := x.queue
	x.queue = nil
	x.mu.Unlock()
	if err != nil {
		return err
	}
	for _, replay := range queue {
		if err := replay(); err != nil {
			return err
		}
	}
	return nil
}

// deferred holds back an event when a Defer in ctx selects it. replay
// dispatches it later.
func (d *Dispatcher) deferred(ctx context.Context, ev any, name func() string, replay func(ctx context.Context) error) bool {
	if d.deferring.Load() == 0 {
		return false
	}
	top, _ := ctx.Value(deferKey{}).(*deferral)
	x := top.nearest(d)
	if x == nil || x.off || (len(x.only) > 0 && !matchAny(x.only, ev, name)) {
		return false
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	x.queue = append(x.queue, func() error {
		return replay(context.WithValue(ctx, deferKey{}, &deferral{d: d, off: true, outer: top}))
	})
	return true
}
