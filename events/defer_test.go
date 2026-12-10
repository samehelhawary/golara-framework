package events

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

func fooListener(d *Dispatcher, l *log, name string) {
	ListenName(d, name, func(_ context.Context, _ string, p any) error { l.add(fmt.Sprint(p)); return nil })
}

// Source: EventsDispatcherTest::testDeferEventExecution, DeferEventsTest::testDeferEvents
func TestDefer(t *testing.T) {
	d := New()
	var l log
	fooListener(d, &l, "foo")
	result := ""
	err := d.Defer(ctx, func(ctx context.Context) error {
		_ = d.DispatchName(ctx, "foo", "bar")
		l.want(t)
		result = "callback_result"
		return nil
	})
	if err != nil || result != "callback_result" {
		t.Fatal(err)
	}
	l.want(t, "bar")
}

// Source: EventsDispatcherTest::testDeferMultipleEvents
func TestDeferMultiple(t *testing.T) {
	d := New()
	var l log
	fooListener(d, &l, "foo")
	fooListener(d, &l, "bar")
	_ = d.Defer(ctx, func(ctx context.Context) error {
		_ = d.DispatchName(ctx, "foo", "foo1")
		_ = d.DispatchName(ctx, "bar", "bar")
		_ = d.DispatchName(ctx, "foo", "foo2")
		l.want(t)
		return nil
	})
	l.want(t, "foo1", "bar", "foo2")
}

// Source: EventsDispatcherTest::testDeferNestedEvents
func TestDeferNested(t *testing.T) {
	d := New()
	var l log
	fooListener(d, &l, "foo")
	_ = d.Defer(ctx, func(ctx context.Context) error {
		_ = d.DispatchName(ctx, "foo", "outer1")
		_ = d.Defer(ctx, func(ctx context.Context) error {
			_ = d.DispatchName(ctx, "foo", "inner")
			l.want(t)
			return nil
		})
		l.want(t, "inner")
		_ = d.DispatchName(ctx, "foo", "outer2")
		return nil
	})
	l.want(t, "inner", "outer1", "outer2")
}

// Source: EventsDispatcherTest::testDeferSpecificEvents, testDeferSpecificNestedEvents
func TestDeferSpecific(t *testing.T) {
	d := New()
	var l log
	fooListener(d, &l, "foo")
	fooListener(d, &l, "bar")
	_ = d.Defer(ctx, func(ctx context.Context) error {
		_ = d.DispatchName(ctx, "foo", "outer-deferred")
		_ = d.DispatchName(ctx, "bar", "outer-immediate")
		l.want(t, "outer-immediate")
		_ = d.Defer(ctx, func(ctx context.Context) error {
			_ = d.DispatchName(ctx, "foo", "inner-deferred")
			_ = d.DispatchName(ctx, "bar", "inner-immediate")
			l.want(t, "outer-immediate", "inner-immediate")
			return nil
		}, Name("foo"))
		l.want(t, "outer-immediate", "inner-immediate", "inner-deferred")
		return nil
	}, Name("foo"))
	l.want(t, "outer-immediate", "inner-immediate", "inner-deferred", "outer-deferred")
}

// Source: EventsDispatcherTest::testDeferSpecificObjectEvents, DeferEventsTest::testDeferSpecificModelEvents
func TestDeferSpecificTyped(t *testing.T) {
	d := New()
	var l log
	Listen(d, func(_ context.Context, e orderShipped) error { l.add(fmt.Sprint("order", e.ID)); return nil })
	Listen(d, func(_ context.Context, e userCreated) error { l.add("user " + e.Name); return nil })
	_ = d.Defer(ctx, func(ctx context.Context) error {
		_ = DispatchTo(ctx, d, orderShipped{1})
		_ = DispatchTo(ctx, d, userCreated{"ann"})
		_ = DispatchTo(ctx, d, orderShipped{2})
		l.want(t, "user ann")
		return nil
	}, Type[orderShipped]())
	l.want(t, "user ann", "order1", "order2")

	// Where narrows by value; dynamic dispatch defers too.
	var m log
	d2 := New()
	Listen(d2, func(_ context.Context, e orderShipped) error { m.add(fmt.Sprint(e.ID)); return nil })
	_ = d2.Defer(ctx, func(ctx context.Context) error {
		_ = DispatchTo(ctx, d2, orderShipped{1})
		_ = d2.Dispatch(ctx, orderShipped{2})
		m.want(t, "2")
		return nil
	}, Where(func(e orderShipped) bool { return e.ID == 1 }))
	m.want(t, "2", "1")
}

func TestDeferErrorsAndOtherContexts(t *testing.T) {
	d := New()
	var l log
	fooListener(d, &l, "foo")
	boom := errors.New("boom")
	// fn fails: the held events are dropped.
	if err := d.Defer(ctx, func(ctx context.Context) error {
		_ = d.DispatchName(ctx, "foo", "dropped")
		return boom
	}); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	l.want(t)
	// A dispatch with a ctx outside Defer is not held back.
	_ = d.Defer(ctx, func(context.Context) error {
		_ = d.DispatchName(ctx, "foo", "outside")
		return nil
	})
	l.want(t, "outside")
	// Another dispatcher is not deferred.
	other := New()
	fooListener(other, &l, "foo")
	_ = d.Defer(ctx, func(ctx context.Context) error {
		_ = other.DispatchName(ctx, "foo", "other")
		l.want(t, "outside", "other")
		return nil
	})
	// A held event's listener error is returned.
	ListenName(d, "bad", func(context.Context, string, any) error { return boom })
	if err := d.Defer(ctx, func(ctx context.Context) error { return d.DispatchName(ctx, "bad", nil) }); !errors.Is(err, boom) {
		t.Fatalf("replay err = %v", err)
	}
	// Events dispatched by a replayed event's listeners are not held.
	ListenName(d, "chain", func(ctx context.Context, _ string, _ any) error { return d.DispatchName(ctx, "foo", "chained") })
	_ = d.Defer(ctx, func(ctx context.Context) error { return d.DispatchName(ctx, "chain", nil) })
	l.want(t, "outside", "other", "chained")
	if d.deferring.Load() != 0 {
		t.Error("deferring counter leaked")
	}
}
