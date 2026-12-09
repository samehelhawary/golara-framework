package strata

import "context"

// belongsToManyQuery returns the query for the related models of p.
// Stub: implemented by the BelongsToMany work.
//
//nolint:unused // contract stub
func (r *Relation[P, R]) belongsToManyQuery(ctx context.Context, p *P) *Q[R] {
	q := Query[R](ctx)
	if q.err == nil {
		q.err = errNotImplemented
	}
	return q
}

// belongsToManyEager loads the related models of all parents with one
// query: q is the related query with the eager constraints and nested
// loads already applied. Stub: implemented by the BelongsToMany work.
//
//nolint:unused // contract stub
func (r *Relation[P, R]) belongsToManyEager(ctx context.Context, parents []*P, q *Q[R]) error {
	return errNotImplemented
}
