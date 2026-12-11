package events

import (
	"context"
	"errors"
	"testing"
)

// broadcastable is matched by the test hook.
type broadcastable interface{ Channels() []string }

type shippedBroadcast struct{ ID int }

func (shippedBroadcast) Channels() []string { return []string{"orders"} }

type ptrBroadcast struct{ ID int }

func (*ptrBroadcast) Channels() []string { return nil }

func isBroadcastable(ev any) bool { _, ok := ev.(broadcastable); return ok }

// Source: Dispatcher::dispatch (broadcastEvent for ShouldBroadcast events,
// before the listeners), EventsDispatcherTest::testShouldBroadcastSuccess
func TestUseBroadcast(t *testing.T) {
	d := New()
	var order []string
	d.UseBroadcast(isBroadcastable, func(_ context.Context, ev any) error {
		order = append(order, "broadcast")
		return nil
	})
	Listen(d, func(context.Context, shippedBroadcast) error { order = append(order, "listener"); return nil })
	Listen(d, func(context.Context, orderShipped) error { order = append(order, "plain"); return nil })

	if err := DispatchTo(ctx, d, shippedBroadcast{1}); err != nil {
		t.Fatal(err)
	}
	if err := DispatchTo(ctx, d, orderShipped{1}); err != nil {
		t.Fatal(err)
	}
	if err := d.Dispatch(ctx, shippedBroadcast{2}); err != nil {
		t.Fatal(err)
	}
	// Typed as an interface, a pointer, or without listeners.
	if err := Dispatch[broadcastable](WithDispatcher(ctx, d), shippedBroadcast{3}); err != nil {
		t.Fatal(err)
	}
	if err := DispatchTo(ctx, d, &ptrBroadcast{4}); err != nil {
		t.Fatal(err)
	}
	want := []string{"broadcast", "listener", "plain", "broadcast", "listener", "broadcast", "listener", "broadcast"}
	if len(order) != len(want) {
		t.Fatalf("order = %v", order)
	}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("order = %v", order)
		}
	}

	// An error stops the dispatch.
	order = nil
	boom := errors.New("boom")
	d.UseBroadcast(isBroadcastable, func(context.Context, any) error { return boom })
	if err := DispatchTo(ctx, d, shippedBroadcast{1}); !errors.Is(err, boom) || len(order) != 0 {
		t.Errorf("err = %v order = %v", err, order)
	}

	// Removed.
	d.UseBroadcast(nil, nil)
	if err := DispatchTo(ctx, d, shippedBroadcast{1}); err != nil || len(order) != 1 {
		t.Errorf("removed: err = %v order = %v", err, order)
	}
}

// A faked event is not broadcast, as Event::fake stops broadcasting in the
// source framework.
func TestUseBroadcastFaked(t *testing.T) {
	d := New()
	n := 0
	d.UseBroadcast(isBroadcastable, func(context.Context, any) error { n++; return nil })
	Fake(t, d)
	if err := DispatchTo(ctx, d, shippedBroadcast{1}); err != nil || n != 0 {
		t.Errorf("faked: err = %v broadcasts = %d", err, n)
	}
}

// The hook keeps the typed fast path of events that are not broadcast.
func BenchmarkEventDispatchWithBroadcast(b *testing.B) {
	d := New()
	d.UseBroadcast(isBroadcastable, func(context.Context, any) error { return nil })
	Listen(d, func(context.Context, orderShipped) error { return nil })
	e := orderShipped{1}
	b.ReportAllocs()
	for b.Loop() {
		if err := DispatchTo(ctx, d, e); err != nil {
			b.Fatal(err)
		}
	}
}
