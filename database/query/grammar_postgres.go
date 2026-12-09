package query

import (
	"encoding/hex"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

// PostgresGrammar compiles queries for PostgreSQL.
type PostgresGrammar struct {
	BaseGrammar
}

var _ Grammar = PostgresGrammar{}

var postgresOperators = []string{
	"=", "<", ">", "<=", ">=", "<>", "!=",
	"like", "not like", "between", "ilike", "not ilike",
	"~", "&", "|", "#", "<<", ">>", "<<=", ">>=",
	"&&", "@>", "<@", "?", "?|", "?&", "||", "-", "@?", "@@", "#-",
	"is distinct from", "is not distinct from",
}

var postgresBitwiseOperators = []string{"~", "&", "|", "#", "<<", ">>", "<<=", ">>="}

var (
	pgCustomMu        sync.Mutex
	pgOperators       atomic.Pointer[[]string]
	pgCascadeTruncate atomic.Bool
)

func init() {
	ops := slices.Clone(postgresOperators)
	pgOperators.Store(&ops)
	pgCascadeTruncate.Store(true)
}

// PostgresCustomOperators adds operators the Postgres grammar accepts in
// where clauses (for extensions). Empty strings are ignored.
func PostgresCustomOperators(operators ...string) {
	pgCustomMu.Lock()
	defer pgCustomMu.Unlock()
	ops := slices.Clone(*pgOperators.Load())
	for _, op := range operators {
		if op != "" && !slices.Contains(ops, op) {
			ops = append(ops, op)
		}
	}
	pgOperators.Store(&ops)
}

// PostgresCascadeOnTruncate sets whether Truncate adds "cascade" (default
// true).
func PostgresCascadeOnTruncate(cascade bool) { pgCascadeTruncate.Store(cascade) }

// Operators returns the Postgres operators, custom ones included.
func (PostgresGrammar) Operators() []string { return *pgOperators.Load() }

// BitwiseOperators returns the Postgres bitwise operators.
func (PostgresGrammar) BitwiseOperators() []string { return postgresBitwiseOperators }

// Escape quotes a value; booleans are true/false and binary values bytea
// hex literals.
func (PostgresGrammar) Escape(value any, binary bool) (string, error) {
	return escapeValue(value, binary, "true", "false", func(b []byte) string {
		return `'\x` + hex.EncodeToString(b) + `'::bytea`
	})
}

// WhereBasic casts the column to text for like operators.
func (g PostgresGrammar) WhereBasic(c *Compiler, b *Builder, w *Where) string {
	if strings.Contains(strings.ToLower(w.Operator), "like") {
		return c.Wrap(w.Column) + "::text " + w.Operator + " " + c.Parameter(w.Value)
	}
	return g.BaseGrammar.WhereBasic(c, b, w)
}

// WhereBitwise compiles "(column op ?)::bool".
func (PostgresGrammar) WhereBitwise(c *Compiler, _ *Builder, w *Where) string {
	return "(" + c.Wrap(w.Column) + " " + strings.ReplaceAll(w.Operator, "?", "??") + " " + c.Parameter(w.Value) + ")::bool"
}

// WhereLike compiles like (case-sensitive) or ilike.
func (PostgresGrammar) WhereLike(c *Compiler, b *Builder, w *Where) string {
	cp := *w
	cp.Operator = not(w.Not)
	if w.CaseSensitive {
		cp.Operator += "like"
	} else {
		cp.Operator += "ilike"
	}
	return c.G.WhereBasic(c, b, &cp)
}

// WhereDate compiles "column::date op ?".
func (PostgresGrammar) WhereDate(c *Compiler, _ *Builder, w *Where) string {
	column := c.Wrap(w.Column)
	if IsJSONSelector(column) {
		column = "(" + column + ")"
	}
	return column + "::date " + w.Operator + " " + c.Parameter(w.Value)
}

// WhereTime compiles "column::time op ?".
func (PostgresGrammar) WhereTime(c *Compiler, _ *Builder, w *Where) string {
	column := c.Wrap(w.Column)
	if IsJSONSelector(column) {
		column = "(" + column + ")"
	}
	return column + "::time " + w.Operator + " " + c.Parameter(w.Value)
}

// DateBasedWhere compiles "extract(type from column) op ?".
func (PostgresGrammar) DateBasedWhere(c *Compiler, typ string, _ *Builder, w *Where) string {
	return "extract(" + typ + " from " + c.Wrap(w.Column) + ") " + w.Operator + " " + c.Parameter(w.Value)
}

var postgresFullTextLanguages = []string{
	"simple", "arabic", "armenian", "basque", "catalan", "danish", "dutch", "english",
	"esperanto", "estonian", "finnish", "french", "german", "greek", "hindi", "hungarian",
	"indonesian", "irish", "italian", "lithuanian", "nepali", "norwegian", "polish",
	"portuguese", "romanian", "russian", "serbian", "spanish", "swedish", "tamil",
	"turkish", "yiddish",
}

// WhereFullText compiles a tsvector @@ tsquery match.
func (PostgresGrammar) WhereFullText(c *Compiler, _ *Builder, w *Where) string {
	language := w.Options.Language
	if !slices.Contains(postgresFullTextLanguages, language) {
		language = "english"
	}
	cols := make([]string, len(w.Columns))
	for i, col := range w.Columns {
		if w.Options.Vector {
			cols[i] = c.Wrap(col)
		} else {
			cols[i] = "to_tsvector('" + language + "', " + c.Wrap(col) + ")"
		}
	}
	mode := "plainto_tsquery"
	switch w.Options.Mode {
	case "phrase":
		mode = "phraseto_tsquery"
	case "websearch":
		mode = "websearch_to_tsquery"
	case "raw":
		mode = "to_tsquery"
	}
	return "(" + strings.Join(cols, " || ") + ") @@ " + mode + "('" + language + "', " + c.Parameter(w.Value) + ")"
}

// CompileVectorDistanceExpression compiles "(column <=> ?)" (pgvector).
func (PostgresGrammar) CompileVectorDistanceExpression(c *Compiler, column any) string {
	return "(" + c.Wrap(column) + " <=> ?)"
}

// SupportsVectorDistance reports true.
func (PostgresGrammar) SupportsVectorDistance() bool { return true }

// CompileColumns compiles "select [distinct [on (...)]] columns".
func (PostgresGrammar) CompileColumns(c *Compiler, b *Builder, columns []any) string {
	if b.q.Aggregate != nil {
		return ""
	}
	switch {
	case b.q.DistinctOn != nil:
		return "select distinct on (" + c.Columnize(b.q.DistinctOn) + ") " + c.Columnize(columns)
	case b.q.Distinct:
		return "select distinct " + c.Columnize(columns)
	}
	return "select " + c.Columnize(columns)
}

// CompileJSONContains compiles "(column)::jsonb @> ?".
func (PostgresGrammar) CompileJSONContains(c *Compiler, column any, value string) string {
	col := strings.ReplaceAll(c.Wrap(column), "->>", "->")
	return "(" + col + ")::jsonb @> " + value
}

var pgArrayIndex = regexp.MustCompile(`\[(-?[0-9]+)\]$`)

// CompileJSONContainsKey compiles a key or array-index existence check.
func (PostgresGrammar) CompileJSONContainsKey(c *Compiler, column any) string {
	segments := strings.Split(columnString(c, column), "->")
	lastSeg := segments[len(segments)-1]
	segments = segments[:len(segments)-1]
	index, hasIndex := "", false
	if isValidInt(lastSeg) {
		index, hasIndex = strings.TrimSpace(lastSeg), true
	} else if m := pgArrayIndex.FindStringSubmatch(lastSeg); m != nil {
		segments = append(segments, beforeLast(lastSeg, m[0]))
		index, hasIndex = m[1], true
	}
	col := strings.ReplaceAll(c.Wrap(strings.Join(segments, "->")), "->>", "->")
	if hasIndex {
		i, _ := strconv.Atoi(index)
		n := i + 1
		if i < 0 {
			n = -i
		}
		return "case when jsonb_typeof((" + col + ")::jsonb) = 'array' then jsonb_array_length((" + col + ")::jsonb) >= " + strconv.Itoa(n) + " else false end"
	}
	key := "'" + strings.ReplaceAll(lastSeg, "'", "''") + "'"
	return "coalesce((" + col + ")::jsonb ?? " + key + ", false)"
}

// isValidInt mirrors PHP's FILTER_VALIDATE_INT.
func isValidInt(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	d := s
	if d[0] == '-' || d[0] == '+' {
		d = d[1:]
	}
	if d == "" || (len(d) > 1 && d[0] == '0') {
		return false
	}
	for i := 0; i < len(d); i++ {
		if d[i] < '0' || d[i] > '9' {
			return false
		}
	}
	_, err := strconv.ParseInt(s, 10, 64)
	return err == nil
}

// CompileJSONLength compiles "jsonb_array_length((column)::jsonb) op ?".
func (PostgresGrammar) CompileJSONLength(c *Compiler, column any, operator, value string) string {
	col := strings.ReplaceAll(c.Wrap(column), "->>", "->")
	return "jsonb_array_length((" + col + ")::jsonb) " + operator + " " + value
}

// CompileHaving compiles bitwise havings as "(column op ?)::bool".
func (g PostgresGrammar) CompileHaving(c *Compiler, b *Builder, h *Having) string {
	if h.Type == HavingTypeBitwise {
		return "(" + c.Wrap(h.Column) + " " + h.Operator + " " + c.Parameter(h.Value) + ")::bool"
	}
	return g.BaseGrammar.CompileHaving(c, b, h)
}

// CompileLock compiles "for update" or "for share" (or a raw lock).
func (PostgresGrammar) CompileLock(_ *Compiler, _ *Builder, lock Lock) string {
	if lock.IsRaw {
		return lock.Raw
	}
	if lock.Update {
		return "for update"
	}
	return "for share"
}

// NoKeyUpdateLock returns "for no key update".
func (PostgresGrammar) NoKeyUpdateLock() any { return "for no key update" }

// CompileInsertOrIgnore compiles an insert with "on conflict do nothing".
func (PostgresGrammar) CompileInsertOrIgnore(c *Compiler, b *Builder, rows []Row) string {
	return c.G.CompileInsert(c, b, rows) + " on conflict do nothing"
}

// CompileInsertOrIgnoreReturning compiles an insert that ignores conflicts
// and returns columns.
func (PostgresGrammar) CompileInsertOrIgnoreReturning(c *Compiler, b *Builder, rows []Row, returning, uniqueBy []any) string {
	insert := c.G.CompileInsert(c, b, rows)
	if uniqueBy == nil {
		return insert + " on conflict do nothing returning " + c.Columnize(returning)
	}
	return insert + " on conflict (" + c.Columnize(uniqueBy) + ") do nothing returning " + c.Columnize(returning)
}

// CompileInsertOrIgnoreUsing compiles an insert-select that ignores
// conflicts.
func (PostgresGrammar) CompileInsertOrIgnoreUsing(c *Compiler, b *Builder, columns []any, sql string) string {
	return c.G.CompileInsertUsing(c, b, columns, sql) + " on conflict do nothing"
}

// CompileInsertGetID compiles an insert "returning" the id column.
func (PostgresGrammar) CompileInsertGetID(c *Compiler, b *Builder, row Row, sequence string) string {
	if sequence == "" {
		sequence = "id"
	}
	return c.G.CompileInsert(c, b, []Row{row}) + " returning " + c.Wrap(sequence)
}

// CompileUpdate uses a ctid subquery when the update has joins or a limit.
func (g PostgresGrammar) CompileUpdate(c *Compiler, b *Builder, values []Pair) string {
	if b.q.Joins != nil || b.q.HasLimit {
		table := c.WrapTable(b.q.From)
		columns := c.G.CompileUpdateColumns(c, b, values)
		sel := c.G.CompileSelect(c, b.Select(ctidColumn(b)))
		return "update " + table + " set " + columns + " where " + c.Wrap("ctid") + " in (" + sel + ")"
	}
	return g.BaseGrammar.CompileUpdate(c, b, values)
}

func ctidColumn(b *Builder) string {
	from, ok := b.q.From.(string)
	if !ok {
		from, _ = expressionValue(b.grammar, b.q.From)
	}
	segs := asSplitter.Split(from, -1)
	return segs[len(segs)-1] + ".ctid"
}

// CompileUpdateColumns compiles the set list; JSON selectors become
// jsonb_set calls and qualified columns lose their table.
func (PostgresGrammar) CompileUpdateColumns(c *Compiler, _ *Builder, values []Pair) string {
	var sb strings.Builder
	for i, p := range values {
		if i > 0 {
			sb.WriteString(", ")
		}
		column := p.Column
		if j := strings.LastIndexByte(column, '.'); j >= 0 {
			column = column[j+1:]
		}
		if IsJSONSelector(p.Column) {
			sb.WriteString(compileJSONUpdateColumn(c, column, p.Value))
			continue
		}
		sb.WriteString(c.Wrap(column) + " = " + c.Parameter(p.Value))
	}
	return sb.String()
}

func compileJSONUpdateColumn(c *Compiler, key string, value any) string {
	segments := strings.Split(key, "->")
	field := c.Wrap(segments[0])
	path := "'{" + strings.Join(wrapJSONPathAttributes(segments[1:], `"`), ",") + "}'"
	return field + " = jsonb_set(" + field + "::jsonb, " + path + ", " + c.Parameter(value) + ")"
}

// CompileUpsert compiles "insert ... on conflict (...) do update set ...".
func (PostgresGrammar) CompileUpsert(c *Compiler, b *Builder, rows []Row, uniqueBy []any, update []Pair) string {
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

// CompileJoinLateral compiles "type join lateral (...) on true".
func (PostgresGrammar) CompileJoinLateral(_ *Compiler, join *JoinClause, expression string) string {
	return strings.TrimSpace(join.join.typ + " join lateral " + expression + " on true")
}

// CompileUpdateFrom compiles "update table set ... from joined where ...".
func (PostgresGrammar) CompileUpdateFrom(c *Compiler, b *Builder, values []Pair) string {
	table := c.WrapTable(b.q.From)
	columns := c.G.CompileUpdateColumns(c, b, values)
	from := ""
	if b.q.Joins != nil {
		froms := make([]string, len(b.q.Joins))
		for i, j := range b.q.Joins {
			froms[i] = c.WrapTable(j.join.table)
		}
		if len(froms) > 0 {
			from = " from " + strings.Join(froms, ", ")
		}
	}
	where := compileUpdateWheres(c, b)
	return strings.TrimSpace("update " + table + " set " + columns + from + " " + where)
}

func compileUpdateWheres(c *Compiler, b *Builder) string {
	base := c.G.CompileWheres(c, b)
	if b.q.Joins == nil {
		return base
	}
	var parts []string
	for _, j := range b.q.Joins {
		for i := range j.q.Wheres {
			w := &j.q.Wheres[i]
			parts = append(parts, w.Boolean+" "+c.G.CompileWhere(c, b, w))
		}
	}
	joinWheres := strings.Join(parts, " ")
	if strings.TrimSpace(base) == "" {
		return "where " + RemoveLeadingBoolean(joinWheres)
	}
	return base + " " + joinWheres
}

// postgresUpdateValue JSON-encodes slices, maps and JSON selector values.
func postgresUpdateValue(column string, value any) any {
	switch value.(type) {
	case BindingList, []byte:
		return value
	case map[string]any:
		if s, err := jsonEncode(value); err == nil {
			return s
		}
		return value
	}
	if _, ok := toAnySlice(value); ok {
		if s, err := jsonEncode(value); err == nil {
			return s
		}
		return value
	}
	if IsJSONSelector(column) && !isExpression(value) {
		if s, err := jsonEncode(value); err == nil {
			return s
		}
	}
	return value
}

// PrepareBindingsForUpdateFrom orders the bindings of an update-from: the
// values, the where bindings, then the rest except select.
func (PostgresGrammar) PrepareBindingsForUpdateFrom(_ *Compiler, b *Builder, values []Pair) []any {
	var out []any
	for _, p := range values {
		out = append(out, postgresUpdateValue(p.Column, p.Value))
	}
	out = append(out, b.bindings[BindingWhere]...)
	for t := BindingFrom; t < bindingTypes; t++ {
		if t == BindingWhere {
			continue
		}
		out = append(out, b.bindings[t]...)
	}
	return out
}

// PrepareBindingsForUpdate orders the bindings of an update: the values,
// then every binding except select.
func (PostgresGrammar) PrepareBindingsForUpdate(_ *Compiler, b *Builder, values []Pair) []any {
	var out []any
	for _, p := range values {
		out = appendFlat(out, postgresUpdateValue(p.Column, p.Value))
	}
	for t := BindingFrom; t < bindingTypes; t++ {
		out = append(out, b.bindings[t]...)
	}
	return out
}

// CompileDelete uses a ctid subquery when the delete has joins or a limit.
func (g PostgresGrammar) CompileDelete(c *Compiler, b *Builder) string {
	if b.q.Joins != nil || b.q.HasLimit {
		table := c.WrapTable(b.q.From)
		sel := c.G.CompileSelect(c, b.Select(ctidColumn(b)))
		return "delete from " + table + " where " + c.Wrap("ctid") + " in (" + sel + ")"
	}
	return g.BaseGrammar.CompileDelete(c, b)
}

// CompileTruncate compiles "truncate table restart identity [cascade]".
func (PostgresGrammar) CompileTruncate(c *Compiler, b *Builder) []Statement {
	sql := "truncate " + c.WrapTable(b.q.From) + " restart identity"
	if pgCascadeTruncate.Load() {
		sql += " cascade"
	}
	return []Statement{{SQL: sql}}
}

// CompileThreadCount counts the open connections.
func (PostgresGrammar) CompileThreadCount() string {
	return `select count(*) as "Value" from pg_stat_activity`
}

// WrapJSONSelector compiles "column"->'a'->>'b'.
func (PostgresGrammar) WrapJSONSelector(c *Compiler, value string) string {
	path := strings.Split(value, "->")
	field := wrapSegments(c, strings.Split(path[0], "."))
	wrapped := wrapJSONPathAttributes(path[1:], "'")
	if len(wrapped) == 0 {
		return field
	}
	attribute := wrapped[len(wrapped)-1]
	wrapped = wrapped[:len(wrapped)-1]
	if len(wrapped) > 0 {
		return field + "->" + strings.Join(wrapped, "->") + "->>" + attribute
	}
	return field + "->>" + attribute
}

// WrapJSONBooleanSelector compiles "(column->'a')::jsonb".
func (g PostgresGrammar) WrapJSONBooleanSelector(c *Compiler, value string) string {
	return "(" + strings.ReplaceAll(c.G.WrapJSONSelector(c, value), "->>", "->") + ")::jsonb"
}

// WrapJSONBooleanValue compiles "'value'::jsonb".
func (PostgresGrammar) WrapJSONBooleanValue(value string) string {
	return "'" + value + "'::jsonb"
}

// wrapJSONPathAttributes quotes path attributes (array keys split out);
// integer attributes stay bare.
func wrapJSONPathAttributes(path []string, quote string) []string {
	var out []string
	for _, attr := range path {
		for _, a := range parseJSONPathArrayKeys(attr) {
			if isValidInt(a) {
				out = append(out, a)
				continue
			}
			a = strings.ReplaceAll(a, "'", "''")
			if quote != "'" {
				a = strings.ReplaceAll(a, quote, quote+quote)
			}
			out = append(out, quote+a+quote)
		}
	}
	return out
}

var jsonArrayKey = regexp.MustCompile(`\[([^\]]+)\]`)

func parseJSONPathArrayKeys(attribute string) []string {
	m := jsonArrayKeys.FindString(attribute)
	if m == "" {
		return []string{attribute}
	}
	key := beforeLast(attribute, m)
	out := []string{}
	if key != "" {
		out = append(out, key)
	}
	for _, k := range jsonArrayKey.FindAllStringSubmatch(m, -1) {
		if k[1] != "" {
			out = append(out, k[1])
		}
	}
	return out
}

// SubstituteBindingsIntoRawSQL substitutes bindings, then turns the doubled
// "?" operators back into single ones.
func (g PostgresGrammar) SubstituteBindingsIntoRawSQL(c *Compiler, sql string, bindings []any) string {
	q := g.BaseGrammar.SubstituteBindingsIntoRawSQL(c, sql, bindings)
	for _, op := range c.G.Operators() {
		if !strings.Contains(op, "?") {
			continue
		}
		q = strings.ReplaceAll(q, strings.ReplaceAll(op, "?", "??"), op)
	}
	return q
}
