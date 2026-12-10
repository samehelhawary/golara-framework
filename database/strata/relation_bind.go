package strata

import (
	"context"
	"fmt"
)

// QueryParent is Query for a parent given as any, which must be a *P. It
// serves callers that know the related type R but not the parent type,
// such as scoped route model binding (database/strata/routebind), which
// finds the parent's relation by name. A parent of another type records
// an error on the returned query.
func (r *Relation[P, R]) QueryParent(ctx context.Context, parent any) *Q[R] {
	p, ok := parent.(*P)
	if !ok || p == nil {
		var zero P
		return errQ[R](fmt.Errorf("strata: relation %q: parent is %T, not *%T", r.Name, parent, zero))
	}
	return r.Query(ctx, p)
}
