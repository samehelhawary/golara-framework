package apitokens

import (
	"sync"

	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
)

// MiddlewareStateful is the alias Provider registers for
// EnsureFrontendRequestsAreStateful.
const MiddlewareStateful = "stateful"

// StatefulMiddleware are the middleware EnsureFrontendRequestsAreStateful
// runs for a request from a stateful domain, by alias: cookie
// encryption, queued cookies, the session and the CSRF check, as the
// source framework's middleware runs them.
var StatefulMiddleware = []any{
	routing.MiddlewareEncryptCookie,
	routing.MiddlewareQueuedCookies,
	routing.MiddlewareStartSession,
	routing.MiddlewareCSRF,
}

// EnsureFrontendRequestsAreStateful gives the requests of a first-party
// single-page application a session on API routes: for a request from
// one of the stateful domains (Manager.IsFrontendRequest), it runs
// StatefulMiddleware, resolved through r's aliases on the first such
// request; other requests, those of programs with a bearer token, pass
// through without a session or a CSRF check. With it in the "api"
// group, the SPA's API routes need not run the "web" group.
//
//	foundation.Configure(...).
//		WithProviders(apitokens.Provider{}).
//		WithMiddleware(func(m *foundation.Middleware) {
//			m.APIPrepend(apitokens.MiddlewareStateful)
//		})
//
// m nil uses the Default manager of each request.
func EnsureFrontendRequestsAreStateful(m *Manager, r *routing.Router) http.Middleware {
	resolve := sync.OnceValues(func() (http.Middleware, error) {
		return r.ResolveMiddleware(StatefulMiddleware...)
	})
	return func(next http.Handler) http.Handler {
		var (
			once     sync.Once
			stateful http.Handler
			err      error
		)
		return func(c *http.Ctx) error {
			tokens := m
			if tokens == nil {
				tokens = Default()
			}
			if tokens == nil || !tokens.IsFrontendRequest(c) {
				return next(c)
			}
			once.Do(func() {
				var mw http.Middleware
				if mw, err = resolve(); err == nil {
					stateful = mw(next)
				}
			})
			if err != nil {
				return err
			}
			return stateful(c)
		}
	}
}
