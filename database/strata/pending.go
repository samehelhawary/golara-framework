package strata

import (
	"context"
	"maps"
	"slices"
	"sort"
)

// WithAttributes adds pending attributes to the query (the source's
// Builder::withAttributes): models the query makes or creates (Create,
// FirstOrNew, FirstOrCreate, CreateOrFirst, UpdateOrCreate) start with
// them, under the mass-assignment rules, and each attribute is also a
// where condition on the query. WithPendingAttributes adds them without
// the conditions.
//
//	q := strata.Query[*Post](ctx).WithAttributes(map[string]any{"type": "featured"})
//	featured, err := q.Get(ctx)              // where "posts"."type" = 'featured'
//	post, err := q.Create(ctx, map[string]any{"title": "Hi"}) // type = featured
func (q *Q[T]) WithAttributes(attrs map[string]any) *Q[T] {
	for _, c := range sortedKeys(attrs) {
		q.b.Where(q.QualifyColumn(c), "=", qArg(q, attrs[c]))
	}
	return q.WithPendingAttributes(attrs)
}

// WithPendingAttributes adds attributes that models the query makes or
// creates start with, like WithAttributes, without adding them as where
// conditions (the source's withAttributes(..., asConditions: false)).
func (q *Q[T]) WithPendingAttributes(attrs map[string]any) *Q[T] {
	next := maps.Clone(q.pending)
	if next == nil {
		next = make(map[string]any, len(attrs))
	}
	maps.Copy(next, attrs)
	q.pending = next
	return q
}

// PendingAttributes returns the query's pending attributes.
func (q *Q[T]) PendingAttributes() map[string]any { return maps.Clone(q.pending) }

// AfterQuery registers a callback run on the models Get returns (and so
// First, Find, the paginators and chunks), after eager loading; its
// result replaces them (the source's afterQuery).
func (q *Q[T]) AfterQuery(fn func(ctx context.Context, models []T) ([]T, error)) *Q[T] {
	q.after = append(slices.Clip(q.after), fn)
	return q
}

// afterQuery runs the AfterQuery callbacks.
func qAfterQuery[T any](ctx context.Context, q *Q[T], models []T) ([]T, error) {
	for _, fn := range q.after {
		var err error
		if models, err = fn(ctx, models); err != nil {
			return nil, err
		}
	}
	return models, nil
}

// sortedKeys returns the keys of m in order, for deterministic SQL.
func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// --- relation pending attributes ------------------------------------------------

// attributeConditions adds the relation's pending attributes as where
// conditions on a query for R selecting from table (R's table, or the
// alias of a self-relation subquery), and records them as the query's
// pending attributes.
func relAttributeConditions[P, R any](r *Relation[P, R], q *Q[R], table string) *Q[R] {
	if len(r.Attributes) == 0 {
		return q
	}
	if !r.PendingAttributes {
		for _, c := range sortedKeys(r.Attributes) {
			q.b.Where(table+"."+c, "=", qArg(q, r.Attributes[c]))
		}
	}
	return q.WithPendingAttributes(r.Attributes)
}

// applyPending sets the relation's pending attributes on m (the source's
// setForeignAttributesForCreate): those not given in provided, or, when
// provided is nil (Save of a model built elsewhere), those whose field
// is still zero. They are set directly, outside the mass-assignment
// rules, as the source's setAttribute.
func relApplyPending[P, R any](r *Relation[P, R], m R, provided map[string]any) error {
	if len(r.Attributes) == 0 {
		return nil
	}
	zero := r.rm.New()
	for _, c := range sortedKeys(r.Attributes) {
		i, ok := r.rm.column(c)
		if !ok {
			return &RelationNotFoundError{Model: r.rm.Name, Relation: r.Name + " attribute " + c}
		}
		if provided != nil {
			if _, given := provided[c]; given {
				continue
			}
		} else if !equivalent(r.rm.Value(m, i), r.rm.Value(zero, i)) {
			continue
		}
		if err := r.rm.set(m, i, r.Attributes[c]); err != nil {
			return err
		}
	}
	return nil
}
