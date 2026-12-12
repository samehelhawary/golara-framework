package routing

import (
	"maps"
	"slices"
	"strings"

	"github.com/samehelhawary/golara-framework/http"
)

// groupAttrs are the attributes a group passes to the routes inside it.
type groupAttrs struct {
	prefix        string
	prefixSet     bool
	as            string
	middleware    []any
	excluded      []string
	domain        string
	wheres        map[string]string
	scopeBindings *bool
}

// mergeAttrs merges new group attributes into the enclosing ones, following
// the source's RouteGroup::merge: the domain is replaced, names are
// concatenated, prefixes are joined (the enclosing prefix first unless
// prependExisting is false), constraints are merged, and middleware lists
// are appended.
func mergeAttrs(n, old groupAttrs, prependExisting bool) groupAttrs {
	out := groupAttrs{
		as:         old.as + n.as,
		middleware: append(slices.Clone(old.middleware), n.middleware...),
		excluded:   append(slices.Clone(old.excluded), n.excluded...),
		domain:     old.domain,
		prefix:     old.prefix,
		prefixSet:  old.prefixSet || n.prefixSet,
	}
	if n.domain != "" {
		out.domain = n.domain
	}
	if n.prefixSet {
		if prependExisting {
			out.prefix = strings.Trim(strings.Trim(old.prefix, "/")+"/"+strings.Trim(n.prefix, "/"), "/")
		} else {
			out.prefix = strings.Trim(strings.Trim(n.prefix, "/")+"/"+strings.Trim(old.prefix, "/"), "/")
		}
	}
	if len(old.wheres) > 0 || len(n.wheres) > 0 {
		out.wheres = maps.Clone(old.wheres)
		if out.wheres == nil {
			out.wheres = make(map[string]string, len(n.wheres))
		}
		maps.Copy(out.wheres, n.wheres)
	}
	out.scopeBindings = old.scopeBindings
	if n.scopeBindings != nil {
		out.scopeBindings = n.scopeBindings
	}
	return out
}

// GroupOption sets an attribute of a route group.
type GroupOption func(*groupAttrs)

// Prefix prefixes the URIs of the group's routes.
func Prefix(prefix string) GroupOption {
	return func(a *groupAttrs) { a.prefix, a.prefixSet = prefix, true }
}

// As prefixes the names of the group's routes, the source's "as", like
// Registrar.As and Route.As.
func As(prefix string) GroupOption { return func(a *groupAttrs) { a.as += prefix } }

// Name is As.
//
// Deprecated: use As. Name will be removed in 1.0.
func Name(prefix string) GroupOption { return As(prefix) }

// Middleware adds middleware to the group's routes.
func Middleware(entries ...any) GroupOption {
	mustValidEntries(entries)
	return func(a *groupAttrs) { a.middleware = append(a.middleware, entries...) }
}

// WithoutMiddleware removes middleware from the group's routes.
func WithoutMiddleware(names ...string) GroupOption {
	return func(a *groupAttrs) { a.excluded = append(a.excluded, names...) }
}

// Domain restricts the group's routes to a host pattern.
func Domain(pattern string) GroupOption { return func(a *groupAttrs) { a.domain = pattern } }

// Where constrains a parameter for every route in the group.
func Where(param, pattern string) GroupOption {
	return func(a *groupAttrs) {
		if a.wheres == nil {
			a.wheres = make(map[string]string)
		}
		a.wheres[param] = pattern
	}
}

// ScopeBindings scopes child bindings for every route in the group.
func ScopeBindings() GroupOption {
	return func(a *groupAttrs) {
		v := true
		a.scopeBindings = &v
	}
}

// Group registers the routes added by fn with the given attributes. Groups
// nest; attributes merge with the enclosing group.
func (r *Router) Group(fn func(r *Router), opts ...GroupOption) {
	var attrs groupAttrs
	for _, o := range opts {
		o(&attrs)
	}
	r.group(attrs, fn)
}

func (r *Router) group(attrs groupAttrs, fn func(r *Router)) {
	r.mustNotBeCompiled()
	r.stack = append(r.stack, mergeAttrs(attrs, r.current(), true))
	defer func() { r.stack = r.stack[:len(r.stack)-1] }()
	fn(r)
}

// Registrar collects attributes fluently before a group or a single route,
// the source's RouteRegistrar:
//
//	r.Prefix("admin").Middleware("auth").As("admin.").Group(func(r *routing.Router) { ... })
//	r.Middleware("auth").Get("/profile", profile)
type Registrar struct {
	r     *Router
	attrs groupAttrs
}

// Prefix starts a registrar with a URI prefix.
func (r *Router) Prefix(prefix string) *Registrar { return (&Registrar{r: r}).Prefix(prefix) }

// Middleware starts a registrar with middleware.
func (r *Router) Middleware(entries ...any) *Registrar {
	return (&Registrar{r: r}).Middleware(entries...)
}

// WithoutMiddleware starts a registrar that removes middleware.
func (r *Router) WithoutMiddleware(names ...string) *Registrar {
	return (&Registrar{r: r}).WithoutMiddleware(names...)
}

// As starts a registrar with a name prefix.
func (r *Router) As(name string) *Registrar { return (&Registrar{r: r}).As(name) }

// Domain starts a registrar with a domain.
func (r *Router) Domain(pattern string) *Registrar { return (&Registrar{r: r}).Domain(pattern) }

// Where starts a registrar with a parameter constraint.
func (r *Router) Where(param, pattern string) *Registrar {
	return (&Registrar{r: r}).Where(param, pattern)
}

// ScopeBindings starts a registrar that scopes child bindings.
func (r *Router) ScopeBindings() *Registrar { return (&Registrar{r: r}).ScopeBindings() }

// Prefix adds a URI prefix.
func (g *Registrar) Prefix(prefix string) *Registrar {
	Prefix(prefix)(&g.attrs)
	return g
}

// Middleware adds middleware.
func (g *Registrar) Middleware(entries ...any) *Registrar {
	Middleware(entries...)(&g.attrs)
	return g
}

// WithoutMiddleware removes middleware.
func (g *Registrar) WithoutMiddleware(names ...string) *Registrar {
	WithoutMiddleware(names...)(&g.attrs)
	return g
}

// As adds a name prefix.
func (g *Registrar) As(name string) *Registrar {
	Name(name)(&g.attrs)
	return g
}

// Domain sets the domain.
func (g *Registrar) Domain(pattern string) *Registrar {
	Domain(pattern)(&g.attrs)
	return g
}

// Where adds a parameter constraint.
func (g *Registrar) Where(param, pattern string) *Registrar {
	Where(param, pattern)(&g.attrs)
	return g
}

// ScopeBindings scopes child bindings.
func (g *Registrar) ScopeBindings() *Registrar {
	ScopeBindings()(&g.attrs)
	return g
}

// Group registers the routes added by fn with the collected attributes.
func (g *Registrar) Group(fn func(r *Router)) { g.r.group(g.attrs, fn) }

func (g *Registrar) add(methods []string, uri string, h http.Handler) *Route {
	attrs := g.attrs
	rt := g.r.addRoute(methods, uri, h, &attrs)
	if g.attrs.as != "" {
		// r.As("home").Get(...) names the route, as the source's
		// Route::as('home')->get(...) does.
		rt.As("")
	}
	return rt
}

// Get registers a GET route with the collected attributes.
func (g *Registrar) Get(uri string, h http.Handler) *Route {
	return g.add([]string{"GET", "HEAD"}, uri, h)
}

// Post registers a POST route with the collected attributes.
func (g *Registrar) Post(uri string, h http.Handler) *Route { return g.add([]string{"POST"}, uri, h) }

// Put registers a PUT route with the collected attributes.
func (g *Registrar) Put(uri string, h http.Handler) *Route { return g.add([]string{"PUT"}, uri, h) }

// Patch registers a PATCH route with the collected attributes.
func (g *Registrar) Patch(uri string, h http.Handler) *Route {
	return g.add([]string{"PATCH"}, uri, h)
}

// Delete registers a DELETE route with the collected attributes.
func (g *Registrar) Delete(uri string, h http.Handler) *Route {
	return g.add([]string{"DELETE"}, uri, h)
}

// Options registers an OPTIONS route with the collected attributes.
func (g *Registrar) Options(uri string, h http.Handler) *Route {
	return g.add([]string{"OPTIONS"}, uri, h)
}

// Any registers a route for every standard method with the collected
// attributes.
func (g *Registrar) Any(uri string, h http.Handler) *Route {
	return g.add(slices.Clone(verbs), uri, h)
}

// Match registers a route for the given methods with the collected
// attributes.
func (g *Registrar) Match(methods []string, uri string, h http.Handler) *Route {
	return g.add(normalizeMethods(methods), uri, h)
}

// Resource registers a resource controller inside the collected attributes.
func (g *Registrar) Resource(name string, ctrl any, opts ...ResourceOption) *PendingResource {
	var p *PendingResource
	g.Group(func(r *Router) { p = r.Resource(name, ctrl, opts...) })
	return p
}

// APIResource registers an API resource controller inside the collected
// attributes.
func (g *Registrar) APIResource(name string, ctrl any, opts ...ResourceOption) *PendingResource {
	var p *PendingResource
	g.Group(func(r *Router) { p = r.APIResource(name, ctrl, opts...) })
	return p
}
