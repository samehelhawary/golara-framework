package concurrency

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	golaraerrors "github.com/samehelhawary/golara-framework/errors"
)

var bg = context.Background()

func val[T any](v T) Task[T] {
	return func(context.Context) (T, error) { return v, nil }
}

// noLeak fails t when goroutines started by the test are still running
// shortly after it ends (a small stand-in for goleak).
func noLeak(t *testing.T) {
	t.Helper()
	before := runtime.NumGoroutine()
	t.Cleanup(func() {
		deadline := time.Now().Add(2 * time.Second)
		for runtime.NumGoroutine() > before && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		if n := runtime.NumGoroutine(); n > before {
			t.Errorf("%d goroutines leaked", n-before)
		}
	})
}

// Source: ConcurrencyTest::testWorkCanBeDistributed,
// testRunPreservesCallbackOrder
func TestRun(t *testing.T) {
	noLeak(t)
	slow := func(d time.Duration, v int) Task[int] {
		return func(context.Context) (int, error) { time.Sleep(d); return v, nil }
	}
	got, err := Run(bg, slow(30*time.Millisecond, 2), slow(0, 4), slow(10*time.Millisecond, 6))
	if err != nil || fmt.Sprint(got) != "[2 4 6]" {
		t.Errorf("Run = %v, %v", got, err)
	}
	if got, err := Run[int](bg); err != nil || len(got) != 0 {
		t.Errorf("no tasks: %v %v", got, err)
	}
}

// Source: ConcurrencyTest::testOutputIsMappedToArrayInput
func TestRunMap(t *testing.T) {
	got, err := RunMap(bg, map[string]Task[int]{"first": val(2), "second": val(4)})
	if err != nil || got["first"] != 2 || got["second"] != 4 || len(got) != 2 {
		t.Errorf("RunMap = %v, %v", got, err)
	}
	boom := errors.New("boom")
	if _, err := RunMap(bg, map[string]Task[int]{"x": func(context.Context) (int, error) { return 0, boom }}); !errors.Is(err, boom) {
		t.Errorf("err = %v", err)
	}
}

// Source: ConcurrencyTest::testRunHandlerProcessErrorCode,
// testRunHandlerProcessErrorWithDefaultExceptionWithoutParam,
// testRunHandlerProcessErrorWithCustomExceptionWithoutParam,
// testRunHandlerProcessErrorWithCustomExceptionWithParam
func TestRunErrors(t *testing.T) {
	noLeak(t)
	type custom struct{ error }
	boom := custom{errors.New("custom")}
	cancelled := make(chan bool, 1)
	_, err := Run(bg,
		func(context.Context) (int, error) { return 0, boom },
		func(ctx context.Context) (int, error) {
			select {
			case <-ctx.Done():
				cancelled <- true
			case <-time.After(5 * time.Second):
				cancelled <- false
			}
			return 0, nil
		})
	var c custom
	if !errors.As(err, &c) {
		t.Errorf("err = %v, want the task's error", err)
	}
	if !<-cancelled {
		t.Error("the other task's ctx was not cancelled")
	}
}

// A panic in a task becomes a *errors.PanicError.
func TestRunPanics(t *testing.T) {
	_, err := Run(bg, func(context.Context) (int, error) { panic("exit(1)") })
	var pe *golaraerrors.PanicError
	if !errors.As(err, &pe) || pe.Value != "exit(1)" {
		t.Errorf("err = %v", err)
	}
	// Source: ConcurrencyTest::testRunHandlerProcessErrorWithFalseyParam
	_, err = Run(bg, func(context.Context) (int, error) { panic(0) })
	if !errors.As(err, &pe) {
		t.Errorf("falsey panic err = %v", err)
	}
}

func TestRunTyped(t *testing.T) {
	a, b, err := Run2(bg, val(1), val("two"))
	if err != nil || a != 1 || b != "two" {
		t.Errorf("Run2 = %v %v %v", a, b, err)
	}
	a3, b3, c3, err := Run3(bg, val(1), val("2"), val(3.0))
	if err != nil || a3 != 1 || b3 != "2" || c3 != 3.0 {
		t.Error("Run3")
	}
	a4, b4, c4, d4, err := Run4(bg, val(1), val(2), val(3), val(true))
	if err != nil || a4+b4+c4 != 6 || !d4 {
		t.Error("Run4")
	}
	a5, b5, c5, d5, e5, err := Run5(bg, val(1), val(2), val(3), val(4), val("5"))
	if err != nil || a5+b5+c5+d5 != 10 || e5 != "5" {
		t.Error("Run5")
	}
	boom := errors.New("boom")
	bad := func(context.Context) (int, error) { return 0, boom }
	if _, _, err := Run2(bg, val(1), bad); !errors.Is(err, boom) {
		t.Error("Run2 error")
	}
	if _, _, _, err := Run3(bg, val(1), val(2), bad); !errors.Is(err, boom) {
		t.Error("Run3 error")
	}
	if _, _, _, _, err := Run4(bg, val(1), val(2), val(3), bad); !errors.Is(err, boom) {
		t.Error("Run4 error")
	}
	if _, _, _, _, _, err := Run5(bg, val(1), val(2), val(3), val(4), bad); !errors.Is(err, boom) {
		t.Error("Run5 error")
	}
}

// All and Map respect the limit.
func TestAllAndMapLimit(t *testing.T) {
	noLeak(t)
	var active, peak atomic.Int32
	work := func(context.Context) error {
		n := active.Add(1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
		active.Add(-1)
		return nil
	}
	tasks := make([]func(context.Context) error, 10)
	for i := range tasks {
		tasks[i] = work
	}
	if err := All(bg, 3, tasks...); err != nil {
		t.Fatal(err)
	}
	if p := peak.Load(); p > 3 || p < 1 {
		t.Errorf("peak = %d", p)
	}
	out, err := Map(bg, 2, []int{1, 2, 3, 4}, func(_ context.Context, i int) (string, error) {
		return fmt.Sprint(i * i), nil
	})
	if err != nil || fmt.Sprint(out) != "[1 4 9 16]" {
		t.Errorf("Map = %v %v", out, err)
	}
	boom := errors.New("boom")
	if _, err := Map(bg, 0, []int{1, 2}, func(_ context.Context, i int) (int, error) {
		if i == 2 {
			return 0, boom
		}
		return i, nil
	}); !errors.Is(err, boom) {
		t.Errorf("Map err = %v", err)
	}
	if err := All(bg, 0, func(context.Context) error { panic("x") }); err == nil {
		t.Error("All panic not returned")
	}
}

// Source: ConcurrencyTest::testContextIsPropagatedToConcurrentProcesses,
// testRunPassesContextWhenFacadesAreNotRegistered
func TestContextPropagates(t *testing.T) {
	type key struct{}
	ctx := context.WithValue(bg, key{}, "v")
	got, err := Run(ctx, func(ctx context.Context) (string, error) { return ctx.Value(key{}).(string), nil })
	if err != nil || got[0] != "v" {
		t.Errorf("%v %v", got, err)
	}
}

// WithSync runs the tasks one after another, in order, and stops at the
// first error.
func TestWithSync(t *testing.T) {
	ctx := WithSync(bg)
	var order []int
	var mu sync.Mutex
	step := func(i int) Task[int] {
		return func(context.Context) (int, error) {
			mu.Lock()
			order = append(order, i)
			mu.Unlock()
			return i, nil
		}
	}
	if _, err := Run(ctx, step(1), step(2), step(3)); err != nil || fmt.Sprint(order) != "[1 2 3]" {
		t.Errorf("order %v %v", order, err)
	}
	boom := errors.New("boom")
	ran := false
	err := All(ctx, 0, func(context.Context) error { return boom }, func(context.Context) error { ran = true; return nil })
	if !errors.Is(err, boom) || ran {
		t.Errorf("sync All: %v ran=%v", err, ran)
	}
	done := false
	Defer(ctx, func(context.Context) error { done = true; return nil })
	if !done {
		t.Error("sync Defer did not run at once")
	}
}

// Source: ConcurrencyTest::testDeferPassesContextWhenFacadesAreNotRegistered
// (without an application, Defer runs the tasks on goroutines with a
// detached ctx)
func TestDeferWithoutApp(t *testing.T) {
	UseDeferrer(nil)
	type key struct{}
	ctx, cancel := context.WithCancel(context.WithValue(bg, key{}, "v"))
	cancel()
	got := make(chan string, 2)
	Defer(ctx, func(ctx context.Context) error {
		if ctx.Err() != nil {
			got <- "cancelled"
		} else {
			got <- ctx.Value(key{}).(string)
		}
		return nil
	}, func(context.Context) error { panic("dropped") })
	if v := <-got; v != "v" {
		t.Errorf("deferred ctx: %q", v)
	}
}

// A deferrer takes the tasks it accepts; the others run on goroutines.
func TestUseDeferrer(t *testing.T) {
	var taken atomic.Int32
	UseDeferrer(func(_ context.Context, task func(context.Context) error) bool {
		taken.Add(1)
		return true
	})
	defer UseDeferrer(nil)
	Defer(bg, func(context.Context) error { return nil }, func(context.Context) error { return nil })
	if taken.Load() != 2 {
		t.Errorf("taken = %d", taken.Load())
	}
	UseDeferrer(func(context.Context, func(context.Context) error) bool { return false })
	ran := make(chan struct{})
	Defer(bg, func(context.Context) error { close(ran); return nil })
	select {
	case <-ran:
	case <-time.After(2 * time.Second):
		t.Error("refused task did not run")
	}
}

func BenchmarkRun2(b *testing.B) {
	b.ReportAllocs()
	x, y := val(1), val("a")
	for b.Loop() {
		if _, _, err := Run2(bg, x, y); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkAll(b *testing.B) {
	b.ReportAllocs()
	nop := func(context.Context) error { return nil }
	tasks := []func(context.Context) error{nop, nop, nop, nop, nop, nop, nop, nop}
	for b.Loop() {
		if err := All(bg, 4, tasks...); err != nil {
			b.Fatal(err)
		}
	}
}
