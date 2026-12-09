package sqlserver

import (
	"encoding/hex"
	"errors"
	"regexp"
	"strconv"
	"strings"

	"github.com/samehelhawary/golara-framework/database/query"
)

// Grammar compiles queries for SQL Server. It ports the source framework's
// SqlServerGrammar: bracket quoting, "top" and offset/fetch paging, table
// hints for locks, openjson/json_value for JSON and merge for upserts.
type Grammar struct {
	query.BaseGrammar
}

var _ query.Grammar = Grammar{}

var operators = []string{
	"=", "<", ">", "<=", ">=", "!<", "!>", "<>", "!=",
	"like", "not like", "ilike",
	"&", "&=", "|", "|=", "^", "^=",
}

// ErrInvalidIndexName is recorded when a forced index name holds
// characters other than letters, digits, "_" and "$".
var ErrInvalidIndexName = errors.New("query: index name contains invalid characters")

// Operators returns the SQL Server operators.
func (Grammar) Operators() []string { return operators }

// DateFormat is the format of dates in raw SQL (with milliseconds).
func (Grammar) DateFormat() string { return "2006-01-02 15:04:05.000" }

// Escape quotes a value for raw SQL; booleans are 1/0 and binary values
// 0x hex literals.
func (g Grammar) Escape(value any, binary bool) (string, error) {
	switch v := value.(type) {
	case []byte:
		return "0x" + hex.EncodeToString(v), nil
	case string:
		if binary {
			return "0x" + hex.EncodeToString([]byte(v)), nil
		}
	}
	return g.BaseGrammar.Escape(value, false)
}

// PrepareBindingForJSONContains JSON-encodes booleans and binds other
// values as they are.
func (Grammar) PrepareBindingForJSONContains(value any) (any, error) {
	if b, ok := value.(bool); ok {
		return strconv.FormatBool(b), nil
	}
	return value, nil
}

// --- identifiers ------------------------------------------------------------

// WrapValue quotes one identifier with brackets ("*" stays bare).
func (Grammar) WrapValue(value string) string {
	if value == "*" {
		return value
	}
	return "[" + strings.ReplaceAll(value, "]", "]]") + "]"
}

var tableValuedFunction = regexp.MustCompile(`^(.+?)(\(.*?\))\]$`)

// WrapTable wraps a table name; a table-valued function call keeps its
// argument list outside the brackets ("users(1)" becomes [users](1)).
func (g Grammar) WrapTable(c *query.Compiler, table any) string {
	if query.IsExpression(table) {
		return g.BaseGrammar.WrapTable(c, table)
	}
	wrapped := g.BaseGrammar.WrapTable(c, table)
	if m := tableValuedFunction.FindStringSubmatch(wrapped); m != nil {
		return m[1] + "]" + m[2]
	}
	return wrapped
}

// WrapJSONSelector compiles json_value(column, 'path').
func (Grammar) WrapJSONSelector(c *query.Compiler, value string) string {
	field, path := query.WrapJSONFieldAndPath(c, value)
	return "json_value(" + field + path + ")"
}

// WrapJSONBooleanValue quotes a JSON boolean ('true').
func (Grammar) WrapJSONBooleanValue(value string) string { return "'" + value + "'" }

// --- selects ----------------------------------------------------------------

// Positions of the limit and offset components in query.CompileComponents.
const (
	componentLimit  = 9
	componentOffset = 10
)

// CompileSelect adds the "order by (SELECT 0)" that offset needs when the
// query has no order, and compiles the offset before the limit
// ("offset n rows fetch next m rows only").
func (g Grammar) CompileSelect(c *query.Compiler, b *query.Builder) string {
	q := b.Clauses()
	if q.HasOffset && q.Offset != 0 && len(q.Orders) == 0 {
		orders := q.Orders
		q.Orders = []query.Order{{SQL: "(SELECT 0)"}}
		defer func() { q.Orders = orders }()
	}
	if ((len(q.Unions) > 0 || q.Havings != nil) && q.Aggregate != nil) || q.GroupLimit != nil {
		return g.BaseGrammar.CompileSelect(c, b)
	}
	original := q.Columns
	if q.Columns == nil {
		q.Columns = []any{"*"}
	}
	parts := query.CompileComponents(c, b)
	parts[componentLimit], parts[componentOffset] = parts[componentOffset], parts[componentLimit]
	sql := strings.TrimSpace(query.Concatenate(parts[:]))
	if len(q.Unions) > 0 {
		sql = c.G.WrapUnion(sql) + " " + query.CompileUnions(c, b)
	}
	q.Columns = original
	return sql
}

// limitedWithoutOffset reports whether the query has a positive limit and
// no offset: the cases compiled with "top".
func limitedWithoutOffset(q *query.Clauses) bool {
	return q.HasLimit && q.Limit > 0 && (!q.HasOffset || q.Offset <= 0)
}

// CompileColumns compiles "select [distinct] [top n] columns".
func (Grammar) CompileColumns(c *query.Compiler, b *query.Builder, columns []any) string {
	q := b.Clauses()
	if q.Aggregate != nil {
		return ""
	}
	sel := "select "
	if q.Distinct {
		sel = "select distinct "
	}
	if limitedWithoutOffset(q) {
		sel += "top " + strconv.Itoa(q.Limit) + " "
	}
	return sel + c.Columnize(columns)
}

// CompileFrom compiles "from table" with the lock as a table hint.
func (g Grammar) CompileFrom(c *query.Compiler, b *query.Builder, table any) string {
	from := g.BaseGrammar.CompileFrom(c, b, table)
	lock := b.Clauses().Lock
	switch {
	case lock.IsRaw:
		return from + " " + lock.Raw
	case lock.Set && lock.Update:
		return from + " with(rowlock,updlock,holdlock)"
	case lock.Set:
		return from + " with(rowlock,holdlock)"
	}
	return from
}

var indexName = regexp.MustCompile(`^[a-zA-Z0-9_$]+$`)

// CompileIndexHint compiles a forced index as a table hint; other hints
// are ignored.
func (Grammar) CompileIndexHint(c *query.Compiler, _ *query.Builder, hint *query.IndexHint) string {
	if hint.Type != "force" {
		return ""
	}
	if !indexName.MatchString(hint.Index) {
		c.Fail(ErrInvalidIndexName)
		return ""
	}
	return "with (index([" + hint.Index + "]))"
}

// CompileJoinLateral compiles "cross apply" (or "outer apply" for a left
// lateral join).
func (Grammar) CompileJoinLateral(_ *query.Compiler, join *query.JoinClause, expression string) string {
	typ := "cross"
	if join.Type() == "left" {
		typ = "outer"
	}
	return strings.TrimSpace(typ + " apply " + expression)
}

// WhereBitwise compiles "(column op ?) != 0".
func (Grammar) WhereBitwise(c *query.Compiler, _ *query.Builder, w *query.Where) string {
	return "(" + c.Wrap(w.Column) + " " + strings.ReplaceAll(w.Operator, "?", "??") + " " + c.Parameter(w.Value) + ") != 0"
}

// WhereNullSafeEquals compiles "exists (select column intersect select ?)".
func (Grammar) WhereNullSafeEquals(c *query.Compiler, _ *query.Builder, w *query.Where) string {
	return "exists (select " + c.Wrap(w.Column) + " intersect select " + c.Parameter(w.Value) + ")"
}

// WhereDate compiles "cast(column as date) op ?".
func (Grammar) WhereDate(c *query.Compiler, _ *query.Builder, w *query.Where) string {
	return "cast(" + c.Wrap(w.Column) + " as date) " + w.Operator + " " + c.Parameter(w.Value)
}

// WhereTime compiles "cast(column as time) op ?".
func (Grammar) WhereTime(c *query.Compiler, _ *query.Builder, w *query.Where) string {
	return "cast(" + c.Wrap(w.Column) + " as time) " + w.Operator + " " + c.Parameter(w.Value)
}

func columnName(c *query.Compiler, column any) string {
	if s, ok := column.(string); ok {
		return s
	}
	return c.Value(column)
}

// CompileJSONContains compiles "? in (select [value] from openjson(...))".
func (Grammar) CompileJSONContains(c *query.Compiler, column any, value string) string {
	field, path := query.WrapJSONFieldAndPath(c, columnName(c, column))
	return value + " in (select [value] from openjson(" + field + path + "))"
}

var trailingArrayIndex = regexp.MustCompile(`\[([0-9]+)\]$`)

// CompileJSONContainsKey compiles "'key' in (select [key] from
// openjson(...))"; a trailing [n] tests an array index.
func (Grammar) CompileJSONContainsKey(c *query.Compiler, column any) string {
	segments := strings.Split(columnName(c, column), "->")
	last := segments[len(segments)-1]
	segments = segments[:len(segments)-1]
	var key string
	if m := trailingArrayIndex.FindStringSubmatch(last); m != nil {
		segments = append(segments, strings.TrimSuffix(last, m[0]))
		key = m[1]
	} else {
		key = "'" + strings.ReplaceAll(last, "'", "''") + "'"
	}
	field, path := query.WrapJSONFieldAndPath(c, strings.Join(segments, "->"))
	return key + " in (select [key] from openjson(" + field + path + "))"
}

// CompileJSONLength compiles "(select count(*) from openjson(...)) op ?".
func (Grammar) CompileJSONLength(c *query.Compiler, column any, operator, value string) string {
	field, path := query.WrapJSONFieldAndPath(c, columnName(c, column))
	return "(select count(*) from openjson(" + field + path + ")) " + operator + " " + value
}

// CompileJSONValueCast compiles json_query(value).
func (Grammar) CompileJSONValueCast(value string) string { return "json_query(" + value + ")" }

// CompileHaving compiles bitwise havings as "(column op ?) != 0".
func (g Grammar) CompileHaving(c *query.Compiler, b *query.Builder, h *query.Having) string {
	if h.Type == query.HavingTypeBitwise {
		return "(" + c.Wrap(h.Column) + " " + h.Operator + " " + c.Parameter(h.Value) + ") != 0"
	}
	return g.BaseGrammar.CompileHaving(c, b, h)
}

// CompileRandom compiles NEWID().
func (Grammar) CompileRandom(string) string { return "NEWID()" }

// CompileLimit compiles "fetch next n rows only" when the query has an
// offset; without one the limit is a "top" in the select list.
func (Grammar) CompileLimit(_ *query.Compiler, b *query.Builder, limit int) string {
	q := b.Clauses()
	if limit != 0 && q.HasOffset && q.Offset > 0 {
		return "fetch next " + strconv.Itoa(limit) + " rows only"
	}
	return ""
}

// CompileOffset compiles "offset n rows".
func (Grammar) CompileOffset(_ *query.Compiler, _ *query.Builder, offset int) string {
	if offset != 0 {
		return "offset " + strconv.Itoa(offset) + " rows"
	}
	return ""
}

// CompileRowNumber orders by (select 0) when the query has no order.
func (g Grammar) CompileRowNumber(c *query.Compiler, partition any, orders string) string {
	if orders == "" {
		orders = "order by (select 0)"
	}
	return g.BaseGrammar.CompileRowNumber(c, partition, orders)
}

// CompileLock compiles nothing: locks are table hints in the from clause.
func (Grammar) CompileLock(*query.Compiler, *query.Builder, query.Lock) string { return "" }

// WrapUnion wraps a union member as a derived table. The table prefix is
// not applied to its [temp_table] alias.
func (g Grammar) WrapUnion(sql string) string {
	return "select * from (" + sql + ") as " + g.WrapValue("temp_table")
}

// CompileExists compiles "select top 1 1 [exists] from ...".
func (Grammar) CompileExists(c *query.Compiler, b *query.Builder) string {
	q := b.Clone()
	q.Clauses().Columns = nil
	q.SelectRaw("1 [exists]").Limit(1)
	return c.G.CompileSelect(c, q)
}

// CompileExistsColumn compiles "case when exists(...) then 1 else 0 end".
func (Grammar) CompileExistsColumn(sql string) string {
	return "case when exists(" + sql + ") then 1 else 0 end"
}

// --- writes -----------------------------------------------------------------

// aliasOf returns the alias of a wrapped "table as alias", or the table.
func aliasOf(table string) string {
	if i := strings.LastIndex(table, " as "); i >= 0 {
		return table[i+4:]
	}
	return table
}

func compileTopSubquery(c *query.Compiler, b *query.Builder, table, where string) string {
	q := b.Clauses()
	return strings.TrimSpace("select top (" + strconv.Itoa(q.Limit) + ") * from " + table + " " + where + " " + c.G.CompileOrders(c, b, q.Orders))
}

// CompileUpdateWithoutJoins compiles "update top (n)" for a limit, or an
// update through an ordered top subquery when the limit has an order.
func (g Grammar) CompileUpdateWithoutJoins(c *query.Compiler, b *query.Builder, table, columns, where string) string {
	q := b.Clauses()
	if limitedWithoutOffset(q) && len(q.Orders) > 0 {
		alias := aliasOf(table)
		return "update " + alias + " set " + columns + " from (" + compileTopSubquery(c, b, table, where) + ") as " + alias
	}
	sql := g.BaseGrammar.CompileUpdateWithoutJoins(c, b, table, columns, where)
	if limitedWithoutOffset(q) {
		sql = strings.Replace(sql, "update", "update top ("+strconv.Itoa(q.Limit)+")", 1)
	}
	return sql
}

// CompileUpdateWithJoins compiles "update alias set ... from table joins
// where".
func (Grammar) CompileUpdateWithJoins(c *query.Compiler, b *query.Builder, table, columns, where string) string {
	joins := c.G.CompileJoins(c, b, b.Clauses().Joins)
	return "update " + aliasOf(table) + " set " + columns + " from " + table + " " + joins + " " + where
}

// PrepareBindingsForUpdate orders the bindings of an update: the values,
// then every other binding except select (the joins follow "set").
func (Grammar) PrepareBindingsForUpdate(_ *query.Compiler, b *query.Builder, values []query.Pair) []any {
	var out []any
	for _, p := range values {
		out = query.AppendFlat(out, p.Value)
	}
	raw := b.RawBindings()
	for t := query.BindingFrom; int(t) < len(raw); t++ {
		out = append(out, raw[t]...)
	}
	return out
}

// CompileUpsert compiles a merge statement.
func (Grammar) CompileUpsert(c *query.Compiler, b *query.Builder, rows []query.Row, uniqueBy []any, update []query.Pair) string {
	from := columnName(c, b.Clauses().From)
	cols := make([]any, len(rows[0]))
	for i, p := range rows[0] {
		cols[i] = p.Column
	}
	columns := c.Columnize(cols)

	var sb strings.Builder
	sb.WriteString("merge " + c.WrapTable(b.Clauses().From) + " using (values ")
	for i, row := range rows {
		if i > 0 {
			sb.WriteString(", ")
		}
		values := make([]any, len(row))
		for j, p := range row {
			values[j] = p.Value
		}
		sb.WriteString("(" + c.Parameterize(values) + ")")
	}
	sb.WriteString(") " + c.WrapTable("laravel_source") + " (" + columns + ") on ")
	for i, u := range uniqueBy {
		if i > 0 {
			sb.WriteString(" and ")
		}
		col := columnName(c, u)
		sb.WriteString(c.Wrap("laravel_source."+col) + " = " + c.Wrap(from+"."+col))
	}
	sb.WriteByte(' ')
	if len(update) > 0 {
		sb.WriteString("when matched then update set ")
		for i, p := range update {
			if i > 0 {
				sb.WriteString(", ")
			}
			if _, ok := p.Value.(query.Excluded); ok {
				sb.WriteString(c.Wrap(p.Column) + " = " + c.Wrap("laravel_source."+p.Column))
			} else {
				sb.WriteString(c.Wrap(p.Column) + " = " + c.Parameter(p.Value))
			}
		}
		sb.WriteByte(' ')
	}
	sb.WriteString("when not matched then insert (" + columns + ") values (" + columns + ");")
	return sb.String()
}

// CompileDeleteWithoutJoins compiles "delete top (n)" for a limit, or a
// delete through an ordered top subquery when the limit has an order.
func (g Grammar) CompileDeleteWithoutJoins(c *query.Compiler, b *query.Builder, table, where string) string {
	q := b.Clauses()
	if limitedWithoutOffset(q) && len(q.Orders) > 0 {
		alias := aliasOf(table)
		return "delete " + alias + " from (" + compileTopSubquery(c, b, table, where) + ") as " + alias
	}
	sql := g.BaseGrammar.CompileDeleteWithoutJoins(c, b, table, where)
	if limitedWithoutOffset(q) {
		sql = strings.Replace(sql, "delete", "delete top ("+strconv.Itoa(q.Limit)+")", 1)
	}
	return sql
}

// CompileThreadCount counts the running sessions.
func (Grammar) CompileThreadCount() string {
	return "select count(*) Value from sys.dm_exec_sessions where status = N'running'"
}

// CompileSavepoint compiles "SAVE TRANSACTION name".
func (Grammar) CompileSavepoint(name string) string { return "SAVE TRANSACTION " + name }

// CompileSavepointRollBack compiles "ROLLBACK TRANSACTION name".
func (Grammar) CompileSavepointRollBack(name string) string { return "ROLLBACK TRANSACTION " + name }
