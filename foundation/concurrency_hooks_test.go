package foundation

import (
	"context"
	"testing"

	"github.com/samehelhawary/golara-framework/concurrency"
)

// Source: ConcurrencyTest::testContextIsPropagatedToDeferredConcurrentProcesses
// (concurrency.Defer joins the request's deferred work and keeps ctx values)
func TestConcurrencyDeferUsesTheApp(t *testing.T) {
	app := mustCreate(t, newBuilder(t))
	ctx, d := app.WithDeferred(WithApp(context.WithValue(context.Background(), ctxKey{}, "v"), app))
	got := make(chan string, 1)
	concurrency.Defer(ctx, func(ctx context.Context) error {
		got <- ctx.Value(ctxKey{}).(string)
		return nil
	})
	if d.Len() != 1 {
		t.Fatalf("deferred = %d, want 1", d.Len())
	}
	app.Flush(d, false)
	if err := app.WaitDeferred(context.Background()); err != nil {
		t.Fatal(err)
	}
	if v := <-got; v != "v" {
		t.Errorf("ctx value = %q", v)
	}
}
