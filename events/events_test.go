package events

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
)

type orderShipped struct{ ID int }

type userCreated struct{ Name string }

func (userCreated) EventName() string { return "users.created" }

type shippable interface{ Shippable() int }

func (o orderShipped) Shippable() int { return o.ID }

type log struct {
	mu  sync.Mutex
	got []string
}

func (l *log) add(s string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.got = append(l.got, s)
}

func (l *log) list() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.got)
}

func (l *log) want(t *testing.T, want ...string) {
	t.Helper()
	if got := l.list(); !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

var ctx = context.Background()

// Source: EventsDispatcherTest::testBasicEventExecution, testEventClassesArePayload, testClassesWork
func TestDispatchTyped(t *testing.T) {
	d := New()
	var l log
	Listen(d, func(_ context.Context, e orderShipped) error { l.add(fmt.Sprint("a", e.ID)); return nil })
	Listen(d, func(_ context.Context, e orderShipped) error { l.add(fmt.Sprint("b", e.ID)); return nil })
	if err := DispatchTo(ctx, d, orderShipped{1}); err != nil {
		t.Fatal(err)
	}
	l.want(t, "a1", "b1")
	// No listeners: nothing happens.
	if err := DispatchTo(ctx, d, struct{}{}); err != nil {
		t.Fatal(err)
	}
}

// Source: EventsDispatcherTest::testReturningFalseStopsPropagation, testReturningFalsyValuesContinuesPropagation
func TestStopAndErrors(t *testing.T) {
	d := New()
	var l log
	Listen(d, func(context.Context, orderShipped) error { l.add("1"); return nil })
	Listen(d, func(context.Context, orderShipped) error { l.add("2"); return ErrStop })
	Listen(d, func(context.Context, orderShipped) error { l.add("3"); return nil })
	if err := DispatchTo(ctx, d, orderShipped{}); err != nil {
		t.Fatal(err)
	}
	l.want(t, "1", "2")

	boom := errors.New("boom")
	d2 := New()
	Listen(d2, func(context.Context, orderShipped) error { return boom })
	Listen(d2, func(context.Context, orderShipped) error { t.Error("ran after an error"); return nil })
	if err := DispatchTo(ctx, d2, orderShipped{}); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	// Wrapped ErrStop also stops quietly.
	d3 := New()
	ListenName(d3, "x", func(context.Context, string, any) error { return fmt.Errorf("w: %w", ErrStop) })
	ListenName(d3, "x", func(context.Context, string, any) error { t.Error("ran after stop"); return nil })
	if err := d3.DispatchName(ctx, "x", nil); err != nil {
		t.Fatal(err)
	}
}

// Source: EventsDispatcherTest::testHaltingEventExecution, testResponseWhenNoListenersAreSet
func TestUntil(t *testing.T) {
	d := New()
	Listen(d, func(context.Context, orderShipped) error { return nil })
	Respond(d, func(context.Context, orderShipped) (*string, error) { return nil, nil }) // nil: no response
	Respond(d, func(_ context.Context, e orderShipped) (string, error) { return fmt.Sprint("here", e.ID), nil })
	Respond(d, func(context.Context, orderShipped) (string, error) { t.Error("ran after halting"); return "", nil })
	r, ok, err := Until[string](ctx, d, orderShipped{7})
	if err != nil || !ok || r != "here7" {
		t.Fatalf("Until = %q %v %v", r, ok, err)
	}
	// Plain dispatch ignores responses and runs every listener.
	d2 := New()
	n := 0
	Respond(d2, func(context.Context, orderShipped) (int, error) { n++; return 1, nil })
	Respond(d2, func(context.Context, orderShipped) (int, error) { n++; return 2, nil })
	if err := DispatchTo(ctx, d2, orderShipped{}); err != nil || n != 2 {
		t.Fatalf("n = %d, %v", n, err)
	}
	// No listeners: not found.
	if _, ok, err := Until[string](ctx, New(), orderShipped{}); ok || err != nil {
		t.Fatalf("empty Until = %v %v", ok, err)
	}
	// A response of another type is an error.
	if _, ok, err := Until[int](ctx, d, orderShipped{}); !ok || err == nil {
		t.Fatalf("mismatched Until = %v %v", ok, err)
	}
	// Named responders.
	RespondName(d, "q", func(context.Context, string, any) (any, error) { return "named", nil })
	if r, ok, err := UntilName[string](ctx, d, "q", nil); r != "named" || !ok || err != nil {
		t.Fatalf("UntilName = %q %v %v", r, ok, err)
	}
	// Errors from a responder.
	boom := errors.New("boom")
	d3 := New()
	Respond(d3, func(context.Context, orderShipped) (int, error) { return 0, boom })
	if _, _, err := Until[int](ctx, d3, orderShipped{}); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
}

// Source: EventsDispatcherTest::testWildcardListeners, testWildcardListenersWithResponses, testEventPassedFirstToWildcards
func TestNamedAndWildcards(t *testing.T) {
	d := New()
	var l log
	ListenName(d, "foo.bar", func(_ context.Context, name string, p any) error {
		l.add("regular " + name + " " + fmt.Sprint(p))
		return nil
	})
	ListenName(d, "foo.*", func(_ context.Context, name string, _ any) error { l.add("wildcard " + name); return nil })
	ListenName(d, "bar.*", func(context.Context, string, any) error { l.add("nope"); return nil })
	if err := d.DispatchName(ctx, "foo.bar", 1); err != nil {
		t.Fatal(err)
	}
	l.want(t, "regular foo.bar 1", "wildcard foo.bar")
	if !d.HasWildcardListeners("foo.bar") || d.HasWildcardListeners("baz") {
		t.Error("HasWildcardListeners")
	}
	// Typed events are seen under their name: EventName, else the Go type.
	var names []string
	ListenName(d, "*", func(_ context.Context, name string, p any) error { names = append(names, name); return nil })
	ListenName(d, "users.created", func(_ context.Context, _ string, p any) error {
		names = append(names, "exact "+p.(userCreated).Name)
		return nil
	})
	_ = DispatchTo(ctx, d, userCreated{"ann"})
	_ = DispatchTo(ctx, d, orderShipped{})
	want := []string{"exact ann", "users.created", "events.orderShipped"}
	if !slices.Equal(names, want) {
		t.Errorf("names = %q, want %q", names, want)
	}
}

// Source: EventsDispatcherTest::testInterfacesWork, testBothClassesAndInterfacesWork
func TestInterfaceListeners(t *testing.T) {
	d := New()
	var l log
	Listen(d, func(_ context.Context, s shippable) error { l.add(fmt.Sprint("iface", s.Shippable())); return nil })
	Respond(d, func(_ context.Context, s shippable) (any, error) { l.add("iface-resp"); return nil, nil })
	Listen(d, func(context.Context, orderShipped) error { l.add("class"); return nil })
	_ = DispatchTo(ctx, d, orderShipped{3})
	l.want(t, "class", "iface3", "iface-resp")
	_ = DispatchTo(ctx, d, userCreated{})
	l.want(t, "class", "iface3", "iface-resp")
	if !HasListeners[shippable](d) || len(Listeners[shippable](d)) != 2 {
		t.Error("interface listeners not found")
	}
	// Dispatching through an interface-typed value finds the concrete
	// type's listeners.
	var s shippable = orderShipped{4}
	_ = DispatchTo(ctx, d, s)
	l.want(t, "class", "iface3", "iface-resp", "class", "iface4", "iface-resp")
	_ = d.Dispatch(ctx, any(orderShipped{5}))
	if got := l.list(); got[len(got)-2] != "iface5" {
		t.Errorf("Dispatch(any) = %q", got)
	}
	Forget[shippable](d)
	if HasListeners[shippable](d) {
		t.Error("Forget interface")
	}
	// An interface listener can stop, err and respond.
	d2 := New()
	Respond(d2, func(context.Context, shippable) (any, error) { return "r", nil })
	if r, _, _ := Until[string](ctx, d2, orderShipped{}); r != "r" {
		t.Errorf("iface Until = %q", r)
	}
}

// Source: EventsDispatcherTest::testListenersCanBeRemoved, testWildcardListenersCanBeRemoved,
// testWildcardCacheIsClearedWhenListenersAreRemoved, testListenersCanBeFound, testWildcardListenersCanBeFound
func TestForgetAndFind(t *testing.T) {
	d := New()
	if HasListeners[orderShipped](d) || d.HasListenersName("foo") {
		t.Fatal("empty dispatcher has listeners")
	}
	Listen(d, func(context.Context, orderShipped) error { t.Error("forgotten listener ran"); return nil })
	ListenName(d, "foo", func(context.Context, string, any) error { t.Error("forgotten name ran"); return nil })
	ListenName(d, "foo.*", func(context.Context, string, any) error { t.Error("forgotten wildcard ran"); return nil })
	ListenName(d, "bar.*", func(context.Context, string, any) error { return nil })
	if !HasListeners[orderShipped](d) || !d.HasListenersName("foo") || !d.HasListenersName("foo.*") || !d.HasListenersName("foo.x") {
		t.Fatal("listeners not found")
	}
	Forget[orderShipped](d)
	d.ForgetName("foo")
	d.ForgetName("foo.*")
	_ = DispatchTo(ctx, d, orderShipped{})
	_ = d.DispatchName(ctx, "foo", nil)
	_ = d.DispatchName(ctx, "foo.bar", nil)
	if HasListeners[orderShipped](d) || d.HasListenersName("foo") || d.HasWildcardListeners("foo.bar") || !d.HasWildcardListeners("bar.x") {
		t.Error("listeners not removed")
	}
}

// Source: EventsDispatcherTest::testQueuedEventsAreFired, testQueuedEventsCanBeForgotten,
// testMultiplePushedEventsWillGetFlushed, testPushMethodCanAcceptObjectAsPayload
func TestPushFlush(t *testing.T) {
	d := New()
	var l log
	ListenName(d, "update", func(_ context.Context, _ string, p any) error { l.add(fmt.Sprint(p)); return nil })
	d.Push("update", "taylor")
	d.Push("update", orderShipped{2})
	l.want(t)
	if err := d.Flush(ctx, "update"); err != nil {
		t.Fatal(err)
	}
	l.want(t, "taylor", "{2}")
	d.ForgetPushed()
	_ = d.Flush(ctx, "update")
	l.want(t, "taylor", "{2}")
	boom := errors.New("boom")
	ListenName(d, "bad", func(context.Context, string, any) error { return boom })
	d.Push("bad", 1)
	if err := d.Flush(ctx, "bad"); !errors.Is(err, boom) {
		t.Errorf("Flush err = %v", err)
	}
}

// Source: EventsDispatcherTest::testNestedEvent, testDuplicateListenersWillFire
func TestListenDuringDispatch(t *testing.T) {
	d := New()
	var l log
	Listen(d, func(context.Context, orderShipped) error {
		Listen(d, func(context.Context, orderShipped) error { l.add("fired"); return nil })
		return nil
	})
	_ = DispatchTo(ctx, d, orderShipped{})
	l.want(t)
	_ = DispatchTo(ctx, d, orderShipped{})
	l.want(t, "fired")
}

type mailer struct{ l *log }

func (m mailer) Handle(_ context.Context, e orderShipped) error {
	m.l.add(fmt.Sprint("mail", e.ID))
	return nil
}

type sub struct{ l *log }

func (s *sub) Subscribe(d *Dispatcher) {
	ListenHandler[orderShipped](d, mailer(*s))
	ListenName(d, "users.*", func(_ context.Context, n string, _ any) error { s.l.add(n); return nil })
}

// Source: EventsSubscriberTest::testEventSubscribeCanAcceptObject; EventsDispatcherTest::testClassesWork,
// testListenersObjectsCreationOrder, test_Listener_object_creation_is_lazy, testGetListeners
func TestHandlersAndSubscribers(t *testing.T) {
	d := New()
	var l log
	d.Subscribe(&sub{l: &l})
	created := 0
	ListenLazy(d, func() Handler[orderShipped] { created++; return mailer{&l} })
	if created != 0 {
		t.Fatal("lazy listener created at registration")
	}
	_ = DispatchTo(ctx, d, orderShipped{1})
	_ = DispatchTo(ctx, d, orderShipped{2})
	_ = DispatchTo(ctx, d, userCreated{})
	if created != 1 {
		t.Errorf("lazy listener created %d times", created)
	}
	l.want(t, "mail1", "mail1", "mail2", "mail2", "users.created")
	if got := Listeners[orderShipped](d); !slices.Equal(got, []string{"events.mailer", "lazy"}) {
		t.Errorf("Listeners = %q", got)
	}
}

type queued struct{ mailer }

func (queued) ShouldQueue() {}

func TestQueuedHandlers(t *testing.T) {
	d := New()
	var l log
	ListenHandler[orderShipped](d, queued{mailer{&l}})
	_ = DispatchTo(ctx, d, orderShipped{1}) // no queue: runs synchronously
	var gotListener, gotEvent any
	d.UseQueue(func(_ context.Context, listener, event any) error {
		gotListener, gotEvent = listener, event
		return nil
	})
	_ = DispatchTo(ctx, d, orderShipped{2})
	l.want(t, "mail1")
	if _, ok := gotListener.(queued); !ok || gotEvent != (orderShipped{2}) {
		t.Errorf("queued %v %v", gotListener, gotEvent)
	}
	d.UseQueue(nil)
	_ = DispatchTo(ctx, d, orderShipped{3})
	l.want(t, "mail1", "mail3")
}

func TestPackageDispatcher(t *testing.T) {
	prev := Default()
	t.Cleanup(func() { SetDefault(prev) })
	d := New()
	SetDefault(d)
	if Default() != d || From(nil) != d { //nolint:staticcheck // nil ctx is accepted
		t.Fatal("Use")
	}
	var l log
	Listen(d, func(context.Context, orderShipped) error { l.add("default"); return nil })
	other := New()
	Listen(other, func(context.Context, orderShipped) error { l.add("ctx"); return nil })
	ListenName(other, "n", func(context.Context, string, any) error { l.add("ctx-name"); return nil })
	_ = Dispatch(ctx, orderShipped{})
	c2 := WithDispatcher(ctx, other)
	_ = Dispatch(c2, orderShipped{})
	_ = DispatchName(c2, "n", nil)
	l.want(t, "default", "ctx", "ctx-name")
	SetDefault(nil)
	if Default() == nil || Default() == d {
		t.Error("SetDefault(nil) should install a fresh dispatcher")
	}
}

func TestMatch(t *testing.T) {
	for _, c := range []struct {
		p, n string
		want bool
	}{
		{"foo", "foo", true}, {"foo", "foo.bar", false}, {"foo.*", "foo.bar", true}, {"*", "anything", true},
		{"*.created", "users.created", true}, {"*.created", "users.updated", false}, {"a*b*c", "axxbyyc", true},
		{"a*b*c", "axxc", false}, {"a*b", "ab", true}, {"x*", "y", false},
	} {
		if got := Match(c.p, c.n); got != c.want {
			t.Errorf("Match(%q, %q) = %v", c.p, c.n, got)
		}
	}
}

func TestReportTo(t *testing.T) {
	d := New()
	var got error
	d.ReportTo(func(_ context.Context, err error) { got = err })
	d.reportErr(ctx, errors.New("x"))
	if got == nil || got.Error() != "x" {
		t.Errorf("reported %v", got)
	}
	d.ReportTo(nil)
	d.reportErr(ctx, errors.New("to slog")) // does not panic
	d.reportErr(ctx, nil)
}

func TestConcurrentListenAndDispatch(t *testing.T) {
	d := New()
	var wg sync.WaitGroup
	var mu sync.Mutex
	n := 0
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			Listen(d, func(context.Context, orderShipped) error { mu.Lock(); n++; mu.Unlock(); return nil })
		}()
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				_ = DispatchTo(ctx, d, orderShipped{j})
				_ = d.DispatchName(ctx, "x", j)
			}
		}()
	}
	wg.Wait()
	if len(Listeners[orderShipped](d)) != 8 {
		t.Error("lost a listener")
	}
}

func BenchmarkEventDispatch(b *testing.B) {
	d := New()
	for i := 0; i < 3; i++ {
		Listen(d, func(_ context.Context, e orderShipped) error {
			if e.ID < 0 {
				return errors.New("neg")
			}
			return nil
		})
	}
	e := orderShipped{1}
	b.ReportAllocs()
	for b.Loop() {
		if err := DispatchTo(ctx, d, e); err != nil {
			b.Fatal(err)
		}
	}
}
