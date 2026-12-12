package events

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// recorder is a TB that collects failures.
type recorder struct {
	testing.TB
	errs []string
}

func (r *recorder) Helper() {}
func (r *recorder) Errorf(format string, a ...any) {
	r.errs = append(r.errs, fmt.Sprintf(format, a...))
}

func expectFail(t *testing.T, want string, fn func(tb TB)) {
	t.Helper()
	r := &recorder{TB: t}
	fn(r)
	if len(r.errs) == 0 || !strings.Contains(strings.Join(r.errs, "\n"), want) {
		t.Errorf("failures %q, want %q", r.errs, want)
	}
}

// Source: EventFakeTest::testAssertDispatched, testAssertDispatchedWithCallbackInt, testAssertDispatchedTimes,
// testAssertNotDispatched, testAssertNothingDispatched (support/SupportTestingEventFakeTest)
func TestFakeAssertions(t *testing.T) {
	d := New()
	Listen(d, func(context.Context, orderShipped) error { t.Error("faked event reached its listener"); return nil })
	f := Fake(t, d)
	f.AssertNothingDispatched(t)
	_ = DispatchTo(ctx, d, orderShipped{1})
	_ = DispatchTo(ctx, d, orderShipped{2})
	_ = d.DispatchName(ctx, "named", "p")
	AssertDispatched[orderShipped](t, f)
	AssertDispatched(t, f, func(e orderShipped) bool { return e.ID == 2 })
	AssertDispatchedTimes[orderShipped](t, f, 2)
	AssertDispatchedTimes(t, f, 1, func(e orderShipped) bool { return e.ID == 1 })
	AssertNotDispatched[userCreated](t, f)
	AssertNotDispatched(t, f, func(e orderShipped) bool { return e.ID == 3 })
	AssertDispatched[shippable](t, f) // by interface
	f.AssertDispatchedName(t, "named")
	f.AssertDispatchedName(t, "named", 1)
	f.AssertDispatchedName(t, "events.orderShipped", 2)
	f.AssertNotDispatchedName(t, "other")
	if got := f.DispatchedName("named"); len(got) != 1 || got[0] != "p" {
		t.Errorf("DispatchedName = %v", got)
	}
	if len(f.Records()) != 3 || f.Dispatcher() != d {
		t.Error("Records")
	}

	expectFail(t, "[events.userCreated] event was not dispatched", func(tb TB) { AssertDispatched[userCreated](tb, f) })
	expectFail(t, "dispatched 2 times instead of 3 times", func(tb TB) { AssertDispatchedTimes[orderShipped](tb, f, 3) })
	expectFail(t, "unexpected [events.orderShipped] event was dispatched 2 times", func(tb TB) { AssertNotDispatched[orderShipped](tb, f) })
	expectFail(t, "3 unexpected events", f.AssertNothingDispatched)
	expectFail(t, "[nope] event was not dispatched", func(tb TB) { f.AssertDispatchedName(tb, "nope") })
	expectFail(t, "dispatched 1 times instead of 2 times", func(tb TB) { f.AssertDispatchedName(tb, "named", 2) })
	expectFail(t, "unexpected [named] event", func(tb TB) { f.AssertNotDispatchedName(tb, "named") })
}

// Source: EventFakeTest::testNonFakedEventGetsProperlyDispatched, testNonFakedEventGetsProperlyDispatchedAndReturnsResponses,
// testNonFakedHaltedEventGetsProperlyDispatchedAndReturnsResponse, testFakeExceptAllowsGivenEventToBeDispatched,
// testFakeExceptAllowsGivenEventsToBeDispatched, testEventsListedInExceptAreProperlyDispatched
func TestFakeOnlyExcept(t *testing.T) {
	d := New()
	var l log
	Listen(d, func(context.Context, orderShipped) error { l.add("order"); return nil })
	Respond(d, func(context.Context, userCreated) (string, error) { l.add("user"); return "resp", nil })
	f := Fake(t, d, FakeOnly(Type[orderShipped]()))
	_ = DispatchTo(ctx, d, orderShipped{})
	r, ok, err := Until[string](ctx, d, userCreated{})
	if r != "resp" || !ok || err != nil {
		t.Errorf("non-faked Until = %q %v %v", r, ok, err)
	}
	l.want(t, "user")
	AssertDispatchedOnce[orderShipped](t, f)
	AssertNotDispatched[userCreated](t, f)
	// A non-faked event's listeners can still stop the dispatch.
	Listen(d, func(context.Context, userCreated) error { return ErrStop })
	Listen(d, func(context.Context, userCreated) error { t.Error("ran after stop"); return nil })
	_ = DispatchTo(ctx, d, userCreated{})

	d2 := New()
	var m log
	ListenName(d2, "a", func(context.Context, string, any) error { m.add("a"); return nil })
	ListenName(d2, "b", func(context.Context, string, any) error { m.add("b"); return nil })
	Listen(d2, func(context.Context, userCreated) error { m.add("user"); return nil })
	f2 := Fake(t, d2, FakeExcept(Name("a"), Name("users.*")))
	_ = d2.DispatchName(ctx, "a", nil)
	_ = d2.DispatchName(ctx, "b", nil)
	_ = DispatchTo(ctx, d2, userCreated{})
	m.want(t, "a", "user")
	f2.AssertDispatchedName(t, "b")
	f2.AssertNotDispatchedName(t, "a")
}

func TestFakeRestoresAndAssertListening(t *testing.T) {
	d := New()
	var l log
	ListenHandler[orderShipped](d, mailer{&l})
	t.Run("faked", func(t *testing.T) {
		f := Fake(t, d)
		_ = DispatchTo(ctx, d, orderShipped{1})
		AssertListening[orderShipped](t, f, "events.mailer")
		expectFail(t, "does not have the [other] listener", func(tb TB) { AssertListening[orderShipped](tb, f, "other") })
		// The package functions reach the fake through Context.
		_ = Dispatch(f.Context(ctx), orderShipped{2})
		AssertDispatchedTimes[orderShipped](t, f, 2)
	})
	_ = DispatchTo(ctx, d, orderShipped{3})
	l.want(t, "mail3")

	prev := Default()
	t.Cleanup(func() { SetDefault(prev) })
	SetDefault(New())
	f := Fake(t, nil)
	_ = Dispatch(ctx, orderShipped{})
	AssertDispatched[orderShipped](t, f)
}

// Source: EventFakeTest::testAssertNothingDispatchedShouldDispatchAfterCommit
func TestFakeAfterCommit(t *testing.T) {
	useDatabaseCommits(t)
	c := memoryConn(t)
	d := New()
	f := Fake(t, d)
	_ = c.Transaction(ctx, func(ctx context.Context) error {
		_ = DispatchTo(ctx, d, paid{})
		return errRollback
	})
	f.AssertNothingDispatched(t)
	_ = c.Transaction(ctx, func(ctx context.Context) error {
		_ = DispatchTo(ctx, d, paid{})
		f.AssertNothingDispatched(t)
		return nil
	})
	AssertDispatched[paid](t, f)
}
