package routing

import (
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/support/str"
)

// verbs is the source framework's Router::$verbs, used by Any.
var verbs = []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "QUERY"}

// Router registers routes and dispatches requests to them.
//
// Register routes, middleware and groups at boot, then call Compile once.
// Compile builds an immutable matching tree and composes every route's
// middleware into a single handler, so serving a request takes no locks and
// does not allocate for the match. Registering after Compile panics.
//
// Registration is not safe for concurrent use; serving is.
type Router struct {
	routes    []*Route
	pending   []*PendingResource
	stack     []groupAttrs
	aliases   map[string]MiddlewareFactory
	groups    map[string][]any
	priority  []string
	global    []any
	patterns  map[string]string
	resources resourceConfig

	errorHandler func(c *http.Ctx, err error)
	binders      map[string]binder
	urlGen       atomic.Pointer[URLGenerator]

	compiled bool
	ready    atomic.Bool
	mu       sync.Mutex
	byName   map[string]*Route
	table    table
	entry    http.Handler

	// skipping is set by EnableMiddlewareSkipping; skip caches the chains
	// built for SkipMiddleware requests (skip.go).
	skipping atomic.Bool
	skip     skipChains
}

// Option configures a Router.
type Option func(*Router)

// WithErrorHandler sets the function that handles errors returned by route
// handlers and middleware, and the router's own 404 and 405 errors. The
// default writes errors.StatusOf(err) with a plain-text message.
func WithErrorHandler(fn http.ErrorWriter) Option {
	return func(r *Router) { r.errorHandler = fn }
}

// New returns an empty router with the default middleware priority list.
func New(opts ...Option) *Router {
	r := &Router{
		aliases:      make(map[string]MiddlewareFactory),
		groups:       make(map[string][]any),
		priority:     slices.Clone(DefaultPriority),
		patterns:     make(map[string]string),
		errorHandler: defaultErrorHandler,
	}
	r.resources.verbs = map[string]string{"create": "create", "edit": "edit"}
	for _, o := range opts {
		o(r)
	}
	return r
}

// SetErrorHandler replaces the error handler. See WithErrorHandler.
func (r *Router) SetErrorHandler(fn http.ErrorWriter) {
	r.mustNotBeCompiled()
	r.errorHandler = fn
}

func (r *Router) mustNotBeCompiled() {
	if r.compiled {
		panic("routing: the router is compiled; register routes and middleware before Compile")
	}
}

// Pattern sets a global constraint for every parameter with the name, the
// source's Router::pattern. A route's own Where takes precedence.
func (r *Router) Pattern(param, pattern string) *Router {
	r.mustNotBeCompiled()
	r.patterns[param] = pattern
	return r
}

// Patterns sets several global constraints.
func (r *Router) Patterns(patterns map[string]string) *Router {
	for k, v := range patterns {
		r.Pattern(k, v)
	}
	return r
}

// GlobalPatterns returns a copy of the global constraints.
func (r *Router) GlobalPatterns() map[string]string { return maps.Clone(r.patterns) }

// Get registers a GET (and HEAD) route.
func (r *Router) Get(uri string, h http.Handler) *Route {
	return r.addRoute([]string{"GET", "HEAD"}, uri, h, nil)
}

// Post registers a POST route.
func (r *Router) Post(uri string, h http.Handler) *Route {
	return r.addRoute([]string{"POST"}, uri, h, nil)
}

// Put registers a PUT route.
func (r *Router) Put(uri string, h http.Handler) *Route {
	return r.addRoute([]string{"PUT"}, uri, h, nil)
}

// Patch registers a PATCH route.
func (r *Router) Patch(uri string, h http.Handler) *Route {
	return r.addRoute([]string{"PATCH"}, uri, h, nil)
}

// Delete registers a DELETE route.
func (r *Router) Delete(uri string, h http.Handler) *Route {
	return r.addRoute([]string{"DELETE"}, uri, h, nil)
}

// Options registers an OPTIONS route.
func (r *Router) Options(uri string, h http.Handler) *Route {
	return r.addRoute([]string{"OPTIONS"}, uri, h, nil)
}

// Head registers a HEAD-only route.
func (r *Router) Head(uri string, h http.Handler) *Route {
	return r.addRoute([]string{"HEAD"}, uri, h, nil)
}

// Query registers a route for the QUERY method.
func (r *Router) Query(uri string, h http.Handler) *Route {
	return r.addRoute([]string{"QUERY"}, uri, h, nil)
}

// Any registers a route for every standard method.
func (r *Router) Any(uri string, h http.Handler) *Route {
	return r.addRoute(slices.Clone(verbs), uri, h, nil)
}

// Match registers a route for the given methods. GET implies HEAD.
func (r *Router) Match(methods []string, uri string, h http.Handler) *Route {
	return r.addRoute(normalizeMethods(methods), uri, h, nil)
}

func normalizeMethods(methods []string) []string {
	out := make([]string, 0, len(methods)+1)
	for _, m := range methods {
		m = strings.ToUpper(m)
		if !slices.Contains(out, m) {
			out = append(out, m)
		}
	}
	if slices.Contains(out, "GET") && !slices.Contains(out, "HEAD") {
		i := slices.Index(out, "GET")
		out = slices.Insert(out, i+1, "HEAD")
	}
	return out
}

func (r *Router) current() groupAttrs {
	if len(r.stack) == 0 {
		return groupAttrs{}
	}
	return r.stack[len(r.stack)-1]
}

// addRoute creates a route inside the current group. local holds attributes
// given to a single route through a registrar (r.Prefix("x").Get(...));
// they merge with the group without prepending the group's prefix first,
// as the source does for route actions.
func (r *Router) addRoute(methods []string, uri string, h http.Handler, local *groupAttrs) *Route {
	r.mustNotBeCompiled()
	if h == nil {
		panic("routing: nil handler for route " + uri)
	}
	attrs := r.current()
	if local != nil {
		attrs = mergeAttrs(*local, attrs, false)
	}
	rt := &Route{
		router:     r,
		methods:    methods,
		handler:    h,
		action:     funcName(h),
		asPrefix:   attrs.as,
		middleware: slices.Clone(attrs.middleware),
		excluded:   slices.Clone(attrs.excluded),
		wheres:     maps.Clone(attrs.wheres),
		domain:     attrs.domain,
	}
	if attrs.scopeBindings != nil {
		v := *attrs.scopeBindings
		rt.scopeBindings = &v
	}
	rt.uri, rt.bindingFields = stripBindingFields(joinPrefix(attrs.prefix, uri))
	r.routes = append(r.routes, rt)
	return rt
}

// Redirect is RedirectRoute.
//
// Deprecated: use RedirectRoute; routing.Redirect builds a redirect
// response. Router.Redirect will be removed in 1.0.
func (r *Router) Redirect(from, destination string, status ...int) *Route {
	return r.RedirectRoute(from, destination, status...)
}

// PermanentRedirect is PermanentRedirectRoute.
//
// Deprecated: use PermanentRedirectRoute. PermanentRedirect will be
// removed in 1.0.
func (r *Router) PermanentRedirect(from, destination string) *Route {
	return r.PermanentRedirectRoute(from, destination)
}

// RedirectRoute registers a route that redirects to destination with
// status (302 by default). Parameters in destination, such as
// "/users/{user}", are filled from the matched route. A destination
// without a leading slash is sent as given, as the source does.
func (r *Router) RedirectRoute(from, destination string, status ...int) *Route {
	code := 302
	if len(status) > 0 {
		code = status[0]
	}
	rt := r.Any(from, redirectHandler(destination, code))
	rt.action = "Redirect"
	return rt
}

// PermanentRedirectRoute registers a 301 redirect.
func (r *Router) PermanentRedirectRoute(from, destination string) *Route {
	return r.RedirectRoute(from, destination, 301)
}

// Fallback registers the route that runs when no other route matches a
// GET or HEAD request. Like the source, it is a catch-all route that is
// matched last.
func (r *Router) Fallback(h http.Handler) *Route {
	rt := r.Get("{fallbackPlaceholder}", h).Where("fallbackPlaceholder", ".*")
	rt.fallback = true
	return rt
}

// Health registers a health-check route that answers 200 "OK", the
// equivalent of the source's /up route.
func (r *Router) Health(path string) *Route {
	rt := r.Get(path, func(c *http.Ctx) error {
		c.W.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, err := c.W.WriteString("OK")
		return err
	})
	rt.action = "Health"
	return rt
}

// Routes returns every registered route in registration order. Pending
// resource registrations are materialized first.
func (r *Router) Routes() []*Route {
	r.materialize()
	return slices.Clone(r.routes)
}

// ByName returns the route with the given name.
func (r *Router) ByName(name string) (*Route, bool) {
	if r.compiled {
		rt, ok := r.byName[name]
		return rt, ok
	}
	r.materialize()
	var found *Route
	for _, rt := range r.routes {
		if rt.name == name {
			found = rt
		}
	}
	return found, found != nil
}

// HasRoute reports whether every given name is a registered route.
func (r *Router) HasRoute(names ...string) bool {
	for _, n := range names {
		if _, ok := r.ByName(n); !ok {
			return false
		}
	}
	return len(names) > 0
}

// CurrentRouteName returns the name of the route matched for c, or "".
//
// Deprecated: use c.Route().Name() after checking c.Route() for nil, or
// c.RouteIs to test the name. CurrentRouteName will be removed in 1.0.
func CurrentRouteName(c *http.Ctx) string {
	if rt := c.Route(); rt != nil {
		return rt.Name()
	}
	return ""
}

// Is reports whether the route matched for c has a name matching any of
// the patterns, which may use * wildcards. It is the source's
// Route::is / Router::currentRouteNamed.
//
// Deprecated: use c.RouteIs. Is will be removed in 1.0.
func Is(c *http.Ctx, patterns ...string) bool {
	name := CurrentRouteName(c)
	if name == "" {
		return false
	}
	for _, p := range patterns {
		if matchGlob(p, name) {
			return true
		}
	}
	return false
}

// CurrentRoute returns the matched *Route for c, or nil.
func CurrentRoute(c *http.Ctx) *Route {
	rt, _ := c.Route().(*Route)
	return rt
}

func matchGlob(pattern, value string) bool { return str.Is(pattern, value) }
