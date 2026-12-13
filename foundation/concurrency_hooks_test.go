package foundation

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/concurrency"
)

// Source: ConcurrencyTest::testContextIsPropagatedToDeferredConcurrentProcesses
// (concurrency.Defer joins the request's deferred work and keeps ctx values)
func TestConcurrencyDeferUsesTheApp(t *testing.T) {
	app := mustCreate(t, newBuilder(t))
	ctx, d := app.withDeferred(WithApp(context.WithValue(context.Background(), ctxKey{}, "v"), app))
	got := make(chan string, 1)
	concurrency.Defer(ctx, func(ctx context.Context) error {
		got <- ctx.Value(ctxKey{}).(string)
		return nil
	})
	if d.len() != 1 {
		t.Fatalf("deferred = %d, want 1", d.len())
	}
	app.flush(d, false)
	if err := app.WaitDeferred(context.Background()); err != nil {
		t.Fatal(err)
	}
	if v := <-got; v != "v" {
		t.Errorf("ctx value = %q", v)
	}
}

// Under concurrency.WithSync the tasks of one Defer call still wait for
// the end of the request or command, as the source framework's sync
// driver defers them, but they run one after another, in order, as a
// single deferred callback; without WithSync each task is a callback of
// its own on the pool. A failing or panicking task does not stop the
// later ones, and every failure is reported.
func TestConcurrencyDeferWithSyncRunsInOrder(t *testing.T) {
	rec := &syncRec{}
	app := mustCreate(t, newBuilder(t).WithDeferWorkers(4).
		WithLogger(func(*App) (*slog.Logger, io.Closer, error) { return slog.New(rec), nil, nil }))
	ctx, d := app.withDeferred(concurrency.WithSync(WithApp(context.Background(), app)))
	var (
		mu      sync.Mutex
		order   []int
		running atomic.Int32
		overlap atomic.Bool
	)
	task := func(i int, err error) func(context.Context) error {
		return func(context.Context) error {
			if running.Add(1) > 1 {
				overlap.Store(true)
			}
			time.Sleep(time.Duration(6-i) * 5 * time.Millisecond)
			mu.Lock()
			order = append(order, i)
			mu.Unlock()
			running.Add(-1)
			if i == 3 {
				panic("three")
			}
			return err
		}
	}
	concurrency.Defer(ctx, task(1, nil), task(2, errors.New("two")), task(3, nil), task(4, nil), task(5, nil))
	if d.len() != 1 {
		t.Errorf("deferred = %d callbacks, want 1", d.len())
	}
	mu.Lock()
	ran := len(order)
	mu.Unlock()
	if ran != 0 {
		t.Errorf("%d tasks ran before the command ended", ran)
	}
	app.flush(d, false)
	if err := app.WaitDeferred(context.Background()); err != nil {
		t.Fatal(err)
	}
	if overlap.Load() || !slices.Equal(order, []int{1, 2, 3, 4, 5}) {
		t.Errorf("order = %v, overlap = %v; want 1..5 one at a time", order, overlap.Load())
	}
	if msg := strings.Join(rec.messages(), "|"); !strings.Contains(msg, "two") || !strings.Contains(msg, "three") {
		t.Errorf("reported %q, want both failures", msg)
	}
}
