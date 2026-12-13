package query

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"iter"
	"slices"
	"strings"

	"github.com/samehelhawary/golara-framework/database"
)

// Conn is what a Builder needs from a database connection. *database.Connection
// implements it.
type Conn interface {
	Name() string
	DriverName() string
	DatabaseName() string
	TablePrefix() string
	Select(ctx context.Context, query string, bindings ...any) ([]database.Record, error)
	SelectFromWriteConnection(ctx context.Context, query string, bindings ...any) ([]database.Record, error)
	Cursor(ctx context.Context, query string, bindings ...any) iter.Seq2[database.Record, error]
	Exec(ctx context.Context, query string, bindings ...any) (sql.Result, error)
	Insert(ctx context.Context, query string, bindings ...any) error
	Update(ctx context.Context, query string, bindings ...any) (int64, error)
	Delete(ctx context.Context, query string, bindings ...any) (int64, error)
	Statement(ctx context.Context, query string, bindings ...any) error
	AffectingStatement(ctx context.Context, query string, bindings ...any) (int64, error)
	RecordsHaveBeenModified(ctx context.Context)
	UseWriteConnectionWhenReading(ctx context.Context) context.Context
}

var _ Conn = (*database.Connection)(nil)

// BindingType names one of the binding lists of a query.
type BindingType int

// The binding lists, in the order their values are sent to the database.
const (
	BindingSelect BindingType = iota
	BindingFrom
	BindingJoin
	BindingWhere
	BindingGroupBy
	BindingHaving
	BindingOrder
	BindingUnion
	BindingUnionOrder
	bindingTypes
)

var bindingNames = [bindingTypes]string{"select", "from", "join", "where", "groupBy", "having", "order", "union", "unionOrder"}

// String returns the source framework's name of the binding type.
func (t BindingType) String() string {
	if t < 0 || t >= bindingTypes {
		return fmt.Sprintf("BindingType(%d)", int(t))
	}
	return bindingNames[t]
}

// Aggregate is an aggregate function and its columns.
type Aggregate struct {
	Function string
	Columns  []any
}

// IndexHint is an index hint (MySQL, SQLite).
type IndexHint struct {
	Type  string // hint, force or ignore
	Index string
}

// GroupLimit limits the rows per group (used for eager-load limits).
type GroupLimit struct {
	Value  int
	Column any
}

// Union is one query unioned to the main query.
type Union struct {
	Query *Builder
	All   bool
}

// Lock is the lock clause of a query: Update (for update), a shared lock
// (for share) or a raw lock string. Set reports whether a lock is set.
type Lock struct {
	Set    bool
	Update bool
	Raw    string
	IsRaw  bool
}

// Clauses holds the parts of a query. Grammars read it; builder methods
// write it. Nil slices mean "not set".
type Clauses struct {
	Aggregate      *Aggregate
	Columns        []any
	Distinct       bool
	DistinctOn     []any
	From           any // string, Expression or nil
	IndexHint      *IndexHint
	Joins          []*JoinClause
	Wheres         []Where
	Groups         []any
	Havings        []Having
	Orders         []Order
	Limit          int
	HasLimit       bool
	GroupLimit     *GroupLimit
	Offset         int
	HasOffset      bool
	Unions         []Union
	UnionLimit     int
	HasUnionLimit  bool
	UnionOffset    int
	HasUnionOffset bool
	UnionOrders    []Order
	Lock           Lock
	Timeout        int // seconds; 0 means none
}

// joinInfo marks a builder as the condition list of a join.
type joinInfo struct {
	typ     string
	table   any
	lateral bool
}

// Builder builds one SQL query. Methods mutate the builder and return it
// for chaining; Clone copies it.
type Builder struct {
	conn       Conn
	grammar    Grammar
	processor  Processor
	q          Clauses
	bindings   [bindingTypes][]any
	join       *joinInfo
	before     []func(*Builder)
	after      []func([]database.Record) []database.Record
	useWriter  bool
	err        error
	operators  []string
	bitwiseOps []string
	mapBinding func(any) any
}

// builderOperators are the operators every grammar accepts.
var builderOperators = []string{
	"=", "<", ">", "<=", ">=", "<>", "!=", "<=>",
	"like", "like binary", "not like", "ilike",
	"&", "|", "^", "<<", ">>", "&~", "is", "is not",
	"rlike", "not rlike", "regexp", "not regexp",
	"~", "~*", "!~", "!~*", "similar to",
	"not similar to", "not ilike", "~~*", "!~~*",
}

var builderBitwiseOperators = []string{"&", "|", "^", "<<", ">>", "&~"}

// New returns a builder on conn, with the grammar and processor registered
// for its driver.
func New(conn Conn) *Builder {
	g, p, err := lookupDriver(conn.DriverName())
	b := NewBuilder(conn, g, p)
	b.err = err
	return b
}

// NewBuilder returns a builder on conn with an explicit grammar and
// processor. A nil grammar is BaseGrammar; a nil processor is
// BaseProcessor.
func NewBuilder(conn Conn, g Grammar, p Processor) *Builder {
	if g == nil {
		g = BaseGrammar{}
	}
	if p == nil {
		p = BaseProcessor{}
	}
	return &Builder{conn: conn, grammar: g, processor: p}
}

// Table returns a builder on conn selecting from table (a name, "name as
// alias", an Expression or a subquery with an alias).
func Table(conn Conn, table any, as ...string) *Builder {
	return New(conn).From(table, as...)
}

// ToBase returns b itself; it makes *Builder a Subquery.
func (b *Builder) ToBase() *Builder { return b }

// Err returns the first error recorded while building the query.
func (b *Builder) Err() error { return b.err }

// fail records err if no error was recorded yet.
func (b *Builder) fail(err error) *Builder {
	if b.err == nil && err != nil {
		b.err = err
	}
	return b
}

func (b *Builder) failf(format string, args ...any) *Builder {
	return b.fail(fmt.Errorf("query: "+format, args...))
}

// Connection returns the builder's connection.
func (b *Builder) Connection() Conn { return b.conn }

// Grammar returns the builder's grammar.
func (b *Builder) Grammar() Grammar { return b.grammar }

// Processor returns the builder's processor.
func (b *Builder) Processor() Processor { return b.processor }

// Clauses returns the parts of the query, for grammars and processors.
func (b *Builder) Clauses() *Clauses { return &b.q }

// IsJoin reports whether b holds the conditions of a join clause.
func (b *Builder) IsJoin() bool { return b.join != nil }

func (b *Builder) prefix() string {
	if b.conn == nil {
		return ""
	}
	return b.conn.TablePrefix()
}

// compiler returns a compiler for b's grammar and table prefix.
func (b *Builder) compiler() *Compiler {
	return &Compiler{G: b.grammar, Prefix: b.prefix()}
}

// wrap wraps a column name with the builder's grammar.
func (b *Builder) wrap(v any) string { return b.compiler().Wrap(v) }

// wrapTable wraps a table name with the builder's grammar.
func (b *Builder) wrapTable(v any) string { return b.compiler().WrapTable(v) }

// NewQuery returns an empty builder on the same connection, grammar and
// processor. On a join clause it returns an empty join clause.
func (b *Builder) NewQuery() *Builder {
	n := &Builder{conn: b.conn, grammar: b.grammar, processor: b.processor, operators: b.operators, bitwiseOps: b.bitwiseOps}
	if b.join != nil {
		j := *b.join
		n.join = &j
	}
	return n
}

// forSubQuery returns a builder for a subquery (never a join clause).
func (b *Builder) forSubQuery() *Builder {
	return &Builder{conn: b.conn, grammar: b.grammar, processor: b.processor, operators: b.operators, bitwiseOps: b.bitwiseOps}
}

// Clone returns a copy of b. Clause slices are copied, so changing the
// clone does not change b; nested queries are shared.
func (b *Builder) Clone() *Builder {
	c := *b
	c.q.Columns = slices.Clone(b.q.Columns)
	c.q.DistinctOn = slices.Clone(b.q.DistinctOn)
	c.q.Joins = slices.Clone(b.q.Joins)
	c.q.Wheres = slices.Clone(b.q.Wheres)
	c.q.Groups = slices.Clone(b.q.Groups)
	c.q.Havings = slices.Clone(b.q.Havings)
	c.q.Orders = slices.Clone(b.q.Orders)
	c.q.Unions = slices.Clone(b.q.Unions)
	c.q.UnionOrders = slices.Clone(b.q.UnionOrders)
	if b.q.Aggregate != nil {
		a := *b.q.Aggregate
		c.q.Aggregate = &a
	}
	for i := range b.bindings {
		c.bindings[i] = slices.Clone(b.bindings[i])
	}
	c.before = slices.Clone(b.before)
	c.after = slices.Clone(b.after)
	if b.join != nil {
		j := *b.join
		c.join = &j
	}
	return &c
}

// CloneWithout returns a clone with the named properties reset. Names
// follow the source framework: aggregate, columns, distinct, from,
// indexHint, joins, wheres, groups, havings, orders, limit, groupLimit,
// offset, unions, unionLimit, unionOffset, unionOrders, lock.
func (b *Builder) CloneWithout(properties ...string) *Builder {
	c := b.Clone()
	for _, p := range properties {
		switch p {
		case "aggregate":
			c.q.Aggregate = nil
		case "columns":
			c.q.Columns = nil
		case "distinct":
			c.q.Distinct, c.q.DistinctOn = false, nil
		case "from":
			c.q.From = nil
		case "indexHint":
			c.q.IndexHint = nil
		case "joins":
			c.q.Joins = nil
		case "wheres":
			c.q.Wheres = nil
		case "groups":
			c.q.Groups = nil
		case "havings":
			c.q.Havings = nil
		case "orders":
			c.q.Orders = nil
		case "limit":
			c.q.Limit, c.q.HasLimit = 0, false
		case "groupLimit":
			c.q.GroupLimit = nil
		case "offset":
			c.q.Offset, c.q.HasOffset = 0, false
		case "unions":
			c.q.Unions = nil
		case "unionLimit":
			c.q.UnionLimit, c.q.HasUnionLimit = 0, false
		case "unionOffset":
			c.q.UnionOffset, c.q.HasUnionOffset = 0, false
		case "unionOrders":
			c.q.UnionOrders = nil
		case "lock":
			c.q.Lock = Lock{}
		default:
			c.failf("unknown builder property %q", p)
		}
	}
	return c
}

// CloneWithoutBindings returns a clone with the given binding lists
// emptied.
func (b *Builder) CloneWithoutBindings(types ...BindingType) *Builder {
	c := b.Clone()
	for _, t := range types {
		if t >= 0 && t < bindingTypes {
			c.bindings[t] = nil
		}
	}
	return c
}

// --- select ---------------------------------------------------------------

// Select sets the columns to select (replacing earlier ones). Columns are
// names ("id", "users.name as n"), Expressions, or Alias values for
// subqueries. With no columns it selects *.
func (b *Builder) Select(columns ...any) *Builder {
	if len(columns) == 0 {
		columns = []any{"*"}
	}
	b.q.Columns = []any{}
	b.bindings[BindingSelect] = nil
	for _, col := range flattenColumns(columns) {
		if a, ok := col.(Alias); ok {
			b.SelectSub(a.Query, a.As)
			continue
		}
		b.q.Columns = append(b.q.Columns, col)
	}
	return b
}

// flattenColumns expands []string and []any arguments.
func flattenColumns(cols []any) []any {
	n := 0
	for _, c := range cols {
		switch x := c.(type) {
		case []string:
			n += len(x)
		case []any:
			n += len(x)
		default:
			n++
		}
	}
	if n == len(cols) {
		ok := true
		for _, c := range cols {
			switch c.(type) {
			case []string, []any:
				ok = false
			}
		}
		if ok {
			return cols
		}
	}
	out := make([]any, 0, n)
	for _, c := range cols {
		switch x := c.(type) {
		case []string:
			for _, s := range x {
				out = append(out, s)
			}
		case []any:
			out = append(out, x...)
		default:
			out = append(out, c)
		}
	}
	return out
}

// SelectSub adds a subquery column: (subquery) as "alias".
func (b *Builder) SelectSub(q any, as string) *Builder {
	sub, bindings, err := b.createSub(q)
	if err != nil {
		return b.fail(err)
	}
	return b.SelectRaw("("+sub+") as "+b.wrap(as), bindings...)
}

// SelectExpression adds (expression) as "alias".
func (b *Builder) SelectExpression(expression any, as string) *Builder {
	v, ok := expressionValue(b.grammar, expression)
	if !ok {
		v = fmt.Sprint(expression)
	}
	return b.SelectRaw("(" + v + ") as " + b.wrap(as))
}

// SelectRaw adds a raw select expression with its bindings.
func (b *Builder) SelectRaw(expression string, bindings ...any) *Builder {
	b.AddSelect(Raw(expression))
	if len(bindings) > 0 {
		b.addBindings(BindingSelect, bindings)
	}
	return b
}

// FromSub selects from a subquery aliased as as.
func (b *Builder) FromSub(q any, as string) *Builder {
	sub, bindings, err := b.createSub(q)
	if err != nil {
		return b.fail(err)
	}
	return b.FromRaw("("+sub+") as "+b.wrapTable(as), bindings...)
}

// FromRaw sets a raw from clause with its bindings.
func (b *Builder) FromRaw(expression string, bindings ...any) *Builder {
	b.q.From = Raw(expression)
	b.addBindings(BindingFrom, bindings)
	return b
}

// createSub compiles a subquery argument: a *Builder, a Subquery, a
// func(*Builder) or a string of SQL.
func (b *Builder) createSub(q any) (string, []any, error) {
	if fn, ok := q.(func(*Builder)); ok {
		sub := b.forSubQuery()
		fn(sub)
		q = sub
	}
	return b.parseSub(q)
}

func (b *Builder) parseSub(q any) (string, []any, error) {
	switch x := q.(type) {
	case Subquery:
		sub := b.prependDatabaseNameIfCrossDatabaseQuery(x.ToBase())
		s, err := sub.ToSQL()
		if err != nil {
			return "", nil, err
		}
		return s, sub.Bindings(), nil
	case string:
		return x, nil, nil
	case Expression:
		return x.SQL, nil, nil
	}
	return "", nil, errors.New("query: a subquery must be a query builder, a func(*query.Builder) or a string")
}

func (b *Builder) prependDatabaseNameIfCrossDatabaseQuery(q *Builder) *Builder {
	if q.conn == nil || b.conn == nil {
		return q
	}
	db := q.conn.DatabaseName()
	if db == b.conn.DatabaseName() {
		return q
	}
	if from, ok := q.q.From.(string); ok && !strings.HasPrefix(from, db) && !strings.Contains(from, ".") {
		q.From(db + "." + from)
	}
	return q
}

// AddSelect adds columns to the select list, skipping columns already
// selected.
func (b *Builder) AddSelect(columns ...any) *Builder {
	for _, col := range flattenColumns(columns) {
		if a, ok := col.(Alias); ok {
			if b.q.Columns == nil {
				if from, ok := b.q.From.(string); ok {
					b.Select(from + ".*")
				} else {
					b.Select(".*")
				}
			}
			b.SelectSub(a.Query, a.As)
			continue
		}
		if b.q.Columns != nil && containsColumn(b.q.Columns, col) {
			continue
		}
		b.q.Columns = append(b.q.Columns, col)
	}
	return b
}

func containsColumn(cols []any, col any) bool {
	for _, c := range cols {
		if sameValue(c, col) {
			return true
		}
	}
	return false
}

// sameValue compares two column values (strings or expressions).
func sameValue(a, b any) bool {
	switch x := a.(type) {
	case string:
		y, ok := b.(string)
		return ok && x == y
	case Expression:
		y, ok := b.(Expression)
		return ok && x == y
	}
	return false
}

// SelectVectorDistance selects the vector distance between column and
// vector, as alias (default "<column>_distance"). Postgres (pgvector) and
// MariaDB support it.
func (b *Builder) SelectVectorDistance(column string, vector any, as ...string) *Builder {
	if err := b.ensureVectors(); err != nil {
		return b.fail(err)
	}
	enc, err := encodeVector(vector)
	if err != nil {
		return b.fail(err)
	}
	b.addBinding(BindingSelect, enc)
	alias := column + "_distance"
	if len(as) > 0 && as[0] != "" {
		alias = as[0]
	}
	c := b.compiler()
	return b.AddSelect(Raw(b.grammar.CompileVectorDistanceExpression(c, column) + " as " + c.Wrap(alias)))
}

// Distinct makes the query return distinct rows. With columns it selects
// distinct on those columns (Postgres) or counts distinct columns in
// aggregates. Distinct(false) turns it off.
func (b *Builder) Distinct(columns ...any) *Builder {
	if len(columns) == 1 {
		if v, ok := columns[0].(bool); ok {
			b.q.Distinct, b.q.DistinctOn = v, nil
			return b
		}
	}
	cols := flattenColumns(columns)
	if len(cols) == 0 {
		b.q.Distinct, b.q.DistinctOn = true, nil
		return b
	}
	b.q.Distinct, b.q.DistinctOn = true, cols
	return b
}

// From sets the table (a name, "name as alias", an Expression, or a
// subquery with as giving its alias).
func (b *Builder) From(table any, as ...string) *Builder {
	alias := ""
	if len(as) > 0 {
		alias = as[0]
	}
	if isQueryable(table) {
		return b.FromSub(table, alias)
	}
	if s, ok := table.(string); ok && alias != "" {
		b.q.From = s + " as " + alias
		return b
	}
	b.q.From = table
	return b
}

// UseIndex adds an index hint (MySQL: use index).
func (b *Builder) UseIndex(index string) *Builder {
	b.q.IndexHint = &IndexHint{Type: "hint", Index: index}
	return b
}

// ForceIndex adds a force-index hint.
func (b *Builder) ForceIndex(index string) *Builder {
	b.q.IndexHint = &IndexHint{Type: "force", Index: index}
	return b
}

// IgnoreIndex adds an ignore-index hint.
func (b *Builder) IgnoreIndex(index string) *Builder {
	b.q.IndexHint = &IndexHint{Type: "ignore", Index: index}
	return b
}

// GetColumns returns the selected columns as strings (expressions
// compiled), or nil when no columns are set.
func (b *Builder) GetColumns() []string {
	if b.q.Columns == nil {
		return nil
	}
	out := make([]string, len(b.q.Columns))
	for i, c := range b.q.Columns {
		if v, ok := expressionValue(b.grammar, c); ok {
			out[i] = v
		} else {
			out[i] = fmt.Sprint(c)
		}
	}
	return out
}

// Raw returns a raw expression.
func (b *Builder) Raw(sql string) Expression { return Raw(sql) }

// UseWriteConnection makes selects read from the write connection.
func (b *Builder) UseWriteConnection() *Builder {
	b.useWriter = true
	return b
}

// GetLimit returns the limit (the union limit when the query has unions)
// and whether one is set.
func (b *Builder) GetLimit() (int, bool) {
	if len(b.q.Unions) > 0 {
		return b.q.UnionLimit, b.q.HasUnionLimit
	}
	return b.q.Limit, b.q.HasLimit
}

// GetOffset returns the offset (the union offset when the query has
// unions) and whether one is set.
func (b *Builder) GetOffset() (int, bool) {
	if len(b.q.Unions) > 0 {
		return b.q.UnionOffset, b.q.HasUnionOffset
	}
	return b.q.Offset, b.q.HasOffset
}

// When calls fn when cond is true, else otherwise (if given).
func (b *Builder) When(cond bool, fn func(*Builder), otherwise ...func(*Builder)) *Builder {
	if cond {
		fn(b)
	} else {
		for _, o := range otherwise {
			o(b)
		}
	}
	return b
}

// Unless calls fn when cond is false, else otherwise (if given).
func (b *Builder) Unless(cond bool, fn func(*Builder), otherwise ...func(*Builder)) *Builder {
	return b.When(!cond, fn, otherwise...)
}

// Tap calls fn with b and returns b.
func (b *Builder) Tap(fn func(*Builder)) *Builder {
	fn(b)
	return b
}

// --- bindings ---------------------------------------------------------------

// Bindings returns all bindings in clause order.
func (b *Builder) Bindings() []any {
	n := 0
	for i := range b.bindings {
		n += len(b.bindings[i])
	}
	if n == 0 {
		return []any{}
	}
	out := make([]any, 0, n)
	if b.q.GroupLimit != nil {
		// A group limit compiles the orders into the row_number() window
		// of the select list, so their bindings follow the select ones.
		out = append(out, b.bindings[BindingSelect]...)
		out = append(out, b.bindings[BindingOrder]...)
		for i := range b.bindings {
			if t := BindingType(i); t != BindingSelect && t != BindingOrder {
				out = append(out, b.bindings[i]...)
			}
		}
		return out
	}
	for i := range b.bindings {
		out = append(out, b.bindings[i]...)
	}
	return out
}

// BindingsOf returns one binding list.
func (b *Builder) BindingsOf(t BindingType) []any {
	if t < 0 || t >= bindingTypes {
		return nil
	}
	return b.bindings[t]
}

// SetBindings replaces one binding list.
func (b *Builder) SetBindings(bindings []any, t BindingType) *Builder {
	if t < 0 || t >= bindingTypes {
		return b.failf("invalid binding type: %d", int(t))
	}
	b.bindings[t] = bindings
	return b
}

// AddBinding appends values to one binding list. A []any argument is
// appended element by element.
func (b *Builder) AddBinding(value any, t BindingType) *Builder {
	if t < 0 || t >= bindingTypes {
		return b.failf("invalid binding type: %d", int(t))
	}
	if vs, ok := value.([]any); ok {
		b.addBindings(t, vs)
		return b
	}
	b.addBinding(t, value)
	return b
}

// MapBindings sets fn to convert every value bound to b from then on:
// the values of where, having, join, order and other clauses, including
// those merged from nested wheres and subqueries (the subquery itself is
// not changed). Insert and update values are not bindings in this sense
// and are left alone. Clones of b keep fn; NewQuery does not. Strata
// uses it to bind times in the zone of strata.SetLocation; a nil fn
// removes the conversion.
func (b *Builder) MapBindings(fn func(any) any) *Builder {
	b.mapBinding = fn
	return b
}

func (b *Builder) addBinding(t BindingType, v any) {
	if b.mapBinding != nil {
		v = b.mapBinding(v)
	}
	b.bindings[t] = append(b.bindings[t], v)
}

func (b *Builder) addBindings(t BindingType, vs []any) {
	if len(vs) == 0 {
		return
	}
	if b.mapBinding == nil {
		b.bindings[t] = append(b.bindings[t], vs...)
		return
	}
	for _, v := range vs {
		b.bindings[t] = append(b.bindings[t], b.mapBinding(v))
	}
}

// MergeBindings appends q's bindings, list by list.
func (b *Builder) MergeBindings(q *Builder) *Builder {
	for i := range q.bindings {
		b.addBindings(BindingType(i), q.bindings[i])
	}
	return b
}

// cleanBindings drops expressions from bindings.
func cleanBindings(bindings []any) []any {
	out := make([]any, 0, len(bindings))
	for _, v := range bindings {
		if !isExpression(v) {
			out = append(out, v)
		}
	}
	return out
}

// flattenValue returns the first element of a slice value, or v.
func flattenValue(v any) any {
	if vs, ok := toAnySlice(v); ok {
		if len(vs) == 0 {
			return nil
		}
		return flattenValue(vs[0])
	}
	return v
}

// toAnySlice converts common slice types to []any without reflection.
func toAnySlice(v any) ([]any, bool) {
	switch x := v.(type) {
	case []any:
		return x, true
	case []string:
		return sliceAny(x), true
	case []int:
		return sliceAny(x), true
	case []int8:
		return sliceAny(x), true
	case []int16:
		return sliceAny(x), true
	case []int32:
		return sliceAny(x), true
	case []int64:
		return sliceAny(x), true
	case []uint:
		return sliceAny(x), true
	case []uint16:
		return sliceAny(x), true
	case []uint32:
		return sliceAny(x), true
	case []uint64:
		return sliceAny(x), true
	case []float32:
		return sliceAny(x), true
	case []float64:
		return sliceAny(x), true
	case []bool:
		return sliceAny(x), true
	case []Expression:
		return sliceAny(x), true
	}
	return nil, false
}

// Values converts a typed slice to []any, for WhereIn and friends with
// element types toAnySlice does not know.
func Values[T any](xs []T) []any { return sliceAny(xs) }

func sliceAny[T any](xs []T) []any {
	out := make([]any, len(xs))
	for i, x := range xs {
		out[i] = x
	}
	return out
}
