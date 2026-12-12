package events

import (
	"context"
	"slices"
	"sync"

	"github.com/samehelhawary/golara-framework/support"
)

// TB is the part of testing.TB the fakes and assertions use.
type TB = support.TB

// Record is one event a fake recorded: Event is the typed event, or the
// payload of a named one.
type Record struct {
	Name  string
	Event any
}

// EventFake records the events dispatched through a faked dispatcher
// instead of running their listeners, the source framework's EventFake.
type EventFake struct {
	d      *Dispatcher
	only   []Selector
	except []Selector
	mu     sync.Mutex
	recs   []Record
}

// FakeOption narrows what a fake intercepts.
type FakeOption func(f *EventFake)

// FakeOnly fakes just the selected events; the others reach their listeners.
func FakeOnly(sel ...Selector) FakeOption {
	return func(f *EventFake) { f.only = append(f.only, sel...) }
}

// FakeExcept fakes every event but the selected ones.
func FakeExcept(sel ...Selector) FakeOption {
	return func(f *EventFake) { f.except = append(f.except, sel...) }
}

// Fake makes d (the default dispatcher when nil) record its events instead
// of dispatching them, until the test ends. Listeners stay registered, so
// AssertListening can check them.
func Fake(t TB, d *Dispatcher, opts ...FakeOption) *EventFake {
	t.Helper()
	if d == nil {
		d = Default()
	}
	f := &EventFake{d: d}
	for _, o := range opts {
		o(f)
	}
	prev := d.fake.Swap(f)
	t.Cleanup(func() { d.fake.Store(prev) })
	return f
}

// Dispatcher returns the faked dispatcher.
func (f *EventFake) Dispatcher() *Dispatcher { return f.d }

func (f *EventFake) fakes(ev any, name func() string) bool {
	if len(f.only) > 0 && !matchAny(f.only, ev, name) {
		return false
	}
	return !matchAny(f.except, ev, name)
}

func (f *EventFake) record(name string, ev any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.recs = append(f.recs, Record{Name: name, Event: ev})
}

// Records returns everything recorded, in order.
func (f *EventFake) Records() []Record {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.recs)
}

// Dispatched returns the recorded events of type E for which every pred
// holds.
func Dispatched[E any](f *EventFake, pred ...func(E) bool) []E {
	var out []E
next:
	for _, r := range f.Records() {
		e, ok := r.Event.(E)
		if !ok {
			continue
		}
		for _, p := range pred {
			if !p(e) {
				continue next
			}
		}
		out = append(out, e)
	}
	return out
}

func typeName[E any]() string { return label((*E)(nil))[1:] }

// AssertDispatched checks that an event of type E (matching every pred)
// was dispatched.
func AssertDispatched[E any](t TB, f *EventFake, pred ...func(E) bool) {
	t.Helper()
	if len(Dispatched(f, pred...)) == 0 {
		t.Errorf("events: the expected [%s] event was not dispatched", typeName[E]())
	}
}

// AssertDispatchedTimes checks that events of type E (matching every pred)
// were dispatched n times.
func AssertDispatchedTimes[E any](t TB, f *EventFake, n int, pred ...func(E) bool) {
	t.Helper()
	if got := len(Dispatched(f, pred...)); got != n {
		t.Errorf("events: the expected [%s] event was dispatched %d times instead of %d times", typeName[E](), got, n)
	}
}

// AssertDispatchedOnce checks that an event of type E was dispatched
// exactly once.
func AssertDispatchedOnce[E any](t TB, f *EventFake) {
	t.Helper()
	AssertDispatchedTimes[E](t, f, 1)
}

// AssertNotDispatched checks that no event of type E (matching every pred)
// was dispatched.
func AssertNotDispatched[E any](t TB, f *EventFake, pred ...func(E) bool) {
	t.Helper()
	if got := len(Dispatched(f, pred...)); got != 0 {
		t.Errorf("events: the unexpected [%s] event was dispatched %d times", typeName[E](), got)
	}
}

// AssertNothingDispatched checks that no event was recorded.
func (f *EventFake) AssertNothingDispatched(t TB) {
	t.Helper()
	if recs := f.Records(); len(recs) > 0 {
		names := make([]string, len(recs))
		for i, r := range recs {
			names[i] = r.Name
		}
		t.Errorf("events: %d unexpected events were dispatched: %v", len(recs), names)
	}
}

// DispatchedName returns the payloads recorded under name.
func (f *EventFake) DispatchedName(name string) []any {
	var out []any
	for _, r := range f.Records() {
		if r.Name == name {
			out = append(out, r.Event)
		}
	}
	return out
}

// AssertDispatchedName checks that an event named name was dispatched,
// times times when given.
func (f *EventFake) AssertDispatchedName(t TB, name string, times ...int) {
	t.Helper()
	got := len(f.DispatchedName(name))
	switch {
	case len(times) > 0 && got != times[0]:
		t.Errorf("events: the expected [%s] event was dispatched %d times instead of %d times", name, got, times[0])
	case len(times) == 0 && got == 0:
		t.Errorf("events: the expected [%s] event was not dispatched", name)
	}
}

// AssertNotDispatchedName checks that no event named name was dispatched.
func (f *EventFake) AssertNotDispatchedName(t TB, name string) {
	t.Helper()
	if got := len(f.DispatchedName(name)); got > 0 {
		t.Errorf("events: the unexpected [%s] event was dispatched %d times", name, got)
	}
}

// AssertListening checks that E has a listener labelled listener: a
// handler's type as %T prints it ("*listeners.SendMail"), "func" or
// "lazy".
func AssertListening[E any](t TB, f *EventFake, listener string) {
	t.Helper()
	if !slices.Contains(Listeners[E](f.d), listener) {
		t.Errorf("events: event [%s] does not have the [%s] listener attached to it", typeName[E](), listener)
	}
}

// Context returns ctx with the faked dispatcher, for code that uses the
// package functions.
func (f *EventFake) Context(ctx context.Context) context.Context { return WithDispatcher(ctx, f.d) }
