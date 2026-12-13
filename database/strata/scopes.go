package strata

import (
	"context"
	"slices"
	"strings"

	"github.com/samehelhawary/golara-framework/database/query"
)

// globalScope is a named constraint added to every query of a model.
type globalScope[T any] struct {
	name string
	fn   func(*Q[T])
	// ctxFn is set instead of fn by AddGlobalScopeContext.
	ctxFn func(context.Context, *Q[T])
}

// softDeleteScope names the soft-delete scope, the source framework's
// SoftDeletingScope.
const softDeleteScope = "softDeletes"

// AddGlobalScope adds a constraint applied to every query for models of
// type T (the source framework's addGlobalScope); a scope with the same
// name is replaced. Register scopes at boot. Queries apply them when they
// run, after the query's own constraints, with each scope's wheres
// grouped so an "or" cannot escape it:
//
//	strata.AddGlobalScope[*Post]("published", func(q *strata.Q[*Post]) { q.Where("published", true) })
func AddGlobalScope[T any](name string, fn func(*Q[T])) {
	if fn == nil {
		return
	}
	addGlobalScope(globalScope[T]{name: name, fn: fn})
}

// AddGlobalScopeContext is AddGlobalScope for a constraint that depends on
// the context the query runs with, such as the tenant of the request:
//
//	strata.AddGlobalScopeContext[*Project]("tenant", func(ctx context.Context, q *strata.Q[*Project]) {
//		if id, ok := TenantFrom(ctx); ok {
//			q.Where("tenant_id", id)
//		}
//	})
//
// The context is the one given to the method that runs the query (Get,
// First, Count, Update...); ToSQL, Bindings and ToBase use the context of
// Query, and a query started with QueryOn has none there
// (context.Background). Relations and eager loads pass on the context
// they run with.
func AddGlobalScopeContext[T any](name string, fn func(context.Context, *Q[T])) {
	if fn == nil {
		return
	}
	addGlobalScope(globalScope[T]{name: name, ctxFn: fn})
}

func addGlobalScope[T any](g globalScope[T]) {
	r := registryOf[T]()
	r.mu.Lock()
	defer r.mu.Unlock()
	var next []globalScope[T]
	if cur := r.scopes.Load(); cur != nil {
		next = slices.Clone(*cur)
	}
	if i := slices.IndexFunc(next, func(s globalScope[T]) bool { return s.name == g.name }); i >= 0 {
		next[i] = g
	} else {
		next = append(next, g)
	}
	r.scopes.Store(&next)
}

// HasGlobalScope reports whether model type T has the global scope name.
func HasGlobalScope[T any](name string) bool {
	if cur := registryOf[T]().scopes.Load(); cur != nil {
		return slices.ContainsFunc(*cur, func(s globalScope[T]) bool { return s.name == name })
	}
	return false
}

// FlushGlobalScopes removes the global scopes added with AddGlobalScope
// for model type T, for tests. The soft-delete scope is not affected.
func FlushGlobalScopes[T any]() {
	r := registryOf[T]()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.scopes.Store(nil)
}

// WithGlobalScope adds a named scope to this query only (the source
// framework's withGlobalScope).
func (q *Q[T]) WithGlobalScope(name string, fn func(*Q[T])) *Q[T] {
	q.extra = append(slices.Clone(q.extra), globalScope[T]{name: name, fn: fn})
	return q
}

// withoutGlobalScope removes the named global scopes from this query.
func (q *Q[T]) withoutGlobalScope(names ...string) *Q[T] {
	q.removed = append(slices.Clone(q.removed), names...)
	return q
}

// WithoutGlobalScopes removes the named global scopes from this query,
// or all of them when no name is given.
func (q *Q[T]) WithoutGlobalScopes(names ...string) *Q[T] {
	if len(names) == 0 {
		q.removeAll = true
		return q
	}
	return q.withoutGlobalScope(names...)
}

// WithoutGlobalScopesExcept removes every global scope but the named ones.
func (q *Q[T]) WithoutGlobalScopesExcept(names ...string) *Q[T] {
	for _, s := range qAllScopes(q) {
		if !slices.Contains(names, s.name) {
			q.removed = append(slices.Clone(q.removed), s.name)
		}
	}
	return q
}

// RemovedScopes returns the names of the global scopes removed from this
// query.
func (q *Q[T]) RemovedScopes() []string {
	if q.removeAll {
		var out []string
		for _, s := range qAllScopes(q) {
			out = append(out, s.name)
		}
		return out
	}
	return slices.Clone(q.removed)
}

// Scope applies local scopes, query functions of the application such as
//
//	func Popular(q *strata.Q[*Post]) { q.Where("votes", ">", 100) }
//
// grouping the wheres each one adds as the source framework does for
// its scope methods, so strata.Query[*Post](ctx).Where("a", 1).OrWhere("b", 2).Scope(Popular)
// keeps the "or" inside its own group.
func (q *Q[T]) Scope(scopes ...func(*Q[T])) *Q[T] {
	for _, fn := range scopes {
		qCallScope(q, fn)
	}
	return q
}

// allScopes returns the soft-delete scope, the model's global scopes and
// the query's own scopes, in that order.
func qAllScopes[T any](q *Q[T]) []globalScope[T] {
	var out []globalScope[T]
	if q.meta != nil && q.meta.SoftDelete != "" {
		out = append(out, globalScope[T]{name: softDeleteScope, fn: func(q *Q[T]) {
			q.b.WhereNull(q.meta.qualify(q.meta.SoftDelete))
		}})
	}
	if cur := registryOf[T]().scopes.Load(); cur != nil {
		out = append(out, *cur...)
	}
	return append(out, q.extra...)
}

// activeScopes returns the scopes this query applies.
func qActiveScopes[T any](q *Q[T]) []globalScope[T] {
	if q.removeAll {
		return nil
	}
	all := qAllScopes(q)
	if len(q.removed) == 0 {
		return all
	}
	out := all[:0]
	for _, s := range all {
		if !slices.Contains(q.removed, s.name) {
			out = append(out, s)
		}
	}
	return out
}

// scoped returns the query with its global scopes applied: q itself when
// there is none, else a clone, so q can still be changed and run again.
func qScoped[T any](ctx context.Context, q *Q[T]) *Q[T] {
	if q.applied || q.meta == nil || q.err != nil {
		return q
	}
	scopes := qActiveScopes(q)
	if len(scopes) == 0 {
		return q
	}
	c := q.Clone()
	c.applied = true
	if ctx == nil {
		ctx = context.Background()
	}
	for _, s := range scopes {
		if s.ctxFn != nil {
			qCallScope(c, func(q *Q[T]) { s.ctxFn(ctx, q) })
		} else {
			qCallScope(c, s.fn)
		}
	}
	return c
}

// callScope runs a scope and groups the wheres it added, the source
// framework's callScope.
func qCallScope[T any](q *Q[T], fn func(*Q[T])) {
	n := len(q.b.Clauses().Wheres)
	fn(q)
	cl := q.b.Clauses()
	if len(cl.Wheres) <= n {
		return
	}
	all := cl.Wheres
	cl.Wheres = nil
	qGroupWheres(q, all[:n:n])
	qGroupWheres(q, all[n:])
}

// groupWheres appends a slice of wheres, as one nested group when it
// contains an "or".
func qGroupWheres[T any](q *Q[T], wheres []query.Where) {
	cl := q.b.Clauses()
	if !slices.ContainsFunc(wheres, func(w query.Where) bool { return strings.Contains(w.Boolean, "or") }) {
		cl.Wheres = append(cl.Wheres, wheres...)
		return
	}
	nested := q.b.ForNestedWhere()
	nested.Clauses().Wheres = slices.Clone(wheres)
	cl.Wheres = append(cl.Wheres, query.Where{
		Type: query.WhereTypeNested, Query: nested, Boolean: strings.Replace(wheres[0].Boolean, " not", "", 1),
	})
}

// ToBase returns the underlying builder with the global scopes applied,
// so a *Q can be used as a subquery of another query (the source
// framework's toBase).
func (q *Q[T]) ToBase() *query.Builder { return qScoped(q.ctx, q).b }
