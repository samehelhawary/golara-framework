package strata

// The builder methods Q wraps directly; the others are clauses for Apply
// (clauses.go).

// HavingRaw applies the builder's HavingRaw.
func (q *Q[T]) HavingRaw(sql string, bindings ...any) *Q[T] {
	q.b.HavingRaw(sql, bindings...)
	return q
}

// Lock applies the builder's Lock.
func (q *Q[T]) Lock(value any) *Q[T] { q.b.Lock(value); return q }

// OrderByRaw applies the builder's OrderByRaw.
func (q *Q[T]) OrderByRaw(sql string, bindings ...any) *Q[T] {
	q.b.OrderByRaw(sql, bindings...)
	return q
}
