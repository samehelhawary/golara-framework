package testing

import (
	stdtesting "testing"

	"github.com/samehelhawary/golara-framework/foundation"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
)

// GlobalHeader is a global middleware; it defines its own closure so
// WithoutMiddleware can name it.
func GlobalHeader() http.Middleware {
	return func(next http.Handler) http.Handler {
		return func(c *http.Ctx) error {
			c.SetHeader("X-Global", "1")
			return next(c)
		}
	}
}

func middlewareApp(t *stdtesting.T) *App {
	t.Helper()
	return NewApp(t, func() *foundation.Builder {
		return foundation.Configure(foundation.UseBasePath(t.TempDir())).WithEnvLookup(noEnv).
			WithMiddleware(func(m *foundation.Middleware) {
				m.Prepend(GlobalHeader())
				m.Alias("guard", routing.Simple(func(http.Handler) http.Handler {
					return func(c *http.Ctx) error { return c.String(401, "no") }
				}))
				m.Alias("stamp", routing.Simple(func(next http.Handler) http.Handler {
					return func(c *http.Ctx) error {
						c.SetHeader("X-Stamp", "1")
						return next(c)
					}
				}))
			}).
			WithRouting(func(r *routing.Router) {
				r.Get("/secret", func(c *http.Ctx) error { return c.String(200, "secret") }).Middleware("web", "guard", "stamp")
				r.Get("/open", func(c *http.Ctx) error { return c.String(200, "open") }).Middleware("stamp")
			})
	}, Config("app.key", testKey))
}

// Source: MakesHttpRequests::withoutMiddleware / withMiddleware.
func TestWithoutMiddleware(t *stdtesting.T) {
	app := middlewareApp(t)

	// Normally: the guard answers 401; the global and alias run.
	app.GetJSON("/secret").AssertUnauthorized().AssertHeader("X-Global", "1")
	app.Get("/open").AssertOk().AssertHeader("X-Stamp", "1").AssertHeader("X-Global", "1")

	app.WithoutMiddleware("guard")
	app.GetJSON("/secret").AssertOk().AssertHeader("X-Stamp", "1").AssertHeader("X-Global", "1").AssertCookie("golara_session")

	app.WithoutMiddleware("web", "GlobalHeader")
	app.GetJSON("/secret").AssertOk().AssertHeader("X-Stamp", "1").AssertHeaderMissing("X-Global").AssertCookieMissing("golara_session")

	app.WithoutMiddleware()
	app.Get("/open").AssertOk().AssertHeaderMissing("X-Stamp").AssertHeaderMissing("X-Global")

	// WithMiddleware() clears the skip-everything switch only.
	app.WithMiddleware()
	app.GetJSON("/secret").AssertOk().AssertHeader("X-Stamp", "1").AssertHeaderMissing("X-Global")

	app.WithMiddleware("guard", "web", "GlobalHeader")
	app.GetJSON("/secret").AssertUnauthorized().AssertHeader("X-Global", "1")

	// Another app is unaffected.
	other := middlewareApp(t)
	other.GetJSON("/secret").AssertUnauthorized()
	other.WithMiddleware("guard") // nothing skipped: a no-op
	other.GetJSON("/secret").AssertUnauthorized()
}
