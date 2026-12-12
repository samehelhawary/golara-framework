package query

import (
	"strings"

	"github.com/samehelhawary/golara-framework/database"
)

// HavingType names the kind of a having clause.
type HavingType string

// The having clause kinds.
const (
	HavingTypeBasic      HavingType = "Basic"
	HavingTypeExpression HavingType = "Expression"
	HavingTypeNested     HavingType = "Nested"
	HavingTypeNull       HavingType = "Null"
	HavingTypeNotNull    HavingType = "NotNull"
	HavingTypeBetween    HavingType = "between"
	HavingTypeRaw        HavingType = "Raw"
	HavingTypeBitwise    HavingType = "Bitwise"
)

// Having is one having clause.
type Having struct {
	Type     HavingType
	Boolean  string
	Column   any
	Operator string
	Value    any
	Values   []any
	Not      bool
	Query    *Builder
	SQL      string
}

// Order is one order-by item: a column and direction, a raw SQL string
// (SQL set), or an "in order of" list (Values set).
type Order struct {
	Column    any
	Direction string
	SQL       any // raw SQL string or expression
	InOrderOf bool
	Values    []any
}

// GroupBy adds group-by columns.
func (b *Builder) GroupBy(groups ...any) *Builder {
	b.q.Groups = append(b.q.Groups, flattenColumns(groups)...)
	return b
}

// GroupByRaw adds a raw group-by expression with its bindings.
func (b *Builder) GroupByRaw(sql string, bindings ...any) *Builder {
	b.q.Groups = append(b.q.Groups, Raw(sql))
	b.addBindings(BindingGroupBy, bindings)
	return b
}

// Having adds a having clause: Having("count", ">", 1), Having("count", 1),
// Having(func(q *query.Builder) {...}) or a ConditionExpression.
func (b *Builder) Having(column any, args ...any) *Builder {
	return b.having(column, args, "and")
}

// OrHaving adds an "or" having clause.
func (b *Builder) OrHaving(column any, args ...any) *Builder {
	return b.having(column, args, "or")
}

func (b *Builder) having(column any, args []any, boolean string) *Builder {
	if c, ok := column.(ConditionExpression); ok && c.IsCondition() {
		b.q.Havings = append(b.q.Havings, Having{Type: HavingTypeExpression, Column: c, Boolean: boolean})
		return b
	}
	operator, value, ok := b.operatorArgs(args)
	if !ok {
		return b
	}
	if fn, ok := column.(func(*Builder)); ok && operator == nil {
		return b.HavingNested(fn, boolean)
	}
	if operator == nil {
		operator = "="
	} else if b.invalidOperator(operator) {
		value, operator = operator, "="
	}
	op := operator.(string)
	typ := HavingTypeBasic
	if b.isBitwiseOperator(op) {
		typ = HavingTypeBitwise
	}
	b.q.Havings = append(b.q.Havings, Having{Type: typ, Column: column, Operator: op, Value: value, Boolean: boolean})
	if !isExpression(value) {
		b.addBinding(BindingHaving, flattenValue(value))
	}
	return b
}

// HavingNested adds the havings fn adds as one parenthesised group.
func (b *Builder) HavingNested(fn func(*Builder), boolean ...string) *Builder {
	q := b.forNestedWhere()
	fn(q)
	return b.AddNestedHavingQuery(q, boolean...)
}

// AddNestedHavingQuery adds q's havings as one group.
func (b *Builder) AddNestedHavingQuery(q *Builder, boolean ...string) *Builder {
	if q.err != nil {
		b.fail(q.err)
	}
	if len(q.q.Havings) > 0 {
		b.q.Havings = append(b.q.Havings, Having{Type: HavingTypeNested, Query: q, Boolean: firstString(boolean, "and")})
		b.addBindings(BindingHaving, q.bindings[BindingHaving])
	}
	return b
}

// HavingNull adds "having column is null" for each column.
func (b *Builder) HavingNull(columns ...any) *Builder {
	return b.havingNull(flattenColumns(columns), "and", false)
}

// OrHavingNull is the "or" form of HavingNull.
func (b *Builder) OrHavingNull(columns ...any) *Builder {
	return b.havingNull(flattenColumns(columns), "or", false)
}

// HavingNotNull adds "having column is not null" for each column.
func (b *Builder) HavingNotNull(columns ...any) *Builder {
	return b.havingNull(flattenColumns(columns), "and", true)
}

// OrHavingNotNull is the "or" form of HavingNotNull.
func (b *Builder) OrHavingNotNull(columns ...any) *Builder {
	return b.havingNull(flattenColumns(columns), "or", true)
}

func (b *Builder) havingNull(columns []any, boolean string, not bool) *Builder {
	typ := HavingTypeNull
	if not {
		typ = HavingTypeNotNull
	}
	for _, col := range columns {
		b.q.Havings = append(b.q.Havings, Having{Type: typ, Column: col, Boolean: boolean})
	}
	return b
}

// HavingBetween adds "having column between min and max".
func (b *Builder) HavingBetween(column, values any) *Builder {
	return b.havingBetween(column, values, "and", false)
}

// HavingNotBetween adds "having column not between min and max".
func (b *Builder) HavingNotBetween(column, values any) *Builder {
	return b.havingBetween(column, values, "and", true)
}

// OrHavingBetween is the "or" form of HavingBetween.
func (b *Builder) OrHavingBetween(column, values any) *Builder {
	return b.havingBetween(column, values, "or", false)
}

// OrHavingNotBetween is the "or" form of HavingNotBetween.
func (b *Builder) OrHavingNotBetween(column, values any) *Builder {
	return b.havingBetween(column, values, "or", true)
}

func (b *Builder) havingBetween(column, values any, boolean string, not bool) *Builder {
	vs, err := betweenValues(values)
	if err != nil {
		return b.fail(err)
	}
	b.q.Havings = append(b.q.Havings, Having{Type: HavingTypeBetween, Column: column, Values: vs, Boolean: boolean, Not: not})
	b.addBindings(BindingHaving, firstTwo(cleanBindings(flattenBindings(vs))))
	return b
}

// HavingRaw adds a raw having clause with its bindings.
func (b *Builder) HavingRaw(sql string, bindings ...any) *Builder {
	return b.havingRaw(sql, bindings, "and")
}

// OrHavingRaw adds a raw "or" having clause.
func (b *Builder) OrHavingRaw(sql string, bindings ...any) *Builder {
	return b.havingRaw(sql, bindings, "or")
}

func (b *Builder) havingRaw(sql string, bindings []any, boolean string) *Builder {
	b.q.Havings = append(b.q.Havings, Having{Type: HavingTypeRaw, SQL: sql, Boolean: boolean})
	b.addBindings(BindingHaving, bindings)
	return b
}

// --- order ----------------------------------------------------------------

func (b *Builder) orderTarget() (*[]Order, BindingType) {
	if len(b.q.Unions) > 0 {
		return &b.q.UnionOrders, BindingUnionOrder
	}
	return &b.q.Orders, BindingOrder
}

// OrderBy adds an order-by column (a name, an Expression or a subquery);
// direction is "asc" (default) or "desc".
func (b *Builder) OrderBy(column any, direction ...string) *Builder {
	dir := "asc"
	if len(direction) > 0 {
		switch strings.ToLower(direction[0]) {
		case "asc":
		case "desc":
			dir = "desc"
		default:
			return b.failf(`order direction must be "asc" or "desc"`)
		}
	}
	target, bt := b.orderTarget()
	if isQueryable(column) {
		sub, bindings, err := b.createSub(column)
		if err != nil {
			return b.fail(err)
		}
		column = Raw("(" + sub + ")")
		b.addBindings(bt, bindings)
	}
	*target = append(*target, Order{Column: column, Direction: dir})
	return b
}

// OrderByDesc adds a descending order-by column.
func (b *Builder) OrderByDesc(column any) *Builder { return b.OrderBy(column, "desc") }

// Latest orders by column (default created_at) descending.
func (b *Builder) Latest(column ...any) *Builder {
	return b.OrderBy(firstColumn(column, "created_at"), "desc")
}

// Oldest orders by column (default created_at) ascending.
func (b *Builder) Oldest(column ...any) *Builder {
	return b.OrderBy(firstColumn(column, "created_at"), "asc")
}

func firstColumn(v []any, def string) any {
	if len(v) > 0 && v[0] != nil {
		return v[0]
	}
	return def
}

// OrderByVectorDistance orders by the vector distance to vector.
func (b *Builder) OrderByVectorDistance(column string, vector any) *Builder {
	if err := b.ensureVectors(); err != nil {
		return b.fail(err)
	}
	enc, err := encodeVector(vector)
	if err != nil {
		return b.fail(err)
	}
	target, bt := b.orderTarget()
	b.addBinding(bt, enc)
	*target = append(*target, Order{Column: Raw(b.grammar.CompileVectorDistanceExpression(b.compiler(), column)), Direction: "asc"})
	return b
}

// InRandomOrder orders randomly, with an optional seed (MySQL).
func (b *Builder) InRandomOrder(seed ...string) *Builder {
	s := firstString(seed, "")
	if v, ok := b.grammar.(interface{ CheckRandomSeed(string) error }); ok {
		if err := v.CheckRandomSeed(s); err != nil {
			return b.fail(err)
		}
	}
	return b.OrderByRaw(b.grammar.CompileRandom(s))
}

// InOrderOf orders rows by the position of column's value in values.
func (b *Builder) InOrderOf(column, values any) *Builder {
	vs, ok := toAnySlice(values)
	if !ok {
		return b.failf("InOrderOf values must be a slice, got %T", values)
	}
	if len(vs) == 0 {
		return b
	}
	target, bt := b.orderTarget()
	*target = append(*target, Order{Column: column, InOrderOf: true, Values: vs})
	b.addBindings(bt, cleanBindings(vs))
	return b
}

// OrderByRaw adds a raw order-by expression with its bindings.
func (b *Builder) OrderByRaw(sql string, bindings ...any) *Builder {
	target, bt := b.orderTarget()
	*target = append(*target, Order{SQL: sql})
	b.addBindings(bt, bindings)
	return b
}

// Skip is an alias of Offset.
func (b *Builder) Skip(n int) *Builder { return b.Offset(n) }

// Offset sets the number of rows to skip (negative values are 0).
func (b *Builder) Offset(n int) *Builder {
	n = max(0, n)
	if len(b.q.Unions) > 0 {
		b.q.UnionOffset, b.q.HasUnionOffset = n, true
	} else {
		b.q.Offset, b.q.HasOffset = n, true
	}
	return b
}

// Take is an alias of Limit.
func (b *Builder) Take(n int) *Builder { return b.Limit(n) }

// Limit sets the maximum number of rows. Negative values are ignored.
func (b *Builder) Limit(n int) *Builder {
	if n < 0 {
		return b
	}
	if len(b.q.Unions) > 0 {
		b.q.UnionLimit, b.q.HasUnionLimit = n, true
	} else {
		b.q.Limit, b.q.HasLimit = n, true
	}
	return b
}

// GroupLimit limits the rows per value of column (the window-function
// form eager-load limits use).
func (b *Builder) GroupLimit(value int, column any) *Builder {
	if value >= 0 {
		b.q.GroupLimit = &GroupLimit{Value: value, Column: column}
	}
	return b
}

// ForPage sets the offset and limit for page (1-based) of perPage rows.
func (b *Builder) ForPage(page, perPage int) *Builder {
	return b.Offset((page - 1) * perPage).Limit(perPage)
}

// ForPageBeforeID pages descending by column (default id) before lastID;
// a nil lastID starts at the top.
func (b *Builder) ForPageBeforeID(perPage int, lastID any, column ...string) *Builder {
	col := firstString(column, "id")
	b.q.Orders = b.removeExistingOrdersFor(col)
	if lastID == nil {
		b.WhereNotNull(col)
	} else {
		b.Where(col, "<", lastID)
	}
	return b.OrderBy(col, "desc").Limit(perPage)
}

// ForPageAfterID pages ascending by column (default id) after lastID; a
// nil lastID starts at the beginning.
func (b *Builder) ForPageAfterID(perPage int, lastID any, column ...string) *Builder {
	col := firstString(column, "id")
	b.q.Orders = b.removeExistingOrdersFor(col)
	if lastID == nil {
		b.WhereNotNull(col)
	} else {
		b.Where(col, ">", lastID)
	}
	return b.OrderBy(col, "asc").Limit(perPage)
}

func (b *Builder) removeExistingOrdersFor(column string) []Order {
	out := make([]Order, 0, len(b.q.Orders))
	for _, o := range b.q.Orders {
		if s, ok := o.Column.(string); ok && s == column {
			continue
		}
		out = append(out, o)
	}
	return out
}

// Reorder removes all orders, then orders by column when given.
func (b *Builder) Reorder(column any, direction ...string) *Builder {
	b.q.Orders, b.q.UnionOrders = nil, nil
	b.bindings[BindingOrder], b.bindings[BindingUnionOrder] = nil, nil
	if column != nil && column != "" {
		return b.OrderBy(column, direction...)
	}
	return b
}

// ReorderDesc removes all orders, then orders by column descending.
func (b *Builder) ReorderDesc(column any) *Builder { return b.Reorder(column, "desc") }

// --- unions, locks, callbacks ---------------------------------------------

// Union adds a union with q (a *Builder, a Subquery or a func(*Builder)).
func (b *Builder) Union(q any, all ...bool) *Builder {
	var u *Builder
	if fn, ok := q.(func(*Builder)); ok {
		u = b.NewQuery()
		fn(u)
	} else if s, ok := q.(Subquery); ok {
		u = s.ToBase()
	} else {
		return b.failf("a union query must be a query builder or a func(*query.Builder), got %T", q)
	}
	if u.err != nil {
		b.fail(u.err)
	}
	b.q.Unions = append(b.q.Unions, Union{Query: u, All: firstBool(all)})
	b.addBindings(BindingUnion, u.Bindings())
	return b
}

// UnionAll adds a "union all" with q.
func (b *Builder) UnionAll(q any) *Builder { return b.Union(q, true) }

// Lock sets the lock: true is "for update", false a shared lock, a string
// a raw lock clause. Locked selects read from the write connection.
func (b *Builder) Lock(value any) *Builder {
	switch v := value.(type) {
	case bool:
		b.q.Lock = Lock{Set: true, Update: v}
	case string:
		b.q.Lock = Lock{Set: true, Raw: v, IsRaw: true}
	case nil:
		b.q.Lock = Lock{}
		return b
	default:
		return b.failf("lock must be a bool or a string, got %T", value)
	}
	b.useWriter = true
	return b
}

// LockForUpdate locks the selected rows for update.
func (b *Builder) LockForUpdate() *Builder { return b.Lock(true) }

// LockForNoKeyUpdate locks the rows for update without blocking foreign
// key checks (Postgres "for no key update"; others fall back to for
// update).
func (b *Builder) LockForNoKeyUpdate() *Builder { return b.Lock(b.grammar.NoKeyUpdateLock()) }

// SharedLock takes a shared lock on the selected rows.
func (b *Builder) SharedLock() *Builder { return b.Lock(false) }

// Timeout sets a query execution timeout in seconds (MySQL); 0 clears it.
func (b *Builder) Timeout(seconds int) *Builder {
	if seconds < 0 {
		return b.failf("timeout must be greater than zero")
	}
	b.q.Timeout = seconds
	return b
}

// BeforeQuery registers a callback run on the builder before the query
// executes (and before ToSQL compiles it).
func (b *Builder) BeforeQuery(fn func(*Builder)) *Builder {
	b.before = append(b.before, fn)
	return b
}

// ApplyBeforeQueryCallbacks runs and clears the before-query callbacks.
func (b *Builder) ApplyBeforeQueryCallbacks() {
	cbs := b.before
	for _, fn := range cbs {
		fn(b)
	}
	b.before = nil
}

// AfterQuery registers a callback that receives (and may replace) the
// records of Get, First, Cursor and the methods built on them.
func (b *Builder) AfterQuery(fn func([]database.Record) []database.Record) *Builder {
	b.after = append(b.after, fn)
	return b
}

func (b *Builder) applyAfterQueryCallbacks(records []database.Record) []database.Record {
	for _, fn := range b.after {
		if r := fn(records); r != nil {
			records = r
		}
	}
	return records
}
