package query

import (
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/samehelhawary/golara-framework/database"
)

func init() {
	RegisterGrammar("mysql", MySQLGrammar{}, MySQLProcessor{})
}

// MySQLGrammar compiles queries for MySQL.
type MySQLGrammar struct {
	BaseGrammar
}

var _ Grammar = MySQLGrammar{}

var mysqlOperators = []string{"sounds like"}

// ServerVersioner is implemented by connections that report the database
// server version. The MySQL grammar uses it to pick the group limit form
// of MySQL before 8.0.11.
type ServerVersioner interface {
	ServerVersion() string
}

// configurer is implemented by connections that expose their
// configuration (*database.Connection does).
type configurer interface {
	Config() database.ConnectionConfig
}

// Operators returns the MySQL operators ("sounds like").
func (MySQLGrammar) Operators() []string { return mysqlOperators }

// Escape quotes a value for embedding in SQL the way MySQL's quoting does:
// strings escape quotes and control characters with backslashes, booleans
// are 1/0 and binary values are x'hex' literals.
func (MySQLGrammar) Escape(value any, binary bool) (string, error) {
	var (
		s     string
		isStr bool
	)
	switch v := value.(type) {
	case Expression:
		return v.SQL, nil
	case string:
		s, isStr = v, true
	case fmt.Stringer:
		s, isStr = v.String(), true
	}
	if isStr && !binary {
		if _, err := escapeString(s, false, nil); err != nil {
			return "", err
		}
		return mysqlQuote(s), nil
	}
	return escapeValue(value, binary, "1", "0", func(b []byte) string {
		return "x'" + hex.EncodeToString(b) + "'"
	})
}

// mysqlQuote quotes s like mysql_real_escape_string.
func mysqlQuote(s string) string {
	var sb strings.Builder
	sb.Grow(len(s) + 2)
	sb.WriteByte('\'')
	for i := 0; i < len(s); i++ {
		switch ch := s[i]; ch {
		case 0:
			sb.WriteString(`\0`)
		case '\n':
			sb.WriteString(`\n`)
		case '\r':
			sb.WriteString(`\r`)
		case '\\':
			sb.WriteString(`\\`)
		case '\'':
			sb.WriteString(`\'`)
		case '"':
			sb.WriteString(`\"`)
		case 0x1a:
			sb.WriteString(`\Z`)
		default:
			sb.WriteByte(ch)
		}
	}
	sb.WriteByte('\'')
	return sb.String()
}

// CompileSelect compiles a select, adding the MAX_EXECUTION_TIME optimizer
// hint when the query has a timeout.
func (g MySQLGrammar) CompileSelect(c *Compiler, b *Builder) string {
	sql := g.BaseGrammar.CompileSelect(c, b)
	if b.q.Timeout <= 0 {
		return sql
	}
	if len(sql) < 6 || !strings.EqualFold(sql[:6], "select") || (len(sql) > 6 && isWordByte(sql[6])) {
		return sql
	}
	return "select /*+ MAX_EXECUTION_TIME(" + strconv.Itoa(b.q.Timeout*1000) + ") */" + sql[6:]
}

func isWordByte(ch byte) bool {
	return ch == '_' || ch >= '0' && ch <= '9' || ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z'
}

// WhereBinary compiles "column = binary ?" (or "!= binary").
func (MySQLGrammar) WhereBinary(c *Compiler, b *Builder, w *Where) string {
	cp := *w
	cp.Operator = "= binary"
	if w.Not {
		cp.Operator = "!= binary"
	}
	return c.G.WhereBasic(c, b, &cp)
}

// WhereLike compiles like, or "like binary" when case sensitive.
func (MySQLGrammar) WhereLike(c *Compiler, b *Builder, w *Where) string {
	cp := *w
	cp.Operator = not(w.Not) + "like"
	if w.CaseSensitive {
		cp.Operator += " binary"
	}
	return c.G.WhereBasic(c, b, &cp)
}

// WhereNullSafeEquals compiles "column <=> ?".
func (MySQLGrammar) WhereNullSafeEquals(c *Compiler, _ *Builder, w *Where) string {
	return c.Wrap(w.Column) + " <=> " + c.Parameter(w.Value)
}

// WhereNull treats a JSON null like a missing JSON key.
func (g MySQLGrammar) WhereNull(c *Compiler, b *Builder, w *Where) string {
	if column := columnString(c, w.Column); IsJSONSelector(column) {
		field, path := WrapJSONFieldAndPath(c, column)
		return "(json_extract(" + field + path + ") is null OR json_type(json_extract(" + field + path + ")) = json_type('null'))"
	}
	return g.BaseGrammar.WhereNull(c, b, w)
}

// WhereNotNull excludes JSON nulls as well as missing JSON keys.
func (g MySQLGrammar) WhereNotNull(c *Compiler, b *Builder, w *Where) string {
	if column := columnString(c, w.Column); IsJSONSelector(column) {
		field, path := WrapJSONFieldAndPath(c, column)
		return "(json_extract(" + field + path + ") is not null AND json_type(json_extract(" + field + path + ")) != json_type('null'))"
	}
	return g.BaseGrammar.WhereNotNull(c, b, w)
}

// WhereFullText compiles "match (columns) against (? in ... mode)".
func (MySQLGrammar) WhereFullText(c *Compiler, _ *Builder, w *Where) string {
	mode := " in natural language mode"
	if w.Options.Mode == "boolean" {
		mode = " in boolean mode"
	}
	expanded := ""
	if w.Options.Expanded && w.Options.Mode != "boolean" {
		expanded = " with query expansion"
	}
	return "match (" + c.Columnize(w.Columns) + ") against (" + c.Parameter(w.Value) + mode + expanded + ")"
}

var mysqlIndexName = regexp.MustCompile(`^[a-zA-Z0-9_$]+$`)

// ErrInvalidIndexName is recorded when an index hint names an index with
// characters other than letters, digits, "_" and "$".
var ErrInvalidIndexName = errors.New("query: index name contains invalid characters")

// CompileIndexHint compiles "use index", "force index" or "ignore index".
func (MySQLGrammar) CompileIndexHint(c *Compiler, _ *Builder, hint *IndexHint) string {
	for _, i := range strings.Split(hint.Index, ",") {
		if !mysqlIndexName.MatchString(strings.TrimSpace(i)) {
			c.Fail(ErrInvalidIndexName)
			return ""
		}
	}
	switch hint.Type {
	case "hint":
		return "use index (" + hint.Index + ")"
	case "force":
		return "force index (" + hint.Index + ")"
	}
	return "ignore index (" + hint.Index + ")"
}

// UseLegacyGroupLimit reports whether the connection is MySQL older than
// 8.0.11, which has no window functions. It is false unless the
// connection implements ServerVersioner.
func (MySQLGrammar) UseLegacyGroupLimit(b *Builder) bool {
	v, ok := b.conn.(ServerVersioner)
	if !ok {
		return false
	}
	version := v.ServerVersion()
	if strings.Contains(version, "MariaDB") {
		return false
	}
	return compareVersions(version, "8.0.11") < 0
}

// compareVersions compares the leading dotted numbers of two versions.
func compareVersions(a, b string) int {
	pa, pb := versionParts(a), versionParts(b)
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var x, y int
		if i < len(pa) {
			x = pa[i]
		}
		if i < len(pb) {
			y = pb[i]
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}

func versionParts(v string) []int {
	var out []int
	for _, p := range strings.Split(v, ".") {
		end := 0
		for end < len(p) && p[end] >= '0' && p[end] <= '9' {
			end++
		}
		if end == 0 {
			break
		}
		n, _ := strconv.Atoi(p[:end])
		out = append(out, n)
		if end < len(p) {
			break
		}
	}
	return out
}

// CompileGroupLimit uses user variables on MySQL before 8.0.11 and
// row_number() otherwise.
func (g MySQLGrammar) CompileGroupLimit(c *Compiler, b *Builder) string {
	if l, ok := c.G.(interface{ UseLegacyGroupLimit(*Builder) bool }); ok && l.UseLegacyGroupLimit(b) {
		return compileLegacyGroupLimit(c, b)
	}
	return g.BaseGrammar.CompileGroupLimit(c, b)
}

// compileLegacyGroupLimit numbers the rows of each group with user
// variables (MySQL before 8.0.11).
func compileLegacyGroupLimit(c *Compiler, b *Builder) string {
	limit := b.q.GroupLimit.Value
	offset, hasOffset := b.q.Offset, b.q.HasOffset
	if hasOffset {
		limit += offset
		b.q.Offset, b.q.HasOffset = 0, false
	}
	columnName := columnString(c, b.q.GroupLimit.Column)
	if i := strings.LastIndexByte(columnName, '.'); i >= 0 {
		columnName = columnName[i+1:]
	}
	column := c.Wrap(columnName)
	partition := ", @laravel_row := if(@laravel_group = " + column + ", @laravel_row + 1, 1) as `laravel_row`" +
		", @laravel_group := " + column
	b.q.Orders = append([]Order{{Column: b.q.GroupLimit.Column, Direction: "asc"}}, b.q.Orders...)
	parts := compileComponents(c, b)
	from := "(select @laravel_row := 0, @laravel_group := 0) as `laravel_vars`, (" + concatenate(parts[:]) + ") as `laravel_table`"
	sql := "select `laravel_table`.*" + partition + " from " + from + " having `laravel_row` <= " + strconv.Itoa(limit)
	if hasOffset {
		sql += " and `laravel_row` > " + strconv.Itoa(offset)
	}
	return sql + " order by `laravel_row`"
}

// CompileInsert compiles an insert; no values give "() values ()".
func (g MySQLGrammar) CompileInsert(c *Compiler, b *Builder, rows []Row) string {
	if len(rows) == 0 || len(rows[0]) == 0 {
		n := max(len(rows), 1)
		return "insert into " + c.WrapTable(b.q.From) + " () values " + strings.Repeat("(), ", n-1) + "()"
	}
	return g.BaseGrammar.CompileInsert(c, b, rows)
}

// CompileInsertOrIgnore compiles "insert ignore into ...".
func (MySQLGrammar) CompileInsertOrIgnore(c *Compiler, b *Builder, rows []Row) string {
	return strings.Replace(c.G.CompileInsert(c, b, rows), "insert", "insert ignore", 1)
}

// CompileInsertOrIgnoreUsing compiles "insert ignore into ... select".
func (MySQLGrammar) CompileInsertOrIgnoreUsing(c *Compiler, b *Builder, columns []any, sql string) string {
	return strings.Replace(c.G.CompileInsertUsing(c, b, columns, sql), "insert", "insert ignore", 1)
}

// CompileJSONContains compiles "json_contains(field, value[, path])".
func (MySQLGrammar) CompileJSONContains(c *Compiler, column any, value string) string {
	field, path := WrapJSONFieldAndPath(c, columnString(c, column))
	return "json_contains(" + field + ", " + value + path + ")"
}

// CompileJSONOverlaps compiles "json_overlaps(field, value)".
func (MySQLGrammar) CompileJSONOverlaps(c *Compiler, column any, value string) string {
	field, path := WrapJSONFieldAndPath(c, columnString(c, column))
	if path != "" {
		field = "json_extract(" + field + path + ")"
	}
	return "json_overlaps(" + field + ", " + value + ")"
}

// CompileJSONContainsKey compiles "ifnull(json_contains_path(...), 0)".
func (MySQLGrammar) CompileJSONContainsKey(c *Compiler, column any) string {
	field, path := WrapJSONFieldAndPath(c, columnString(c, column))
	return "ifnull(json_contains_path(" + field + ", 'one'" + path + "), 0)"
}

// CompileJSONLength compiles "json_length(field[, path]) op value".
func (MySQLGrammar) CompileJSONLength(c *Compiler, column any, operator, value string) string {
	field, path := WrapJSONFieldAndPath(c, columnString(c, column))
	return "json_length(" + field + path + ") " + operator + " " + value
}

// CompileJSONValueCast compiles "cast(value as json)".
func (MySQLGrammar) CompileJSONValueCast(value string) string {
	return "cast(" + value + " as json)"
}

// CheckRandomSeed rejects a seed that is not numeric.
func (MySQLGrammar) CheckRandomSeed(seed string) error {
	if seed != "" && !isNumeric(seed) {
		return errors.New("query: the seed value must be numeric")
	}
	return nil
}

// isNumeric mirrors PHP's is_numeric for strings: optional surrounding
// whitespace, a sign, digits with an optional fraction, and an exponent.
func isNumeric(s string) bool {
	s = strings.Trim(s, " \t\n\r\v\f")
	if s == "" {
		return false
	}
	i := 0
	if s[i] == '+' || s[i] == '-' {
		i++
	}
	digits := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i, digits = i+1, digits+1
	}
	if i < len(s) && s[i] == '.' {
		i++
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i, digits = i+1, digits+1
		}
	}
	if digits == 0 {
		return false
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		i++
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}
		exp := 0
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i, exp = i+1, exp+1
		}
		if exp == 0 {
			return false
		}
	}
	return i == len(s)
}

// CompileRandom compiles "RAND()" or "RAND(seed)".
func (MySQLGrammar) CompileRandom(seed string) string {
	if seed == "" {
		return "RAND()"
	}
	return "RAND(" + strconv.FormatInt(toInt64(strings.TrimSpace(seed)), 10) + ")"
}

// CompileLock compiles "for update" or "lock in share mode" (or a raw
// lock).
func (MySQLGrammar) CompileLock(_ *Compiler, _ *Builder, lock Lock) string {
	if lock.IsRaw {
		return lock.Raw
	}
	if lock.Update {
		return "for update"
	}
	return "lock in share mode"
}

// CompileUpdateColumns compiles the set list; JSON selectors become
// json_set calls.
func (MySQLGrammar) CompileUpdateColumns(c *Compiler, _ *Builder, values []Pair) string {
	var sb strings.Builder
	for i, p := range values {
		if i > 0 {
			sb.WriteString(", ")
		}
		if IsJSONSelector(p.Column) {
			sb.WriteString(compileMySQLJSONUpdateColumn(c, p.Column, p.Value))
			continue
		}
		sb.WriteString(c.Wrap(p.Column) + " = " + c.Parameter(p.Value))
	}
	return sb.String()
}

// compileMySQLJSONUpdateColumn compiles "field = json_set(field, path,
// value)". Booleans are inlined; arrays and maps are cast to JSON.
func compileMySQLJSONUpdateColumn(c *Compiler, key string, value any) string {
	var v string
	switch {
	case value == true:
		v = "true"
	case value == false:
		v = "false"
	case isJSONArrayValue(value):
		v = c.G.CompileJSONValueCast("?")
	default:
		v = c.Parameter(value)
	}
	field, path := WrapJSONFieldAndPath(c, key)
	return field + " = json_set(" + field + path + ", " + v + ")"
}

// isJSONArrayValue reports whether v is a PHP array: a map or a slice
// other than bytes.
func isJSONArrayValue(v any) bool {
	switch v.(type) {
	case nil, []byte, BindingList, string:
		return false
	case map[string]any:
		return true
	}
	_, ok := toAnySlice(v)
	return ok
}

// CompileUpsert compiles "insert ... on duplicate key update ...". With
// the connection option use_upsert_alias, the inserted row is aliased
// (MySQL 8.0.19+) instead of read through values().
func (MySQLGrammar) CompileUpsert(c *Compiler, b *Builder, rows []Row, _ []any, update []Pair) string {
	useAlias := false
	if cf, ok := b.conn.(configurer); ok {
		useAlias = truthy(cf.Config().Options["use_upsert_alias"])
	}
	sql := c.G.CompileInsert(c, b, rows)
	if useAlias {
		sql += " as laravel_upsert_alias"
	}
	sql += " on duplicate key update "
	parts := make([]string, len(update))
	for i, p := range update {
		column := c.Wrap(p.Column)
		switch {
		case !isExcluded(p.Value):
			parts[i] = column + " = " + c.Parameter(p.Value)
		case useAlias:
			parts[i] = column + " = " + c.Wrap("laravel_upsert_alias") + "." + column
		default:
			parts[i] = column + " = values(" + column + ")"
		}
	}
	return sql + strings.Join(parts, ", ")
}

func isExcluded(v any) bool {
	_, ok := v.(Excluded)
	return ok
}

// CompileJoinLateral compiles "type join lateral (...) on true".
func (MySQLGrammar) CompileJoinLateral(_ *Compiler, join *JoinClause, expression string) string {
	return strings.TrimSpace(join.join.typ + " join lateral " + expression + " on true")
}

// SupportsStraightJoins reports true.
func (MySQLGrammar) SupportsStraightJoins(*Compiler) bool { return true }

// CompileUpdateWithoutJoins adds the order and limit clauses.
func (g MySQLGrammar) CompileUpdateWithoutJoins(c *Compiler, b *Builder, table, columns, where string) string {
	return mysqlOrderAndLimit(c, b, g.BaseGrammar.CompileUpdateWithoutJoins(c, b, table, columns, where))
}

// PrepareBindingsForUpdate leaves out JSON booleans (they are inlined) and
// JSON-encodes arrays and maps.
func (g MySQLGrammar) PrepareBindingsForUpdate(c *Compiler, b *Builder, values []Pair) []any {
	kept := make([]Pair, 0, len(values))
	for _, p := range values {
		if _, isBool := p.Value.(bool); isBool && IsJSONSelector(p.Column) {
			continue
		}
		if isJSONArrayValue(p.Value) {
			if s, err := jsonEncode(p.Value); err == nil {
				p.Value = s
			} else {
				c.Fail(err)
			}
		}
		kept = append(kept, p)
	}
	return g.BaseGrammar.PrepareBindingsForUpdate(c, b, kept)
}

// CompileDeleteWithoutJoins adds the order and limit clauses.
func (g MySQLGrammar) CompileDeleteWithoutJoins(c *Compiler, b *Builder, table, where string) string {
	return mysqlOrderAndLimit(c, b, g.BaseGrammar.CompileDeleteWithoutJoins(c, b, table, where))
}

// CompileDeleteWithJoins adds the order and limit clauses, for platforms
// that accept them with joined deletes (MySQL itself rejects them).
func (g MySQLGrammar) CompileDeleteWithJoins(c *Compiler, b *Builder, table, where string) string {
	return mysqlOrderAndLimit(c, b, g.BaseGrammar.CompileDeleteWithJoins(c, b, table, where))
}

func mysqlOrderAndLimit(c *Compiler, b *Builder, sql string) string {
	if len(b.q.Orders) > 0 {
		sql += " " + c.G.CompileOrders(c, b, b.q.Orders)
	}
	if b.q.HasLimit {
		sql += " " + c.G.CompileLimit(c, b, b.q.Limit)
	}
	return sql
}

// CompileThreadCount counts the open connections.
func (MySQLGrammar) CompileThreadCount() string {
	return "select variable_value as `Value` from performance_schema.session_status where variable_name = 'threads_connected'"
}

// WrapValue quotes one identifier with backticks ("*" stays bare).
func (MySQLGrammar) WrapValue(value string) string {
	if value == "*" {
		return value
	}
	return "`" + strings.ReplaceAll(value, "`", "``") + "`"
}

// WrapJSONSelector compiles "json_unquote(json_extract(field, path))".
func (MySQLGrammar) WrapJSONSelector(c *Compiler, value string) string {
	field, path := WrapJSONFieldAndPath(c, value)
	return "json_unquote(json_extract(" + field + path + "))"
}

// WrapJSONBooleanSelector compiles "json_extract(field, path)".
func (MySQLGrammar) WrapJSONBooleanSelector(c *Compiler, value string) string {
	field, path := WrapJSONFieldAndPath(c, value)
	return "json_extract(" + field + path + ")"
}
