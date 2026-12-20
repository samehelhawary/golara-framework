package strata

import (
	"context"
	"testing"
)

type countingObserver struct{ calls *int }

func (o countingObserver) Created(context.Context, *testMember) error { *o.calls++; return nil }

type otherObserver struct{ calls *int }

func (o otherObserver) Created(context.Context, *testMember) error { *o.calls++; return nil }

// Observing an observer type again replaces it, as when every test boots
// the application and its providers again; other observers and listeners
// stay.
func TestObserveRegistersAnObserverTypeOnce(t *testing.T) {
	ctx := setupMembers(t)
	t.Cleanup(func() { FlushEventListeners[*testMember]() })

	var first, second, other, plain int
	On(Created, func(context.Context, *testMember) error { plain++; return nil })
	must(t, Observe[*testMember](countingObserver{&first}))
	must(t, Observe[*testMember](otherObserver{&other}))
	must(t, Observe[*testMember](countingObserver{&second})) // a second boot

	must(t, Create(ctx, &testMember{Name: "a"}))
	if first != 0 || second != 1 || other != 1 || plain != 1 {
		t.Fatalf("first %d, second %d, other %d, plain %d: want 0, 1, 1, 1", first, second, other, plain)
	}

	FlushEventListeners[*testMember]()
	must(t, Observe[*testMember](countingObserver{&second}))
	must(t, Create(ctx, &testMember{Name: "b"}))
	if second != 2 {
		t.Fatalf("after a flush: %d calls, want 2", second)
	}
}
