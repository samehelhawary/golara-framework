package testing

import (
	"fmt"
	stdtesting "testing"

	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/foundation"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
)

type notFoundErr struct{}

func (notFoundErr) Error() string { return "missing thing" }

func exceptionRoutes(r *routing.Router) {
	r.Get("/ok", func(c *http.Ctx) error { return c.String(200, "ok") })
	r.Get("/wrapped", func(*http.Ctx) error { return fmt.Errorf("handler: %w", errors.New("database down")) })
	r.Get("/abort", func(*http.Ctx) error { return errors.HTTP(404, "Nope") })
	r.Get("/panic", func(*http.Ctx) error { panic("kaboom") })
	r.Get("/except", func(*http.Ctx) error { return notFoundErr{} })
}

// Source: FoundationExceptionsHandlerTest / InteractsWithExceptionHandling
// (withoutExceptionHandling rethrows; withExceptionHandling restores).
func TestWithoutExceptionHandling(t *stdtesting.T) {
	app := NewApp(t, func() *foundation.Builder {
		return foundation.Configure(foundation.UseBasePath(t.TempDir())).WithEnvLookup(noEnv).WithRouting(exceptionRoutes)
	})
	f := record(t)
	app.t = f

	// Handled by default: only the response tells.
	f.expectPass(t, func() { app.Get("/wrapped").AssertInternalServerError() })

	app.WithoutExceptionHandling(errors.Matches[notFoundErr]())
	f.expectPass(t, func() { app.Get("/ok").AssertOk() })
	f.expectFail(t, "caused by: database down", func() { app.Get("/wrapped").AssertInternalServerError() })
	f.expectFail(t, "Nope", func() { app.Get("/abort").AssertNotFound() })
	f.expectFail(t, "goroutine", func() { app.Get("/panic") })
	f.expectPass(t, func() { app.Get("/except").AssertInternalServerError() })

	app.WithExceptionHandling()
	f.expectPass(t, func() { app.Get("/wrapped").AssertInternalServerError() })
	// Turning it on again keeps a single hook.
	app.WithoutExceptionHandling().WithoutExceptionHandling()
	app.Get("/wrapped")
	if got := f.take(); len(got) != 1 {
		t.Errorf("failures = %d, want 1", len(got))
	}
}
