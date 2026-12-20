package routing

import (
	stderrors "errors"
	stdhttp "net/http"

	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/http"
)

// ErrModelNotFound is returned (or wrapped) by a binding resolver when no
// model matches the parameter. SubstituteBindings turns it into the route's
// Missing handler or a 404 response.
var ErrModelNotFound = stderrors.New("routing: no model matches the route parameter")

// Binding describes the route parameter a resolver is asked to bind.
type Binding struct {
	// Param is the parameter name, for example "post".
	Param string
	// Value is the raw parameter value from the URL.
	Value string
	// Field is the binding field from {post:slug}, or "" for the route key.
	Field string
	// Parent is the model bound to the previous parameter when the binding
	// is scoped to it (see Scoped), otherwise nil.
	Parent any
	// Scoped reports whether the child must be looked up through Parent,
	// as in /users/{user}/posts/{post:slug}.
	Scoped bool
	// WithTrashed reports whether soft-deleted models may be bound.
	WithTrashed bool
}

type binder func(c *http.Ctx, b Binding) (any, error)

// RegisterBinding registers the resolver for a route parameter name, the source's
// Route::bind. SubstituteBindings calls it for every route that has the
// parameter, and handlers read the result with Model:
//
//	routing.RegisterBinding(r, "post", func(c *http.Ctx, b routing.Binding) (*Post, error) {
//		return posts.Find(c, b.Value)
//	})
//
// A resolver signals "not found" by returning ErrModelNotFound (or an error
// wrapping it, or a 404 HTTP error).
func RegisterBinding[T any](r *Router, param string, resolve func(c *http.Ctx, b Binding) (T, error)) {
	r.mustNotBeCompiled()
	if r.binders == nil {
		r.binders = make(map[string]binder)
	}
	r.binders[param] = func(c *http.Ctx, b Binding) (any, error) { return resolve(c, b) }
}

// HasBinding reports whether a resolver is registered for the parameter.
func (r *Router) HasBinding(param string) bool {
	_, ok := r.binders[param]
	return ok
}

// ResolveBinding resolves a parameter with the resolver registered by
// Bind, outside a route: broadcasting binds channel parameters this way
// (the source framework's BindingRegistrar::getBindingCallback). bound is
// false when no resolver is registered for param.
func (r *Router) ResolveBinding(c *http.Ctx, param, value string) (v any, bound bool, err error) {
	resolve, ok := r.binders[param]
	if !ok {
		return nil, false, nil
	}
	v, err = resolve(c, Binding{Param: param, Value: value})
	return v, true, err
}

type boundKey struct{ param string }

// Model returns the value bound to a route parameter by SubstituteBindings.
func Model[T any](c *http.Ctx, param string) (T, bool) {
	v, ok := c.Get(boundKey{param})
	t, isT := v.(T)
	return t, ok && isT
}

// SetModel stores a bound value for a parameter, for tests and for custom
// binding middleware.
func SetModel(c *http.Ctx, param string, value any) { c.Set(boundKey{param}, value) }

// BindingField returns the binding field of a parameter on the matched
// route ({post:slug} gives "slug"), or "".
func BindingField(c *http.Ctx, param string) string {
	if rt := CurrentRoute(c); rt != nil {
		return rt.BindingField(param)
	}
	return ""
}

// Missing sets the handler that runs instead of a 404 when model binding
// finds no model for one of the route's parameters. err is the resolver's
// error.
func (rt *Route) Missing(fn func(c *http.Ctx, err error) error) *Route {
	rt.mutable()
	rt.missing = fn
	return rt
}

// SubstituteBindings returns the middleware that resolves the route's bound
// parameters with the resolvers registered by Bind, in parameter order. It
// is the source's SubstituteBindings middleware; register it under the
// "bindings" alias.
func SubstituteBindings(r *Router) http.Middleware {
	return func(next http.Handler) http.Handler {
		return func(c *http.Ctx) error {
			rt := CurrentRoute(c)
			if rt == nil || len(r.binders) == 0 {
				return next(c)
			}
			if done, err := bindRoute(c, r, rt); done {
				return err
			}
			return next(c)
		}
	}
}

// bindRoute binds the route's parameters. done reports that the request
// was answered (by an error or the Missing handler) and next must not run.
func bindRoute(c *http.Ctx, r *Router, rt *Route) (done bool, err error) {
	names, _ := rt.urlParams()
	var parent any
	for _, name := range names {
		resolve, ok := r.binders[name]
		if !ok {
			continue
		}
		value, ok := c.LookupParam(name)
		if !ok || value == "" {
			continue
		}
		field := rt.bindingFields[name]
		scoped := parent != nil && !rt.PreventsScopedBindings() && (rt.EnforcesScopedBindings() || field != "")
		b := Binding{Param: name, Value: value, Field: field, Scoped: scoped, WithTrashed: rt.withTrashed}
		if scoped {
			b.Parent = parent
		}
		v, err := resolve(c, b)
		if err != nil {
			if !isNotFound(err) {
				return true, err
			}
			if rt.missing != nil {
				return true, rt.missing(c, err)
			}
			return true, notFoundError(err)
		}
		c.Set(boundKey{name}, v)
		parent = v
	}
	return false, nil
}

// notFoundError is the error a missing binding ends the request with. An
// error that already answers 404 (a model's not-found error, as FindOrFail
// returns) is kept, so the response carries its message, as the source
// framework renders ModelNotFoundException; any other is wrapped in a 404
// HTTP error.
func notFoundError(err error) error {
	if sc, ok := errors.AsType[errors.StatusCoder](err); ok && sc.StatusCode() == stdhttp.StatusNotFound {
		return err
	}
	return errors.HTTP(stdhttp.StatusNotFound).Wrap(err)
}

func isNotFound(err error) bool {
	if errors.Is(err, ErrModelNotFound) {
		return true
	}
	he, ok := errors.AsType[*errors.HTTPError](err)
	return ok && he.Status == stdhttp.StatusNotFound
}
