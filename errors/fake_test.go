package errors

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
)

// fakeT records failures for the fake's assertions.
type fakeT struct {
	testing.TB
	mu   sync.Mutex
	msgs []string
}

func (f *fakeT) Errorf(format string, args ...any) {
	f.mu.Lock()
	f.msgs = append(f.msgs, fmt.Sprintf(format, args...))
	f.mu.Unlock()
}

func (f *fakeT) take() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	m := f.msgs
	f.msgs = nil
	return m
}

type otherErr struct{}

func (otherErr) Error() string { return "other" }

// Source: ExceptionsFacadeTest::testFakeAssertReported and friends.
func TestFakeAssertions(t *testing.T) {
	rec := &recorder{}
	h := NewHandler(rec)
	ctx := context.Background()
	f := Fake(t, h)
	ft := &fakeT{TB: t}

	f.AssertNothingReported(ft)
	h.Report(ctx, &customErr{"one"})
	h.Report(ctx, fmt.Errorf("wrapped: %w", &customErr{"two"}))
	if rec.count() != 0 {
		t.Fatalf("faked errors were logged")
	}
	if f.Handler() != h || len(f.Reported()) != 2 || f.FirstReported().Error() != "one" {
		t.Fatalf("reported = %v", f.Reported())
	}

	AssertReported[*customErr](ft, f)
	AssertReported(ft, f, func(e *customErr) bool { return e.msg == "two" })
	AssertNotReported[otherErr](ft, f)
	AssertNotReported(ft, f, func(e *customErr) bool { return e.msg == "three" })
	f.AssertReportedCount(ft, 2)
	if got := ft.take(); len(got) != 0 {
		t.Fatalf("unexpected failures %q", got)
	}

	AssertReported[otherErr](ft, f)
	AssertReported(ft, f, func(e *customErr) bool { return false })
	AssertNotReported[*customErr](ft, f)
	f.AssertReportedCount(ft, 1)
	f.AssertNothingReported(ft)
	want := []string{
		"The expected [errors.otherErr] exception was not reported.",
		"The expected [*errors.customErr] exception was not reported.",
		"The expected [*errors.customErr] exception was reported.",
		"The total number of exceptions reported was 2 instead of 1.",
		"The following exceptions were reported: *errors.customErr, *fmt.wrapError.",
	}
	if got := ft.take(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("failures:\n%s", strings.Join(got, "\n"))
	}
	AssertReported[error](ft, f)
	if got := ft.take(); len(got) != 0 {
		t.Errorf("interface type: %q", got)
	}
	if typeNameOf[error]() != "error" {
		t.Errorf("typeNameOf[error] = %s", typeNameOf[error]())
	}
}

// Source: ExceptionsFacadeTest::testFakeAssertReportedWithFakedExceptions,
// testAppReportablesAreNotCalledIfExceptionIsNotFaked.
func TestFakeOnlySomeErrors(t *testing.T) {
	rec := &recorder{}
	h := NewHandler(rec)
	f := Fake(t, h, Matches[*customErr]())
	h.Report(context.Background(), &customErr{"faked"})
	h.Report(context.Background(), otherErr{})
	if len(f.Reported()) != 1 || rec.count() != 1 {
		t.Errorf("reported = %v, logged = %d", f.Reported(), rec.count())
	}
}

// Source: ExceptionsFacadeTest::testThrowOnReport,
// testThrowOnReportDoesNotThrowExceptionsThatShouldNotBeReported,
// testThrowReportedExceptionsWhenThereIsNone.
func TestFakeFailOnReportAndShouldReport(t *testing.T) {
	h := NewHandler(nil)
	DontReport[otherErr](h)
	ft := &fakeT{TB: t}
	f := Fake(ft, h)
	if f.FirstReported() != nil {
		t.Errorf("FirstReported without reports")
	}
	f.FailOnReport()
	h.Report(context.Background(), otherErr{})
	h.Report(context.Background(), ignoredErr{})
	if len(f.Reported()) != 0 || len(ft.take()) != 0 {
		t.Errorf("errors that should not be reported were recorded")
	}
	h.Report(context.Background(), &customErr{"boom"})
	if got := ft.take(); len(got) != 1 || got[0] != "An error was reported: boom" {
		t.Errorf("FailOnReport = %q", got)
	}
}

func TestFakeRestoredAtCleanup(t *testing.T) {
	rec := &recorder{}
	h := NewHandler(rec)
	var outer *ReportFake
	t.Run("inner", func(t *testing.T) {
		outer = Fake(t, h)
		t.Run("nested", func(t *testing.T) {
			Fake(t, h)
			h.Report(context.Background(), &customErr{"x"})
		})
		h.Report(context.Background(), &customErr{"y"})
	})
	if len(outer.Reported()) != 1 || outer.Reported()[0].Error() != "y" {
		t.Errorf("outer fake = %v", outer.Reported())
	}
	h.Report(context.Background(), &customErr{"z"})
	if rec.count() != 1 {
		t.Errorf("the handler should log again after the fakes end, logged %d", rec.count())
	}
}

func TestRenderHook(t *testing.T) {
	RunRenderHook(context.Background(), New("ignored"))
	var got error
	ctx := WithRenderHook(context.Background(), func(err error) { got = err })
	RunRenderHook(ctx, New("boom"))
	if got == nil || got.Error() != "boom" {
		t.Errorf("hook got %v", got)
	}
}
