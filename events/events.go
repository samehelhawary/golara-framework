package events

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/samehelhawary/golara-framework/internal/reflectx"
)

// ErrStop stops a dispatch without an error when a listener returns it:
// the listeners after it do not run. It is the source framework's
// "return false" from a listener.
var ErrStop = errors.New("events: stop propagation")

// Named is implemented by events that have a name for named and wildcard
// listeners. Without it an event's name is its Go type name.
type Named interface {
	EventName() string
}

// ShouldDispatchAfterCommit marks an event that is dispatched only after
// the database transaction in ctx commits, and dropped when it rolls back.
// Outside a transaction it is dispatched at once.
type ShouldDispatchAfterCommit interface {
	ShouldDispatchAfterCommit()
}

// ShouldHandleEventsAfterCommit marks a listener (a Handler) that runs
// only after the database transaction in ctx commits.
type ShouldHandleEventsAfterCommit interface {
	ShouldHandleEventsAfterCommit()
}

// ShouldQueue marks a listener (a Handler) that runs on the queue: the
// dispatcher hands it to the function installed with UseQueue.
type ShouldQueue interface {
	ShouldQueue()
}

// Handler is a listener type: a struct with a Handle method, the source
// framework's listener classes.
type Handler[E any] interface {
	Handle(ctx context.Context, e E) error
}

// Subscriber registers several listeners at once, the source framework's
// event subscribers.
type Subscriber interface {
	Subscribe(d *Dispatcher)
}

// NamedListener handles named events: name is the dispatched name (the
// matching one, for wildcard patterns) and payload what was dispatched
// with it, or the typed event.
type NamedListener func(ctx context.Context, name string, payload any) error

// QueueFunc hands a ShouldQueue listener and its event to the queue.
type QueueFunc func(ctx context.Context, listener, event any) error

// AfterCommitFunc runs fn after the database transaction in ctx commits,
// or at once without a transaction.
type AfterCommitFunc func(ctx context.Context, fn func(ctx context.Context))

var afterCommit atomic.Pointer[AfterCommitFunc]

// UseAfterCommit installs the transaction hook used by after-commit events
// and listeners; the application installs database.AfterCommit. Without
// it they run at once. It is process-wide: not for parallel tests.
func UseAfterCommit(fn AfterCommitFunc) {
	if fn == nil {
		afterCommit.Store(nil)
		return
	}
	afterCommit.Store(&fn)
}

func runAfterCommit(ctx context.Context, fn func(ctx context.Context)) {
	if h := afterCommit.Load(); h != nil {
		(*h)(ctx, fn)
		return
	}
	fn(ctx)
}

// entry is one registered listener. fn is a func(context.Context, E) error
// or a func(context.Context, E) (any, error) for typed listeners.
type entry struct {
	fn    any
	label string
}

// group holds the listeners of one event type.
type group struct {
	entries     []entry
	afterCommit bool // the event type implements ShouldDispatchAfterCommit
	// run invokes the group with an event of the group's type; matched is
	// false when ev has another type.
	run func(ctx context.Context, entries []entry, ev any, halt bool) (resp any, matched, stop bool, err error)
}

// dynEntry is a named, wildcard or interface listener.
type dynEntry struct {
	pattern string // named and wildcard listeners
	key     any    // interface listeners: the interface's key
	label   string
	named   func(ctx context.Context, name string, payload any) (any, error)
	iface   func(ctx context.Context, ev any) (resp any, matched bool, err error)
}

type table struct {
	typed     map[any]*group
	named     map[string][]dynEntry
	wildcards []dynEntry
	ifaces    []dynEntry
}

func (t *table) dynamic() bool {
	return len(t.named) > 0 || len(t.wildcards) > 0 || len(t.ifaces) > 0
}

// Dispatcher holds listeners and dispatches events to them. Registration
// is safe at any time, including from a listener (the new listener runs
// from the next dispatch on); dispatch reads the listener table without
// locks. The zero value is not usable: use New.
type Dispatcher struct {
	mu        sync.Mutex
	tab       atomic.Pointer[table]
	pushed    map[string][]any
	fake      atomic.Pointer[EventFake]
	deferring atomic.Int32
	queue     atomic.Pointer[QueueFunc]
	report    atomic.Pointer[func(context.Context, error)]
	broadcast atomic.Pointer[broadcastHook]
}

// New returns an empty dispatcher.
func New() *Dispatcher {
	d := &Dispatcher{pushed: map[string][]any{}}
	d.tab.Store(&table{typed: map[any]*group{}, named: map[string][]dynEntry{}})
	return d
}

// UseQueue installs the function that queues ShouldQueue listeners. The
// queue package installs it; without it they run synchronously.
func (d *Dispatcher) UseQueue(fn QueueFunc) {
	if fn == nil {
		d.queue.Store(nil)
		return
	}
	d.queue.Store(&fn)
}

// ReportTo sets where errors go that no caller can receive: those of
// listeners run after a transaction commits. The default logs them with
// slog.
func (d *Dispatcher) ReportTo(fn func(ctx context.Context, err error)) {
	if fn == nil {
		d.report.Store(nil)
		return
	}
	d.report.Store(&fn)
}

func (d *Dispatcher) reportErr(ctx context.Context, err error) {
	if err == nil {
		return
	}
	if r := d.report.Load(); r != nil {
		(*r)(ctx, err)
		return
	}
	slog.ErrorContext(ctx, "events: listener failed", "error", err)
}

// update applies fn to a copy of the listener table.
func (d *Dispatcher) update(fn func(t *table)) {
	d.mu.Lock()
	defer d.mu.Unlock()
	old := d.tab.Load()
	t := &table{
		typed:     make(map[any]*group, len(old.typed)),
		named:     make(map[string][]dynEntry, len(old.named)),
		wildcards: old.wildcards[:len(old.wildcards):len(old.wildcards)],
		ifaces:    old.ifaces[:len(old.ifaces):len(old.ifaces)],
	}
	for k, g := range old.typed {
		t.typed[k] = g
	}
	for k, v := range old.named {
		t.named[k] = v
	}
	fn(t)
	d.tab.Store(t)
}

// typeKey is the comparable key of E: a typed nil pointer, distinct for
// every type, built without allocation or reflection.
func typeKey[E any]() any { return (*E)(nil) }

// isInterface reports whether E is an interface type.
func isInterface[E any]() bool {
	var zero E
	return any(zero) == nil
}

func label(v any) string { return fmt.Sprintf("%T", v) }

// Listen registers fn for events of type E. When E is an interface type,
// fn runs for every event that implements it.
func Listen[E any](d *Dispatcher, fn func(ctx context.Context, e E) error) {
	add[E](d, fn, "func")
}

// Respond registers a listener that returns a response, for Until. In a
// plain dispatch the response is ignored.
func Respond[E, R any](d *Dispatcher, fn func(ctx context.Context, e E) (R, error)) {
	add[E](d, func(ctx context.Context, e E) (any, error) {
		r, err := fn(ctx, e)
		return r, err
	}, "func")
}

// ListenHandler registers a listener type. A handler that implements
// ShouldHandleEventsAfterCommit runs after the transaction in ctx commits;
// one that implements ShouldQueue goes to the queue (see UseQueue).
func ListenHandler[E any](d *Dispatcher, h Handler[E]) {
	add[E](d, handlerFunc(d, h), label(h))
}

// ListenLazy registers a listener type created on its first event, the
// source framework's lazily resolved listener classes.
func ListenLazy[E any](d *Dispatcher, newHandler func() Handler[E]) {
	var (
		once sync.Once
		fn   func(context.Context, E) error
	)
	add[E](d, func(ctx context.Context, e E) error {
		once.Do(func() { fn = handlerFunc(d, newHandler()) })
		return fn(ctx, e)
	}, "lazy")
}

func handlerFunc[E any](d *Dispatcher, h Handler[E]) func(context.Context, E) error {
	fn := h.Handle
	if _, ok := h.(ShouldQueue); ok {
		inner := fn
		fn = func(ctx context.Context, e E) error {
			if q := d.queue.Load(); q != nil {
				return (*q)(ctx, h, e)
			}
			return inner(ctx, e)
		}
	}
	if _, ok := h.(ShouldHandleEventsAfterCommit); ok {
		inner := fn
		fn = func(ctx context.Context, e E) error {
			runAfterCommit(ctx, func(ctx context.Context) { d.reportErr(ctx, inner(ctx, e)) })
			return nil
		}
	}
	return fn
}

func add[E any](d *Dispatcher, fn any, lbl string) {
	if isInterface[E]() {
		var call func(ctx context.Context, ev any) (any, bool, error)
		switch f := fn.(type) {
		case func(context.Context, E) error:
			call = func(ctx context.Context, ev any) (any, bool, error) {
				e, ok := ev.(E)
				if !ok {
					return nil, false, nil
				}
				return nil, true, f(ctx, e)
			}
		case func(context.Context, E) (any, error):
			call = func(ctx context.Context, ev any) (any, bool, error) {
				e, ok := ev.(E)
				if !ok {
					return nil, false, nil
				}
				r, err := f(ctx, e)
				return r, true, err
			}
		}
		d.update(func(t *table) {
			t.ifaces = append(t.ifaces, dynEntry{key: typeKey[E](), label: lbl, iface: call})
		})
		return
	}
	d.update(func(t *table) {
		k := typeKey[E]()
		g := &group{run: runGroupAny[E]}
		if old := t.typed[k]; old != nil {
			g.entries = old.entries[:len(old.entries):len(old.entries)]
		}
		var zero E
		_, g.afterCommit = any(zero).(ShouldDispatchAfterCommit)
		g.entries = append(g.entries, entry{fn: fn, label: lbl})
		t.typed[k] = g
	})
}

// ListenName registers fn for a named event, or for every name matching
// pattern when it contains "*" (a wildcard listener). Typed events are
// seen under their name (see Named).
func ListenName(d *Dispatcher, pattern string, fn NamedListener) {
	addNamed(d, pattern, func(ctx context.Context, name string, payload any) (any, error) {
		return nil, fn(ctx, name, payload)
	})
}

// RespondName is ListenName for a listener that returns a response, for
// UntilName and Until.
func RespondName(d *Dispatcher, pattern string, fn func(ctx context.Context, name string, payload any) (any, error)) {
	addNamed(d, pattern, fn)
}

func addNamed(d *Dispatcher, pattern string, fn func(ctx context.Context, name string, payload any) (any, error)) {
	e := dynEntry{pattern: pattern, label: "func", named: fn}
	d.update(func(t *table) {
		if strings.Contains(pattern, "*") {
			t.wildcards = append(t.wildcards, e)
			return
		}
		list := t.named[pattern]
		t.named[pattern] = append(list[:len(list):len(list)], e)
	})
}

// Subscribe registers the listeners of each subscriber.
func (d *Dispatcher) Subscribe(subs ...Subscriber) {
	for _, s := range subs {
		s.Subscribe(d)
	}
}

// Forget removes the listeners of E (of the interface E, for an interface
// type).
func Forget[E any](d *Dispatcher) {
	k := typeKey[E]()
	d.update(func(t *table) {
		delete(t.typed, k)
		var keep []dynEntry
		for _, e := range t.ifaces {
			if e.key != k {
				keep = append(keep, e)
			}
		}
		t.ifaces = keep
	})
}

// ForgetName removes the listeners of a name, or of a wildcard pattern.
func (d *Dispatcher) ForgetName(pattern string) {
	d.update(func(t *table) {
		if !strings.Contains(pattern, "*") {
			delete(t.named, pattern)
			return
		}
		var keep []dynEntry
		for _, e := range t.wildcards {
			if e.pattern != pattern {
				keep = append(keep, e)
			}
		}
		t.wildcards = keep
	})
}

// HasListeners reports whether E has listeners of its own.
func HasListeners[E any](d *Dispatcher) bool {
	t := d.tab.Load()
	if g := t.typed[typeKey[E]()]; g != nil && len(g.entries) > 0 {
		return true
	}
	k := typeKey[E]()
	for _, e := range t.ifaces {
		if e.key == k {
			return true
		}
	}
	return false
}

// Listening reports whether dispatching an E to d can reach anything: E's
// own or interface listeners, named or wildcard listeners, a fake or a
// deferral. Code that dispatches framework events checks it before
// building an event that allocates, so nobody pays when nobody listens.
func Listening[E any](d *Dispatcher) bool {
	if d == nil {
		return false
	}
	t := d.tab.Load()
	if g := t.typed[typeKey[E]()]; g != nil && len(g.entries) > 0 {
		return true
	}
	return t.dynamic() || d.fake.Load() != nil || d.deferring.Load() > 0
}

// HasNamedListeners reports whether d has any named or wildcard listener,
// a fake or a deferral: whether dispatching some name can reach anything.
// Code that dispatches named framework events (such as Strata's
// "eloquent.created: models.User") checks it before building the name.
func (d *Dispatcher) HasNamedListeners() bool {
	if d == nil {
		return false
	}
	t := d.tab.Load()
	return len(t.named) > 0 || len(t.wildcards) > 0 || d.fake.Load() != nil || d.deferring.Load() > 0
}

// HasListenersName reports whether name has listeners, its own or
// wildcard ones.
func (d *Dispatcher) HasListenersName(name string) bool {
	t := d.tab.Load()
	if len(t.named[name]) > 0 {
		return true
	}
	for _, e := range t.wildcards {
		if e.pattern == name {
			return true
		}
	}
	return d.HasWildcardListeners(name)
}

// HasWildcardListeners reports whether a wildcard listener matches name.
func (d *Dispatcher) HasWildcardListeners(name string) bool {
	for _, e := range d.tab.Load().wildcards {
		if Match(e.pattern, name) {
			return true
		}
	}
	return false
}

// Listeners returns the labels of E's listeners in order: the handler's
// type for ListenHandler ("*listeners.SendMail"), "func" for functions
// and "lazy" for ListenLazy.
func Listeners[E any](d *Dispatcher) []string {
	t := d.tab.Load()
	var out []string
	if g := t.typed[typeKey[E]()]; g != nil {
		for _, e := range g.entries {
			out = append(out, e.label)
		}
	}
	k := typeKey[E]()
	for _, e := range t.ifaces {
		if e.key == k {
			out = append(out, e.label)
		}
	}
	return out
}

// Match reports whether name matches pattern, where "*" matches any run
// of characters (the source framework's Str::is).
func Match(pattern, name string) bool {
	if !strings.Contains(pattern, "*") {
		return pattern == name
	}
	parts := strings.Split(pattern, "*")
	if !strings.HasPrefix(name, parts[0]) {
		return false
	}
	name = name[len(parts[0]):]
	last := parts[len(parts)-1]
	for _, p := range parts[1 : len(parts)-1] {
		i := strings.Index(name, p)
		if i < 0 {
			return false
		}
		name = name[i+len(p):]
	}
	return strings.HasSuffix(name, last)
}

// isNilResponse reports whether a listener's response counts as none.
func isNilResponse(v any) bool { return reflectx.IsNil(v) }
