package strata

import (
	"context"
	"errors"
	"fmt"
	"iter"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
	"github.com/samehelhawary/golara-framework/pagination"
)

// First returns the first model; ok is false when there is none.
func (q *Q[T]) First(ctx context.Context) (T, bool, error) {
	items, err := q.Limit(1).Get(ctx)
	if err != nil || len(items) == 0 {
		var zero T
		return zero, false, err
	}
	return items[0], true, nil
}

// FirstOrFail returns the first model or a *NotFoundError.
func (q *Q[T]) FirstOrFail(ctx context.Context) (T, error) {
	m, ok, err := q.First(ctx)
	if err == nil && !ok {
		err = q.meta.notFound()
	}
	return m, err
}

// FirstOr returns the first model, or the result of fn when there is none.
func (q *Q[T]) FirstOr(ctx context.Context, fn func() (T, error)) (T, error) {
	m, ok, err := q.First(ctx)
	if err != nil || ok {
		return m, err
	}
	return fn()
}

// FirstWhere adds a where clause and returns the first model.
func (q *Q[T]) FirstWhere(ctx context.Context, column any, args ...any) (T, bool, error) {
	return q.Where(column, args...).First(ctx)
}

// Sole returns the only matching model: a *NotFoundError when there is
// none and a *query.MultipleRecordsFoundError when there are several.
func (q *Q[T]) Sole(ctx context.Context) (T, error) {
	var zero T
	items, err := q.Limit(2).Get(ctx)
	switch {
	case err != nil:
		return zero, err
	case len(items) == 0:
		return zero, q.meta.notFound()
	case len(items) > 1:
		return zero, &query.MultipleRecordsFoundError{Count: len(items)}
	}
	return items[0], nil
}

// Find returns the model with the key id; ok is false when there is none.
func (q *Q[T]) Find(ctx context.Context, id any) (T, bool, error) {
	if q.meta == nil {
		var zero T
		return zero, false, q.Err()
	}
	return q.WhereKey(id).First(ctx)
}

// FindMany returns the models with the keys ids (none for no ids).
func (q *Q[T]) FindMany(ctx context.Context, ids []any) ([]T, error) {
	if len(ids) == 0 {
		return nil, q.Err()
	}
	if q.meta == nil {
		return nil, q.Err()
	}
	return q.WhereKey(ids).Get(ctx)
}

// FindOrFail returns the model with the key id or a *NotFoundError.
func (q *Q[T]) FindOrFail(ctx context.Context, id any) (T, error) {
	m, ok, err := q.Find(ctx, id)
	if err == nil && !ok {
		err = q.meta.notFound(id)
	}
	return m, err
}

// FindManyOrFail returns the models with the keys ids, or a
// *NotFoundError listing the ids that were not found.
func (q *Q[T]) FindManyOrFail(ctx context.Context, ids []any) ([]T, error) {
	items, err := q.FindMany(ctx, ids)
	if err != nil {
		return nil, err
	}
	unique := uniqueKeys(ids)
	if len(items) == len(unique) {
		return items, nil
	}
	found := make(map[any]bool, len(items))
	for i := range items {
		found[normalizeKey(q.meta.key(items[i]))] = true
	}
	var missing []any
	for _, id := range unique {
		if !found[normalizeKey(id)] {
			missing = append(missing, id)
		}
	}
	return nil, q.meta.notFound(missing...)
}

// FindOr returns the model with the key id, or the result of fn.
func (q *Q[T]) FindOr(ctx context.Context, id any, fn func() (T, error)) (T, error) {
	m, ok, err := q.Find(ctx, id)
	if err != nil || ok {
		return m, err
	}
	return fn()
}

// uniqueKeys removes duplicate ids, keeping the first occurrence.
func uniqueKeys(ids []any) []any {
	seen := map[any]bool{}
	out := make([]any, 0, len(ids))
	for _, id := range ids {
		k := normalizeKey(id)
		if !seen[k] {
			seen[k] = true
			out = append(out, id)
		}
	}
	return out
}

// normalizeKey makes integer keys of different Go types compare equal.
func normalizeKey(v any) any {
	switch x := v.(type) {
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		n, _ := asInt(x)
		return n
	case []byte:
		return string(x)
	}
	return v
}

// Value returns a column of the first row.
func (q *Q[T]) Value(ctx context.Context, column any) (any, error) {
	if err := q.Err(); err != nil {
		return nil, err
	}
	return qScoped(ctx, q).b.Value(qReadContext(ctx, q), column)
}

// Pluck returns the values of a column.
func (q *Q[T]) Pluck(ctx context.Context, column any) ([]any, error) {
	if err := q.Err(); err != nil {
		return nil, err
	}
	return qScoped(ctx, q).b.Pluck(qReadContext(ctx, q), column)
}

// Count returns the number of matching rows.
func (q *Q[T]) Count(ctx context.Context, columns ...any) (int64, error) {
	if err := q.Err(); err != nil {
		return 0, err
	}
	return qScoped(ctx, q).b.Count(qReadContext(ctx, q), columns...)
}

// Exists reports whether any row matches.
func (q *Q[T]) Exists(ctx context.Context) (bool, error) {
	if err := q.Err(); err != nil {
		return false, err
	}
	return qScoped(ctx, q).b.Exists(qReadContext(ctx, q))
}

// DoesntExist reports whether no row matches.
func (q *Q[T]) DoesntExist(ctx context.Context) (bool, error) {
	ok, err := q.Exists(ctx)
	return !ok, err
}

// Min returns the minimum of a column.
func (q *Q[T]) Min(ctx context.Context, column any) (any, error) {
	return qAggregate(ctx, q, func(ctx context.Context, b *query.Builder) (any, error) { return b.Min(ctx, column) })
}

// Max returns the maximum of a column.
func (q *Q[T]) Max(ctx context.Context, column any) (any, error) {
	return qAggregate(ctx, q, func(ctx context.Context, b *query.Builder) (any, error) { return b.Max(ctx, column) })
}

// Sum returns the sum of a column.
func (q *Q[T]) Sum(ctx context.Context, column any) (any, error) {
	return qAggregate(ctx, q, func(ctx context.Context, b *query.Builder) (any, error) { return b.Sum(ctx, column) })
}

// Avg returns the average of a column.
func (q *Q[T]) Avg(ctx context.Context, column any) (any, error) {
	return qAggregate(ctx, q, func(ctx context.Context, b *query.Builder) (any, error) { return b.Avg(ctx, column) })
}

func qAggregate[T any](ctx context.Context, q *Q[T], fn func(context.Context, *query.Builder) (any, error)) (any, error) {
	if err := q.Err(); err != nil {
		return nil, err
	}
	return fn(qReadContext(ctx, q), qScoped(ctx, q).b)
}

// --- chunking -------------------------------------------------------------------

// ErrStop ends Chunk and ChunkByID early without an error when returned
// by the callback (the source framework's "return false").
var ErrStop = query.ErrStop

// Chunk calls fn with pages of count models, paging with offsets. It
// returns false when fn stopped early with ErrStop.
func (q *Q[T]) Chunk(ctx context.Context, count int, fn func(models []T, page int) error) (bool, error) {
	if count < 1 {
		return false, errors.New("strata: the chunk size should be at least 1")
	}
	if err := qEnsureOrder(q); err != nil {
		return false, err
	}
	for page := 1; ; page++ {
		items, err := q.Clone().ForPage(page, count).Get(ctx)
		if err != nil {
			return false, err
		}
		if len(items) == 0 {
			return true, nil
		}
		if err := fn(items, page); err != nil {
			if errors.Is(err, ErrStop) {
				return false, nil
			}
			return false, err
		}
		if len(items) != count {
			return true, nil
		}
	}
}

// ensureOrder orders by the key when the query has no order, as the
// source framework's enforceOrderBy does for its model queries.
func qEnsureOrder[T any](q *Q[T]) error {
	if err := q.Err(); err != nil {
		return err
	}
	if len(q.b.Clauses().Orders) == 0 && len(q.b.Clauses().UnionOrders) == 0 {
		q.b.OrderBy(q.meta.qualify(q.meta.PrimaryKey), "asc")
	}
	return nil
}

// ChunkByID calls fn with pages of count models, paging by the key
// (column, default the primary key), which is safe while updating rows.
func (q *Q[T]) ChunkByID(ctx context.Context, count int, fn func(models []T, page int) error, column ...string) (bool, error) {
	return qChunkByID(ctx, q, count, fn, column, false)
}

// ChunkByIDDesc is ChunkByID in descending key order.
func (q *Q[T]) ChunkByIDDesc(ctx context.Context, count int, fn func(models []T, page int) error, column ...string) (bool, error) {
	return qChunkByID(ctx, q, count, fn, column, true)
}

func qChunkByID[T any](ctx context.Context, q *Q[T], count int, fn func([]T, int) error, column []string, desc bool) (bool, error) {
	if err := q.Err(); err != nil {
		return false, err
	}
	if count < 1 {
		return false, errors.New("strata: the chunk size should be at least 1")
	}
	col := q.meta.PrimaryKey
	if len(column) > 0 && column[0] != "" {
		col = column[0]
	}
	idx, ok := q.meta.column(col)
	if !ok {
		return false, fmt.Errorf("strata: %s has no column %q to chunk by", q.meta.Name, col)
	}
	qualified := q.meta.qualify(col)
	var last any
	for page := 1; ; page++ {
		c := q.Clone()
		if desc {
			c.b.ForPageBeforeID(count, last, qualified)
		} else {
			c.b.ForPageAfterID(count, last, qualified)
		}
		items, err := c.Get(ctx)
		if err != nil {
			return false, err
		}
		if len(items) == 0 {
			return true, nil
		}
		if err := fn(items, page); err != nil {
			if errors.Is(err, ErrStop) {
				return false, nil
			}
			return false, err
		}
		last = q.meta.Value(items[len(items)-1], idx)
		if len(items) != count {
			return true, nil
		}
	}
}

// Lazy yields every model, fetching pages of chunkSize (default 1000)
// with offsets.
func (q *Q[T]) Lazy(ctx context.Context, chunkSize ...int) iter.Seq2[T, error] {
	size := 1000
	if len(chunkSize) > 0 {
		size = chunkSize[0]
	}
	return qLazy(q, func(yield func([]T, int) error) (bool, error) { return q.Chunk(ctx, size, yield) })
}

// LazyByID yields every model, paging by the key (column, default the
// primary key).
func (q *Q[T]) LazyByID(ctx context.Context, chunkSize int, column ...string) iter.Seq2[T, error] {
	return qLazy(q, func(yield func([]T, int) error) (bool, error) {
		return q.ChunkByID(ctx, chunkSize, yield, column...)
	})
}

// LazyByIDDesc is LazyByID in descending key order.
func (q *Q[T]) LazyByIDDesc(ctx context.Context, chunkSize int, column ...string) iter.Seq2[T, error] {
	return qLazy(q, func(yield func([]T, int) error) (bool, error) {
		return q.ChunkByIDDesc(ctx, chunkSize, yield, column...)
	})
}

func qLazy[T any](q *Q[T], chunk func(func([]T, int) error) (bool, error)) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		_, err := chunk(func(items []T, _ int) error {
			for _, m := range items {
				if !yield(m, nil) {
					return ErrStop
				}
			}
			return nil
		})
		if err != nil {
			var zero T
			yield(zero, err)
		}
	}
}

// --- pagination ---------------------------------------------------------------

// Paginate returns one page of models with the total count (page 0 reads
// the page from the request in ctx; perPage 0 is 15).
func (q *Q[T]) Paginate(ctx context.Context, perPage, page int) (*pagination.LengthAware[T], error) {
	return q.PaginateWith(ctx, query.PageOptions{PerPage: perPage, Page: page})
}

// PaginateWith is Paginate with all the options.
func (q *Q[T]) PaginateWith(ctx context.Context, o query.PageOptions) (*pagination.LengthAware[T], error) {
	if err := q.Err(); err != nil {
		return nil, err
	}
	pageName := o.PageName
	if pageName == "" {
		pageName = "page"
	}
	page := o.Page
	if page < 1 {
		page = pagination.ResolveCurrentPage(ctx, pageName)
	}
	var total int
	if o.Total != nil {
		total = *o.Total
	} else {
		n, err := qScoped(ctx, q).b.GetCountForPagination(qReadContext(ctx, q))
		if err != nil {
			return nil, err
		}
		total = int(n)
	}
	perPage := o.PerPage
	if o.PerPageFunc != nil {
		perPage = o.PerPageFunc(total)
	} else if perPage <= 0 {
		perPage = query.DefaultPerPage
	}
	var items []T
	if total > 0 {
		var err error
		if items, err = qSelectColumns(q, o.Columns).ForPage(page, perPage).Get(ctx); err != nil {
			return nil, err
		}
	}
	return pagination.NewLengthAware(ctx, items, total, perPage, page, pagination.Options{
		Path: pagination.ResolveCurrentPath(ctx), PageName: pageName,
	}), nil
}

func qSelectColumns[T any](q *Q[T], columns []any) *Q[T] {
	if len(columns) > 0 && q.b.Clauses().Columns == nil {
		q.b.Select(columns...)
	}
	return q
}

// SimplePaginate returns one page of models without a count query.
func (q *Q[T]) SimplePaginate(ctx context.Context, perPage, page int) (*pagination.Simple[T], error) {
	return q.SimplePaginateWith(ctx, query.PageOptions{PerPage: perPage, Page: page})
}

// SimplePaginateWith is SimplePaginate with all the options.
func (q *Q[T]) SimplePaginateWith(ctx context.Context, o query.PageOptions) (*pagination.Simple[T], error) {
	if err := q.Err(); err != nil {
		return nil, err
	}
	pageName := o.PageName
	if pageName == "" {
		pageName = "page"
	}
	page := o.Page
	if page < 1 {
		page = pagination.ResolveCurrentPage(ctx, pageName)
	}
	perPage := o.PerPage
	if perPage <= 0 {
		perPage = query.DefaultPerPage
	}
	items, err := qSelectColumns(q, o.Columns).Offset((page - 1) * perPage).Limit(perPage + 1).Get(ctx)
	if err != nil {
		return nil, err
	}
	return pagination.NewSimple(ctx, items, perPage, page, pagination.Options{
		Path: pagination.ResolveCurrentPath(ctx), PageName: pageName,
	}), nil
}

// CursorPaginate returns one page of models positioned by a cursor (nil
// reads it from the request in ctx). The query must be ordered; it is
// ordered by the key when it is not.
func (q *Q[T]) CursorPaginate(ctx context.Context, perPage int, cursor *pagination.Cursor) (*pagination.CursorPaginator[T], error) {
	return q.CursorPaginateWith(ctx, query.CursorOptions{PerPage: perPage, Cursor: cursor})
}

// CursorPaginateWith is CursorPaginate with all the options.
func (q *Q[T]) CursorPaginateWith(ctx context.Context, o query.CursorOptions) (*pagination.CursorPaginator[T], error) {
	if err := qEnsureOrder(q); err != nil {
		return nil, err
	}
	meta := q.meta
	s := qScoped(ctx, q)
	param := func(item any, name string) (any, bool) {
		m, ok := item.(T)
		if !ok {
			return nil, false
		}
		i, ok := meta.column(name)
		if !ok {
			return nil, false
		}
		return meta.Value(m, i), true
	}
	retrieved := meta.firesRetrieved(ctx)
	build := func(r database.Record) (T, error) {
		m, err := meta.fromRecord(r)
		if err == nil && retrieved {
			err = fire(ctx, Retrieved, m)
		}
		return m, err
	}
	return query.CursorPaginateScan(qReadContext(ctx, q), s.b, o, build, param)
}
