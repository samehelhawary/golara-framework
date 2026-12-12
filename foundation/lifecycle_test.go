package foundation

import (
	"context"
	stderrors "errors"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestTerminate(t *testing.T) {
	// Source: FoundationApplicationTest::testTerminationTests
	app := mustCreate(t, newBuilder(t))
	var order []int
	e1, e2 := stderrors.New("one"), stderrors.New("two")
	app.Terminating(func(context.Context) error { order = append(order, 1); return e1 })
	app.Terminating(func(context.Context) error { order = append(order, 2); return nil })
	app.Terminating(func(context.Context) error { order = append(order, 3); return e2 })

	err := app.Terminate(context.Background())
	if !slices.Equal(order, []int{1, 2, 3}) {
		t.Errorf("order = %v", order)
	}
	if !stderrors.Is(err, e1) || !stderrors.Is(err, e2) {
		t.Errorf("err = %v, want both joined", err)
	}
}

type ctxKey struct{}

func TestDeferRunsWithDetachedContext(t *testing.T) {
	app := mustCreate(t, newBuilder(t))
	ctx, cancel := context.WithCancel(context.WithValue(context.Background(), ctxKey{}, "v"))
	cancel()

	got := make(chan string, 1)
	app.Defer(ctx, func(ctx context.Context) error {
		if ctx.Err() != nil {
			got <- "cancelled"
			return nil
		}
		got <- ctx.Value(ctxKey{}).(string)
		return nil
	})
	if err := app.WaitDeferred(context.Background()); err != nil {
		t.Fatal(err)
	}
	if v := <-got; v != "v" {
		t.Errorf("deferred ctx: %q", v)
	}
}

func TestDeferCollectionAndFlush(t *testing.T) {
	// Source: DeferredCallbackCollection behaviour (named replace, forget, always).
	app := mustCreate(t, newBuilder(t).WithDeferWorkers(1))
	ctx, d := app.withDeferred(context.Background())

	var mu sync.Mutex
	var ran []string
	rec := func(s string) func(context.Context) error {
		return func(context.Context) error {
			mu.Lock()
			ran = append(ran, s)
			mu.Unlock()
			return nil
		}
	}
	app.Defer(ctx, rec("plain"))
	app.Defer(ctx, rec("named-old"), DeferName("n"))
	app.Defer(ctx, rec("named-new"), DeferName("n"))
	app.Defer(ctx, rec("forgotten"), DeferName("gone"))
	app.Defer(ctx, rec("always"), DeferAlways())
	d.forget("gone")

	if d.len() != 3 {
		t.Fatalf("Len = %d, want 3", d.len())
	}
	mu.Lock()
	if len(ran) != 0 {
		t.Fatal("callbacks ran before Flush")
	}
	mu.Unlock()

	app.flush(d, false)
	if err := app.WaitDeferred(context.Background()); err != nil {
		t.Fatal(err)
	}
	slices.Sort(ran)
	if strings.Join(ran, ",") != "always,named-new,plain" {
		t.Errorf("ran = %v", ran)
	}
	if d.len() != 0 {
		t.Error("Flush should empty the collection")
	}
}

func TestFlushFailedRunsOnlyAlways(t *testing.T) {
	app := mustCreate(t, newBuilder(t))
	ctx, d := app.withDeferred(context.Background())
	var n atomic.Int32
	app.Defer(ctx, func(context.Context) error { n.Add(1); return nil })
	app.Defer(ctx, func(context.Context) error { n.Add(10); return nil }, DeferAlways())
	app.flush(d, true)
	if err := app.WaitDeferred(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n.Load() != 10 {
		t.Errorf("n = %d, want 10 (only the always callback)", n.Load())
	}
}

func TestNestedDefer(t *testing.T) {
	// Source: DeferredCallbackTest::test_callbacks_deferred_within_a_deferred_callback_are_invoked
	app := mustCreate(t, newBuilder(t))
	ctx, d := app.withDeferred(context.Background())
	var mu sync.Mutex
	var result []string
	done := make(chan struct{})
	app.Defer(ctx, func(ctx context.Context) error {
		mu.Lock()
		result = append(result, "first")
		mu.Unlock()
		app.Defer(ctx, func(context.Context) error {
			mu.Lock()
			result = append(result, "second")
			mu.Unlock()
			close(done)
			return nil
		})
		return nil
	})
	app.flush(d, false)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("nested deferred callback never ran")
	}
	mu.Lock()
	defer mu.Unlock()
	if strings.Join(result, ",") != "first,second" {
		t.Errorf("result = %v", result)
	}
}

func TestDeferBoundedConcurrency(t *testing.T) {
	const workers = 2
	app := mustCreate(t, newBuilder(t).WithDeferWorkers(workers))
	var cur, peak atomic.Int32
	for range 10 {
		app.Defer(context.Background(), func(context.Context) error {
			n := cur.Add(1)
			for {
				p := peak.Load()
				if n <= p || peak.CompareAndSwap(p, n) {
					break
				}
			}
			time.Sleep(5 * time.Millisecond)
			cur.Add(-1)
			return nil
		})
	}
	if err := app.WaitDeferred(context.Background()); err != nil {
		t.Fatal(err)
	}
	if peak.Load() > workers {
		t.Errorf("peak concurrency %d > %d", peak.Load(), workers)
	}
}

func TestDeferErrorsAndPanicsAreReported(t *testing.T) {
	rec := &syncRec{}
	app := mustCreate(t, newBuilder(t).
		WithLogger(func(*App) (*slog.Logger, io.Closer, error) { return slog.New(rec), nil, nil }))
	app.Defer(context.Background(), func(context.Context) error { return stderrors.New("deferred failure") })
	app.Defer(context.Background(), func(context.Context) error { panic("deferred panic") })
	if err := app.WaitDeferred(context.Background()); err != nil {
		t.Fatal(err)
	}
	msgs := rec.messages()
	slices.Sort(msgs)
	if strings.Join(msgs, "|") != "deferred failure|panic: deferred panic" {
		t.Errorf("reported = %v", msgs)
	}
}

func TestShutdown(t *testing.T) {
	closer := &countCloser{}
	app := mustCreate(t, newBuilder(t).
		WithLogger(func(*App) (*slog.Logger, io.Closer, error) { return slog.New(slog.DiscardHandler), closer, nil }))
	var finished atomic.Bool
	terminated := 0
	app.Terminating(func(context.Context) error { terminated++; return nil })
	app.Defer(context.Background(), func(context.Context) error {
		time.Sleep(20 * time.Millisecond)
		finished.Store(true)
		return nil
	})
	if err := app.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !finished.Load() || terminated != 1 || closer.n != 1 {
		t.Errorf("finished=%v terminated=%d closes=%d", finished.Load(), terminated, closer.n)
	}
	// Shutdown is idempotent.
	if err := app.Shutdown(context.Background()); err != nil || terminated != 1 || closer.n != 1 {
		t.Error("second Shutdown repeated work")
	}
	// After shutdown, Defer runs synchronously.
	ran := false
	app.Defer(context.Background(), func(context.Context) error { ran = true; return nil })
	if !ran {
		t.Error("Defer after Shutdown should run synchronously")
	}
}

func TestShutdownTimeout(t *testing.T) {
	app := mustCreate(t, newBuilder(t))
	release := make(chan struct{})
	defer close(release)
	app.Defer(context.Background(), func(context.Context) error { <-release; return nil })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if err := app.Shutdown(ctx); !stderrors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v, want deadline exceeded", err)
	}
}

func TestShutdownJoinsErrors(t *testing.T) {
	closeErr := stderrors.New("close failed")
	app := mustCreate(t, newBuilder(t).
		WithLogger(func(*App) (*slog.Logger, io.Closer, error) {
			return slog.New(slog.DiscardHandler), errCloser{closeErr}, nil
		}))
	termErr := stderrors.New("terminate failed")
	app.Terminating(func(context.Context) error { return termErr })
	err := app.Shutdown(context.Background())
	if !stderrors.Is(err, closeErr) || !stderrors.Is(err, termErr) {
		t.Errorf("err = %v", err)
	}
}

type errCloser struct{ err error }

func (c errCloser) Close() error { return c.err }

// syncRec is a concurrency-safe slog handler that records messages.
type syncRec struct {
	mu   sync.Mutex
	msgs []string
}

func (r *syncRec) Enabled(context.Context, slog.Level) bool { return true }
func (r *syncRec) Handle(_ context.Context, rec slog.Record) error {
	r.mu.Lock()
	r.msgs = append(r.msgs, rec.Message)
	r.mu.Unlock()
	return nil
}
func (r *syncRec) WithAttrs([]slog.Attr) slog.Handler { return r }
func (r *syncRec) WithGroup(string) slog.Handler      { return r }

func (r *syncRec) messages() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.msgs)
}

func TestForgetDeferred(t *testing.T) {
	app := mustCreate(t, newBuilder(t).WithDeferWorkers(1))
	ctx, d := app.withDeferred(context.Background())
	var ran atomic.Int32
	app.Defer(ctx, func(context.Context) error { ran.Add(1); return nil }, DeferName("report"))
	app.Defer(ctx, func(context.Context) error { ran.Add(10); return nil })
	app.ForgetDeferred(ctx, "report")
	app.ForgetDeferred(context.Background(), "report") // outside a request: no-op
	app.flush(d, false)
	if err := app.WaitDeferred(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := ran.Load(); got != 10 {
		t.Errorf("ran = %d, want only the unnamed callback (10)", got)
	}
}

func TestShutdownTimeoutOption(t *testing.T) {
	if got := mustCreate(t, newBuilder(t)).shutdownTimeout; got != defaultShutdownTimeout {
		t.Errorf("default = %v, want %v", got, defaultShutdownTimeout)
	}
	if got := mustCreate(t, newBuilder(t).WithShutdownTimeout(3*time.Second)).shutdownTimeout; got != 3*time.Second {
		t.Errorf("WithShutdownTimeout(3s) = %v", got)
	}
}
