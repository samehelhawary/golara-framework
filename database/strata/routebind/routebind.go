// Package routebind binds route parameters to Strata models: the source
// framework's implicit route model binding (ImplicitRouteBinding and
// Model::resolveRouteBinding), registered per parameter with a type:
//
//	routebind.Model[*User](r, "user")
//	routebind.Model[*Post](r, "post") // {post}, {post:slug}
//
//	r.Get("/users/{user}/posts/{post:slug}", func(c *http.Ctx) error {
//		post, _ := routebind.Get[*Post](c, "post")
//		...
//	})
//
// The parameter value is looked up on the model's route key: the binding
// field of the route ({post:slug}), else the model's RouteKeyName() when
// it has that method, else its primary key. When no model matches, the
// request ends with the route's Missing handler or a 404, as with every
// routing.RegisterBinding resolver. Bound values are T.
//
// Scoped bindings (Route.ScopeBindings, or a binding field on a child
// parameter) look the child up through the parent's relation named after
// the child parameter in plural camel case ("post" → "posts"), as the
// source's childRouteBindingRelationshipName. A parent model can choose
// another relation with a ChildRouteBindingRelation(child string) string
// method, and a binding can name its relation with the Parent option. The
// parent must be bound by routebind.Model (or the relation given with
// Parent).
//
// Models customize resolution with methods on T:
//
//	RouteKeyName() string                                          // the route key column
//	RouteBindingQuery(q *strata.Q[T], value, field string) *strata.Q[T] // the source's resolveRouteBindingQuery
//	ResolveRouteBinding(ctx context.Context, value, field string) (bool, error) // replaces the lookup
//
// Route.WithTrashed lets soft-deleted models bind.
package routebind

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync"

	"github.com/samehelhawary/golara-framework/database/strata"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
	"github.com/samehelhawary/golara-framework/support/str"
)

// Option configures the binding of one parameter.
type Option[T any] func(*binding[T])

type binding[T any] struct {
	param  string
	parent func(ctx context.Context, parent any) (*strata.Q[T], strata.RelKind, bool)
	query  func(c *http.Ctx, q *strata.Q[T])
}

// Parent scopes the child binding through rel when the parameter before
// it is bound to a P, instead of the relation found by name.
func Parent[P, T any](rel *strata.Relation[P, T]) Option[T] {
	return func(b *binding[T]) {
		b.parent = func(ctx context.Context, parent any) (*strata.Q[T], strata.RelKind, bool) {
			p, ok := parent.(P)
			if !ok {
				return nil, 0, false
			}
			return rel.Query(ctx, p), rel.Kind, true
		}
	}
}

// Query adds constraints to the binding's query, for this parameter only
// (for every binding of the model, give the model a RouteBindingQuery
// method).
func Query[T any](fn func(c *http.Ctx, q *strata.Q[T])) Option[T] {
	return func(b *binding[T]) { b.query = fn }
}

// Model registers the implicit binding of param to model type T on r, and
// records T as a possible parent of scoped child bindings.
func Model[T any](r *routing.Router, param string, opts ...Option[T]) {
	b := &binding[T]{param: param}
	for _, o := range opts {
		o(b)
	}
	registerParent[T]()
	routing.RegisterBinding(r, param, b.resolve)
}

// Get returns the model bound to param.
func Get[T any](c *http.Ctx, param string) (T, bool) {
	return routing.Model[T](c, param)
}

// RouteKeyName returns the column a parameter binds on by default: the
// model's RouteKeyName() method, else its primary key (the source's
// getRouteKeyName).
func RouteKeyName[T any]() string {
	var zero T
	if k, ok := any(zero).(interface{ RouteKeyName() string }); ok {
		return k.RouteKeyName()
	}
	if meta, err := strata.MetaOf[T](); err == nil {
		return meta.PrimaryKey
	}
	return "id"
}

// RouteKey returns the value of m's route key column as URL text (the
// source's getRouteKey). A model implements routing.RouteKeyer with it:
//
//	func (u User) RouteKey() string { return routebind.RouteKey(&u) }
func RouteKey[T any](m T) string {
	return RouteField(m, RouteKeyName[T]())
}

// RouteField returns the value of column field of m as URL text, for
// routing.RouteFielder ({post:slug} parameters).
func RouteField[T any](m T, field string) string {
	meta, err := strata.MetaOf[T]()
	if err != nil {
		return ""
	}
	for i, c := range meta.Columns {
		if c == field {
			return text(meta.Value(m, i))
		}
	}
	return ""
}

func text(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case []byte:
		return string(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case int:
		return strconv.Itoa(x)
	case fmt.Stringer:
		return x.String()
	}
	return fmt.Sprint(v)
}

// NotFoundError is returned when no model matches a parameter. It reads
// as the source's ModelNotFoundException message and matches both
// routing.ErrModelNotFound and strata.ErrModelNotFound with errors.Is, so
// the router answers 404 (or the route's Missing handler runs).
type NotFoundError struct {
	// Err is the *strata.NotFoundError of the model.
	Err error
}

func (e *NotFoundError) Error() string { return e.Err.Error() }

// Unwrap returns the model error.
func (e *NotFoundError) Unwrap() error { return e.Err }

// Is matches routing.ErrModelNotFound.
func (e *NotFoundError) Is(target error) bool { return target == routing.ErrModelNotFound }

// StatusCode is 404.
func (e *NotFoundError) StatusCode() int { return 404 }

func notFound[T any](value string) error {
	name := "model"
	if meta, err := strata.MetaOf[T](); err == nil {
		name = meta.Name
	}
	return &NotFoundError{Err: &strata.NotFoundError{Model: name, IDs: []any{value}}}
}

// resolve is the routing.RegisterBinding resolver.
func (b *binding[T]) resolve(c *http.Ctx, bd routing.Binding) (T, error) {
	var none T
	meta, err := strata.MetaOf[T]()
	if err != nil {
		return none, err
	}
	field := bd.Field
	if field == "" {
		field = RouteKeyName[T]()
	}
	if !bd.Scoped {
		m := meta.New()
		if r, ok := any(m).(interface {
			ResolveRouteBinding(ctx context.Context, value, field string) (bool, error)
		}); ok {
			found, err := r.ResolveRouteBinding(c, bd.Value, bd.Field)
			if err != nil {
				return none, err
			}
			if !found {
				return none, notFound[T](bd.Value)
			}
			return m, nil
		}
	}
	value, ok := keyValue(meta, field, bd.Value)
	if !ok {
		return none, notFound[T](bd.Value)
	}
	var q *strata.Q[T]
	if bd.Scoped {
		var kind strata.RelKind
		q, kind, err = b.childQuery(c, bd.Parent)
		if err != nil {
			return none, err
		}
		switch kind {
		case strata.HasManyThrough, strata.BelongsToMany, strata.MorphToMany, strata.MorphedByMany:
			// The related table is joined to another one.
			field = meta.Table + "." + field
		}
	} else {
		q = strata.Query[T](c)
	}
	if bd.WithTrashed && strata.SoftDeletable[T]() {
		q.WithTrashed()
	}
	if h, ok := any(none).(interface {
		RouteBindingQuery(q *strata.Q[T], value, field string) *strata.Q[T]
	}); ok {
		q = h.RouteBindingQuery(q, bd.Value, field)
	} else {
		q.Where(field, value)
	}
	if b.query != nil {
		b.query(c, q)
	}
	m, found, err := q.First(c)
	if err != nil {
		return none, err
	}
	if !found {
		return none, notFound[T](bd.Value)
	}
	return m, nil
}

// keyValue converts the parameter text for an integer primary key; text
// that is not an integer matches no row.
func keyValue[T any](meta *strata.Meta[T], field, value string) (any, bool) {
	if field != meta.PrimaryKey || meta.KeyType != strata.KeyInt {
		return value, true
	}
	n, err := strconv.ParseInt(value, 10, 64)
	return n, err == nil
}

// errNoParent is returned for a scoped binding whose parent has no
// relation for the child.
var errNoParent = errors.New("routebind: no relation scopes the child binding")

// childQuery returns the query for the child through the parent's
// relation.
func (b *binding[T]) childQuery(ctx context.Context, parent any) (*strata.Q[T], strata.RelKind, error) {
	if b.parent != nil {
		if q, kind, ok := b.parent(ctx, parent); ok {
			return q, kind, nil
		}
	}
	name := childRelationName(parent, b.param)
	rel, ok := relationOf(parent, name)
	if !ok {
		return nil, 0, fmt.Errorf("%w: %T has no relation %q for {%s}", errNoParent, parent, name, b.param)
	}
	r, ok := rel.(interface {
		QueryParent(ctx context.Context, parent any) *strata.Q[T]
		RelationKind() strata.RelKind
	})
	if !ok {
		var zero T
		return nil, 0, fmt.Errorf("%w: relation %q of %T does not relate %T", errNoParent, name, parent, zero)
	}
	return r.QueryParent(ctx, parent), r.RelationKind(), nil
}

// childRelationName is the parent's relation for a child parameter: its
// ChildRouteBindingRelation method, else the plural camel case of the
// parameter.
func childRelationName(parent any, child string) string {
	if p, ok := parent.(interface{ ChildRouteBindingRelation(string) string }); ok {
		if name := p.ChildRouteBindingRelation(child); name != "" {
			return name
		}
	}
	return str.Plural(str.Camel(child))
}

// parents holds, per registered model type, a function that returns the
// relations of a parent value of that type by name.
var (
	parentsMu sync.RWMutex
	parents   = map[any]func(parent any, name string) (any, bool){}
)

func registerParent[T any]() {
	parentsMu.Lock()
	defer parentsMu.Unlock()
	parents[*new(T)] = func(parent any, name string) (any, bool) {
		if _, ok := parent.(T); !ok {
			return nil, false
		}
		meta, err := strata.MetaOf[T]()
		if err != nil {
			return nil, false
		}
		for _, rel := range meta.Relations {
			if rel.RelationName() == name {
				return rel, true
			}
		}
		return nil, false
	}
}

// relationOf finds the relation name of a parent value.
func relationOf(parent any, name string) (any, bool) {
	parentsMu.RLock()
	defer parentsMu.RUnlock()
	for _, find := range parents {
		if rel, ok := find(parent, name); ok {
			return rel, true
		}
	}
	return nil, false
}
