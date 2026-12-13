package strata

import "context"

// FindSole returns the only model with the key id: a *NotFoundError
// when there is none and a *query.MultipleRecordsFoundError when the key
// matches more than one (the source's findSole).
func (q *Q[T]) FindSole(ctx context.Context, id any) (T, error) {
	return q.WhereKey(id).Sole(ctx)
}

// ValueOrFail returns column of the first row: a *NotFoundError when
// there is no row (the source's valueOrFail). A NULL value is nil.
func (q *Q[T]) ValueOrFail(ctx context.Context, column any) (any, error) {
	if err := q.Err(); err != nil {
		return nil, err
	}
	b := qScoped(ctx, q).b.Clone().Limit(1)
	values, err := b.Pluck(qReadContext(ctx, q), column)
	if err != nil {
		return nil, err
	}
	if len(values) == 0 {
		return nil, q.meta.notFound()
	}
	return values[0], nil
}

// Touch sets the update timestamp (or column, when given) of every
// matching row to now and returns the number of rows (the source's
// Builder::touch). Without a column, a model without timestamps touches
// nothing.
func (q *Q[T]) Touch(ctx context.Context, column ...string) (int64, error) {
	if err := q.Err(); err != nil {
		return 0, err
	}
	col := ""
	if len(column) > 0 {
		col = column[0]
	}
	if col == "" {
		if !q.meta.Timestamps || q.meta.UpdatedAt == "" {
			return 0, nil
		}
		col = q.meta.UpdatedAt
	}
	return qScoped(ctx, q).b.Update(ctx, map[string]any{col: FreshTimestamp(ctx)})
}
