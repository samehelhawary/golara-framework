package errors

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
)

// recorder is a Logger that records log calls.
type recorder struct {
	mu      sync.Mutex
	entries []entry
}

type entry struct {
	level slog.Level
	msg   string
	attrs map[string]string
}

func (r *recorder) LogAttrs(_ context.Context, level slog.Level, msg string, attrs ...slog.Attr) {
	m := map[string]string{}
	for _, a := range attrs {
		m[a.Key] = a.Value.String()
	}
	r.mu.Lock()
	r.entries = append(r.entries, entry{level, msg, m})
	r.mu.Unlock()
}

func (r *recorder) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.entries)
}

type customErr struct{ msg string }

func (e *customErr) Error() string { return e.msg }

type ignoredErr struct{}

func (ignoredErr) Error() string   { return "ignored" }
func (ignoredErr) ShouldntReport() {}

type selfReporting struct{ handled bool }

func (e *selfReporting) Error() string                 { return "self" }
func (e *selfReporting) Report(_ context.Context) bool { return e.handled }

type withContext struct{}

func (withContext) Error() string { return "ctx" }
func (withContext) ReportContext() []slog.Attr {
	return []slog.Attr{slog.String("order_id", "42")}
}

// nonComparable has a slice field, so comparing two values of it panics.
type nonComparable struct{ parts []string }

func (e nonComparable) Error() string { return strings.Join(e.parts, ",") }

func TestReportLogsAtErrorLevel(t *testing.T) {
	// Source: FoundationExceptionsHandlerTest::testHandlerReportsExceptionAsContext
	rec := &recorder{}
	h := NewHandler(rec)
	h.Report(context.Background(), &customErr{"boom"})
	if rec.count() != 1 {
		t.Fatalf("entries = %d, want 1", rec.count())
	}
	e := rec.entries[0]
	if e.level != slog.LevelError || e.msg != "boom" || e.attrs["error_type"] != "*errors.customErr" {
		t.Errorf("unexpected entry: %+v", e)
	}
}

func TestReportNilIsIgnored(t *testing.T) {
	rec := &recorder{}
	NewHandler(rec).Report(context.Background(), nil)
	if rec.count() != 0 {
		t.Error("nil error was reported")
	}
}

func TestDontReport(t *testing.T) {
	tests := []struct {
		name  string
		setup func(h *Handler)
		err   error
		want  int
	}{
		{"ShouldntReport marker", func(*Handler) {}, ignoredErr{}, 0},
		// Source: FoundationExceptionsHandlerTest::testHandlerIgnoresNotReportableExceptions
		{"DontReport type", func(h *Handler) { DontReport[*customErr](h) }, &customErr{"x"}, 0},
		{"DontReport type matches wrapped", func(h *Handler) { DontReport[*customErr](h) }, Errorf("w: %w", &customErr{"x"}), 0},
		{"DontReport other type", func(h *Handler) { DontReport[*HTTPError](h) }, &customErr{"x"}, 1},
		// Source: FoundationExceptionsHandlerTest::testItCanSkipExceptionReportingUsingCallback
		{"DontReportWhen", func(h *Handler) {
			h.DontReportWhen(func(err error) bool { return strings.HasPrefix(err.Error(), "skip") })
		}, New("skip me"), 0},
		// Source: FoundationExceptionsHandlerTest::testItCanSampleExceptionsByClass, testItDoesNotThrottleExceptionsByDefault
		{"Throttle drops", func(h *Handler) {
			h.Throttle(func(context.Context, error) bool { return false })
		}, New("x"), 0},
		{"Throttle allows", func(h *Handler) {
			h.Throttle(func(context.Context, error) bool { return true })
		}, New("x"), 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := &recorder{}
			h := NewHandler(rec)
			tt.setup(h)
			h.Report(context.Background(), tt.err)
			if rec.count() != tt.want {
				t.Errorf("entries = %d, want %d", rec.count(), tt.want)
			}
			wantShould := tt.want == 1 || strings.HasPrefix(tt.name, "Throttle")
			if got := h.ShouldReport(tt.err); got != wantShould {
				t.Errorf("ShouldReport = %v, want %v", got, wantShould)
			}
		})
	}
}

func TestReportCallbacks(t *testing.T) {
	// Source: FoundationExceptionsHandlerTest::testHandlerReportsExceptionUsingCallableClass
	t.Run("callback continues to default logging", func(t *testing.T) {
		rec := &recorder{}
		h := NewHandler(rec)
		var seen string
		Report(h, func(_ context.Context, err *customErr) bool { seen = err.msg; return true })
		h.Report(context.Background(), &customErr{"hello"})
		if seen != "hello" || rec.count() != 1 {
			t.Errorf("seen=%q entries=%d", seen, rec.count())
		}
	})
	t.Run("callback returning false stops", func(t *testing.T) {
		rec := &recorder{}
		h := NewHandler(rec)
		calls := 0
		Report(h, func(context.Context, *customErr) bool { calls++; return false })
		Report(h, func(context.Context, *customErr) bool { calls++; return true })
		h.Report(context.Background(), &customErr{"x"})
		if calls != 1 || rec.count() != 0 {
			t.Errorf("calls=%d entries=%d, want 1 and 0", calls, rec.count())
		}
	})
	t.Run("callback for other type is skipped", func(t *testing.T) {
		rec := &recorder{}
		h := NewHandler(rec)
		Report(h, func(context.Context, *HTTPError) bool { t.Error("wrong callback ran"); return false })
		h.Report(context.Background(), &customErr{"x"})
		if rec.count() != 1 {
			t.Errorf("entries = %d, want 1", rec.count())
		}
	})
}

func TestSelfReporter(t *testing.T) {
	// Source: FoundationExceptionsHandlerTest::testHandlerCallsReportMethodWithDependencies
	rec := &recorder{}
	h := NewHandler(rec)
	h.Report(context.Background(), &selfReporting{handled: true})
	h.Report(context.Background(), &selfReporting{handled: false})
	if rec.count() != 1 {
		t.Errorf("entries = %d, want 1 (only the unhandled one)", rec.count())
	}
}

func TestMap(t *testing.T) {
	rec := &recorder{}
	h := NewHandler(rec)
	Map(h, func(e *customErr) error { return HTTP(400, "mapped: "+e.msg) })
	h.Report(context.Background(), &customErr{"orig"})
	if rec.count() != 1 || rec.entries[0].msg != "mapped: orig" || rec.entries[0].attrs["status"] != "400" {
		t.Errorf("unexpected entries: %+v", rec.entries)
	}
}

func TestLevelAndContext(t *testing.T) {
	// Source: FoundationExceptionsHandlerTest::testHandlerReportsExceptionWithCustomLogLevel, testHandlerCallsContextMethodIfPresent
	rec := &recorder{}
	h := NewHandler(rec)
	Level[*customErr](h, slog.LevelWarn)
	h.Context(func(context.Context, error) []slog.Attr { return []slog.Attr{slog.String("request_id", "r1")} })

	h.Report(context.Background(), &customErr{"warn me"})
	h.Report(context.Background(), withContext{})

	if rec.entries[0].level != slog.LevelWarn || rec.entries[0].attrs["request_id"] != "r1" {
		t.Errorf("first entry: %+v", rec.entries[0])
	}
	if rec.entries[1].level != slog.LevelError || rec.entries[1].attrs["order_id"] != "42" {
		t.Errorf("second entry: %+v", rec.entries[1])
	}
}

func TestPanicErrorIncludesStack(t *testing.T) {
	rec := &recorder{}
	NewHandler(rec).Report(context.Background(), NewPanicError("bad"))
	if !strings.Contains(rec.entries[0].attrs["stack"], "goroutine") {
		t.Error("stack attribute missing")
	}
}

func TestDontReportDuplicates(t *testing.T) {
	// Source: FoundationExceptionsHandlerTest::testItReportsDuplicateExceptions, testItCanDedupeExceptions
	rec := &recorder{}
	h := NewHandler(rec)
	h.DontReportDuplicates()
	ctx := context.Background()

	e := &customErr{"once"}
	h.Report(ctx, e)
	h.Report(ctx, e)
	h.Report(ctx, &customErr{"once"}) // a different value with the same text
	if rec.count() != 2 {
		t.Errorf("entries = %d, want 2", rec.count())
	}

	// Errors whose type is not comparable must not panic, and are never deduplicated.
	nc := nonComparable{parts: []string{"a"}}
	h.Report(ctx, nc)
	h.Report(ctx, nc)
	if rec.count() != 4 {
		t.Errorf("entries = %d, want 4", rec.count())
	}
}

func TestDuplicatesRingIsBounded(t *testing.T) {
	rec := &recorder{}
	h := NewHandler(rec)
	h.DontReportDuplicates()
	first := &customErr{"first"}
	h.Report(context.Background(), first)
	for range recentSize {
		h.Report(context.Background(), &customErr{"filler"})
	}
	// first has been evicted from the ring, so it is reported again.
	h.Report(context.Background(), first)
	if rec.count() != recentSize+2 {
		t.Errorf("entries = %d, want %d", rec.count(), recentSize+2)
	}
}

func TestNilLoggerAndSetLogger(t *testing.T) {
	h := NewHandler(nil)
	h.Report(context.Background(), io.EOF) // must not panic
	rec := &recorder{}
	h.SetLogger(rec)
	h.Report(context.Background(), io.EOF)
	if rec.count() != 1 {
		t.Errorf("entries = %d, want 1", rec.count())
	}
}

func TestConcurrentReport(t *testing.T) {
	rec := &recorder{}
	h := NewHandler(rec)
	h.DontReportDuplicates()
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 100 {
				h.Report(context.Background(), &customErr{"c"})
			}
		})
	}
	wg.Wait()
	if rec.count() != 800 {
		t.Errorf("entries = %d, want 800", rec.count())
	}
}

func TestSlogLoggerSatisfiesLogger(t *testing.T) {
	var _ Logger = slog.New(slog.DiscardHandler)
}

func BenchmarkReport(b *testing.B) {
	b.ReportAllocs()
	h := NewHandler(slog.New(slog.DiscardHandler))
	DontReport[*HTTPError](h)
	err := &customErr{"bench"}
	ctx := context.Background()
	for b.Loop() {
		h.Report(ctx, err)
	}
}

func TestRenderHooks(t *testing.T) {
	h := NewHandler(nil)
	if h.MapError(nil) != nil || h.RenderJSONWhen() != nil || h.Responder() != nil || len(h.Renderers()) != 0 {
		t.Fatal("new handler should have no render hooks")
	}
	sentinel := New("mapped")
	Map(h, func(*HTTPError) error { return sentinel })
	if !Is(h.MapError(HTTP(404)), sentinel) {
		t.Error("MapError should apply Map callbacks")
	}
	h.AddRenderer(func(context.Context, error) (bool, error) { return true, nil })
	h.SetRenderJSONWhen(func(context.Context, error) bool { return true })
	h.SetResponder(func(_ context.Context, _ error, render func() error) error { return render() })
	if len(h.Renderers()) != 1 || h.RenderJSONWhen() == nil || h.Responder() == nil {
		t.Error("hooks not stored")
	}
	h.DontFlash("password", "token")
	if got := h.DontFlashKeys(); len(got) != len(DefaultDontFlash())+1 {
		t.Errorf("DontFlashKeys = %v", got)
	}
}
