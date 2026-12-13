package errors

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"runtime"
	"strings"
	"testing"
)

// originOfStack creates an error with a stack; its frame is the origin.
func originOfStack() error { return WithStack(&customErr{"boom"}) }

func firstFrame(pcs []uintptr) runtime.Frame {
	f, _ := runtime.CallersFrames(pcs).Next()
	return f
}

func TestWithStack(t *testing.T) {
	if WithStack(nil) != nil {
		t.Fatal("WithStack(nil) should be nil")
	}
	err := originOfStack()
	se, ok := err.(*StackError) //nolint:errorlint // the concrete wrapper is under test
	if !ok {
		t.Fatalf("WithStack returned %T", err)
	}
	if err.Error() != "boom" {
		t.Errorf("Error() = %q, want the wrapped message", err.Error())
	}
	if f := firstFrame(se.Callers()); !strings.HasSuffix(f.Function, ".originOfStack") {
		t.Errorf("first frame = %s, want originOfStack", f.Function)
	}
	if got, ok := AsType[*customErr](err); !ok || got.msg != "boom" {
		t.Error("AsType does not see through the wrapper")
	}
	if Unwrap(err) != se.Err { //nolint:errorlint // identity is the point
		t.Error("Unwrap should return the annotated error")
	}
	if (&StackError{}).Error() != "<nil>" {
		t.Error("an empty StackError should not panic")
	}
}

func TestWithStackWrapsOnce(t *testing.T) {
	inner := WithStack(io.EOF)
	if WithStack(inner) != inner { //nolint:errorlint // identity is the point
		t.Error("a second WithStack should return the error unchanged")
	}
	outer := fmt.Errorf("read: %w", inner)
	if WithStack(outer) != outer { //nolint:errorlint // identity is the point
		t.Error("an error wrapping a stack should be returned unchanged")
	}
	if !Is(outer, io.EOF) {
		t.Error("Is does not see through the wrapper")
	}
	pe := NewPanicError("x")
	if WithStack(pe) != error(pe) { //nolint:errorlint // identity is the point
		t.Error("a panic error already has a stack")
	}
	if _, ok := WithStack(&StackError{Err: io.EOF}).(*StackError); !ok { //nolint:errorlint // the concrete wrapper is under test
		t.Error("a StackError without frames should be wrapped")
	}
}

func TestWithStackIsTransparentToTheHandler(t *testing.T) {
	ctx := context.Background()
	rec := &recorder{}
	h := NewHandler(rec)
	h.Report(ctx, WithStack(&customErr{"boom"}))
	if rec.count() != 1 || rec.entries[0].attrs["error_type"] != "*errors.customErr" || rec.entries[0].msg != "boom" {
		t.Fatalf("entries = %+v, want error_type of the wrapped error", rec.entries)
	}

	tests := []struct {
		name  string
		setup func(h *Handler, called *bool)
		err   error
		want  int // log entries
	}{
		{"DontReport", func(h *Handler, _ *bool) { DontReport[*customErr](h) }, &customErr{"x"}, 0},
		{"ShouldntReport", func(*Handler, *bool) {}, ignoredErr{}, 0},
		{"Report callback", func(h *Handler, called *bool) {
			Report(h, func(_ context.Context, e *customErr) bool { *called = true; return false })
		}, &customErr{"x"}, 0},
		{"Map", func(h *Handler, called *bool) {
			Map(h, func(e *customErr) error { *called = true; return ignoredErr{} })
		}, &customErr{"x"}, 0},
		{"SelfReporter", func(*Handler, *bool) {}, &selfReporting{handled: true}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := &recorder{}
			h := NewHandler(rec)
			var called bool
			tt.setup(h, &called)
			err := WithStack(tt.err)
			if h.ShouldReport(err) != h.ShouldReport(tt.err) {
				t.Error("ShouldReport differs for the wrapped error")
			}
			h.Report(ctx, err)
			if rec.count() != tt.want {
				t.Errorf("entries = %d, want %d", rec.count(), tt.want)
			}
		})
	}

	rec = &recorder{}
	h = NewHandler(rec)
	Level[*customErr](h, slog.LevelWarn)
	h.Report(ctx, WithStack(&customErr{"warn"}))
	h.Report(ctx, WithStack(withContext{}))
	if rec.entries[0].level != slog.LevelWarn {
		t.Error("Level does not see through the wrapper")
	}
	if rec.entries[1].attrs["order_id"] != "42" {
		t.Error("ContextProvider does not see through the wrapper")
	}
}

func TestWithStackThrottleKeyAndFakeNames(t *testing.T) {
	h := NewHandler(&recorder{})
	h.HashThrottleKeys(false)
	l := &countingLimiter{inner: memoryLimiterAt(&fakeClock{})}
	h.SetRateLimiter(func() (RateLimiter, error) { return l, nil })
	ThrottleUsing(h, func(context.Context, error) Throttle { return PerSecond(5) })
	h.Report(context.Background(), WithStack(&customErr{"y"}))
	if len(l.keys) != 1 || l.keys[0] != ThrottleKeyPrefix+"*errors.customErr" {
		t.Errorf("keys = %v, want the wrapped type", l.keys)
	}

	h2 := NewHandler(&recorder{})
	f := Fake(t, h2)
	ft := &fakeT{TB: t}
	h2.Report(context.Background(), WithStack(&customErr{"z"}))
	AssertReported[*customErr](ft, f)
	f.AssertNothingReported(ft)
	got := ft.take()
	if len(got) != 1 || got[0] != "The following exceptions were reported: *errors.customErr." {
		t.Errorf("failures = %q", got)
	}
}
