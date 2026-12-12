package query

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/samehelhawary/golara-framework/database"
)

// ErrRecordNotFound is returned (wrapped) by FirstOrFail and Sole when no
// row matches.
var ErrRecordNotFound = errors.New("query: no record found for the given query")

// RecordNotFoundError is returned by FirstOrFail; it matches
// ErrRecordNotFound with errors.Is.
type RecordNotFoundError struct {
	Message string
}

func (e *RecordNotFoundError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return ErrRecordNotFound.Error()
}

// Is makes the error match ErrRecordNotFound.
func (e *RecordNotFoundError) Is(target error) bool { return target == ErrRecordNotFound }

// MultipleRecordsFoundError is returned by Sole when more than one row
// matches.
type MultipleRecordsFoundError struct {
	Count int
}

func (e *MultipleRecordsFoundError) Error() string {
	return fmt.Sprintf("query: %d records were found", e.Count)
}

// compile runs fn with a fresh compiler and returns the SQL and the first
// error of the builder or the compilation.
func (b *Builder) compile(fn func(c *Compiler) string) (string, error) {
	if b.err != nil {
		return "", b.err
	}
	c := b.compiler()
	sql := fn(c)
	if b.err != nil {
		return "", b.err
	}
	if c.err != nil {
		return "", c.err
	}
	return sql, nil
}

// ToSQL runs the before-query callbacks and compiles the select.
func (b *Builder) ToSQL() (string, error) {
	b.ApplyBeforeQueryCallbacks()
	return b.compile(func(c *Compiler) string { return b.grammar.CompileSelect(c, b) })
}

// ToRawSQL compiles the select with the bindings substituted, for
// debugging. Never run the result: escaping is not a substitute for
// bindings.
func (b *Builder) ToRawSQL() (string, error) {
	sql, err := b.ToSQL()
	if err != nil {
		return "", err
	}
	return b.compile(func(c *Compiler) string {
		return b.grammar.SubstituteBindingsIntoRawSQL(c, sql, b.Bindings())
	})
}

// --- selects ----------------------------------------------------------------

func (b *Builder) runSelect(ctx context.Context) ([]database.Record, error) {
	sql, err := b.ToSQL()
	if err != nil {
		return nil, err
	}
	if b.useWriter {
		return b.conn.SelectFromWriteConnection(ctx, sql, b.Bindings()...)
	}
	return b.conn.Select(ctx, sql, b.Bindings()...)
}

// Get runs the select and returns the rows. columns are used only when
// the query selects no columns itself.
func (b *Builder) Get(ctx context.Context, columns ...any) ([]database.Record, error) {
	original := b.q.Columns
	if b.q.Columns == nil {
		if len(columns) == 0 {
			b.q.Columns = []any{"*"}
		} else {
			b.q.Columns = flattenColumns(columns)
		}
	}
	records, err := b.runSelect(ctx)
	b.q.Columns = original
	if err != nil {
		return nil, err
	}
	records = b.processor.ProcessSelect(b, records)
	if b.q.GroupLimit != nil {
		records = withoutGroupLimitKeys(records)
	}
	return b.applyAfterQueryCallbacks(records), nil
}

func withoutGroupLimitKeys(records []database.Record) []database.Record {
	if len(records) == 0 {
		return records
	}
	cols := records[0].Columns()
	keep := make([]int, 0, len(cols))
	for i, c := range cols {
		if c == "laravel_row" || strings.HasPrefix(c, "@laravel_group := ") {
			continue
		}
		keep = append(keep, i)
	}
	if len(keep) == len(cols) {
		return records
	}
	newCols := make([]string, len(keep))
	for i, k := range keep {
		newCols[i] = cols[k]
	}
	out := make([]database.Record, len(records))
	for i, r := range records {
		vals := r.Values()
		nv := make([]any, len(keep))
		for j, k := range keep {
			nv[j] = vals[k]
		}
		out[i] = database.NewRecord(newCols, nv)
	}
	return out
}

// First returns the first row; ok is false when there is none.
func (b *Builder) First(ctx context.Context, columns ...any) (database.Record, bool, error) {
	records, err := b.Limit(1).Get(ctx, columns...)
	if err != nil || len(records) == 0 {
		return database.Record{}, false, err
	}
	return records[0], true, nil
}

// FirstOrFail returns the first row or a *RecordNotFoundError.
func (b *Builder) FirstOrFail(ctx context.Context, columns ...any) (database.Record, error) {
	r, ok, err := b.First(ctx, columns...)
	if err != nil {
		return r, err
	}
	if !ok {
		return r, &RecordNotFoundError{}
	}
	return r, nil
}

// Sole returns the only matching row, ErrRecordNotFound when there is
// none, or a *MultipleRecordsFoundError when there are several.
func (b *Builder) Sole(ctx context.Context, columns ...any) (database.Record, error) {
	records, err := b.Limit(2).Get(ctx, columns...)
	if err != nil {
		return database.Record{}, err
	}
	switch len(records) {
	case 0:
		return database.Record{}, ErrRecordNotFound
	case 1:
		return records[0], nil
	}
	return database.Record{}, &MultipleRecordsFoundError{Count: len(records)}
}

// Find returns the row whose id is id.
func (b *Builder) Find(ctx context.Context, id any, columns ...any) (database.Record, bool, error) {
	return b.Where("id", "=", id).First(ctx, columns...)
}

// Value returns column of the first row, or nil.
func (b *Builder) Value(ctx context.Context, column any) (any, error) {
	r, ok, err := b.First(ctx, column)
	if err != nil || !ok || r.Len() == 0 {
		return nil, err
	}
	return r.Values()[0], nil
}

// RawValue selects a raw expression and returns it from the first row.
func (b *Builder) RawValue(ctx context.Context, expression string, bindings ...any) (any, error) {
	r, ok, err := b.SelectRaw(expression, bindings...).First(ctx)
	if err != nil || !ok || r.Len() == 0 {
		return nil, err
	}
	return r.Values()[0], nil
}

// SoleValue returns column of the only matching row.
func (b *Builder) SoleValue(ctx context.Context, column any) (any, error) {
	r, err := b.Sole(ctx, column)
	if err != nil || r.Len() == 0 {
		return nil, err
	}
	return r.Values()[0], nil
}

// Pluck returns the values of one column.
func (b *Builder) Pluck(ctx context.Context, column any) ([]any, error) {
	records, err := b.pluckRecords(ctx, column, nil)
	if err != nil {
		return nil, err
	}
	col := b.stripTableForPluck(column)
	out := make([]any, len(records))
	for i, r := range records {
		out[i] = r.Value(col)
	}
	return out, nil
}

// PluckMap returns the values of column keyed by the values of key
// (formatted as strings).
func (b *Builder) PluckMap(ctx context.Context, column, key any) (map[string]any, error) {
	records, err := b.pluckRecords(ctx, column, key)
	if err != nil {
		return nil, err
	}
	col, k := b.stripTableForPluck(column), b.stripTableForPluck(key)
	out := make(map[string]any, len(records))
	for _, r := range records {
		out[anyString(r.Value(k))] = r.Value(col)
	}
	return out, nil
}

func (b *Builder) pluckRecords(ctx context.Context, column, key any) ([]database.Record, error) {
	original := b.q.Columns
	if b.q.Columns == nil {
		if key == nil || sameValue(key, column) {
			b.q.Columns = []any{column}
		} else {
			b.q.Columns = []any{column, key}
		}
	}
	records, err := b.runSelect(ctx)
	b.q.Columns = original
	if err != nil {
		return nil, err
	}
	return b.applyAfterQueryCallbacks(b.processor.ProcessSelect(b, records)), nil
}

func (b *Builder) stripTableForPluck(column any) string {
	s, ok := column.(string)
	if !ok {
		s, _ = expressionValue(b.grammar, column)
	}
	if containsFold(s, " as ") {
		segs := splitAsLiteral(s)
		return segs[len(segs)-1]
	}
	if i := strings.LastIndexByte(s, '.'); i >= 0 {
		return s[i+1:]
	}
	return s
}

// splitAsLiteral splits on " as " (any case).
func splitAsLiteral(s string) []string {
	var out []string
	for {
		i := indexFold(s, " as ")
		if i < 0 {
			return append(out, s)
		}
		out = append(out, s[:i])
		s = s[i+4:]
	}
}

// Implode joins the values of column with glue.
func (b *Builder) Implode(ctx context.Context, column any, glue string) (string, error) {
	vals, err := b.Pluck(ctx, column)
	if err != nil {
		return "", err
	}
	parts := make([]string, len(vals))
	for i, v := range vals {
		parts[i] = anyString(v)
	}
	return strings.Join(parts, glue), nil
}

// Exists reports whether any row matches.
func (b *Builder) Exists(ctx context.Context) (bool, error) {
	b.ApplyBeforeQueryCallbacks()
	sql, err := b.compile(func(c *Compiler) string { return b.grammar.CompileExists(c, b) })
	if err != nil {
		return false, err
	}
	var records []database.Record
	if b.useWriter {
		records, err = b.conn.SelectFromWriteConnection(ctx, sql, b.Bindings()...)
	} else {
		records, err = b.conn.Select(ctx, sql, b.Bindings()...)
	}
	if err != nil || len(records) == 0 {
		return false, err
	}
	return truthy(records[0].Value("exists")), nil
}

// DoesntExist reports whether no row matches.
func (b *Builder) DoesntExist(ctx context.Context) (bool, error) {
	ok, err := b.Exists(ctx)
	return !ok, err
}

// Count returns the number of rows (of columns, default *).
func (b *Builder) Count(ctx context.Context, columns ...any) (int64, error) {
	if len(columns) == 0 {
		columns = []any{"*"}
	}
	v, err := b.Aggregate(ctx, "count", columns...)
	return toInt64(v), err
}

// Min returns the minimum of column.
func (b *Builder) Min(ctx context.Context, column any) (any, error) {
	return b.Aggregate(ctx, "min", column)
}

// Max returns the maximum of column.
func (b *Builder) Max(ctx context.Context, column any) (any, error) {
	return b.Aggregate(ctx, "max", column)
}

// Sum returns the sum of column (0 when there are no rows).
func (b *Builder) Sum(ctx context.Context, column any) (any, error) {
	v, err := b.Aggregate(ctx, "sum", column)
	if err == nil && !truthy(v) {
		return int64(0), nil
	}
	return v, err
}

// Avg returns the average of column.
func (b *Builder) Avg(ctx context.Context, column any) (any, error) {
	return b.Aggregate(ctx, "avg", column)
}

// Average is an alias of Avg.
func (b *Builder) Average(ctx context.Context, column any) (any, error) { return b.Avg(ctx, column) }

// Aggregate runs an aggregate function over columns and returns its value
// (nil when there are no rows).
func (b *Builder) Aggregate(ctx context.Context, function string, columns ...any) (any, error) {
	if len(columns) == 0 {
		columns = []any{"*"}
	}
	cols := flattenColumns(columns)
	var clone *Builder
	if len(b.q.Unions) > 0 || b.q.Havings != nil {
		clone = b.Clone()
	} else {
		clone = b.CloneWithout("columns").CloneWithoutBindings(BindingSelect)
	}
	records, err := clone.SetAggregate(function, cols).Get(ctx, cols...)
	if err != nil || len(records) == 0 {
		return nil, err
	}
	return aggregateValue(records[0]), nil
}

func aggregateValue(r database.Record) any {
	for i, c := range r.Columns() {
		if strings.EqualFold(c, "aggregate") {
			return r.Values()[i]
		}
	}
	return nil
}

// NumericAggregate runs an aggregate and returns it as an int64 or a
// float64 (0 when there are no rows).
func (b *Builder) NumericAggregate(ctx context.Context, function string, columns ...any) (any, error) {
	v, err := b.Aggregate(ctx, function, columns...)
	if err != nil {
		return nil, err
	}
	if !truthy(v) {
		return int64(0), nil
	}
	switch x := v.(type) {
	case int64, float64:
		return x, nil
	case int:
		return int64(x), nil
	}
	s := anyString(v)
	if !strings.Contains(s, ".") {
		return toInt64(s), nil
	}
	f, _ := strconv.ParseFloat(s, 64)
	return f, nil
}

// SetAggregate sets the aggregate function; without groups it drops the
// orders.
func (b *Builder) SetAggregate(function string, columns []any) *Builder {
	b.q.Aggregate = &Aggregate{Function: function, Columns: columns}
	if len(b.q.Groups) == 0 {
		b.q.Orders = nil
		b.bindings[BindingOrder] = nil
	}
	return b
}

// Explain runs EXPLAIN on the select.
func (b *Builder) Explain(ctx context.Context) ([]database.Record, error) {
	sql, err := b.ToSQL()
	if err != nil {
		return nil, err
	}
	return b.conn.Select(ctx, "EXPLAIN "+sql, b.Bindings()...)
}

// --- inserts ----------------------------------------------------------------

// mapRow converts a map to a row with its columns sorted.
func mapRow(m map[string]any) Row {
	row := make(Row, 0, len(m))
	for _, k := range sortedKeys(m) {
		row = append(row, Pair{Column: k, Value: m[k]})
	}
	return row
}

func mapRows(values []map[string]any) []Row {
	rows := make([]Row, len(values))
	for i, m := range values {
		rows[i] = mapRow(m)
	}
	return rows
}

func rowBindings(rows []Row) []any {
	var out []any
	for _, r := range rows {
		for _, p := range r {
			if !isExpression(p.Value) {
				out = append(out, p.Value)
			}
		}
	}
	return out
}

// Insert inserts rows (columns sorted by name). No rows is a no-op.
func (b *Builder) Insert(ctx context.Context, values ...map[string]any) error {
	return b.InsertRows(ctx, mapRows(values)...)
}

// InsertRows inserts rows with their columns in the given order. Every
// row must list the same columns in the same order.
func (b *Builder) InsertRows(ctx context.Context, rows ...Row) error {
	if len(rows) == 0 {
		return nil
	}
	b.ApplyBeforeQueryCallbacks()
	sql, err := b.compile(func(c *Compiler) string { return b.grammar.CompileInsert(c, b, rows) })
	if err != nil {
		return err
	}
	return b.conn.Insert(ctx, sql, rowBindings(rows)...)
}

// InsertOrIgnore inserts rows, ignoring rows that fail constraints, and
// returns the number inserted.
func (b *Builder) InsertOrIgnore(ctx context.Context, values ...map[string]any) (int64, error) {
	if len(values) == 0 {
		return 0, nil
	}
	rows := mapRows(values)
	b.ApplyBeforeQueryCallbacks()
	sql, err := b.compile(func(c *Compiler) string { return b.grammar.CompileInsertOrIgnore(c, b, rows) })
	if err != nil {
		return 0, err
	}
	return b.conn.AffectingStatement(ctx, sql, rowBindings(rows)...)
}

// InsertOrIgnoreReturning inserts rows, ignoring conflicts (on uniqueBy,
// or any constraint when uniqueBy is nil), and returns the returning
// columns of the inserted rows (nil returning means *).
func (b *Builder) InsertOrIgnoreReturning(ctx context.Context, values []map[string]any, returning, uniqueBy []any) ([]database.Record, error) {
	if len(values) == 0 {
		return nil, nil
	}
	if uniqueBy != nil && len(uniqueBy) == 0 {
		return nil, errors.New("query: the unique columns must not be empty")
	}
	if returning == nil {
		returning = []any{"*"}
	} else if len(returning) == 0 {
		return nil, errors.New("query: the returning columns must not be empty")
	}
	rows := mapRows(values)
	b.ApplyBeforeQueryCallbacks()
	sql, err := b.compile(func(c *Compiler) string {
		return b.grammar.CompileInsertOrIgnoreReturning(c, b, rows, returning, uniqueBy)
	})
	if err != nil {
		return nil, err
	}
	records, err := b.conn.SelectFromWriteConnection(ctx, sql, rowBindings(rows)...)
	if err == nil && len(records) > 0 {
		b.conn.RecordsHaveBeenModified(ctx)
	}
	return records, err
}

// InsertGetID inserts one row and returns its numeric id (from sequence,
// default "id").
func (b *Builder) InsertGetID(ctx context.Context, values map[string]any, sequence ...string) (int64, error) {
	id, err := b.InsertGetKey(ctx, values, sequence...)
	if err != nil {
		return 0, err
	}
	if n, ok := numericID(id).(int64); ok {
		return n, nil
	}
	return 0, fmt.Errorf("query: the inserted id %v is not numeric; use InsertGetKey", id)
}

// InsertGetKey inserts one row and returns its id as the driver returned
// it (numeric ids as int64).
func (b *Builder) InsertGetKey(ctx context.Context, values map[string]any, sequence ...string) (any, error) {
	row := mapRow(values)
	seq := firstString(sequence, "")
	b.ApplyBeforeQueryCallbacks()
	sql, err := b.compile(func(c *Compiler) string { return b.grammar.CompileInsertGetID(c, b, row, seq) })
	if err != nil {
		return nil, err
	}
	return b.processor.ProcessInsertGetID(ctx, b, sql, rowBindings([]Row{row}), seq)
}

// InsertUsing inserts the rows selected by q (a builder, a func(*Builder)
// or SQL) into columns.
func (b *Builder) InsertUsing(ctx context.Context, columns []any, q any) (int64, error) {
	return b.insertUsing(ctx, columns, q, false)
}

// InsertOrIgnoreUsing is InsertUsing ignoring rows that fail constraints.
func (b *Builder) InsertOrIgnoreUsing(ctx context.Context, columns []any, q any) (int64, error) {
	return b.insertUsing(ctx, columns, q, true)
}

func (b *Builder) insertUsing(ctx context.Context, columns []any, q any, ignore bool) (int64, error) {
	b.ApplyBeforeQueryCallbacks()
	sub, bindings, err := b.createSub(q)
	if err != nil {
		return 0, err
	}
	sql, err := b.compile(func(c *Compiler) string {
		if ignore {
			return b.grammar.CompileInsertOrIgnoreUsing(c, b, columns, sub)
		}
		return b.grammar.CompileInsertUsing(c, b, columns, sub)
	})
	if err != nil {
		return 0, err
	}
	return b.conn.AffectingStatement(ctx, sql, cleanBindings(bindings)...)
}

// --- updates ----------------------------------------------------------------

// Update updates the matching rows (columns sorted by name) and returns
// the number affected. A value may be a subquery builder.
func (b *Builder) Update(ctx context.Context, values map[string]any) (int64, error) {
	return b.UpdatePairs(ctx, mapRow(values)...)
}

// UpdatePairs updates the matching rows with the columns in the given
// order.
func (b *Builder) UpdatePairs(ctx context.Context, values ...Pair) (int64, error) {
	b.ApplyBeforeQueryCallbacks()
	sqlValues := make([]Pair, len(values))
	bindValues := make([]Pair, len(values))
	for i, p := range values {
		sqlValues[i], bindValues[i] = p, p
		if s, ok := p.Value.(Subquery); ok {
			sub, bindings, err := b.parseSub(s)
			if err != nil {
				return 0, err
			}
			sqlValues[i].Value = Raw("(" + sub + ")")
			bindValues[i].Value = BindingList(bindings)
		}
	}
	var bindings []any
	sql, err := b.compile(func(c *Compiler) string {
		sql := b.grammar.CompileUpdate(c, b, sqlValues)
		bindings = b.grammar.PrepareBindingsForUpdate(c, b, bindValues)
		return sql
	})
	if err != nil {
		return 0, err
	}
	return b.conn.Update(ctx, sql, cleanBindings(bindings)...)
}

// UpdateFrom updates the matching rows using the joins as a from clause
// (Postgres).
func (b *Builder) UpdateFrom(ctx context.Context, values map[string]any) (int64, error) {
	pairs := mapRow(values)
	b.ApplyBeforeQueryCallbacks()
	var bindings []any
	sql, err := b.compile(func(c *Compiler) string {
		sql := b.grammar.CompileUpdateFrom(c, b, pairs)
		bindings = b.grammar.PrepareBindingsForUpdateFrom(c, b, pairs)
		return sql
	})
	if err != nil {
		return 0, err
	}
	return b.conn.Update(ctx, sql, cleanBindings(bindings)...)
}

// UpdateOrInsert updates the row matching attributes with values, or
// inserts attributes and values when none matches. values is a
// map[string]any or a func(exists bool) map[string]any.
func (b *Builder) UpdateOrInsert(ctx context.Context, attributes map[string]any, values any) (bool, error) {
	exists, err := b.Where(attributes).Exists(ctx)
	if err != nil {
		return false, err
	}
	var vals map[string]any
	switch v := values.(type) {
	case nil:
	case map[string]any:
		vals = v
	case func(bool) map[string]any:
		vals = v(exists)
	default:
		return false, fmt.Errorf("query: UpdateOrInsert values must be a map or a func(bool) map, got %T", values)
	}
	if !exists {
		merged := make(map[string]any, len(attributes)+len(vals))
		for k, v := range attributes {
			merged[k] = v
		}
		for k, v := range vals {
			merged[k] = v
		}
		return true, b.Insert(ctx, merged)
	}
	if len(vals) == 0 {
		return true, nil
	}
	n, err := b.Limit(1).Update(ctx, vals)
	return n > 0, err
}

// Upsert inserts rows, updating the update columns of rows that conflict
// on uniqueBy. update entries are column names (set from the conflicting
// row), Pair values or maps; nil updates every inserted column, and an
// empty non-nil update makes it a plain insert.
func (b *Builder) Upsert(ctx context.Context, values []map[string]any, uniqueBy []string, update []any) (int64, error) {
	if len(uniqueBy) == 0 {
		return 0, errors.New("query: the unique columns must not be empty")
	}
	if len(values) == 0 {
		return 0, nil
	}
	if update != nil && len(update) == 0 {
		if err := b.Insert(ctx, values...); err != nil {
			return 0, err
		}
		return 1, nil
	}
	rows := mapRows(values)
	var set []Pair
	if update == nil {
		for _, p := range rows[0] {
			set = append(set, Pair{Column: p.Column, Value: Excluded{}})
		}
	} else {
		for _, u := range update {
			switch x := u.(type) {
			case string:
				set = append(set, Pair{Column: x, Value: Excluded{}})
			case Pair:
				set = append(set, x)
			case map[string]any:
				set = append(set, mapRow(x)...)
			default:
				return 0, fmt.Errorf("query: upsert update entries must be column names, Pairs or maps, got %T", u)
			}
		}
	}
	unique := make([]any, len(uniqueBy))
	for i, u := range uniqueBy {
		unique[i] = u
	}
	b.ApplyBeforeQueryCallbacks()
	bindings := rowBindings(rows)
	for _, p := range set {
		if _, ok := p.Value.(Excluded); !ok && !isExpression(p.Value) {
			bindings = append(bindings, p.Value)
		}
	}
	sql, err := b.compile(func(c *Compiler) string { return b.grammar.CompileUpsert(c, b, rows, unique, set) })
	if err != nil {
		return 0, err
	}
	return b.conn.AffectingStatement(ctx, sql, bindings...)
}

// Increment adds amount (a number) to column, setting the extra columns
// too.
func (b *Builder) Increment(ctx context.Context, column string, amount any, extra ...map[string]any) (int64, error) {
	return b.IncrementEach(ctx, map[string]any{column: amount}, extra...)
}

// IncrementEach adds an amount to each column.
func (b *Builder) IncrementEach(ctx context.Context, columns map[string]any, extra ...map[string]any) (int64, error) {
	return b.incDec(ctx, columns, "+", "increment", extra)
}

// Decrement subtracts amount from column.
func (b *Builder) Decrement(ctx context.Context, column string, amount any, extra ...map[string]any) (int64, error) {
	return b.DecrementEach(ctx, map[string]any{column: amount}, extra...)
}

// DecrementEach subtracts an amount from each column.
func (b *Builder) DecrementEach(ctx context.Context, columns map[string]any, extra ...map[string]any) (int64, error) {
	return b.incDec(ctx, columns, "-", "decrement", extra)
}

func (b *Builder) incDec(ctx context.Context, columns map[string]any, op, name string, extra []map[string]any) (int64, error) {
	pairs := make([]Pair, 0, len(columns))
	for _, col := range sortedKeys(columns) {
		amount, ok := numericString(columns[col])
		if !ok {
			return 0, fmt.Errorf("query: non-numeric value passed as %s amount for column: '%s'", name, col)
		}
		pairs = append(pairs, Pair{Column: col, Value: Raw(b.wrap(col) + " " + op + " " + amount)})
	}
	for _, m := range extra {
		for _, k := range sortedKeys(m) {
			replaced := false
			for i := range pairs {
				if pairs[i].Column == k {
					pairs[i].Value, replaced = m[k], true
				}
			}
			if !replaced {
				pairs = append(pairs, Pair{Column: k, Value: m[k]})
			}
		}
	}
	return b.UpdatePairs(ctx, pairs...)
}

// numericString formats a numeric amount, rejecting non-numbers.
func numericString(v any) (string, bool) {
	switch x := v.(type) {
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return fmt.Sprint(x), true
	case float32:
		return strconv.FormatFloat(float64(x), 'f', -1, 32), true
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), true
	case string:
		s := strings.TrimSpace(x)
		if _, err := strconv.ParseFloat(s, 64); err == nil {
			return s, true
		}
	}
	return "", false
}

// --- deletes ----------------------------------------------------------------

// Delete deletes the matching rows (only the row with the given id when
// one is passed) and returns the number deleted.
func (b *Builder) Delete(ctx context.Context, id ...any) (int64, error) {
	if len(id) > 0 && id[0] != nil {
		from, _ := b.q.From.(string)
		b.Where(from+".id", "=", id[0])
	}
	b.ApplyBeforeQueryCallbacks()
	var bindings []any
	sql, err := b.compile(func(c *Compiler) string {
		sql := b.grammar.CompileDelete(c, b)
		bindings = b.grammar.PrepareBindingsForDelete(c, b)
		return sql
	})
	if err != nil {
		return 0, err
	}
	return b.conn.Delete(ctx, sql, cleanBindings(bindings)...)
}

// Truncate empties the table.
func (b *Builder) Truncate(ctx context.Context) error {
	b.ApplyBeforeQueryCallbacks()
	var stmts []Statement
	if _, err := b.compile(func(c *Compiler) string {
		stmts = b.grammar.CompileTruncate(c, b)
		return ""
	}); err != nil {
		return err
	}
	for _, s := range stmts {
		if err := b.conn.Statement(ctx, s.SQL, s.Bindings...); err != nil {
			return err
		}
	}
	return nil
}
