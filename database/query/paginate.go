package query

import (
	"context"
	"strings"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/pagination"
)

// DefaultPerPage is the page size when none is given.
const DefaultPerPage = 15

// PageOptions configures Paginate and SimplePaginate.
type PageOptions struct {
	// PerPage is the page size (default DefaultPerPage).
	PerPage int
	// PerPageFunc computes the page size from the total (Paginate only),
	// like a closure passed as the source framework's $perPage.
	PerPageFunc func(total int) int
	// Columns are selected when the query selects none (default *).
	Columns []any
	// PageName is the page's query parameter (default "page").
	PageName string
	// Page is the page to show; 0 reads it from the request in ctx.
	Page int
	// Total skips the count query when set.
	Total *int
}

// CursorOptions configures CursorPaginate.
type CursorOptions struct {
	// PerPage is the page size (default DefaultPerPage).
	PerPage int
	// Columns are selected when the query selects none (default *).
	Columns []any
	// CursorName is the cursor's query parameter (default "cursor").
	CursorName string
	// Cursor is the current position. When nil, Encoded is decoded, and
	// when that is empty too the cursor is read from the request in ctx.
	Cursor *pagination.Cursor
	// Encoded is an encoded cursor.
	Encoded string
}

// Paginate runs the query for one page with a count query for the total,
// the source framework's paginate. page 0 reads the page from the request
// in ctx (see package pagination). perPage 0 is DefaultPerPage.
func (b *Builder) Paginate(ctx context.Context, perPage, page int, columns ...any) (*pagination.LengthAware[database.Record], error) {
	return b.PaginateWith(ctx, PageOptions{PerPage: perPage, Page: page, Columns: columns})
}

// PaginateWith is Paginate with all the options.
func (b *Builder) PaginateWith(ctx context.Context, o PageOptions) (*pagination.LengthAware[database.Record], error) {
	return paginateUsing(ctx, b, o, func(r database.Record) (database.Record, error) { return r, nil })
}

// PaginateScan is Paginate with each row converted by scan, for typed
// results (Strata's models use it).
func PaginateScan[T any](ctx context.Context, b *Builder, o PageOptions, scan func(database.Record) (T, error)) (*pagination.LengthAware[T], error) {
	return paginateUsing(ctx, b, o, scan)
}

func paginateUsing[T any](ctx context.Context, b *Builder, o PageOptions, scan func(database.Record) (T, error)) (*pagination.LengthAware[T], error) {
	if b.err != nil {
		return nil, b.err
	}
	pageName := cmpOr(o.PageName, "page")
	page := o.Page
	if page < 1 {
		page = pagination.ResolveCurrentPage(ctx, pageName)
	}
	var total int
	if o.Total != nil {
		total = *o.Total
	} else {
		n, err := b.GetCountForPagination(ctx)
		if err != nil {
			return nil, err
		}
		total = int(n)
	}
	perPage := o.PerPage
	if o.PerPageFunc != nil {
		perPage = o.PerPageFunc(total)
	} else if perPage <= 0 {
		perPage = DefaultPerPage
	}
	var items []T
	if total > 0 {
		records, err := b.ForPage(page, perPage).Get(ctx, o.Columns...)
		if err != nil {
			return nil, err
		}
		if items, err = scanAll(records, scan); err != nil {
			return nil, err
		}
	}
	return pagination.NewLengthAware(ctx, items, total, perPage, page, pagination.Options{
		Path: pagination.ResolveCurrentPath(ctx), PageName: pageName,
	}), nil
}

// SimplePaginate runs the query for one page without a count query: it
// fetches one row more than perPage to know whether a next page exists.
func (b *Builder) SimplePaginate(ctx context.Context, perPage, page int, columns ...any) (*pagination.Simple[database.Record], error) {
	return b.SimplePaginateWith(ctx, PageOptions{PerPage: perPage, Page: page, Columns: columns})
}

// SimplePaginateWith is SimplePaginate with all the options (PerPageFunc
// and Total are not used).
func (b *Builder) SimplePaginateWith(ctx context.Context, o PageOptions) (*pagination.Simple[database.Record], error) {
	return simplePaginateUsing(ctx, b, o, func(r database.Record) (database.Record, error) { return r, nil })
}

// SimplePaginateScan is SimplePaginate with each row converted by scan.
func SimplePaginateScan[T any](ctx context.Context, b *Builder, o PageOptions, scan func(database.Record) (T, error)) (*pagination.Simple[T], error) {
	return simplePaginateUsing(ctx, b, o, scan)
}

func simplePaginateUsing[T any](ctx context.Context, b *Builder, o PageOptions, scan func(database.Record) (T, error)) (*pagination.Simple[T], error) {
	pageName := cmpOr(o.PageName, "page")
	page := o.Page
	if page < 1 {
		page = pagination.ResolveCurrentPage(ctx, pageName)
	}
	perPage := o.PerPage
	if perPage <= 0 {
		perPage = DefaultPerPage
	}
	records, err := b.Offset((page-1)*perPage).Limit(perPage+1).Get(ctx, o.Columns...)
	if err != nil {
		return nil, err
	}
	items, err := scanAll(records, scan)
	if err != nil {
		return nil, err
	}
	return pagination.NewSimple(ctx, items, perPage, page, pagination.Options{
		Path: pagination.ResolveCurrentPath(ctx), PageName: pageName,
	}), nil
}

// CursorPaginate pages by the values of the order columns, the source
// framework's cursorPaginate. A nil cursor reads it from the request in
// ctx (the first page when there is none). The query must be ordered.
func (b *Builder) CursorPaginate(ctx context.Context, perPage int, cursor *pagination.Cursor, columns ...any) (*pagination.CursorPaginator[database.Record], error) {
	return b.CursorPaginateWith(ctx, CursorOptions{PerPage: perPage, Cursor: cursor, Columns: columns})
}

// CursorPaginateWith is CursorPaginate with all the options.
func (b *Builder) CursorPaginateWith(ctx context.Context, o CursorOptions) (*pagination.CursorPaginator[database.Record], error) {
	return cursorPaginateUsing(ctx, b, o, func(r database.Record) (database.Record, error) { return r, nil }, nil)
}

// CursorPaginateScan is CursorPaginate with each row converted by scan.
// param reads a cursor parameter from a converted item (see
// pagination.Options.CursorParameter); nil uses the defaults.
func CursorPaginateScan[T any](ctx context.Context, b *Builder, o CursorOptions, scan func(database.Record) (T, error), param func(item any, name string) (any, bool)) (*pagination.CursorPaginator[T], error) {
	return cursorPaginateUsing(ctx, b, o, scan, param)
}

func cursorPaginateUsing[T any](ctx context.Context, b *Builder, o CursorOptions, scan func(database.Record) (T, error), param func(any, string) (any, bool)) (*pagination.CursorPaginator[T], error) {
	cursorName := cmpOr(o.CursorName, "cursor")
	cursor := o.Cursor
	if cursor == nil {
		if o.Encoded != "" {
			cursor = pagination.DecodeCursor(o.Encoded)
		} else {
			cursor = pagination.ResolveCurrentCursor(ctx, cursorName)
		}
	}
	perPage := o.PerPage
	if perPage <= 0 {
		perPage = DefaultPerPage
	}
	orders, err := b.ensureOrderForCursorPagination(cursor != nil && cursor.PointsToPreviousItems())
	if err != nil {
		return nil, err
	}
	if cursor != nil {
		if err := b.addCursorConditions(b, cursor, orders); err != nil {
			return nil, err
		}
	}
	records, err := b.Limit(perPage+1).Get(ctx, o.Columns...)
	if err != nil {
		return nil, err
	}
	items, err := scanAll(records, scan)
	if err != nil {
		return nil, err
	}
	params := make([]string, len(orders))
	for i, ord := range orders {
		params[i] = b.orderColumnName(ord)
	}
	return pagination.NewCursorPaginator(ctx, items, perPage, cursor, pagination.Options{
		Path: pagination.ResolveCurrentPath(ctx), CursorName: cursorName, Parameters: params,
		CursorParameter: param,
	}), nil
}

func scanAll[T any](records []database.Record, scan func(database.Record) (T, error)) ([]T, error) {
	out := make([]T, len(records))
	for i, r := range records {
		v, err := scan(r)
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

func cmpOr(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// GetCountForPagination returns the total number of rows for Paginate:
// grouped queries are counted as a subquery, and orders, limits and
// offsets are ignored.
func (b *Builder) GetCountForPagination(ctx context.Context, columns ...any) (int64, error) {
	if len(columns) == 0 {
		columns = []any{"*"}
	}
	records, err := b.runPaginationCountQuery(ctx, flattenColumns(columns))
	if err != nil || len(records) == 0 {
		return 0, err
	}
	return toInt64(aggregateValue(records[0])), nil
}

func (b *Builder) runPaginationCountQuery(ctx context.Context, columns []any) ([]database.Record, error) {
	if b.err != nil {
		return nil, b.err
	}
	cols := withoutSelectAliases(columns)
	if len(b.q.Groups) > 0 || len(b.q.Havings) > 0 {
		clone := b.cloneForPaginationCount()
		if clone.q.Columns == nil && len(b.q.Joins) > 0 {
			if from, ok := b.q.From.(string); ok {
				clone.Select(from + ".*")
			}
		}
		sql, err := clone.ToSQL()
		if err != nil {
			return nil, err
		}
		q := b.NewQuery().From(Raw("(" + sql + ") as " + b.wrap("aggregate_table"))).MergeBindings(clone)
		return q.SetAggregate("count", cols).Get(ctx)
	}
	var c *Builder
	if len(b.q.Unions) > 0 {
		c = b.CloneWithout("unionOrders", "unionLimit", "unionOffset").CloneWithoutBindings(BindingUnionOrder)
	} else {
		c = b.CloneWithout("columns", "orders", "limit", "offset").CloneWithoutBindings(BindingSelect, BindingOrder)
	}
	return c.SetAggregate("count", cols).Get(ctx)
}

func (b *Builder) cloneForPaginationCount() *Builder {
	return b.CloneWithout("orders", "limit", "offset", "unionOrders", "unionLimit", "unionOffset").
		CloneWithoutBindings(BindingOrder, BindingUnionOrder)
}

// withoutSelectAliases drops " as alias" from string columns.
func withoutSelectAliases(columns []any) []any {
	out := make([]any, len(columns))
	for i, c := range columns {
		if s, ok := c.(string); ok {
			if pos := strings.Index(strings.ToLower(s), " as "); pos >= 0 {
				c = s[:pos]
			}
		}
		out[i] = c
	}
	return out
}

// ensureOrderForCursorPagination returns the orders (with a direction)
// the cursor is built from, reversing them when paging backwards.
func (b *Builder) ensureOrderForCursorPagination(reverse bool) ([]Order, error) {
	if err := b.enforceOrderBy(); err != nil {
		return nil, err
	}
	if reverse {
		flip := func(orders []Order) {
			for i := range orders {
				switch orders[i].Direction {
				case "asc":
					orders[i].Direction = "desc"
				case "desc":
					orders[i].Direction = "asc"
				}
			}
		}
		flip(b.q.Orders)
		flip(b.q.UnionOrders)
	}
	src := b.q.Orders
	if len(b.q.UnionOrders) > 0 {
		src = b.q.UnionOrders
	}
	var out []Order
	for _, o := range src {
		if o.Direction != "" {
			out = append(out, o)
		}
	}
	return out, nil
}

// orderColumnName is the cursor parameter name of an order.
func (b *Builder) orderColumnName(o Order) string {
	if s, ok := o.Column.(string); ok {
		return s
	}
	if v, ok := expressionValue(b.grammar, o.Column); ok {
		return v
	}
	return anyString(o.Column)
}

// addCursorConditions adds the where clauses that start the page after
// (or before) the cursor, on the query and each of its unions: for orders
// a, b it adds (a > ? or (a = ? and (b > ?))), with < for descending
// orders, as the source framework's paginateUsingCursor does.
func (b *Builder) addCursorConditions(top *Builder, cursor *pagination.Cursor, orders []Order) error {
	var firstErr error
	param := func(name string) any {
		v, err := cursor.Parameter(name)
		if err != nil && firstErr == nil {
			firstErr = err
		}
		// A time goes back to the database as a time, so the driver writes
		// it exactly as it wrote the stored value.
		if t, ok := pagination.CursorTime(v); ok {
			return t
		}
		return v
	}
	names := make([]string, len(orders))
	for i, o := range orders {
		names[i] = b.orderColumnName(o)
	}
	var add func(builder *Builder, prev, prevOriginal string, i int, source *Builder)
	add = func(builder *Builder, prev, prevOriginal string, i int, source *Builder) {
		if firstErr != nil {
			return
		}
		unions := builder.unionBuilders()
		if prev != "" {
			if prevOriginal == "" {
				prevOriginal = originalCursorColumn(source, prev)
			}
			builder.Where(cursorColumn(prevOriginal, prev), "=", param(prev))
			for _, u := range unions {
				u.Where(originalCursorColumn(u, prev), "=", param(prev))
			}
		}
		builder.Where(func(second *Builder) {
			column, op := names[i], ">"
			if orders[i].Direction != "asc" {
				op = "<"
			}
			original := originalCursorColumn(source, column)
			second.Where(cursorColumn(original, column), op, param(column))
			if i < len(orders)-1 {
				second.OrWhere(func(third *Builder) { add(third, column, original, i+1, source) })
			}
			for _, u := range unions {
				unionOriginal := originalCursorColumn(u, column)
				u.Where(func(ub *Builder) {
					ub.Where(cursorColumn(unionOriginal, column), op, param(column))
					if i < len(orders)-1 {
						ub.OrWhere(func(fourth *Builder) { add(fourth, column, unionOriginal, i+1, u) })
					}
				})
			}
		})
	}
	add(top, "", "", 0, top)
	if firstErr != nil {
		return firstErr
	}
	// The unions got new constraints: collect their bindings again.
	top.bindings[BindingUnion] = nil
	for _, u := range top.q.Unions {
		top.addBindings(BindingUnion, u.Query.Bindings())
	}
	return top.err
}

// unionBuilders returns the queries unioned to b.
func (b *Builder) unionBuilders() []*Builder {
	out := make([]*Builder, len(b.q.Unions))
	for i, u := range b.q.Unions {
		out[i] = u.Query
	}
	return out
}

// cursorColumn is the column a cursor condition compares: the original
// column of an alias, raw when it is an expression.
func cursorColumn(original, column string) any {
	if original != column && strings.ContainsAny(original, "()") {
		return Raw(original)
	}
	return original
}

// originalCursorColumn returns what an aliased select column stands for:
// for "start_time as created_at", "created_at" is "start_time".
func originalCursorColumn(b *Builder, parameter string) string {
	for _, column := range b.GetColumns() {
		pos := strings.LastIndex(strings.ToLower(column), " as ")
		if pos < 0 {
			continue
		}
		original, alias := column[:pos], column[pos+4:]
		if parameter == alias || b.wrap(parameter) == alias {
			return original
		}
	}
	return parameter
}
