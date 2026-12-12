package broadcast

import (
	"encoding/json"

	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
)

// Auth authorizes the request on the default connection, the source
// framework's Broadcast::auth. A connection that does not authorize
// (Authorizer) answers nothing.
func (m *Manager) Auth(c *http.Ctx) (any, error) {
	b, err := m.Connection()
	if err != nil {
		return nil, err
	}
	a, ok := b.(Authorizer)
	if !ok {
		return nil, nil
	}
	return a.Auth(c, m.channels)
}

// ResolveAuthenticatedUser returns the signed user data of the request on
// the default connection: the user data from the callback set with
// Channels().ResolveAuthenticatedUserUsing, signed by drivers that sign
// it (UserAuthenticator), or nil.
func (m *Manager) ResolveAuthenticatedUser(c *http.Ctx) (any, error) {
	user, err := m.channels.AuthenticatedUser(c)
	if err != nil || user == nil {
		return nil, err
	}
	b, err := m.Connection()
	if err != nil {
		return nil, err
	}
	if a, ok := b.(UserAuthenticator); ok {
		return a.AuthenticateUser(c, user)
	}
	return user, nil
}

// AuthHandler is the channel authorization endpoint, the source
// framework's BroadcastController::authenticate.
func (m *Manager) AuthHandler(c *http.Ctx) error {
	if s := c.Session(); s != nil {
		s.Reflash()
	}
	res, err := m.Auth(c)
	if err != nil {
		return err
	}
	return writeResponse(c, res)
}

// UserAuthHandler is the user authentication endpoint, the source
// framework's BroadcastController::authenticateUser: without user data
// the request is denied.
func (m *Manager) UserAuthHandler(c *http.Ctx) error {
	if s := c.Session(); s != nil {
		s.Reflash()
	}
	res, err := m.ResolveAuthenticatedUser(c)
	if err != nil {
		return err
	}
	if res == nil {
		return ErrAccessDenied
	}
	return writeResponse(c, res)
}

// writeResponse writes an auth response: RawJSON as it is, JSONP with its
// callback, nil as an empty 200 response, anything else as JSON.
func writeResponse(c *http.Ctx, res any) error {
	switch r := res.(type) {
	case nil:
		return c.String(200, "")
	case RawJSON:
		return c.Blob(200, "application/json", r)
	case JSONP:
		return c.JSONP(200, r.Callback, r.Data)
	case string:
		return c.String(200, r)
	case json.RawMessage:
		return c.Blob(200, "application/json", r)
	}
	return c.JSON(200, res)
}

// RouteOption configures the broadcasting routes.
type RouteOption func(*routeOptions)

type routeOptions struct {
	middleware []any
	prefix     string
}

// RouteMiddleware sets the routes' middleware ("web" by default), the
// source framework's route attributes.
func RouteMiddleware(entries ...any) RouteOption {
	return func(o *routeOptions) { o.middleware = append(o.middleware, entries...) }
}

// RoutePrefix puts the routes under a prefix ("api" gives
// /api/broadcasting/auth).
func RoutePrefix(prefix string) RouteOption {
	return func(o *routeOptions) { o.prefix = prefix }
}

func buildRouteOptions(opts []RouteOption) routeOptions {
	var o routeOptions
	for _, f := range opts {
		f(&o)
	}
	if len(o.middleware) == 0 {
		o.middleware = []any{"web"}
	}
	return o
}

func (o routeOptions) uri(path string) string {
	if o.prefix == "" {
		return path
	}
	return "/" + trimSlashes(o.prefix) + path
}

func trimSlashes(s string) string {
	for len(s) > 0 && s[0] == '/' {
		s = s[1:]
	}
	for len(s) > 0 && s[len(s)-1] == '/' {
		s = s[:len(s)-1]
	}
	return s
}

// Routes registers GET and POST /broadcasting/auth, without CSRF
// protection, with the "web" middleware unless RouteMiddleware says
// otherwise: the source framework's Broadcast::routes.
func (m *Manager) Routes(r *routing.Router, opts ...RouteOption) *routing.Route {
	o := buildRouteOptions(opts)
	return r.Match([]string{"GET", "POST"}, o.uri("/broadcasting/auth"), m.AuthHandler).
		Middleware(o.middleware...).
		WithoutMiddleware(routing.MiddlewareCSRF)
}

// UserRoutes registers GET and POST /broadcasting/user-auth, the source
// framework's Broadcast::userRoutes.
func (m *Manager) UserRoutes(r *routing.Router, opts ...RouteOption) *routing.Route {
	o := buildRouteOptions(opts)
	return r.Match([]string{"GET", "POST"}, o.uri("/broadcasting/user-auth"), m.UserAuthHandler).
		Middleware(o.middleware...).
		WithoutMiddleware(routing.MiddlewareCSRF)
}

// Channel registers a channel authorization callback on the manager's
// channels (the source framework's Broadcast::channel).
func (m *Manager) Channel(pattern string, fn ChannelFunc, opts ...ChannelOption) *Manager {
	m.channels.Handle(pattern, fn, opts...)
	return m
}
