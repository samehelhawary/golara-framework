package query

import (
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

func init() {
	RegisterGrammar("sqlite", SQLiteGrammar{}, SQLiteProcessor{})
}

// SQLiteGrammar compiles queries for SQLite.
type SQLiteGrammar struct {
	BaseGrammar
}

var _ Grammar = SQLiteGrammar{}

var sqliteOperators = []string{
	"=", "<", ">", "<=", ">=", "<>", "!=",
	"like", "not like", "ilike",
	"&", "|", "<<", ">>",
}

// Operators returns the SQLite operators.
func (SQLiteGrammar) Operators() []string { return sqliteOperators }

// Escape quotes a value; booleans are 1/0 and binary values x'..' blob
// literals.
func (SQLiteGrammar) Escape(value any, binary bool) (string, error) {
	return escapeValue(value, binary, "1", "0", func(b []byte) string {
		return "x'" + hex.EncodeToString(b) + "'"
	})
}

// CompileLock compiles nothing: SQLite has no row locks.
func (SQLiteGrammar) CompileLock(*Compiler, *Builder, Lock) string { return "" }

// WrapUnion compiles "select * from (sql)".
func (SQLiteGrammar) WrapUnion(sql string) string { return "select * from (" + sql + ")" }

// WhereLike compiles like, or glob when case-sensitive.
func (g SQLiteGrammar) WhereLike(c *Compiler, b *Builder, w *Where) string {
	if !w.CaseSensitive {
		return g.BaseGrammar.WhereLike(c, b, w)
	}
	cp := *w
	cp.Operator = "glob"
	if w.Not {
		cp.Operator = "not glob"
	}
	return c.G.WhereBasic(c, b, &cp)
}

// PrepareWhereLikeBinding turns a case-sensitive like pattern into a glob
// pattern: * and ? are escaped, % becomes * and _ becomes ?.
func (SQLiteGrammar) PrepareWhereLikeBinding(value any, caseSensitive bool) any {
	if !caseSensitive || isExpression(value) {
		return value
	}
	s, ok := value.(string)
	if !ok {
		s = fmt.Sprint(value)
	}
	s = strings.ReplaceAll(s, "*", "[*]")
	s = strings.ReplaceAll(s, "?", "[?]")
	s = strings.ReplaceAll(s, "%", "*")
	return strings.ReplaceAll(s, "_", "?")
}

// WhereNullSafeEquals compiles "column is ?".
func (SQLiteGrammar) WhereNullSafeEquals(c *Compiler, _ *Builder, w *Where) string {
	return c.Wrap(w.Column) + " is " + c.Parameter(w.Value)
}

var sqliteDateFormats = map[string]string{
	"date":  "%Y-%m-%d",
	"time":  "%H:%M:%S",
	"day":   "%d",
	"month": "%m",
	"year":  "%Y",
}

// DateBasedWhere compiles "strftime('format', column) op cast(? as text)".
func (SQLiteGrammar) DateBasedWhere(c *Compiler, typ string, _ *Builder, w *Where) string {
	format, ok := sqliteDateFormats[typ]
	if !ok {
		format = typ
	}
	return "strftime('" + format + "', " + c.Wrap(w.Column) + ") " + w.Operator + " cast(" + c.Parameter(w.Value) + " as text)"
}

var sqliteIndexName = regexp.MustCompile(`^[a-zA-Z0-9_$]+$`)

// errInvalidIndexName reports a forced index name SQLite cannot use.
var errInvalidIndexName = errors.New("query: index name contains invalid characters")

// CompileIndexHint compiles "indexed by index" for a single forced index
// other than the primary key; other hints compile to nothing.
func (SQLiteGrammar) CompileIndexHint(c *Compiler, _ *Builder, hint *IndexHint) string {
	if hint.Type != "force" {
		return ""
	}
	indexes := strings.Split(hint.Index, ",")
	for i, index := range indexes {
		indexes[i] = strings.TrimSpace(index)
		if !sqliteIndexName.MatchString(indexes[i]) {
			c.Fail(errInvalidIndexName)
			return ""
		}
	}
	if len(indexes) > 1 || strings.EqualFold(indexes[0], "primary") {
		return ""
	}
	return "indexed by " + indexes[0]
}

// WrapJSONSelector compiles json_extract(column, '$."a"."b"').
func (SQLiteGrammar) WrapJSONSelector(c *Compiler, value string) string {
	field, path := WrapJSONFieldAndPath(c, value)
	return "json_extract(" + field + path + ")"
}

// CompileJSONLength compiles "json_array_length(column, path) op ?".
func (SQLiteGrammar) CompileJSONLength(c *Compiler, column any, operator, value string) string {
	field, path := WrapJSONFieldAndPath(c, columnString(c, column))
	return "json_array_length(" + field + path + ") " + operator + " " + value
}

// CompileJSONContains compiles an exists over json_each.
func (SQLiteGrammar) CompileJSONContains(c *Compiler, column any, value string) string {
	field, path := WrapJSONFieldAndPath(c, columnString(c, column))
	return "exists (select 1 from json_each(" + field + path + ") where " + c.Wrap("json_each.value") + " is " + value + ")"
}

// PrepareBindingForJSONContains binds the value as is.
func (SQLiteGrammar) PrepareBindingForJSONContains(value any) (any, error) { return value, nil }

// CompileJSONContainsKey compiles "json_type(column, path) is not null".
func (SQLiteGrammar) CompileJSONContainsKey(c *Compiler, column any) string {
	field, path := WrapJSONFieldAndPath(c, columnString(c, column))
	return "json_type(" + field + path + ") is not null"
}

// CompileInsertOrIgnore compiles "insert or ignore into ...".
func (SQLiteGrammar) CompileInsertOrIgnore(c *Compiler, b *Builder, rows []Row) string {
	return strings.Replace(c.G.CompileInsert(c, b, rows), "insert", "insert or ignore", 1)
}

// CompileInsertOrIgnoreReturning compiles an insert that ignores conflicts
// and returns columns.
func (SQLiteGrammar) CompileInsertOrIgnoreReturning(c *Compiler, b *Builder, rows []Row, returning, uniqueBy []any) string {
	insert := c.G.CompileInsert(c, b, rows)
	if uniqueBy == nil {
		return insert + " on conflict do nothing returning " + c.Columnize(returning)
	}
	return insert + " on conflict (" + c.Columnize(uniqueBy) + ") do nothing returning " + c.Columnize(returning)
}

// CompileInsertOrIgnoreUsing compiles "insert or ignore into ... select".
func (SQLiteGrammar) CompileInsertOrIgnoreUsing(c *Compiler, b *Builder, columns []any, sql string) string {
	return strings.Replace(c.G.CompileInsertUsing(c, b, columns, sql), "insert", "insert or ignore", 1)
}

// CompileUpsert compiles "insert ... on conflict (...) do update set ...".
func (SQLiteGrammar) CompileUpsert(c *Compiler, b *Builder, rows []Row, uniqueBy []any, update []Pair) string {
	sql := c.G.CompileInsert(c, b, rows) + " on conflict (" + c.Columnize(uniqueBy) + ") do update set "
	parts := make([]string, len(update))
	for i, p := range update {
		if _, ok := p.Value.(Excluded); ok {
			parts[i] = c.Wrap(p.Column) + " = " + c.G.WrapValue("excluded") + "." + c.Wrap(p.Column)
		} else {
			parts[i] = c.Wrap(p.Column) + " = " + c.Parameter(p.Value)
		}
	}
	return sql + strings.Join(parts, ", ")
}

// CompileUpdate uses a rowid subquery when the update has joins or a
// limit.
func (g SQLiteGrammar) CompileUpdate(c *Compiler, b *Builder, values []Pair) string {
	if b.q.Joins != nil || b.q.HasLimit {
		table := c.WrapTable(b.q.From)
		columns := c.G.CompileUpdateColumns(c, b, values)
		sel := c.G.CompileSelect(c, b.Select(rowidColumn(b)))
		return "update " + table + " set " + columns + " where " + c.Wrap("rowid") + " in (" + sel + ")"
	}
	return g.BaseGrammar.CompileUpdate(c, b, values)
}

// rowidColumn returns "alias.rowid" for the builder's table.
func rowidColumn(b *Builder) string {
	from, ok := b.q.From.(string)
	if !ok {
		from, _ = expressionValue(b.grammar, b.q.From)
	}
	segs := asSplitter.Split(from, -1)
	return segs[len(segs)-1] + ".rowid"
}

// CompileUpdateColumns compiles the set list. JSON selector columns are
// grouped per column into one json_patch call, and qualified columns lose
// their table.
func (SQLiteGrammar) CompileUpdateColumns(c *Compiler, _ *Builder, values []Pair) string {
	var sb strings.Builder
	for i, item := range sqliteUpdateItems(values) {
		if i > 0 {
			sb.WriteString(", ")
		}
		column := item.key
		if j := strings.LastIndexByte(column, '.'); j >= 0 {
			column = column[j+1:]
		}
		sb.WriteString(c.Wrap(column) + " = ")
		if item.patch {
			sb.WriteString("json_patch(ifnull(" + c.Wrap(column) + ", json('{}')), json(" + c.Parameter(item.value) + "))")
			continue
		}
		sb.WriteString(c.Parameter(item.value))
	}
	return sb.String()
}

// PrepareBindingsForUpdate orders the bindings of an update: the values
// (JSON groups, maps and slices JSON-encoded), then every binding except
// select.
func (SQLiteGrammar) PrepareBindingsForUpdate(c *Compiler, b *Builder, values []Pair) []any {
	var out []any
	for _, item := range sqliteUpdateItems(values) {
		v, err := sqliteUpdateValue(item.value)
		if err != nil {
			c.Fail(err)
		}
		out = appendFlat(out, v)
	}
	for t := BindingFrom; t < bindingTypes; t++ {
		out = append(out, b.bindings[t]...)
	}
	return out
}

// sqliteUpdateValue JSON-encodes JSON groups, maps and slices.
func sqliteUpdateValue(value any) (any, error) {
	switch value.(type) {
	case BindingList, []byte:
		return value, nil
	case *sqliteJSONGroup, map[string]any:
		return jsonEncode(value)
	}
	if _, ok := toAnySlice(value); ok {
		return jsonEncode(value)
	}
	return value, nil
}

// sqliteUpdateItem is one column of an update: a plain value, or (patch)
// the JSON value patched into the column.
type sqliteUpdateItem struct {
	key   string
	value any
	patch bool
}

// sqliteUpdateItems drops the JSON selector columns and merges their
// values, grouped per column, into the plain columns: a group replaces a
// plain column of the same key in place, or is appended.
func sqliteUpdateItems(values []Pair) []sqliteUpdateItem {
	items := make([]sqliteUpdateItem, 0, len(values))
	var groups *sqliteJSONGroup
	for _, p := range values {
		if !IsJSONSelector(p.Column) {
			items = append(items, sqliteUpdateItem{key: p.Column, value: p.Value})
			continue
		}
		key := p.Column
		if i := strings.IndexByte(key, '.'); i >= 0 {
			key = key[i+1:]
		}
		if groups == nil {
			groups = newSQLiteJSONGroup()
		}
		groups.set(strings.Split(strings.ReplaceAll(key, "->", "."), "."), p.Value)
	}
	if groups == nil {
		return items
	}
	for _, key := range groups.keys {
		value, replaced := groups.vals[key], false
		for i := range items {
			if items[i].key == key {
				items[i].value, items[i].patch, replaced = value, true, true
				break
			}
		}
		if !replaced {
			items = append(items, sqliteUpdateItem{key: key, value: value, patch: true})
		}
	}
	return items
}

// sqliteJSONGroup is an insertion-ordered JSON object built like the
// source framework's Arr::set on dot paths.
type sqliteJSONGroup struct {
	keys []string
	vals map[string]any
}

func newSQLiteJSONGroup() *sqliteJSONGroup {
	return &sqliteJSONGroup{vals: map[string]any{}}
}

// set stores value at path, creating (or replacing non-object values with)
// nested groups on the way.
func (g *sqliteJSONGroup) set(path []string, value any) {
	for _, seg := range path[:len(path)-1] {
		child, ok := g.vals[seg].(*sqliteJSONGroup)
		if !ok {
			child = newSQLiteJSONGroup()
			g.put(seg, child)
		}
		g = child
	}
	g.put(path[len(path)-1], value)
}

func (g *sqliteJSONGroup) put(key string, value any) {
	if _, ok := g.vals[key]; !ok {
		g.keys = append(g.keys, key)
	}
	g.vals[key] = value
}

// MarshalJSON encodes the group in insertion order. Keys "0".."n-1" in
// order encode as a list, as PHP arrays do.
func (g *sqliteJSONGroup) MarshalJSON() ([]byte, error) {
	list := true
	for i, k := range g.keys {
		if k != strconv.Itoa(i) {
			list = false
			break
		}
	}
	var sb strings.Builder
	if list {
		sb.WriteByte('[')
	} else {
		sb.WriteByte('{')
	}
	for i, k := range g.keys {
		if i > 0 {
			sb.WriteByte(',')
		}
		if !list {
			key, err := jsonEncode(k)
			if err != nil {
				return nil, err
			}
			sb.WriteString(key + ":")
		}
		v, err := jsonEncode(g.vals[k])
		if err != nil {
			return nil, err
		}
		sb.WriteString(v)
	}
	if list {
		sb.WriteByte(']')
	} else {
		sb.WriteByte('}')
	}
	return []byte(sb.String()), nil
}

// CompileDelete uses a rowid subquery when the delete has joins or a
// limit.
func (g SQLiteGrammar) CompileDelete(c *Compiler, b *Builder) string {
	if b.q.Joins != nil || b.q.HasLimit {
		table := c.WrapTable(b.q.From)
		sel := c.G.CompileSelect(c, b.Select(rowidColumn(b)))
		return "delete from " + table + " where " + c.Wrap("rowid") + " in (" + sel + ")"
	}
	return g.BaseGrammar.CompileDelete(c, b)
}

// CompileTruncate deletes the table's sqlite_sequence entry and its rows.
func (SQLiteGrammar) CompileTruncate(c *Compiler, b *Builder) []Statement {
	from, ok := b.q.From.(string)
	if !ok {
		from, _ = expressionValue(c.G, b.q.From)
	}
	schema, table := "", from
	if segs := strings.Split(from, "."); len(segs) > 2 {
		c.Fail(fmt.Errorf("query: three-part table references are not supported: %q", from))
		return nil
	} else if len(segs) == 2 {
		schema, table = c.G.WrapValue(segs[0])+".", segs[1]
	}
	return []Statement{
		{SQL: "delete from " + schema + "sqlite_sequence where name = ?", Bindings: []any{c.Prefix + table}},
		{SQL: "delete from " + c.WrapTable(b.q.From)},
	}
}
