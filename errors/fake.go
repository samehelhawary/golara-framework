package errors

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/samehelhawary/golara-framework/support"
)

// TB is the part of testing.TB the fakes and assertions use.
type TB = support.TB

// ReportFake records the errors a Handler is asked to report instead of
// reporting them: the source framework's Exceptions::fake(). Create it
// with Fake; it is removed when the test ends.
type ReportFake struct {
	h     *Handler
	only  []func(error) bool
	t     TB
	mu    sync.Mutex
	errs  []error
	fail  bool
	inner *ReportFake // the fake this one replaced, restored on cleanup
}

// Matches returns a matcher for Fake's only list: it reports whether an
// error's chain holds an E, as errors.As does.
func Matches[E error]() func(error) bool {
	return func(err error) bool {
		_, ok := AsType[E](err)
		return ok
	}
}

// Fake makes h record reported errors until the test ends. With only
// matchers (see Matches), just the matching errors are faked; the others
// go through h's pipeline as usual.
//
// A faked error that h should not report (DontReport, ShouldntReport and
// the other rules of ShouldReport) is dropped, not recorded, as in the
// source framework. Report callbacks and logging do not run for faked
// errors.
func Fake(t TB, h *Handler, only ...func(error) bool) *ReportFake {
	t.Helper()
	f := &ReportFake{h: h, only: only, t: t}
	f.inner = h.fake.Swap(f)
	t.Cleanup(func() { h.fake.CompareAndSwap(f, f.inner) })
	return f
}

// Handler returns the handler the fake is installed on.
func (f *ReportFake) Handler() *Handler { return f.h }

// intercept records err when it is faked and reports whether it was.
func (f *ReportFake) intercept(err error) bool {
	if len(f.only) > 0 && !matchesAny(f.only, err) {
		return false
	}
	if !f.h.ShouldReport(err) {
		return true
	}
	f.mu.Lock()
	f.errs = append(f.errs, err)
	fail := f.fail
	f.mu.Unlock()
	if fail {
		f.t.Errorf("An error was reported: %v", err)
	}
	return true
}

func matchesAny(ms []func(error) bool, err error) bool {
	for _, m := range ms {
		if m(err) {
			return true
		}
	}
	return false
}

// FailOnReport makes every error reported from now on fail the test,
// the source framework's throwOnReport: Go cannot throw from Report, so
// the failure is reported where the error was.
func (f *ReportFake) FailOnReport() *ReportFake {
	f.mu.Lock()
	f.fail = true
	f.mu.Unlock()
	return f
}

// Reported returns the recorded errors, oldest first.
func (f *ReportFake) Reported() []error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]error(nil), f.errs...)
}

// FirstReported returns the first recorded error, or nil: the source
// framework's throwFirstReported, for a test to return or inspect.
func (f *ReportFake) FirstReported() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.errs) == 0 {
		return nil
	}
	return f.errs[0]
}

func typeNameOf[E error]() string {
	var zero E
	n := fmt.Sprintf("%T", zero)
	if n == "<nil>" {
		n = fmt.Sprintf("%T", (*E)(nil))[1:]
	}
	return n
}

// ReportedOf returns the recorded errors whose chain holds an E that
// passes every predicate.
func ReportedOf[E error](f *ReportFake, pred ...func(E) bool) []E {
	var out []E
	for _, err := range f.Reported() {
		e, ok := AsType[E](err)
		if !ok {
			continue
		}
		pass := true
		for _, p := range pred {
			if !p(e) {
				pass = false
				break
			}
		}
		if pass {
			out = append(out, e)
		}
	}
	return out
}

// AssertReported asserts an error holding an E (passing the predicates)
// was reported.
func AssertReported[E error](t TB, f *ReportFake, pred ...func(E) bool) {
	t.Helper()
	if len(ReportedOf(f, pred...)) == 0 {
		t.Errorf("The expected [%s] exception was not reported.", typeNameOf[E]())
	}
}

// AssertNotReported asserts no error holding an E (passing the
// predicates) was reported.
func AssertNotReported[E error](t TB, f *ReportFake, pred ...func(E) bool) {
	t.Helper()
	if len(ReportedOf(f, pred...)) > 0 {
		t.Errorf("The expected [%s] exception was reported.", typeNameOf[E]())
	}
}

// AssertReportedCount asserts how many errors were reported.
func (f *ReportFake) AssertReportedCount(t TB, n int) {
	t.Helper()
	if total := len(f.Reported()); total != n {
		t.Errorf("The total number of exceptions reported was %d instead of %d.", total, n)
	}
}

// AssertNothingReported asserts no error was reported.
func (f *ReportFake) AssertNothingReported(t TB) {
	t.Helper()
	errs := f.Reported()
	if len(errs) == 0 {
		return
	}
	names := make([]string, len(errs))
	for i, e := range errs {
		names[i] = fmt.Sprintf("%T", e)
	}
	t.Errorf("The following exceptions were reported: %s.", strings.Join(names, ", "))
}

type renderHookKey struct{}

// WithRenderHook returns a copy of ctx whose requests tell fn about every
// error the application renders as a response, reported or not. Tests
// use it for withoutExceptionHandling: the error fails the test instead
// of hiding behind an error page.
// A hook added to a context that already has one runs after it.
func WithRenderHook(ctx context.Context, fn func(err error)) context.Context {
	if prev, ok := ctx.Value(renderHookKey{}).(func(error)); ok && prev != nil {
		next := fn
		fn = func(err error) {
			prev(err)
			next(err)
		}
	}
	return context.WithValue(ctx, renderHookKey{}, fn)
}

// RunRenderHook calls the hook WithRenderHook put in ctx, if any. The
// HTTP kernel calls it before rendering an error.
func RunRenderHook(ctx context.Context, err error) {
	if fn, ok := ctx.Value(renderHookKey{}).(func(error)); ok && fn != nil {
		fn(err)
	}
}
