package strata

import (
	"context"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
)

// Q is a query for models of type T: the source framework's Eloquent
// builder. It wraps a *query.Builder on the model's table and connection;
// fluent methods mutate the query and return it, like the builder's.
// Builder returns the underlying builder for anything not forwarded here.
type Q[T any] struct {
	meta   *Meta[T]
	conn   *database.Connection
	b      *query.Builder
	err    error
	writer bool

	// Global scopes: the query's own scopes, the removed scope names
	// (removeAll removes every scope) and whether they are applied.
	extra     []globalScope[T]
	removed   []string
	removeAll bool
	applied   bool

	// eager lists the relations to eager load (With).
	eager []*eagerNode[T]

	// aggs lists the aliases of the selected relation aggregates
	// (WithCount...), which the scan keeps with the models that have no
	// field for them.
	aggs []string

	// pending holds the pending attributes of WithAttributes, set on the
	// models the query makes or creates.
	pending map[string]any
	// after holds the AfterQuery callbacks, run on the result of Get.
	after []func(context.Context, []T) ([]T, error)
}

// Query starts a query for models of type T on the model's connection
// (its Meta.Connection, else the connection named in ctx, else the
// default).
func Query[T any](ctx context.Context) *Q[T] {
	meta, err := MetaOf[T]()
	if err != nil {
		return &Q[T]{err: err, b: query.NewBuilder(nil, nil, nil)}
	}
	conn, err := meta.conn(ctx)
	if err != nil {
		return &Q[T]{meta: meta, err: err, b: query.NewBuilder(nil, nil, nil)}
	}
	return newQ(meta, conn)
}

// QueryOn starts a query for models of type T on conn.
func QueryOn[T any](conn *database.Connection) *Q[T] {
	meta, err := MetaOf[T]()
	if err != nil {
		return &Q[T]{err: err, b: query.NewBuilder(nil, nil, nil)}
	}
	return newQ(meta, conn)
}

func newQ[T any](meta *Meta[T], conn *database.Connection) *Q[T] {
	return &Q[T]{meta: meta, conn: conn, b: query.Table(conn, meta.Table)}
}

// Builder returns the underlying query builder.
func (q *Q[T]) Builder() *query.Builder { return q.b }

// Connection returns the connection the query runs on.
func (q *Q[T]) Connection() *database.Connection { return q.conn }

// Err returns the first error recorded by the query or its builder.
func (q *Q[T]) Err() error {
	if q.err != nil {
		return q.err
	}
	return q.b.Err()
}

// Clone returns an independent copy of the query.
func (q *Q[T]) Clone() *Q[T] {
	c := *q
	c.b = q.b.Clone()
	return &c
}

// ToSQL compiles the select, with the global scopes applied.
func (q *Q[T]) ToSQL() (string, error) {
	if q.err != nil {
		return "", q.err
	}
	return qScoped(q).b.ToSQL()
}

// Bindings returns the bindings of the select, with the global scopes
// applied.
func (q *Q[T]) Bindings() []any { return qScoped(q).b.Bindings() }

// QualifyColumn returns "table.column" for the model's table.
func (q *Q[T]) QualifyColumn(column string) string {
	if q.meta == nil {
		return column
	}
	return q.meta.qualify(column)
}

// arg converts a func(*Q[T]) nesting closure to the builder's form.
func qArg[T any](q *Q[T], v any) any {
	if fn, ok := v.(func(*Q[T])); ok {
		return func(b *query.Builder) { fn(&Q[T]{meta: q.meta, conn: q.conn, b: b}) }
	}
	return v
}

func qArgs[T any](q *Q[T], vs []any) []any {
	for i, v := range vs {
		vs[i] = qArg(q, v)
	}
	return vs
}

// --- fluent forwarding ----------------------------------------------------------

// Select sets the selected columns.
func (q *Q[T]) Select(columns ...any) *Q[T] { q.b.Select(columns...); return q }

// AddSelect adds selected columns.
func (q *Q[T]) AddSelect(columns ...any) *Q[T] { q.b.AddSelect(columns...); return q }

// SelectRaw adds a raw select expression.
func (q *Q[T]) SelectRaw(expression string, bindings ...any) *Q[T] {
	q.b.SelectRaw(expression, bindings...)
	return q
}

// Distinct makes the select distinct.
func (q *Q[T]) Distinct(columns ...any) *Q[T] { q.b.Distinct(columns...); return q }

// Where adds a where clause: (column, value), (column, operator, value),
// a map of column values, or a nesting closure taking *Q[T] or
// *query.Builder.
func (q *Q[T]) Where(column any, args ...any) *Q[T] {
	q.b.Where(qArg(q, column), qArgs(q, args)...)
	return q
}

// OrWhere adds an "or" where clause.
func (q *Q[T]) OrWhere(column any, args ...any) *Q[T] {
	q.b.OrWhere(qArg(q, column), qArgs(q, args)...)
	return q
}

// WhereNot adds a negated where clause.
func (q *Q[T]) WhereNot(column any, args ...any) *Q[T] {
	q.b.WhereNot(qArg(q, column), qArgs(q, args)...)
	return q
}

// OrWhereNot adds a negated "or" where clause.
func (q *Q[T]) OrWhereNot(column any, args ...any) *Q[T] {
	q.b.OrWhereNot(qArg(q, column), qArgs(q, args)...)
	return q
}

// WhereColumn compares two columns.
func (q *Q[T]) WhereColumn(first any, args ...any) *Q[T] { q.b.WhereColumn(first, args...); return q }

// OrWhereColumn compares two columns with "or".
func (q *Q[T]) OrWhereColumn(first any, args ...any) *Q[T] {
	q.b.OrWhereColumn(first, args...)
	return q
}

// WhereRaw adds a raw where clause.
func (q *Q[T]) WhereRaw(sql any, bindings ...any) *Q[T] { q.b.WhereRaw(sql, bindings...); return q }

// OrWhereRaw adds a raw "or" where clause.
func (q *Q[T]) OrWhereRaw(sql any, bindings ...any) *Q[T] { q.b.OrWhereRaw(sql, bindings...); return q }

// WhereIn adds "column in (values)".
func (q *Q[T]) WhereIn(column, values any) *Q[T] { q.b.WhereIn(column, qArg(q, values)); return q }

// OrWhereIn adds "or column in (values)".
func (q *Q[T]) OrWhereIn(column, values any) *Q[T] { q.b.OrWhereIn(column, qArg(q, values)); return q }

// WhereNotIn adds "column not in (values)".
func (q *Q[T]) WhereNotIn(column, values any) *Q[T] {
	q.b.WhereNotIn(column, qArg(q, values))
	return q
}

// OrWhereNotIn adds "or column not in (values)".
func (q *Q[T]) OrWhereNotIn(column, values any) *Q[T] {
	q.b.OrWhereNotIn(column, qArg(q, values))
	return q
}

// WhereNull adds "column is null".
func (q *Q[T]) WhereNull(columns ...any) *Q[T] { q.b.WhereNull(columns...); return q }

// OrWhereNull adds "or column is null".
func (q *Q[T]) OrWhereNull(columns ...any) *Q[T] { q.b.OrWhereNull(columns...); return q }

// WhereNotNull adds "column is not null".
func (q *Q[T]) WhereNotNull(columns ...any) *Q[T] { q.b.WhereNotNull(columns...); return q }

// OrWhereNotNull adds "or column is not null".
func (q *Q[T]) OrWhereNotNull(columns ...any) *Q[T] { q.b.OrWhereNotNull(columns...); return q }

// WhereBetween adds "column between a and b".
func (q *Q[T]) WhereBetween(column, values any) *Q[T] { q.b.WhereBetween(column, values); return q }

// WhereNotBetween adds "column not between a and b".
func (q *Q[T]) WhereNotBetween(column, values any) *Q[T] {
	q.b.WhereNotBetween(column, values)
	return q
}

// WhereLike adds a like clause.
func (q *Q[T]) WhereLike(column, value any, caseSensitive ...bool) *Q[T] {
	q.b.WhereLike(column, value, caseSensitive...)
	return q
}

// WhereDate compares the date part of a column.
func (q *Q[T]) WhereDate(column any, args ...any) *Q[T] { q.b.WhereDate(column, args...); return q }

// WhereTime compares the time part of a column.
func (q *Q[T]) WhereTime(column any, args ...any) *Q[T] { q.b.WhereTime(column, args...); return q }

// WhereDay compares the day of a column.
func (q *Q[T]) WhereDay(column any, args ...any) *Q[T] { q.b.WhereDay(column, args...); return q }

// WhereMonth compares the month of a column.
func (q *Q[T]) WhereMonth(column any, args ...any) *Q[T] { q.b.WhereMonth(column, args...); return q }

// WhereYear compares the year of a column.
func (q *Q[T]) WhereYear(column any, args ...any) *Q[T] { q.b.WhereYear(column, args...); return q }

// WhereExists adds "exists (subquery)".
func (q *Q[T]) WhereExists(sub any) *Q[T] { q.b.WhereExists(qArg(q, sub)); return q }

// WhereNotExists adds "not exists (subquery)".
func (q *Q[T]) WhereNotExists(sub any) *Q[T] { q.b.WhereNotExists(qArg(q, sub)); return q }

// WhereAny matches when any of the columns matches.
func (q *Q[T]) WhereAny(columns []any, args ...any) *Q[T] { q.b.WhereAny(columns, args...); return q }

// WhereAll matches when all the columns match.
func (q *Q[T]) WhereAll(columns []any, args ...any) *Q[T] { q.b.WhereAll(columns, args...); return q }

// WhereNone matches when none of the columns match.
func (q *Q[T]) WhereNone(columns []any, args ...any) *Q[T] { q.b.WhereNone(columns, args...); return q }

// WhereJSONContains adds a JSON contains clause.
func (q *Q[T]) WhereJSONContains(column string, value any) *Q[T] {
	q.b.WhereJSONContains(column, value)
	return q
}

// WhereKey matches the model key (or keys, for a slice), qualified with
// the table.
func (q *Q[T]) WhereKey(id any) *Q[T] {
	if q.meta == nil {
		return q
	}
	col := q.meta.qualify(q.meta.PrimaryKey)
	if ids, ok := keyList(id); ok {
		q.b.WhereIn(col, ids)
		return q
	}
	q.b.Where(col, "=", id)
	return q
}

// WhereKeyNot excludes the model key (or keys).
func (q *Q[T]) WhereKeyNot(id any) *Q[T] {
	if q.meta == nil {
		return q
	}
	col := q.meta.qualify(q.meta.PrimaryKey)
	if ids, ok := keyList(id); ok {
		q.b.WhereNotIn(col, ids)
		return q
	}
	q.b.Where(col, "!=", id)
	return q
}

// keyList returns the ids of a slice of keys.
func keyList(id any) ([]any, bool) {
	switch x := id.(type) {
	case []any:
		return x, true
	case []int64:
		return query.Values(x), true
	case []int:
		return query.Values(x), true
	case []string:
		return query.Values(x), true
	}
	return nil, false
}

// Join adds an inner join.
func (q *Q[T]) Join(table, first any, args ...any) *Q[T] { q.b.Join(table, first, args...); return q }

// LeftJoin adds a left join.
func (q *Q[T]) LeftJoin(table, first any, args ...any) *Q[T] {
	q.b.LeftJoin(table, first, args...)
	return q
}

// GroupBy adds group by columns.
func (q *Q[T]) GroupBy(groups ...any) *Q[T] { q.b.GroupBy(groups...); return q }

// Having adds a having clause.
func (q *Q[T]) Having(column any, args ...any) *Q[T] { q.b.Having(column, args...); return q }

// OrderBy adds an order by clause.
func (q *Q[T]) OrderBy(column any, direction ...string) *Q[T] {
	q.b.OrderBy(column, direction...)
	return q
}

// OrderByDesc orders by a column descending.
func (q *Q[T]) OrderByDesc(column any) *Q[T] { q.b.OrderByDesc(column); return q }

// Latest orders by a column (default the creation timestamp) descending.
func (q *Q[T]) Latest(column ...any) *Q[T] {
	q.b.Latest(qTimestampColumn(q, column)...)
	return q
}

// Oldest orders by a column (default the creation timestamp) ascending.
func (q *Q[T]) Oldest(column ...any) *Q[T] {
	q.b.Oldest(qTimestampColumn(q, column)...)
	return q
}

func qTimestampColumn[T any](q *Q[T], column []any) []any {
	if len(column) == 0 && q.meta != nil && q.meta.CreatedAt != "" {
		return []any{q.meta.CreatedAt}
	}
	return column
}

// InRandomOrder orders randomly.
func (q *Q[T]) InRandomOrder(seed ...string) *Q[T] { q.b.InRandomOrder(seed...); return q }

// Reorder replaces the orders.
func (q *Q[T]) Reorder(column any, direction ...string) *Q[T] {
	q.b.Reorder(column, direction...)
	return q
}

// Limit limits the rows.
func (q *Q[T]) Limit(n int) *Q[T] { q.b.Limit(n); return q }

// Take is Limit.
func (q *Q[T]) Take(n int) *Q[T] { q.b.Take(n); return q }

// Offset skips rows.
func (q *Q[T]) Offset(n int) *Q[T] { q.b.Offset(n); return q }

// Skip is Offset.
func (q *Q[T]) Skip(n int) *Q[T] { q.b.Skip(n); return q }

// ForPage limits to one page.
func (q *Q[T]) ForPage(page, perPage int) *Q[T] { q.b.ForPage(page, perPage); return q }

// LockForUpdate adds "for update".
func (q *Q[T]) LockForUpdate() *Q[T] { q.b.LockForUpdate(); return q }

// SharedLock adds a shared lock.
func (q *Q[T]) SharedLock() *Q[T] { q.b.SharedLock(); return q }

// UseWritePDO reads from the write connection (the source framework's
// useWritePdo).
func (q *Q[T]) UseWritePDO() *Q[T] { q.writer = true; q.b.UseWriteConnection(); return q }

// When applies fn when cond is true, otherwise the optional fallback.
func (q *Q[T]) When(cond bool, fn func(*Q[T]), otherwise ...func(*Q[T])) *Q[T] {
	if cond {
		fn(q)
	} else if len(otherwise) > 0 {
		otherwise[0](q)
	}
	return q
}

// Unless applies fn when cond is false.
func (q *Q[T]) Unless(cond bool, fn func(*Q[T]), otherwise ...func(*Q[T])) *Q[T] {
	return q.When(!cond, fn, otherwise...)
}

// Tap calls fn with the query and returns it.
func (q *Q[T]) Tap(fn func(*Q[T])) *Q[T] { fn(q); return q }
