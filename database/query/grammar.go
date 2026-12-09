package query

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Compiler carries the state of one compilation: the outermost grammar
// (so BaseGrammar's shared steps reach a dialect's overrides), the table
// prefix and the first error.
type Compiler struct {
	G      Grammar
	Prefix string
	err    error
}

// NewCompiler returns a compiler for g with a table prefix.
func NewCompiler(g Grammar, prefix string) *Compiler { return &Compiler{G: g, Prefix: prefix} }

// Fail records err if no error was recorded yet.
func (c *Compiler) Fail(err error) {
	if c.err == nil && err != nil {
		c.err = err
	}
}

// Err returns the first error recorded.
func (c *Compiler) Err() error { return c.err }

// Wrap wraps a column name (or returns an expression's SQL).
func (c *Compiler) Wrap(v any) string { return c.G.Wrap(c, v) }

// WrapTable wraps a table name with the table prefix.
func (c *Compiler) WrapTable(v any) string { return c.G.WrapTable(c, v) }

// Columnize wraps and joins column names with ", ".
func (c *Compiler) Columnize(cols []any) string {
	switch len(cols) {
	case 0:
		return ""
	case 1:
		return c.Wrap(cols[0])
	}
	var sb strings.Builder
	for i, col := range cols {
		if i > 0 {
			sb.WriteString(", ")
		}
		sb.WriteString(c.Wrap(col))
	}
	return sb.String()
}

// Parameter returns the placeholder for v: "?", or an expression's SQL.
func (c *Compiler) Parameter(v any) string {
	if s, ok := expressionValue(c.G, v); ok {
		return s
	}
	return "?"
}

// Parameterize returns the placeholders for vs, joined with ", ".
func (c *Compiler) Parameterize(vs []any) string {
	var sb strings.Builder
	for i, v := range vs {
		if i > 0 {
			sb.WriteString(", ")
		}
		sb.WriteString(c.Parameter(v))
	}
	return sb.String()
}

// Value returns the SQL of an expression, or v formatted as a string.
func (c *Compiler) Value(v any) string {
	if s, ok := expressionValue(c.G, v); ok {
		return s
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprint(v)
}

// Pair is one column and value of an insert row or an update.
type Pair struct {
	Column string
	Value  any
}

// Row is one row to insert, in column order.
type Row []Pair

// BindingList is an update value that expands to several bindings (the
// bindings of a subquery used as a value).
type BindingList []any

// Excluded marks an upsert update column that takes the value of the row
// that conflicted ("excluded"."column" on Postgres).
type Excluded struct{}

// Statement is one SQL statement with its bindings.
type Statement struct {
	SQL      string
	Bindings []any
}

// Grammar compiles builders to SQL for one database. Implementations embed
// BaseGrammar and override what differs; shared code calls overridable
// steps through c.G.
type Grammar interface {
	// Identifiers and values.
	Wrap(c *Compiler, value any) string
	WrapTable(c *Compiler, table any) string
	WrapValue(value string) string
	WrapJSONSelector(c *Compiler, value string) string
	WrapJSONBooleanSelector(c *Compiler, value string) string
	WrapJSONBooleanValue(value string) string
	Escape(value any, binary bool) (string, error)
	DateFormat() string
	Operators() []string
	BitwiseOperators() []string
	PrepareBindingForJSONContains(value any) (any, error)
	PrepareWhereLikeBinding(value any, caseSensitive bool) any
	SubstituteBindingsIntoRawSQL(c *Compiler, sql string, bindings []any) string

	// Selects.
	CompileSelect(c *Compiler, b *Builder) string
	CompileAggregate(c *Compiler, b *Builder, agg *Aggregate) string
	CompileColumns(c *Compiler, b *Builder, columns []any) string
	CompileFrom(c *Compiler, b *Builder, table any) string
	CompileIndexHint(c *Compiler, b *Builder, hint *IndexHint) string
	CompileJoins(c *Compiler, b *Builder, joins []*JoinClause) string
	CompileJoinLateral(c *Compiler, join *JoinClause, expression string) string
	SupportsStraightJoins(c *Compiler) bool
	CompileWheres(c *Compiler, b *Builder) string
	CompileWhere(c *Compiler, b *Builder, w *Where) string
	WhereBasic(c *Compiler, b *Builder, w *Where) string
	WhereBitwise(c *Compiler, b *Builder, w *Where) string
	WhereLike(c *Compiler, b *Builder, w *Where) string
	WhereBinary(c *Compiler, b *Builder, w *Where) string
	WhereNullSafeEquals(c *Compiler, b *Builder, w *Where) string
	WhereNull(c *Compiler, b *Builder, w *Where) string
	WhereNotNull(c *Compiler, b *Builder, w *Where) string
	WhereDate(c *Compiler, b *Builder, w *Where) string
	WhereTime(c *Compiler, b *Builder, w *Where) string
	WhereDay(c *Compiler, b *Builder, w *Where) string
	WhereMonth(c *Compiler, b *Builder, w *Where) string
	WhereYear(c *Compiler, b *Builder, w *Where) string
	DateBasedWhere(c *Compiler, typ string, b *Builder, w *Where) string
	WhereFullText(c *Compiler, b *Builder, w *Where) string
	CompileJSONContains(c *Compiler, column any, value string) string
	CompileJSONOverlaps(c *Compiler, column any, value string) string
	CompileJSONContainsKey(c *Compiler, column any) string
	CompileJSONLength(c *Compiler, column any, operator, value string) string
	CompileJSONValueCast(value string) string
	CompileVectorDistanceExpression(c *Compiler, column any) string
	SupportsVectorDistance() bool
	CompileGroups(c *Compiler, b *Builder, groups []any) string
	CompileHavings(c *Compiler, b *Builder) string
	CompileHaving(c *Compiler, b *Builder, h *Having) string
	CompileOrders(c *Compiler, b *Builder, orders []Order) string
	CompileRandom(seed string) string
	CompileLimit(c *Compiler, b *Builder, limit int) string
	CompileOffset(c *Compiler, b *Builder, offset int) string
	CompileGroupLimit(c *Compiler, b *Builder) string
	CompileRowNumber(c *Compiler, partition any, orders string) string
	CompileLock(c *Compiler, b *Builder, lock Lock) string
	NoKeyUpdateLock() any
	WrapUnion(sql string) string
	CompileExists(c *Compiler, b *Builder) string
	CompileExistsColumn(sql string) string

	// Writes.
	CompileInsert(c *Compiler, b *Builder, rows []Row) string
	CompileInsertOrIgnore(c *Compiler, b *Builder, rows []Row) string
	CompileInsertOrIgnoreReturning(c *Compiler, b *Builder, rows []Row, returning, uniqueBy []any) string
	CompileInsertGetID(c *Compiler, b *Builder, row Row, sequence string) string
	CompileInsertUsing(c *Compiler, b *Builder, columns []any, sql string) string
	CompileInsertOrIgnoreUsing(c *Compiler, b *Builder, columns []any, sql string) string
	CompileUpdate(c *Compiler, b *Builder, values []Pair) string
	CompileUpdateColumns(c *Compiler, b *Builder, values []Pair) string
	CompileUpdateWithoutJoins(c *Compiler, b *Builder, table, columns, where string) string
	CompileUpdateWithJoins(c *Compiler, b *Builder, table, columns, where string) string
	CompileUpdateFrom(c *Compiler, b *Builder, values []Pair) string
	PrepareBindingsForUpdate(c *Compiler, b *Builder, values []Pair) []any
	PrepareBindingsForUpdateFrom(c *Compiler, b *Builder, values []Pair) []any
	CompileUpsert(c *Compiler, b *Builder, rows []Row, uniqueBy []any, update []Pair) string
	CompileDelete(c *Compiler, b *Builder) string
	CompileDeleteWithoutJoins(c *Compiler, b *Builder, table, where string) string
	CompileDeleteWithJoins(c *Compiler, b *Builder, table, where string) string
	PrepareBindingsForDelete(c *Compiler, b *Builder) []any
	CompileTruncate(c *Compiler, b *Builder) []Statement
	CompileThreadCount() string
	SupportsSavepoints() bool
	CompileSavepoint(name string) string
	CompileSavepointRollBack(name string) string
}

// UnsupportedError reports a clause the grammar's database cannot run.
type UnsupportedError struct {
	Feature string
}

func (e *UnsupportedError) Error() string {
	return "query: this database engine does not support " + e.Feature
}

func unsupported(feature string) error { return &UnsupportedError{Feature: feature} }

// BaseGrammar is the shared grammar. Used alone it quotes identifiers with
// double quotes and supports no database-specific clauses.
type BaseGrammar struct{}

var _ Grammar = BaseGrammar{}

// --- identifiers ----------------------------------------------------------

// Wrap wraps a column name: "users.name" becomes "users"."name", "a as b"
// becomes "a" as "b", and JSON selectors go to WrapJSONSelector.
func (BaseGrammar) Wrap(c *Compiler, value any) string {
	if s, ok := expressionValue(c.G, value); ok {
		return s
	}
	v, ok := value.(string)
	if !ok {
		v = fmt.Sprint(value)
	}
	if containsFold(v, " as ") {
		segs := splitAs(v)
		return c.Wrap(segs[0]) + " as " + c.G.WrapValue(segs[1])
	}
	if strings.Contains(v, "->") {
		return c.G.WrapJSONSelector(c, v)
	}
	return wrapSegments(c, strings.Split(v, "."))
}

// WrapSegments wraps dot-separated segments; the first of several is a
// table and gets the prefix.
func WrapSegments(c *Compiler, segments []string) string { return wrapSegments(c, segments) }

func wrapSegments(c *Compiler, segments []string) string {
	if len(segments) == 1 {
		return c.G.WrapValue(segments[0])
	}
	var sb strings.Builder
	for i, s := range segments {
		if i > 0 {
			sb.WriteByte('.')
			sb.WriteString(c.G.WrapValue(s))
		} else {
			sb.WriteString(c.WrapTable(s))
		}
	}
	return sb.String()
}

// WrapTable wraps a table name and adds the table prefix (to the last
// segment of a schema-qualified name, and to an alias).
func (BaseGrammar) WrapTable(c *Compiler, table any) string {
	if s, ok := expressionValue(c.G, table); ok {
		return s
	}
	t, ok := table.(string)
	if !ok {
		t = fmt.Sprint(table)
	}
	if containsFold(t, " as ") {
		segs := splitAs(t)
		return c.WrapTable(segs[0]) + " as " + c.G.WrapValue(c.Prefix+segs[1])
	}
	if i := strings.LastIndexByte(t, '.'); i >= 0 {
		t = t[:i] + "." + c.Prefix + t[i+1:]
		parts := strings.Split(t, ".")
		for j, p := range parts {
			parts[j] = c.G.WrapValue(p)
		}
		return strings.Join(parts, ".")
	}
	return c.G.WrapValue(c.Prefix + t)
}

// WrapValue quotes one identifier with double quotes ("*" stays bare).
func (BaseGrammar) WrapValue(value string) string {
	if value == "*" {
		return value
	}
	return `"` + strings.ReplaceAll(value, `"`, `""`) + `"`
}

// WrapJSONSelector fails: the base grammar has no JSON support.
func (BaseGrammar) WrapJSONSelector(c *Compiler, value string) string {
	c.Fail(unsupported("JSON operations"))
	return value
}

// WrapJSONBooleanSelector wraps a JSON selector compared to a boolean.
func (BaseGrammar) WrapJSONBooleanSelector(c *Compiler, value string) string {
	return c.G.WrapJSONSelector(c, value)
}

// WrapJSONBooleanValue wraps a JSON boolean value.
func (BaseGrammar) WrapJSONBooleanValue(value string) string { return value }

// containsFold reports whether s contains sub, ignoring ASCII case.
func containsFold(s, sub string) bool { return indexFold(s, sub) >= 0 }

func indexFold(s, sub string) int {
	n := len(sub)
	for i := 0; i+n <= len(s); i++ {
		if strings.EqualFold(s[i:i+n], sub) {
			return i
		}
	}
	return -1
}

var asSplitter = regexp.MustCompile(`(?i)\s+as\s+`)

// splitAs splits "a as b" (any case, any whitespace) into its two parts.
func splitAs(v string) []string {
	segs := asSplitter.Split(v, -1)
	if len(segs) < 2 {
		segs = append(segs, "")
	}
	return segs
}

// IsJSONSelector reports whether value is a JSON selector (has "->").
func IsJSONSelector(value string) bool { return strings.Contains(value, "->") }

// QuoteString quotes a string literal.
func QuoteString(value string) string { return "'" + value + "'" }

// Escape quotes a value for embedding in SQL (for ToRawSQL).
func (g BaseGrammar) Escape(value any, binary bool) (string, error) {
	return escapeValue(value, binary, "1", "0", nil)
}

func escapeValue(value any, binary bool, t, f string, escapeBinary func([]byte) string) (string, error) {
	switch v := value.(type) {
	case nil:
		return "null", nil
	case bool:
		if v {
			return t, nil
		}
		return f, nil
	case int:
		return strconv.Itoa(v), nil
	case int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return fmt.Sprint(v), nil
	case float32:
		return strconv.FormatFloat(float64(v), 'G', -1, 32), nil
	case float64:
		return strconv.FormatFloat(v, 'G', -1, 64), nil
	case []byte:
		if escapeBinary == nil {
			return "", errors.New("query: the database connection does not support escaping binary values")
		}
		return escapeBinary(v), nil
	case Expression:
		return v.SQL, nil
	case fmt.Stringer:
		return escapeString(v.String(), binary, escapeBinary)
	case string:
		return escapeString(v, binary, escapeBinary)
	}
	return "", fmt.Errorf("query: the database connection does not support escaping %T values", value)
}

func escapeString(s string, binary bool, escapeBinary func([]byte) string) (string, error) {
	if binary {
		if escapeBinary == nil {
			return "", errors.New("query: the database connection does not support escaping binary values")
		}
		return escapeBinary([]byte(s)), nil
	}
	if strings.IndexByte(s, 0) >= 0 {
		return "", errors.New("query: strings with null bytes cannot be escaped; use the binary escape option")
	}
	if !utf8.ValidString(s) {
		return "", errors.New("query: strings with invalid UTF-8 byte sequences cannot be escaped")
	}
	return "'" + strings.ReplaceAll(s, "'", "''") + "'", nil
}

// DateFormat is the format of dates in raw SQL (PHP's Y-m-d H:i:s).
func (BaseGrammar) DateFormat() string { return "2006-01-02 15:04:05" }

// Operators returns the grammar's extra operators (none).
func (BaseGrammar) Operators() []string { return nil }

// BitwiseOperators returns the grammar's extra bitwise operators (none).
func (BaseGrammar) BitwiseOperators() []string { return nil }

// PrepareBindingForJSONContains JSON-encodes a whereJsonContains value.
func (BaseGrammar) PrepareBindingForJSONContains(value any) (any, error) {
	return jsonEncode(value)
}

// PrepareWhereLikeBinding returns the binding of a whereLike value.
func (BaseGrammar) PrepareWhereLikeBinding(value any, _ bool) any { return value }

// SubstituteBindingsIntoRawSQL replaces the placeholders of sql with the
// escaped bindings, skipping string literals (with backslash-escaped or
// doubled quotes) and the escaped operator ??.
func (BaseGrammar) SubstituteBindingsIntoRawSQL(c *Compiler, sql string, bindings []any) string {
	escaped := make([]string, len(bindings))
	for i, v := range bindings {
		if t, ok := v.(time.Time); ok {
			v = t.Format(c.G.DateFormat())
		}
		_, binary := v.([]byte)
		s, err := c.G.Escape(v, binary)
		if err != nil {
			c.Fail(err)
			s = "?"
		}
		escaped[i] = s
	}
	var sb strings.Builder
	idx := 0
	inString := false
	for i := 0; i < len(sql); i++ {
		ch := sql[i]
		if i+1 < len(sql) {
			pair := sql[i : i+2]
			if pair == `\'` || pair == "''" || pair == "??" {
				sb.WriteString(pair)
				i++
				continue
			}
		}
		switch {
		case ch == '\'':
			sb.WriteByte(ch)
			inString = !inString
		case ch == '?' && !inString:
			if idx < len(escaped) {
				sb.WriteString(escaped[idx])
				idx++
			} else {
				sb.WriteByte('?')
			}
		default:
			sb.WriteByte(ch)
		}
	}
	return sb.String()
}

// --- selects --------------------------------------------------------------

// The select components, in compile order.
const (
	compAggregate = iota
	compColumns
	compFrom
	compIndexHint
	compJoins
	compWheres
	compGroups
	compHavings
	compOrders
	compLimit
	compOffset
	compLock
	compCount
)

// CompileSelect compiles a select query.
func (BaseGrammar) CompileSelect(c *Compiler, b *Builder) string {
	q := &b.q
	if (len(q.Unions) > 0 || q.Havings != nil) && q.Aggregate != nil {
		return compileUnionAggregate(c, b)
	}
	if q.GroupLimit != nil {
		// Compiling moves the order bindings and clears the offset, so work
		// on a copy: compiling twice must give the same SQL. Bindings()
		// orders the original's bindings to match.
		cl := b.Clone()
		if cl.q.Columns == nil {
			cl.q.Columns = []any{"*"}
		}
		return c.G.CompileGroupLimit(c, cl)
	}
	original := q.Columns
	if q.Columns == nil {
		q.Columns = []any{"*"}
	}
	parts := compileComponents(c, b)
	sql := strings.TrimSpace(concatenate(parts[:]))
	if len(q.Unions) > 0 {
		sql = c.G.WrapUnion(sql) + " " + compileUnions(c, b)
	}
	q.Columns = original
	return sql
}

// CompileComponents compiles the select components of b, indexed in
// compile order (aggregate, columns, from, indexHint, joins, wheres,
// groups, havings, orders, limit, offset, lock).
func CompileComponents(c *Compiler, b *Builder) [12]string { return compileComponents(c, b) }

func compileComponents(c *Compiler, b *Builder) [compCount]string {
	var parts [compCount]string
	q := &b.q
	g := c.G
	if q.Aggregate != nil {
		parts[compAggregate] = g.CompileAggregate(c, b, q.Aggregate)
	}
	if q.Columns != nil {
		parts[compColumns] = g.CompileColumns(c, b, q.Columns)
	}
	if q.From != nil {
		parts[compFrom] = g.CompileFrom(c, b, q.From)
	}
	if q.IndexHint != nil {
		parts[compIndexHint] = g.CompileIndexHint(c, b, q.IndexHint)
	}
	if q.Joins != nil {
		parts[compJoins] = g.CompileJoins(c, b, q.Joins)
	}
	parts[compWheres] = g.CompileWheres(c, b)
	if q.Groups != nil {
		parts[compGroups] = g.CompileGroups(c, b, q.Groups)
	}
	if q.Havings != nil {
		parts[compHavings] = g.CompileHavings(c, b)
	}
	if q.Orders != nil {
		parts[compOrders] = g.CompileOrders(c, b, q.Orders)
	}
	if q.HasLimit {
		parts[compLimit] = g.CompileLimit(c, b, q.Limit)
	}
	if q.HasOffset {
		parts[compOffset] = g.CompileOffset(c, b, q.Offset)
	}
	if q.Lock.Set {
		parts[compLock] = g.CompileLock(c, b, q.Lock)
	}
	return parts
}

// concatenate joins the non-empty segments with spaces.
func concatenate(segments []string) string {
	n := 0
	for _, s := range segments {
		if s != "" {
			n += len(s) + 1
		}
	}
	var sb strings.Builder
	sb.Grow(n)
	for _, s := range segments {
		if s == "" {
			continue
		}
		if sb.Len() > 0 {
			sb.WriteByte(' ')
		}
		sb.WriteString(s)
	}
	return sb.String()
}

// CompileAggregate compiles "select fn(columns) as aggregate".
func (BaseGrammar) CompileAggregate(c *Compiler, b *Builder, agg *Aggregate) string {
	column := c.Columnize(agg.Columns)
	if b.q.DistinctOn != nil {
		column = "distinct " + c.Columnize(b.q.DistinctOn)
	} else if b.q.Distinct && column != "*" {
		column = "distinct " + column
	}
	return "select " + agg.Function + "(" + column + ") as " + c.Wrap("aggregate")
}

// CompileColumns compiles "select [distinct] columns".
func (BaseGrammar) CompileColumns(c *Compiler, b *Builder, columns []any) string {
	if b.q.Aggregate != nil {
		return ""
	}
	if b.q.Distinct {
		return "select distinct " + c.Columnize(columns)
	}
	return "select " + c.Columnize(columns)
}

// CompileFrom compiles "from table".
func (BaseGrammar) CompileFrom(c *Compiler, _ *Builder, table any) string {
	return "from " + c.WrapTable(table)
}

// CompileIndexHint compiles nothing: the base grammar ignores index hints.
func (BaseGrammar) CompileIndexHint(*Compiler, *Builder, *IndexHint) string { return "" }

// CompileJoins compiles the joins.
func (BaseGrammar) CompileJoins(c *Compiler, b *Builder, joins []*JoinClause) string {
	parts := make([]string, 0, len(joins))
	for _, j := range joins {
		table := c.WrapTable(j.join.table)
		tableAndNested := table
		if j.q.Joins != nil {
			tableAndNested = "(" + table + " " + c.G.CompileJoins(c, b, j.q.Joins) + ")"
		}
		if j.join.lateral {
			parts = append(parts, c.G.CompileJoinLateral(c, j, tableAndNested))
			continue
		}
		joinWord := " join"
		if j.join.typ == "straight_join" && c.G.SupportsStraightJoins(c) {
			joinWord = ""
		}
		parts = append(parts, strings.TrimSpace(j.join.typ+joinWord+" "+tableAndNested+" "+c.G.CompileWheres(c, j.Builder)))
	}
	return strings.Join(parts, " ")
}

// CompileJoinLateral fails: the base grammar has no lateral joins.
func (BaseGrammar) CompileJoinLateral(c *Compiler, _ *JoinClause, _ string) string {
	c.Fail(unsupported("lateral joins"))
	return ""
}

// SupportsStraightJoins fails: the base grammar has no straight joins.
func (BaseGrammar) SupportsStraightJoins(c *Compiler) bool {
	c.Fail(unsupported("straight joins"))
	return false
}

// CompileWheres compiles the where clause ("on" for join clauses).
func (BaseGrammar) CompileWheres(c *Compiler, b *Builder) string {
	if len(b.q.Wheres) == 0 {
		return ""
	}
	var sb strings.Builder
	for i := range b.q.Wheres {
		w := &b.q.Wheres[i]
		if i > 0 {
			sb.WriteByte(' ')
		}
		sb.WriteString(w.Boolean)
		sb.WriteByte(' ')
		sb.WriteString(c.G.CompileWhere(c, b, w))
	}
	conj := "where "
	if b.join != nil {
		conj = "on "
	}
	return conj + RemoveLeadingBoolean(sb.String())
}

// RemoveLeadingBoolean removes the first "and " or "or " (any case).
func RemoveLeadingBoolean(s string) string {
	for i := 0; i < len(s); i++ {
		if i+4 <= len(s) && strings.EqualFold(s[i:i+4], "and ") {
			return s[:i] + s[i+4:]
		}
		if i+3 <= len(s) && strings.EqualFold(s[i:i+3], "or ") {
			return s[:i] + s[i+3:]
		}
	}
	return s
}

// CompileWhere compiles one where clause, dispatching on its type.
func (BaseGrammar) CompileWhere(c *Compiler, b *Builder, w *Where) string {
	g := c.G
	switch w.Type {
	case WhereTypeBasic:
		return g.WhereBasic(c, b, w)
	case WhereTypeExpression:
		return c.Value(w.Column)
	case WhereTypeRaw:
		return c.Value(w.SQL)
	case WhereTypeColumn:
		return c.Wrap(w.First) + " " + strings.ReplaceAll(w.Operator, "?", "??") + " " + c.Wrap(w.Second)
	case WhereTypeJSONBoolean:
		return g.WrapJSONBooleanSelector(c, columnString(c, w.Column)) + " " + w.Operator + " " + g.WrapJSONBooleanValue(c.Parameter(w.Value))
	case WhereTypeBitwise:
		return g.WhereBitwise(c, b, w)
	case WhereTypeNullSafeEquals:
		return g.WhereNullSafeEquals(c, b, w)
	case WhereTypeBinary:
		return g.WhereBinary(c, b, w)
	case WhereTypeLike:
		return g.WhereLike(c, b, w)
	case WhereTypeIn:
		if len(w.Values) > 0 {
			return c.Wrap(w.Column) + " in (" + c.Parameterize(w.Values) + ")"
		}
		return "0 = 1"
	case WhereTypeNotIn:
		if len(w.Values) > 0 {
			return c.Wrap(w.Column) + " not in (" + c.Parameterize(w.Values) + ")"
		}
		return "1 = 1"
	case WhereTypeInRaw:
		if len(w.Values) > 0 {
			return c.Wrap(w.Column) + " in (" + joinInts(w.Values) + ")"
		}
		return "0 = 1"
	case WhereTypeNotInRaw:
		if len(w.Values) > 0 {
			return c.Wrap(w.Column) + " not in (" + joinInts(w.Values) + ")"
		}
		return "1 = 1"
	case WhereTypeNull:
		return g.WhereNull(c, b, w)
	case WhereTypeNotNull:
		return g.WhereNotNull(c, b, w)
	case WhereTypeBetween:
		return c.Wrap(w.Column) + " " + between(w.Not) + " " + c.Parameter(first(w.Values)) + " and " + c.Parameter(last(w.Values))
	case WhereTypeBetweenColumns:
		return c.Wrap(w.Column) + " " + between(w.Not) + " " + c.Wrap(first(w.Values)) + " and " + c.Wrap(last(w.Values))
	case WhereTypeValueBetween:
		return c.Parameter(w.Value) + " " + between(w.Not) + " " + c.Wrap(first(w.Columns)) + " and " + c.Wrap(last(w.Columns))
	case WhereTypeDate:
		return g.WhereDate(c, b, w)
	case WhereTypeTime:
		return g.WhereTime(c, b, w)
	case WhereTypeDay:
		return g.WhereDay(c, b, w)
	case WhereTypeMonth:
		return g.WhereMonth(c, b, w)
	case WhereTypeYear:
		return g.WhereYear(c, b, w)
	case WhereTypeNested:
		offset := 6
		if w.Query.join != nil {
			offset = 3
		}
		s := g.CompileWheres(c, w.Query)
		if len(s) < offset {
			return "()"
		}
		return "(" + s[offset:] + ")"
	case WhereTypeSub:
		return c.Wrap(w.Column) + " " + w.Operator + " (" + g.CompileSelect(c, w.Query) + ")"
	case WhereTypeExists:
		return "exists (" + g.CompileSelect(c, w.Query) + ")"
	case WhereTypeNotExists:
		return "not exists (" + g.CompileSelect(c, w.Query) + ")"
	case WhereTypeRowValues:
		return "(" + c.Columnize(w.Columns) + ") " + w.Operator + " (" + c.Parameterize(w.Values) + ")"
	case WhereTypeJSONContains:
		return not(w.Not) + g.CompileJSONContains(c, w.Column, c.Parameter(w.Value))
	case WhereTypeJSONOverlaps:
		return not(w.Not) + g.CompileJSONOverlaps(c, w.Column, c.Parameter(w.Value))
	case WhereTypeJSONContainsKey:
		return not(w.Not) + g.CompileJSONContainsKey(c, w.Column)
	case WhereTypeJSONLength:
		return g.CompileJSONLength(c, w.Column, w.Operator, c.Parameter(w.Value))
	case WhereTypeFullText:
		return g.WhereFullText(c, b, w)
	}
	c.Fail(fmt.Errorf("query: unknown where type %q", w.Type))
	return ""
}

func columnString(c *Compiler, v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return c.Value(v)
}

func joinInts(vs []any) string {
	var sb strings.Builder
	for i, v := range vs {
		if i > 0 {
			sb.WriteString(", ")
		}
		sb.WriteString(strconv.FormatInt(toInt64(v), 10))
	}
	return sb.String()
}

func between(not bool) string {
	if not {
		return "not between"
	}
	return "between"
}

func not(n bool) string {
	if n {
		return "not "
	}
	return ""
}

func first(vs []any) any {
	if len(vs) == 0 {
		return nil
	}
	return vs[0]
}

func last(vs []any) any {
	if len(vs) == 0 {
		return nil
	}
	return vs[len(vs)-1]
}

// WhereBasic compiles "column op ?". A "?" in the operator is doubled so
// that it survives placeholder rewriting.
func (BaseGrammar) WhereBasic(c *Compiler, _ *Builder, w *Where) string {
	return c.Wrap(w.Column) + " " + strings.ReplaceAll(w.Operator, "?", "??") + " " + c.Parameter(w.Value)
}

// WhereBitwise compiles a bitwise comparison like a basic one.
func (BaseGrammar) WhereBitwise(c *Compiler, b *Builder, w *Where) string {
	return c.G.WhereBasic(c, b, w)
}

// WhereLike compiles a case-insensitive like; case-sensitive likes are
// unsupported.
func (BaseGrammar) WhereLike(c *Compiler, b *Builder, w *Where) string {
	if w.CaseSensitive {
		c.Fail(unsupported("case sensitive like operations"))
		return ""
	}
	cp := *w
	cp.Operator = "like"
	if w.Not {
		cp.Operator = "not like"
	}
	return c.G.WhereBasic(c, b, &cp)
}

// WhereBinary fails: the base grammar has no binary comparisons.
func (BaseGrammar) WhereBinary(c *Compiler, _ *Builder, _ *Where) string {
	c.Fail(unsupported("binary comparison operations"))
	return ""
}

// WhereNullSafeEquals compiles "column is not distinct from ?".
func (BaseGrammar) WhereNullSafeEquals(c *Compiler, _ *Builder, w *Where) string {
	return c.Wrap(w.Column) + " is not distinct from " + c.Parameter(w.Value)
}

// WhereNull compiles "column is null".
func (BaseGrammar) WhereNull(c *Compiler, _ *Builder, w *Where) string {
	return c.Wrap(w.Column) + " is null"
}

// WhereNotNull compiles "column is not null".
func (BaseGrammar) WhereNotNull(c *Compiler, _ *Builder, w *Where) string {
	return c.Wrap(w.Column) + " is not null"
}

// WhereDate compiles a date comparison.
func (BaseGrammar) WhereDate(c *Compiler, b *Builder, w *Where) string {
	return c.G.DateBasedWhere(c, "date", b, w)
}

// WhereTime compiles a time comparison.
func (BaseGrammar) WhereTime(c *Compiler, b *Builder, w *Where) string {
	return c.G.DateBasedWhere(c, "time", b, w)
}

// WhereDay compiles a day comparison.
func (BaseGrammar) WhereDay(c *Compiler, b *Builder, w *Where) string {
	return c.G.DateBasedWhere(c, "day", b, w)
}

// WhereMonth compiles a month comparison.
func (BaseGrammar) WhereMonth(c *Compiler, b *Builder, w *Where) string {
	return c.G.DateBasedWhere(c, "month", b, w)
}

// WhereYear compiles a year comparison.
func (BaseGrammar) WhereYear(c *Compiler, b *Builder, w *Where) string {
	return c.G.DateBasedWhere(c, "year", b, w)
}

// DateBasedWhere compiles "type(column) op ?".
func (BaseGrammar) DateBasedWhere(c *Compiler, typ string, _ *Builder, w *Where) string {
	return typ + "(" + c.Wrap(w.Column) + ") " + w.Operator + " " + c.Parameter(w.Value)
}

// WhereFullText fails: the base grammar has no full text search.
func (BaseGrammar) WhereFullText(c *Compiler, _ *Builder, _ *Where) string {
	c.Fail(unsupported("fulltext search operations"))
	return ""
}

// CompileJSONContains fails in the base grammar.
func (BaseGrammar) CompileJSONContains(c *Compiler, _ any, _ string) string {
	c.Fail(unsupported("JSON contains operations"))
	return ""
}

// CompileJSONOverlaps fails in the base grammar.
func (BaseGrammar) CompileJSONOverlaps(c *Compiler, _ any, _ string) string {
	c.Fail(unsupported("JSON overlaps operations"))
	return ""
}

// CompileJSONContainsKey fails in the base grammar.
func (BaseGrammar) CompileJSONContainsKey(c *Compiler, _ any) string {
	c.Fail(unsupported("JSON contains key operations"))
	return ""
}

// CompileJSONLength fails in the base grammar.
func (BaseGrammar) CompileJSONLength(c *Compiler, _ any, _, _ string) string {
	c.Fail(unsupported("JSON length operations"))
	return ""
}

// CompileJSONValueCast returns value unchanged.
func (BaseGrammar) CompileJSONValueCast(value string) string { return value }

// CompileVectorDistanceExpression fails in the base grammar.
func (BaseGrammar) CompileVectorDistanceExpression(c *Compiler, _ any) string {
	c.Fail(ErrVectorsUnsupported)
	return ""
}

// SupportsVectorDistance reports false.
func (BaseGrammar) SupportsVectorDistance() bool { return false }

// CompileGroups compiles "group by columns".
func (BaseGrammar) CompileGroups(c *Compiler, _ *Builder, groups []any) string {
	return "group by " + c.Columnize(groups)
}

// CompileHavings compiles the having clause.
func (BaseGrammar) CompileHavings(c *Compiler, b *Builder) string {
	var sb strings.Builder
	for i := range b.q.Havings {
		h := &b.q.Havings[i]
		if i > 0 {
			sb.WriteByte(' ')
		}
		sb.WriteString(h.Boolean)
		sb.WriteByte(' ')
		sb.WriteString(c.G.CompileHaving(c, b, h))
	}
	return "having " + RemoveLeadingBoolean(sb.String())
}

// CompileHaving compiles one having clause.
func (BaseGrammar) CompileHaving(c *Compiler, b *Builder, h *Having) string {
	switch h.Type {
	case HavingTypeRaw:
		return h.SQL
	case HavingTypeBetween:
		return c.Wrap(h.Column) + " " + between(h.Not) + " " + c.Parameter(first(h.Values)) + " and " + c.Parameter(last(h.Values))
	case HavingTypeNull:
		return c.Wrap(h.Column) + " is null"
	case HavingTypeNotNull:
		return c.Wrap(h.Column) + " is not null"
	case HavingTypeExpression:
		return c.Value(h.Column)
	case HavingTypeNested:
		s := c.G.CompileHavings(c, h.Query)
		if len(s) < 7 {
			return "()"
		}
		return "(" + s[7:] + ")"
	}
	return c.Wrap(h.Column) + " " + h.Operator + " " + c.Parameter(h.Value)
}

// CompileOrders compiles "order by ...".
func (BaseGrammar) CompileOrders(c *Compiler, _ *Builder, orders []Order) string {
	if len(orders) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("order by ")
	for i := range orders {
		if i > 0 {
			sb.WriteString(", ")
		}
		sb.WriteString(compileOrder(c, &orders[i]))
	}
	return sb.String()
}

func compileOrder(c *Compiler, o *Order) string {
	if o.SQL != nil {
		return c.Value(o.SQL)
	}
	if o.InOrderOf {
		column := c.Wrap(o.Column)
		var sb strings.Builder
		sb.WriteString("case ")
		for i, v := range o.Values {
			sb.WriteString("when " + column + " = " + c.Parameter(v) + " then " + strconv.Itoa(i) + " ")
		}
		sb.WriteString("else " + strconv.Itoa(len(o.Values)) + " end")
		return sb.String()
	}
	return c.Wrap(o.Column) + " " + o.Direction
}

// CompileRandom compiles a random order.
func (BaseGrammar) CompileRandom(string) string { return "RANDOM()" }

// CompileLimit compiles "limit n".
func (BaseGrammar) CompileLimit(_ *Compiler, _ *Builder, limit int) string {
	return "limit " + strconv.Itoa(limit)
}

// CompileOffset compiles "offset n".
func (BaseGrammar) CompileOffset(_ *Compiler, _ *Builder, offset int) string {
	return "offset " + strconv.Itoa(offset)
}

// CompileGroupLimit compiles a per-group limit with row_number().
func (BaseGrammar) CompileGroupLimit(c *Compiler, b *Builder) string {
	b.bindings[BindingSelect] = append(b.bindings[BindingSelect], b.bindings[BindingOrder]...)
	b.bindings[BindingOrder] = nil
	limit := b.q.GroupLimit.Value
	offset, hasOffset := b.q.Offset, b.q.HasOffset
	if hasOffset {
		limit += offset
		b.q.Offset, b.q.HasOffset = 0, false
	}
	parts := compileComponents(c, b)
	parts[compColumns] += c.G.CompileRowNumber(c, b.q.GroupLimit.Column, parts[compOrders])
	parts[compOrders] = ""
	table := c.Wrap("laravel_table")
	row := c.Wrap("laravel_row")
	sql := "select * from (" + concatenate(parts[:]) + ") as " + table + " where " + row + " <= " + strconv.Itoa(limit)
	if hasOffset {
		sql += " and " + row + " > " + strconv.Itoa(offset)
	}
	return sql + " order by " + row
}

// CompileRowNumber compiles ", row_number() over (...) as laravel_row".
func (BaseGrammar) CompileRowNumber(c *Compiler, partition any, orders string) string {
	over := strings.TrimSpace("partition by " + c.Wrap(partition) + " " + orders)
	return ", row_number() over (" + over + ") as " + c.Wrap("laravel_row")
}

// CompileLock compiles a raw lock string; boolean locks compile to nothing.
func (BaseGrammar) CompileLock(_ *Compiler, _ *Builder, lock Lock) string {
	if lock.IsRaw {
		return lock.Raw
	}
	return ""
}

// NoKeyUpdateLock returns the lock used by LockForNoKeyUpdate (a plain
// update lock).
func (BaseGrammar) NoKeyUpdateLock() any { return true }

func compileUnions(c *Compiler, b *Builder) string {
	var sb strings.Builder
	for _, u := range b.q.Unions {
		if u.All {
			sb.WriteString(" union all ")
		} else {
			sb.WriteString(" union ")
		}
		u.Query.ApplyBeforeQueryCallbacks()
		uc := &Compiler{G: u.Query.grammar, Prefix: u.Query.prefix()}
		sql := u.Query.grammar.CompileSelect(uc, u.Query)
		c.Fail(uc.err)
		sb.WriteString(c.G.WrapUnion(sql))
	}
	if len(b.q.UnionOrders) > 0 {
		sb.WriteString(" " + c.G.CompileOrders(c, b, b.q.UnionOrders))
	}
	if b.q.HasUnionLim {
		sb.WriteString(" " + c.G.CompileLimit(c, b, b.q.UnionLimit))
	}
	if b.q.HasUnionOff {
		sb.WriteString(" " + c.G.CompileOffset(c, b, b.q.UnionOffset))
	}
	return strings.TrimLeft(sb.String(), " \t\n\r\x00\x0B")
}

// WrapUnion wraps a union member in parentheses.
func (BaseGrammar) WrapUnion(sql string) string { return "(" + sql + ")" }

func compileUnionAggregate(c *Compiler, b *Builder) string {
	sql := c.G.CompileAggregate(c, b, b.q.Aggregate)
	b.q.Aggregate = nil
	return sql + " from (" + c.G.CompileSelect(c, b) + ") as " + c.WrapTable("temp_table")
}

// CompileExists compiles "select exists(select ...) as exists".
func (BaseGrammar) CompileExists(c *Compiler, b *Builder) string {
	return "select exists(" + c.G.CompileSelect(c, b) + ") as " + c.Wrap("exists")
}

// CompileExistsColumn compiles an exists subquery used as a column.
func (BaseGrammar) CompileExistsColumn(sql string) string { return "exists(" + sql + ")" }

// --- writes -----------------------------------------------------------------

// CompileInsert compiles a (batch) insert.
func (BaseGrammar) CompileInsert(c *Compiler, b *Builder, rows []Row) string {
	table := c.WrapTable(b.q.From)
	if len(rows) == 0 || len(rows[0]) == 0 {
		return "insert into " + table + " default values"
	}
	cols := make([]any, len(rows[0]))
	for i, p := range rows[0] {
		cols[i] = p.Column
	}
	var sb strings.Builder
	sb.WriteString("insert into " + table + " (" + c.Columnize(cols) + ") values ")
	for i, row := range rows {
		if i > 0 {
			sb.WriteString(", ")
		}
		sb.WriteByte('(')
		for j, p := range row {
			if j > 0 {
				sb.WriteString(", ")
			}
			sb.WriteString(c.Parameter(p.Value))
		}
		sb.WriteByte(')')
	}
	return sb.String()
}

// CompileInsertOrIgnore fails in the base grammar.
func (BaseGrammar) CompileInsertOrIgnore(c *Compiler, _ *Builder, _ []Row) string {
	c.Fail(unsupported("inserting while ignoring errors"))
	return ""
}

// CompileInsertOrIgnoreReturning fails in the base grammar.
func (BaseGrammar) CompileInsertOrIgnoreReturning(c *Compiler, _ *Builder, _ []Row, _, _ []any) string {
	c.Fail(unsupported("insert or ignore with returning"))
	return ""
}

// CompileInsertGetID compiles an insert whose id is read back.
func (BaseGrammar) CompileInsertGetID(c *Compiler, b *Builder, row Row, _ string) string {
	return c.G.CompileInsert(c, b, []Row{row})
}

// CompileInsertUsing compiles "insert into table (columns) select ...".
func (BaseGrammar) CompileInsertUsing(c *Compiler, b *Builder, columns []any, sql string) string {
	table := c.WrapTable(b.q.From)
	if len(columns) == 0 || (len(columns) == 1 && columns[0] == "*") {
		return "insert into " + table + " " + sql
	}
	return "insert into " + table + " (" + c.Columnize(columns) + ") " + sql
}

// CompileInsertOrIgnoreUsing fails in the base grammar.
func (BaseGrammar) CompileInsertOrIgnoreUsing(c *Compiler, _ *Builder, _ []any, _ string) string {
	c.Fail(unsupported("inserting while ignoring errors"))
	return ""
}

// CompileUpdate compiles an update.
func (BaseGrammar) CompileUpdate(c *Compiler, b *Builder, values []Pair) string {
	table := c.WrapTable(b.q.From)
	columns := c.G.CompileUpdateColumns(c, b, values)
	where := c.G.CompileWheres(c, b)
	if b.q.Joins != nil {
		return strings.TrimSpace(c.G.CompileUpdateWithJoins(c, b, table, columns, where))
	}
	return strings.TrimSpace(c.G.CompileUpdateWithoutJoins(c, b, table, columns, where))
}

// CompileUpdateColumns compiles "column = ?, ...".
func (BaseGrammar) CompileUpdateColumns(c *Compiler, _ *Builder, values []Pair) string {
	var sb strings.Builder
	for i, p := range values {
		if i > 0 {
			sb.WriteString(", ")
		}
		sb.WriteString(c.Wrap(p.Column) + " = " + c.Parameter(p.Value))
	}
	return sb.String()
}

// CompileUpdateWithoutJoins compiles "update table set columns where".
func (BaseGrammar) CompileUpdateWithoutJoins(_ *Compiler, _ *Builder, table, columns, where string) string {
	return "update " + table + " set " + columns + " " + where
}

// CompileUpdateWithJoins compiles "update table joins set columns where".
func (BaseGrammar) CompileUpdateWithJoins(c *Compiler, b *Builder, table, columns, where string) string {
	return "update " + table + " " + c.G.CompileJoins(c, b, b.q.Joins) + " set " + columns + " " + where
}

// CompileUpdateFrom fails in the base grammar.
func (BaseGrammar) CompileUpdateFrom(c *Compiler, _ *Builder, _ []Pair) string {
	c.Fail(unsupported("the updateFrom method"))
	return ""
}

// PrepareBindingsForUpdate orders the bindings of an update: join
// bindings, the values, then the other bindings except select.
func (BaseGrammar) PrepareBindingsForUpdate(_ *Compiler, b *Builder, values []Pair) []any {
	out := append([]any{}, b.bindings[BindingJoin]...)
	for _, p := range values {
		out = appendFlat(out, p.Value)
	}
	for t := BindingFrom; t < bindingTypes; t++ {
		if t == BindingJoin {
			continue
		}
		out = append(out, b.bindings[t]...)
	}
	return out
}

// PrepareBindingsForUpdateFrom fails in the base grammar.
func (BaseGrammar) PrepareBindingsForUpdateFrom(c *Compiler, _ *Builder, _ []Pair) []any {
	c.Fail(unsupported("the updateFrom method"))
	return nil
}

// appendFlat appends v, expanding binding lists and slices.
func appendFlat(out []any, v any) []any {
	switch x := v.(type) {
	case BindingList:
		for _, e := range x {
			out = appendFlat(out, e)
		}
		return out
	case []byte:
		return append(out, v)
	}
	if vs, ok := toAnySlice(v); ok {
		for _, e := range vs {
			out = appendFlat(out, e)
		}
		return out
	}
	return append(out, v)
}

// CompileUpsert fails in the base grammar.
func (BaseGrammar) CompileUpsert(c *Compiler, _ *Builder, _ []Row, _ []any, _ []Pair) string {
	c.Fail(unsupported("upserts"))
	return ""
}

// CompileDelete compiles a delete.
func (BaseGrammar) CompileDelete(c *Compiler, b *Builder) string {
	table := c.WrapTable(b.q.From)
	where := c.G.CompileWheres(c, b)
	if b.q.Joins != nil {
		return strings.TrimSpace(c.G.CompileDeleteWithJoins(c, b, table, where))
	}
	return strings.TrimSpace(c.G.CompileDeleteWithoutJoins(c, b, table, where))
}

// CompileDeleteWithoutJoins compiles "delete from table where".
func (BaseGrammar) CompileDeleteWithoutJoins(_ *Compiler, _ *Builder, table, where string) string {
	return "delete from " + table + " " + where
}

// CompileDeleteWithJoins compiles "delete alias from table joins where".
func (BaseGrammar) CompileDeleteWithJoins(c *Compiler, b *Builder, table, where string) string {
	alias := table
	if i := strings.LastIndex(table, " as "); i >= 0 {
		alias = table[i+4:]
	}
	return "delete " + alias + " from " + table + " " + c.G.CompileJoins(c, b, b.q.Joins) + " " + where
}

// PrepareBindingsForDelete returns every binding except select.
func (BaseGrammar) PrepareBindingsForDelete(_ *Compiler, b *Builder) []any {
	var out []any
	for t := BindingFrom; t < bindingTypes; t++ {
		out = append(out, b.bindings[t]...)
	}
	return out
}

// CompileTruncate compiles "truncate table".
func (BaseGrammar) CompileTruncate(c *Compiler, b *Builder) []Statement {
	return []Statement{{SQL: "truncate table " + c.WrapTable(b.q.From)}}
}

// CompileThreadCount returns "": the base grammar cannot count
// connections.
func (BaseGrammar) CompileThreadCount() string { return "" }

// SupportsSavepoints reports true.
func (BaseGrammar) SupportsSavepoints() bool { return true }

// CompileSavepoint compiles "SAVEPOINT name".
func (BaseGrammar) CompileSavepoint(name string) string { return "SAVEPOINT " + name }

// CompileSavepointRollBack compiles "ROLLBACK TO SAVEPOINT name".
func (BaseGrammar) CompileSavepointRollBack(name string) string {
	return "ROLLBACK TO SAVEPOINT " + name
}

// --- JSON paths (shared by MySQL, MariaDB and SQLite) -----------------------

// WrapJSONFieldAndPath splits a JSON selector into the wrapped field and
// the ", '$."path"'" suffix.
func WrapJSONFieldAndPath(c *Compiler, column string) (field, path string) {
	parts := strings.SplitN(column, "->", 2)
	field = c.Wrap(parts[0])
	if len(parts) > 1 {
		path = ", " + WrapJSONPath(parts[1], "->")
	}
	return field, path
}

var jsonQuoteEscape = regexp.MustCompile(`(\\+)?'`)

// WrapJSONPath compiles a JSON path ('$."a"."b"[0]').
func WrapJSONPath(value, delimiter string) string {
	value = jsonQuoteEscape.ReplaceAllString(value, "''")
	segs := strings.Split(value, delimiter)
	for i, s := range segs {
		segs[i] = wrapJSONPathSegment(s)
	}
	p := strings.Join(segs, ".")
	if strings.HasPrefix(p, "[") {
		return "'$" + p + "'"
	}
	return "'$." + p + "'"
}

var jsonArrayKeys = regexp.MustCompile(`(\[[^\]]+\])+$`)

func wrapJSONPathSegment(segment string) string {
	if m := jsonArrayKeys.FindString(segment); m != "" {
		key := beforeLast(segment, m)
		if key != "" {
			return `"` + key + `"` + m
		}
		return m
	}
	return `"` + segment + `"`
}

func beforeLast(subject, search string) string {
	if i := strings.LastIndex(subject, search); i >= 0 {
		return subject[:i]
	}
	return subject
}
