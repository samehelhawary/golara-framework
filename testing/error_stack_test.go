package testing

import (
	"fmt"
	"strings"
	stdtesting "testing"

	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/foundation"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
)

// plainFailure returns an error that carries no stack.
func plainFailure(*http.Ctx) error { return fmt.Errorf("charge %d declined", 42) }

// loadInvoice creates an error with errors.WithStack; it is the origin
// the debug page shows.
func loadInvoice() error { return errors.WithStack(fmt.Errorf("invoice %d missing", 9)) }

func stackedFailure(*http.Ctx) error { return fmt.Errorf("show invoice: %w", loadInvoice()) }

func errorStackApp(t *stdtesting.T, debug bool) *App {
	return NewApp(t, func() *foundation.Builder {
		return foundation.Configure(foundation.UseBasePath(t.TempDir())).WithEnvLookup(noEnv).
			WithRouting(func(r *routing.Router) {
				r.Get("/plain", plainFailure)
				r.Get("/stacked", stackedFailure)
			})
	}, Config("app.key", testKey), Config("app.debug", debug))
}

// The page lists the source around each frame, this file's included, so the
// checks look for markup (escaped in a source listing) rather than bare text.
func TestDebugPageShowsWhereAHandlerReturnedItsError(t *stdtesting.T) {
	app := errorStackApp(t, true)
	body := app.Get("/plain").AssertStatus(500).Content()
	stack, returned, ok := strings.Cut(body, `<section id="returned">`)
	if !ok {
		t.Fatal(`no "Returned to the framework at" section`)
	}
	if !strings.Contains(stack, "Go errors carry no stack trace") {
		t.Error("a plain error has no origin stack")
	}
	for _, want := range []string{
		`<div class="note">The route handler returned the error`,
		`testing.plainFailure</span><span class="kind">returned the error</span>`,
		`routing.(*Router).Handle</span>`,
	} {
		if !strings.Contains(returned, want) {
			t.Errorf("returned section missing %q", want)
		}
	}
	// The handler's frame is expanded, with its source.
	if !strings.Contains(returned, `handler" open><summary><span class="fn mono">github.com/samehelhawary/golara-framework/testing.plainFailure<`) ||
		!strings.Contains(returned, `plainFailure(*http.Ctx) error`) {
		t.Error("the handler frame should be expanded with its source")
	}
}

func TestDebugPageShowsTheWithStackOrigin(t *stdtesting.T) {
	app := errorStackApp(t, true)
	body := app.Get("/stacked").AssertStatus(500).Content()
	stack, returned, _ := strings.Cut(body, `<section id="returned">`)
	if !strings.Contains(stack, `testing.loadInvoice</span>`) || strings.Contains(stack, "errors.WithStack</span>") {
		t.Error("the Stack section should start where errors.WithStack was called")
	}
	if !strings.Contains(stack, `<div class="type mono">*fmt.wrapError<`) || strings.Contains(stack, `>*errors.StackError<`) ||
		!strings.Contains(stack, `<span class="kind">with stack</span>`) {
		t.Error("the error chain should mark the annotated error instead of listing the annotation")
	}
	if !strings.Contains(returned, `testing.stackedFailure</span>`) {
		t.Error("the returned section should show the handler too")
	}

	j := app.GetJSON("/stacked").AssertStatus(500)
	if j.JSON("exception") != "*fmt.wrapError" {
		t.Errorf("exception = %v", j.JSON("exception"))
	}
	trace, _ := j.JSON("trace").([]any)
	if len(trace) == 0 || !strings.Contains(fmt.Sprint(trace[0]), "testing.loadInvoice") {
		t.Errorf("trace = %v, want the WithStack origin first", trace)
	}
}

func TestErrorStacksOffWithoutDebug(t *stdtesting.T) {
	app := errorStackApp(t, false)
	body := app.Get("/plain").AssertStatus(500).Content()
	if strings.Contains(body, "Returned to the framework") || strings.Contains(body, "plainFailure") {
		t.Error("production error pages must not show stacks")
	}
	if m := app.GetJSON("/stacked").AssertStatus(500); m.JSON("message") != "Server Error" || m.JSON("trace") != nil {
		t.Errorf("production JSON = %s", m.Content())
	}
}
