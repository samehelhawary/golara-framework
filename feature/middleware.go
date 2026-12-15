package feature

import (
	"strings"

	gerrors "github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
)

// MiddlewareName is the alias of the middleware that requires features:
// "features:new-api,beta".
const MiddlewareName = "features"

// Using returns the middleware entry that requires every one of the
// features: Using("new-api", "beta") is "features:new-api,beta".
func Using(names ...string) string { return MiddlewareName + ":" + strings.Join(names, ",") }

// Middleware requires every one of the features to be active for the
// current user. Otherwise the request ends with the manager's inactive
// response: 400 Bad Request unless RespondWhenInactive sets another.
func (m *Manager) Middleware(names ...string) http.Middleware {
	return func(next http.Handler) http.Handler {
		return func(c *http.Ctx) error {
			if m.AllActive(c, names...) {
				return next(c)
			}
			m.mu.RLock()
			fn := m.inactive
			m.mu.RUnlock()
			if fn != nil {
				return fn(c, names)
			}
			return gerrors.Abort(400)
		}
	}
}

// RespondWhenInactive sets what Middleware does when a required feature
// is inactive, such as a 404 or a redirect.
func (m *Manager) RespondWhenInactive(fn func(c *http.Ctx, names []string) error) *Manager {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.inactive = fn
	return m
}

// Factory returns the "features" middleware factory, which the
// application registers.
func Factory(m *Manager) routing.MiddlewareFactory {
	return func(params []string) http.Middleware {
		if len(params) == 0 {
			panic("feature: the features middleware needs feature names (features:name,...)")
		}
		names := make([]string, len(params))
		for i, p := range params {
			names[i] = strings.TrimSpace(p)
		}
		return m.Middleware(names...)
	}
}

// Prop returns a lazy prop of the features' values for the current user,
// by name, for the pages of a single-page application:
//
//	bridge.Share(c, bridge.Props{"features": feature.Prop("new-dashboard", "purchase-button")})
//
// An error is reported and gives false.
func (m *Manager) Prop(names ...string) func(c *http.Ctx) any {
	return func(c *http.Ctx) any {
		out := make(map[string]any, len(names))
		for _, n := range names {
			v, err := m.Value(c, n)
			if err != nil {
				m.reportError(c, err)
				v = false
			}
			out[n] = v
		}
		return out
	}
}

// Prop is Manager.Prop on the default manager, which it looks up when
// the prop is read.
func Prop(names ...string) func(c *http.Ctx) any {
	return func(c *http.Ctx) any { return Default().Prop(names...)(c) }
}
