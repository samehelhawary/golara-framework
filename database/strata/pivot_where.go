package strata

import (
	"strings"

	"github.com/samehelhawary/golara-framework/database/query"
)

// WherePivotFunc adds the wheres fn adds to a builder on the pivot table
// as one parenthesised group of a belongsToMany relation query; their
// unqualified columns are pivot columns (the source's wherePivot with a
// closure, qualifyPivotWheres).
//
//	q := UserRel.Roles.Query(ctx, &u).WherePivotFunc(func(b *query.Builder) {
//		b.Where("active", true).OrWhere("role", "admin")
//	})
func (q *Q[T]) WherePivotFunc(fn func(*query.Builder)) *Q[T] {
	return qWherePivotFunc(q, "WherePivotFunc", fn, "and")
}

// OrWherePivotFunc is WherePivotFunc joined with "or".
func (q *Q[T]) OrWherePivotFunc(fn func(*query.Builder)) *Q[T] {
	return qWherePivotFunc(q, "OrWherePivotFunc", fn, "or")
}

func qWherePivotFunc[T any](q *Q[T], method string, fn func(*query.Builder), boolean string) *Q[T] {
	k := qPivotKeysOf(q, method)
	if k == nil {
		return q
	}
	nested := query.Table(q.conn, k.table)
	fn(nested)
	qualifyPivotWheres(k, nested)
	q.b.AddNestedWhereQuery(nested, boolean)
	return q
}

// qualifyPivotWheres qualifies the unqualified string columns of b's
// wheres, nested groups included, with the pivot table.
func qualifyPivotWheres(k *pivotKeys, b *query.Builder) {
	wheres := b.Clauses().Wheres
	for i := range wheres {
		w := &wheres[i]
		if c, ok := w.Column.(string); ok && !strings.Contains(c, ".") {
			w.Column = k.qualify(c)
		}
		if w.Type == query.WhereTypeNested && w.Query != nil {
			qualifyPivotWheres(k, w.Query)
		}
	}
}
