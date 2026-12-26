package routing

import (
	"fmt"
	"maps"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/samehelhawary/golara-framework/http"
)

// Common parameter constraints, as used by WhereNumber, WhereUUID and the
// other Where helpers.
const (
	PatternNumber       = `[0-9]+`
	PatternAlpha        = `[a-zA-Z]+`
	PatternAlphaNumeric = `[a-zA-Z0-9]+`
	PatternUUID         = `[\da-fA-F]{8}-[\da-fA-F]{4}-[\da-fA-F]{4}-[\da-fA-F]{4}-[\da-fA-F]{12}`
	PatternULID         = `[0-7][0-9a-hjkmnp-tv-zA-HJKMNP-TV-Z]{25}`
)

// Route is one registered route. The registration methods on Router return
// it, so it can be configured fluently:
//
//	r.Get("/posts/{post}", posts.Show).As("posts.show").WhereNumber("post")
//
// A Route must not be changed after the router is compiled.
type Route struct {
	router  *Router
	methods []string
	uri     string // normalized template without leading or trailing slash; "" is the root
	handler http.Handler
	action  string

	name          string
	asPrefix      string // the enclosing groups' name prefix
	named         bool
	middleware    []any
	excluded      []string
	wheres        map[string]string
	domain        string
	defaults      map[string]string
	bindingFields map[string]string
	scopeBindings *bool
	withTrashed   bool
	fallback      bool
	params        []string // every parameter name in the template, in order
	// defFile and defLine are where the route was registered: the first
	// caller outside this package.
	defFile string
	defLine int

	// Filled by Compile.
	chain       http.Handler
	gathered    []string
	defaultList []http.Param
	urlNames    []string        // domain and URI parameter names, for URL generation
	urlOptional map[string]bool // optional parameter names
	urlReady    bool

	missing func(c *http.Ctx, err error) error // see Missing
}

// Name returns the route name, or "" when the route is unnamed. Within a
// named group the group prefix is included, for example "admin.users.index".
func (rt *Route) Name() string { return rt.name }

// URI returns the route template with a leading slash, for example
// "/posts/{post}". Binding fields such as {post:slug} are shown without the
// field.
func (rt *Route) URI() string { return "/" + rt.uri }

// Methods returns the HTTP methods the route answers to. A GET route also
// answers HEAD, as in the source framework.
func (rt *Route) Methods() []string { return slices.Clone(rt.methods) }

// DomainPattern returns the route's domain pattern, or "" for any host.
func (rt *Route) DomainPattern() string { return rt.domain }

// Action describes the route's handler for listings such as route:list: a
// function name, "Controller@method" for resource routes, or "Closure".
func (rt *Route) Action() string { return rt.action }

// Definition returns where the route was registered: the file and line
// of the first call outside the routing package, such as r.Get in
// routes/web.go, or r.Resource for the routes of a resource. The file is
// "" when it is unknown.
func (rt *Route) Definition() (file string, line int) { return rt.defFile, rt.defLine }

// Handler returns the route's handler without middleware.
func (rt *Route) Handler() http.Handler { return rt.handler }

// GatheredMiddleware returns the route's final, sorted middleware list as
// names (with parameters), after groups were expanded and excluded
// middleware removed. It is available after Compile.
func (rt *Route) GatheredMiddleware() []string { return slices.Clone(rt.gathered) }

// ParameterNames returns the names of all parameters in the template, in
// order, including optional ones.
func (rt *Route) ParameterNames() []string { return slices.Clone(rt.params) }

// BindingField returns the model field a parameter binds on, from the
// {post:slug} syntax, or "" when none was given.
func (rt *Route) BindingField(param string) string { return rt.bindingFields[param] }

// BindingFields returns a copy of all parameter binding fields.
func (rt *Route) BindingFields() map[string]string { return maps.Clone(rt.bindingFields) }

// Wheres returns a copy of the route's parameter constraints.
func (rt *Route) Wheres() map[string]string { return maps.Clone(rt.wheres) }

// DefaultValues returns a copy of the route's parameter defaults.
func (rt *Route) DefaultValues() map[string]string { return maps.Clone(rt.defaults) }

// IsFallback reports whether this is the fallback route.
func (rt *Route) IsFallback() bool { return rt.fallback }

// EnforcesScopedBindings reports whether child bindings are scoped to their
// parent, either explicitly or because the route has binding fields.
func (rt *Route) EnforcesScopedBindings() bool {
	if rt.scopeBindings != nil {
		return *rt.scopeBindings
	}
	return false
}

// PreventsScopedBindings reports whether scoped bindings were explicitly
// turned off with WithoutScopedBindings.
func (rt *Route) PreventsScopedBindings() bool {
	return rt.scopeBindings != nil && !*rt.scopeBindings
}

// AllowsTrashed reports whether WithTrashed was called.
func (rt *Route) AllowsTrashed() bool { return rt.withTrashed }

// Named reports whether the route name matches any of the patterns, which
// may use * wildcards.
func (rt *Route) Named(patterns ...string) bool {
	if rt.name == "" {
		return false
	}
	for _, p := range patterns {
		if matchGlob(p, rt.name) {
			return true
		}
	}
	return false
}

func (rt *Route) mutable() {
	if rt.router != nil && rt.router.compiled {
		panic("routing: a route cannot be changed after the router is compiled")
	}
}

// As names the route. Within a named group the name is appended to the
// group's prefix. Calling As twice appends again, as the source's name()
// does.
func (rt *Route) As(name string) *Route {
	rt.mutable()
	if !rt.named {
		rt.name, rt.named = rt.asPrefix, true
	}
	rt.name += name
	return rt
}

// Middleware appends middleware: alias or group names (with optional
// parameters, "throttle:60,1") or http.Middleware values.
func (rt *Route) Middleware(entries ...any) *Route {
	rt.mutable()
	mustValidEntries(entries)
	rt.middleware = append(rt.middleware, entries...)
	return rt
}

// WithoutMiddleware removes the named middleware from this route, including
// middleware it inherits from groups.
func (rt *Route) WithoutMiddleware(names ...string) *Route {
	rt.mutable()
	rt.excluded = append(rt.excluded, names...)
	return rt
}

// Where constrains a parameter with a regular expression. The expression
// is anchored: it must match the whole value.
func (rt *Route) Where(param, pattern string) *Route {
	rt.mutable()
	if rt.wheres == nil {
		rt.wheres = make(map[string]string)
	}
	rt.wheres[param] = pattern
	return rt
}

func (rt *Route) whereAll(pattern string, params []string) *Route {
	for _, p := range params {
		rt.Where(p, pattern)
	}
	return rt
}

// WhereNumber constrains parameters to digits.
func (rt *Route) WhereNumber(params ...string) *Route { return rt.whereAll(PatternNumber, params) }

// WhereAlpha constrains parameters to ASCII letters.
func (rt *Route) WhereAlpha(params ...string) *Route { return rt.whereAll(PatternAlpha, params) }

// WhereAlphaNumeric constrains parameters to ASCII letters and digits.
func (rt *Route) WhereAlphaNumeric(params ...string) *Route {
	return rt.whereAll(PatternAlphaNumeric, params)
}

// WhereUUID constrains parameters to UUIDs.
func (rt *Route) WhereUUID(params ...string) *Route { return rt.whereAll(PatternUUID, params) }

// WhereULID constrains parameters to ULIDs.
func (rt *Route) WhereULID(params ...string) *Route { return rt.whereAll(PatternULID, params) }

// WhereIn constrains a parameter to one of the given values.
func (rt *Route) WhereIn(param string, values ...string) *Route {
	return rt.Where(param, quoteAlternatives(values))
}

func quoteAlternatives(values []string) string {
	quoted := make([]string, len(values))
	for i, v := range values {
		quoted[i] = regexp.QuoteMeta(v)
	}
	return strings.Join(quoted, "|")
}

// Domain restricts the route to hosts matching the pattern, which may
// contain parameters: "{account}.example.com".
func (rt *Route) Domain(pattern string) *Route {
	rt.mutable()
	rt.domain = pattern
	return rt
}

// Defaults sets a default value for a parameter. It is used when an
// optional parameter is absent from the request.
func (rt *Route) Defaults(param, value string) *Route {
	rt.mutable()
	if rt.defaults == nil {
		rt.defaults = make(map[string]string)
	}
	rt.defaults[param] = value
	return rt
}

// ScopeBindings scopes child model bindings to their parent.
func (rt *Route) ScopeBindings() *Route {
	rt.mutable()
	v := true
	rt.scopeBindings = &v
	return rt
}

// WithoutScopedBindings turns scoped bindings off, even when the route has
// binding fields.
func (rt *Route) WithoutScopedBindings() *Route {
	rt.mutable()
	v := false
	rt.scopeBindings = &v
	return rt
}

// WithTrashed lets model binding resolve soft-deleted models. The router
// only records the flag; model binding reads it.
func (rt *Route) WithTrashed() *Route {
	rt.mutable()
	rt.withTrashed = true
	return rt
}

// Prefix prepends a prefix to the route's URI, as the source's
// Route::prefix does.
func (rt *Route) Prefix(prefix string) *Route {
	rt.mutable()
	rt.uri = joinPrefix(prefix, rt.uri)
	return rt
}

// joinPrefix mirrors Route::prefix: rtrim(prefix) + "/" + ltrim(uri), then
// trimmed, keeping "" for the root.
func joinPrefix(prefix, uri string) string {
	return strings.Trim(strings.TrimRight(prefix, "/")+"/"+strings.TrimLeft(uri, "/"), "/")
}

// stripBindingFields turns {post:slug} into {post} and records the field.
func stripBindingFields(uri string) (string, map[string]string) {
	if !strings.Contains(uri, ":") {
		return uri, nil
	}
	var fields map[string]string
	var b strings.Builder
	for {
		open := strings.IndexByte(uri, '{')
		if open < 0 {
			b.WriteString(uri)
			break
		}
		closing := strings.IndexByte(uri[open:], '}')
		if closing < 0 {
			b.WriteString(uri)
			break
		}
		inner := uri[open+1 : open+closing]
		b.WriteString(uri[:open+1])
		if name, field, ok := strings.Cut(inner, ":"); ok {
			optional := strings.HasSuffix(field, "?")
			field = strings.TrimSuffix(field, "?")
			if fields == nil {
				fields = make(map[string]string)
			}
			fields[name] = field
			b.WriteString(name)
			if optional {
				b.WriteByte('?')
			}
		} else {
			b.WriteString(inner)
		}
		b.WriteByte('}')
		uri = uri[open+closing+1:]
	}
	return b.String(), fields
}

// funcPC returns the code pointer of a function value, 0 when it has none.
// It reads it from fmt's %p formatting, so no reflection is needed here.
func funcPC(f any) uintptr {
	pc, err := strconv.ParseUint(strings.TrimPrefix(fmt.Sprintf("%p", f), "0x"), 16, 64)
	if err != nil {
		return 0
	}
	return uintptr(pc)
}

// funcName returns the name of a function value, for route listings.
func funcName(f any) string {
	pc := funcPC(f)
	if pc == 0 {
		return "Closure"
	}
	fn := runtime.FuncForPC(pc)
	if fn == nil {
		return "Closure"
	}
	name := fn.Name()
	if i := strings.LastIndexByte(name, '/'); i >= 0 {
		name = name[i+1:]
	}
	return name
}
