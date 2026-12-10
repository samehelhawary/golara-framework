package foundation

import (
	"context"
	"errors"
	"testing"

	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/events"
)

type appEvent struct{ N int }

type afterCommitEvent struct{}

func (afterCommitEvent) ShouldDispatchAfterCommit() {}

func TestEventsWiring(t *testing.T) {
	app := mustCreate(t, newBuilder(t).WithEnvLookup(lookupOf(map[string]string{"DB_DATABASE": ":memory:"})))
	d := app.Events()
	if d == nil || events.Default() != d {
		t.Fatal("the app dispatcher is not the default")
	}
	if got, err := container.Make[*events.Dispatcher](app.Container()); err != nil || got != d {
		t.Fatalf("container: %v %v", got, err)
	}
	n := 0
	events.Listen(d, func(_ context.Context, e appEvent) error { n += e.N; return nil })
	if err := events.Dispatch(context.Background(), appEvent{2}); err != nil || n != 2 {
		t.Fatalf("n = %d, %v", n, err)
	}
	// After-commit events wait for the app's database transactions.
	ran := false
	events.Listen(d, func(context.Context, afterCommitEvent) error { ran = true; return nil })
	conn, err := app.DB().Connection("")
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.Transaction(context.Background(), func(ctx context.Context) error {
		_ = events.Dispatch(ctx, afterCommitEvent{})
		if ran {
			t.Error("dispatched inside the transaction")
		}
		return errors.New("rollback")
	})
	if ran {
		t.Error("dispatched after a rollback")
	}
}
