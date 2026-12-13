package strata

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"

	"github.com/shopspring/decimal"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
)

// ErrExistingModel is returned by SaveOrIgnore for a model that already
// exists (the source framework's LogicException).
var ErrExistingModel = errors.New("strata: cannot use SaveOrIgnore on an existing model")

// --- saveOrIgnore ----------------------------------------------------------------

// SaveOrIgnore inserts the new model m, ignoring a unique-constraint
// conflict (on the uniqueBy columns, or any unique constraint when none
// are given), the source framework's saveOrIgnore. It reports whether the
// row was inserted. Like Save it fires saving and creating; created and
// saved follow only when the row was inserted, and the key the database
// generated is stored in m. A model that exists is ErrExistingModel.
//
// It runs one "insert ... on conflict do nothing returning *" statement,
// which PostgreSQL, SQLite and MariaDB support; on MySQL and SQL Server
// the grammar returns an error, as in the source framework.
func SaveOrIgnore[T any](ctx context.Context, m T, uniqueBy ...string) (bool, error) {
	meta, err := MetaOf[T]()
	if err != nil {
		return false, err
	}
	if meta.Model(m).st().exists {
		return false, ErrExistingModel
	}
	conn, err := meta.conn(ctx)
	if err != nil {
		return false, err
	}
	if err := fire(ctx, Saving, m); err != nil {
		return false, err
	}
	saved, err := meta.performInsertOrIgnore(ctx, conn, m, uniqueBy)
	if err != nil || !saved {
		return false, err
	}
	err = fire(ctx, Saved, m)
	if err == nil && meta.hasTouches() {
		err = meta.touchOwners(ctx, m, nil)
	}
	meta.syncOriginal(m)
	return true, err
}

func (meta *Meta[T]) performInsertOrIgnore(ctx context.Context, conn *database.Connection, m T, uniqueBy []string) (bool, error) {
	if err := meta.setUniqueIDs(ctx, m); err != nil {
		return false, err
	}
	if err := fire(ctx, Creating, m); err != nil {
		return false, err
	}
	if err := meta.stampInsert(ctx, m, FreshTimestamp(ctx)); err != nil {
		return false, err
	}
	pk := meta.keyIndex()
	omitKey := meta.Incrementing && pk >= 0 && isZeroKey(meta.Value(m, pk))
	row, defaulted := meta.withoutDefaults(meta.insertRow(m, pk, omitKey))
	values := make(map[string]any, len(row))
	for _, p := range row {
		values[p.Column] = p.Value
	}
	var unique []any
	if len(uniqueBy) > 0 {
		unique = make([]any, len(uniqueBy))
		for i, c := range uniqueBy {
			unique[i] = c
		}
	}
	records, err := query.Table(conn, meta.Table).InsertOrIgnoreReturning(ctx, []map[string]any{values}, nil, unique)
	if err != nil || len(records) == 0 {
		return false, err
	}
	if meta.Incrementing && pk >= 0 {
		if id, ok := records[0].Get(meta.PrimaryKey); ok {
			if err := meta.set(m, pk, id); err != nil {
				return true, err
			}
		}
	}
	st := meta.Model(m).st()
	st.exists = true
	st.wasRecentlyCreated = true
	st.changes = nil
	if err := meta.readDefaults(ctx, conn, m, defaulted); err != nil {
		return true, err
	}
	return true, fire(ctx, Created, m)
}

// stampInsert sets the unset timestamp columns of a row being inserted.
func (meta *Meta[T]) stampInsert(ctx context.Context, m T, now any) error {
	if !meta.usesTimestamps(ctx) {
		return nil
	}
	for _, c := range []string{meta.UpdatedAt, meta.CreatedAt} {
		if i, ok := meta.column(c); ok && c != "" && isUnset(meta.Value(m, i)) {
			if err := meta.set(m, i, now); err != nil {
				return err
			}
		}
	}
	return nil
}

// insertRow returns m's columns for an insert: every column but the
// ReadOnly ones, and the key when omitKey is set. Times are converted to
// the SetLocation zone, as query bindings are, so that SQLite, which
// stores times as text, holds every time of a model in one zone.
func (meta *Meta[T]) insertRow(m T, pk int, omitKey bool) query.Row {
	ro := meta.readOnlyMask()
	row := make(query.Row, 0, len(meta.Columns))
	for i, c := range meta.Columns {
		if (ro != nil && ro[i]) || (omitKey && i == pk) {
			continue
		}
		row = append(row, query.Pair{Column: c, Value: zoneBinding(meta.Value(m, i))})
	}
	return row
}

// --- discardChanges --------------------------------------------------------------

// castRestorer is implemented by casts that record a snapshot of their
// value (CastSnapshotter): strataRestore replaces the value with a fresh
// copy decoded from the snapshot, so in-place changes made after the
// snapshot are dropped.
type castRestorer interface{ strataRestore() }

func (j *JSON[T]) strataRestore() {
	var zero T
	j.V = zero
	if j.raw != nil {
		_ = json.Unmarshal(j.raw, &j.V)
	}
}

func (e *Encrypted[T]) strataRestore() {
	var zero T
	e.V = zero
	if e.plain != nil {
		_ = e.setPlaintext(e.plain)
	}
}

// relationCopier copies a relation's field from one model to another
// (implemented by *Relation[P, R]).
type relationCopier[P any] interface{ copyRelation(dst, src P) }

func (r *Relation[P, R]) copyRelation(dst, src P) {
	switch {
	case r.One != nil:
		*r.One(dst) = *r.One(src)
	case r.Many != nil:
		*r.Many(dst) = *r.Many(src)
	}
}

// DiscardChanges resets m's columns to their original values: the values
// last loaded or saved, or the zero values for a model that was never
// either (the source framework's discardChanges). Loaded relations and
// the model's state are kept; Changes is cleared. In-place changes to
// JSON and Encrypted casts are dropped too. Fields that are neither
// columns nor relations take their values as of the last load or save.
// A model without dirty tracking cannot discard its changes.
func DiscardChanges[T any](m T) error {
	meta, err := MetaOf[T]()
	if err != nil {
		return err
	}
	if !meta.Track {
		return fmt.Errorf("strata: %s does not track changes", meta.Name)
	}
	cur := meta.New()
	meta.Copy(cur, m)
	st := *meta.Model(m).st()
	c := meta.New()
	if o := meta.orig(m); !isNil(o) {
		meta.Copy(c, o)
		for i := range meta.Columns {
			if r, ok := meta.Ptr(c, i).(castRestorer); ok {
				r.strataRestore()
			}
		}
	}
	meta.Copy(m, c)
	for _, rel := range meta.Relations {
		if cp, ok := rel.(relationCopier[T]); ok {
			cp.copyRelation(m, cur)
		}
	}
	st.changes = nil
	*meta.Model(m).st() = st
	return nil
}

// --- per-model increment and decrement ------------------------------------------

// Increment adds amount to a column of m, in the model and in its row,
// with optional extra column values (the source framework's model
// increment). Only that row is updated, along with its update timestamp;
// updating and updated fire around the write, and an error from updating
// cancels it after the model's fields were changed, as in the source
// framework. Afterwards the incremented columns are clean, while the
// extra columns stay dirty until the next save, as in the source
// framework. For a model that does not exist it increments every row of
// the table. It returns the number of rows affected.
func Increment[T any](ctx context.Context, m T, column string, amount any, extra ...map[string]any) (int64, error) {
	return modelIncDec(ctx, m, map[string]any{column: amount}, extra, true)
}

// Decrement subtracts amount from a column of m (see Increment).
func Decrement[T any](ctx context.Context, m T, column string, amount any, extra ...map[string]any) (int64, error) {
	return modelIncDec(ctx, m, map[string]any{column: amount}, extra, false)
}

// IncrementEach adds an amount to each column of m (see Increment).
func IncrementEach[T any](ctx context.Context, m T, columns map[string]any, extra ...map[string]any) (int64, error) {
	return modelIncDec(ctx, m, columns, extra, true)
}

// DecrementEach subtracts an amount from each column of m (see Increment).
func DecrementEach[T any](ctx context.Context, m T, columns map[string]any, extra ...map[string]any) (int64, error) {
	return modelIncDec(ctx, m, columns, extra, false)
}

// IncrementQuietly is Increment without model events.
func IncrementQuietly[T any](ctx context.Context, m T, column string, amount any, extra ...map[string]any) (int64, error) {
	return Increment(WithoutEvents(ctx), m, column, amount, extra...)
}

// DecrementQuietly is Decrement without model events.
func DecrementQuietly[T any](ctx context.Context, m T, column string, amount any, extra ...map[string]any) (int64, error) {
	return Decrement(WithoutEvents(ctx), m, column, amount, extra...)
}

// IncrementEachQuietly is IncrementEach without model events.
func IncrementEachQuietly[T any](ctx context.Context, m T, columns map[string]any, extra ...map[string]any) (int64, error) {
	return IncrementEach(WithoutEvents(ctx), m, columns, extra...)
}

// DecrementEachQuietly is DecrementEach without model events.
func DecrementEachQuietly[T any](ctx context.Context, m T, columns map[string]any, extra ...map[string]any) (int64, error) {
	return DecrementEach(WithoutEvents(ctx), m, columns, extra...)
}

func modelIncDec[T any](ctx context.Context, m T, columns map[string]any, extra []map[string]any, inc bool) (int64, error) {
	meta, err := MetaOf[T]()
	if err != nil {
		return 0, err
	}
	conn, err := meta.conn(ctx)
	if err != nil {
		return 0, err
	}
	return meta.incDec(ctx, conn, m, columns, mergeMaps(extra), inc)
}

func mergeMaps(sets []map[string]any) map[string]any {
	out := map[string]any{}
	for _, s := range sets {
		maps.Copy(out, s)
	}
	return out
}

// incDec is the source framework's incrementOrDecrement(Each).
func (meta *Meta[T]) incDec(ctx context.Context, conn *database.Connection, m T, columns, extra map[string]any, inc bool) (int64, error) {
	q := newQ(meta, conn)
	if !meta.Model(m).st().exists {
		return qIncDecEach(ctx, q, columns, extra, inc)
	}
	names := slices.Sorted(maps.Keys(columns))
	idx := make([]int, len(names))
	for j, c := range names {
		i, ok := meta.column(c)
		if !ok {
			return 0, fmt.Errorf("strata: %s has no column %q", meta.Name, c)
		}
		v, err := addAmount(meta.Value(m, i), columns[c], !inc)
		if err != nil {
			return 0, fmt.Errorf("strata: %s.%s: %w", meta.Name, c, err)
		}
		if err := meta.set(m, i, v); err != nil {
			return 0, err
		}
		idx[j] = i
	}
	if err := meta.fill(m, extra); err != nil {
		return 0, err
	}
	// The extra values are written as the model holds them (cast).
	for c := range extra {
		i, _ := meta.column(c)
		extra[c] = meta.Value(m, i)
	}
	if err := fire(ctx, Updating, m); err != nil {
		return 0, err
	}
	key, err := meta.saveKey(m)
	if err != nil {
		return 0, err
	}
	n, err := qIncDecEach(ctx, q.WithoutGlobalScopes().Where(meta.PrimaryKey, key), columns, extra, inc)
	if err != nil {
		return n, err
	}
	dirty := meta.dirty(m)
	changes := make(map[string]any, len(dirty))
	for _, i := range dirty {
		changes[meta.Columns[i]] = meta.Value(m, i)
	}
	meta.Model(m).st().changes = changes
	err = fire(ctx, Updated, m)
	meta.syncOriginalColumns(m, idx)
	return n, err
}

// syncOriginalColumns records the current values of the columns idx as
// their original ones (the source framework's syncOriginalAttributes).
func (meta *Meta[T]) syncOriginalColumns(m T, idx []int) {
	o := meta.orig(m)
	if !meta.Track || isNil(o) {
		return
	}
	for _, i := range idx {
		if meta.assign(o, i, meta.Value(m, i)) != nil {
			// A value that cannot be copied this way: record everything.
			meta.syncOriginal(m)
			return
		}
		if s, ok := meta.Ptr(o, i).(CastSnapshotter); ok {
			s.StrataSnapshot()
		}
	}
}

// addAmount returns cur plus (or, with neg, minus) amount: integers stay
// integers, floats and decimal strings (Decimal casts) keep their kind.
func addAmount(cur, amount any, neg bool) (any, error) {
	cur = numericValue(cur)
	amount = numericValue(amount)
	switch c := cur.(type) {
	case string, []byte:
		s, err := asString(c)
		if err != nil {
			return nil, err
		}
		d, err := decimal.NewFromString(s)
		if err != nil {
			return nil, err
		}
		a, err := decimal.NewFromString(fmt.Sprint(amount))
		if err != nil {
			return nil, err
		}
		if neg {
			a = a.Neg()
		}
		return d.Add(a).String(), nil
	case float64, float32:
		f, _ := asFloat(c)
		a, err := asFloat(amount)
		if err != nil {
			return nil, err
		}
		if neg {
			a = -a
		}
		return f + a, nil
	}
	switch a := amount.(type) {
	case float64, float32:
		f, err := asFloat(cur)
		if err != nil {
			return nil, err
		}
		af, _ := asFloat(a)
		if neg {
			af = -af
		}
		return f + af, nil
	case string:
		if _, err := strconv.ParseInt(a, 10, 64); err != nil {
			return addAmount(fmt.Sprint(cur), a, neg)
		}
	}
	n, err := asInt(cur)
	if err != nil {
		return nil, err
	}
	a, err := asInt(amount)
	if err != nil {
		return nil, err
	}
	if neg {
		a = -a
	}
	return n + a, nil
}

// numericValue unwraps a driver.Valuer and the common pointer kinds; nil
// pointers are nil (which counts as zero).
func numericValue(v any) any {
	if vr, ok := v.(driver.Valuer); ok {
		x, err := callValuer(vr)
		if err != nil {
			return v
		}
		return x
	}
	switch p := v.(type) {
	case *int64:
		if p != nil {
			return *p
		}
		return nil
	case *int:
		if p != nil {
			return *p
		}
		return nil
	case *int32:
		if p != nil {
			return *p
		}
		return nil
	case *float64:
		if p != nil {
			return *p
		}
		return nil
	}
	return v
}

// --- builder increments -------------------------------------------------------------

// IncrementEach adds an amount to each column of the matching rows, with
// optional extra column values, setting the update timestamp (the source
// framework's Builder::incrementEach).
func (q *Q[T]) IncrementEach(ctx context.Context, columns map[string]any, extra ...map[string]any) (int64, error) {
	return qIncDecEach(ctx, q, columns, mergeMaps(extra), true)
}

// DecrementEach subtracts an amount from each column of the matching rows.
func (q *Q[T]) DecrementEach(ctx context.Context, columns map[string]any, extra ...map[string]any) (int64, error) {
	return qIncDecEach(ctx, q, columns, mergeMaps(extra), false)
}

func qIncDecEach[T any](ctx context.Context, q *Q[T], columns, extra map[string]any, inc bool) (int64, error) {
	if err := q.Err(); err != nil {
		return 0, err
	}
	ex := map[string]any{}
	for _, p := range qWithUpdatedAt(ctx, q, extra) {
		ex[p.Column] = p.Value
	}
	b := qScoped(ctx, q).b
	if inc {
		return b.IncrementEach(ctx, columns, ex)
	}
	return b.DecrementEach(ctx, columns, ex)
}

// IncrementOptions configures IncrementOrCreate. The zero value
// increments "count" by 1 and creates with 1.
type IncrementOptions struct {
	// Column is the counter column; "" is "count".
	Column string
	// Default is the counter of a created model; nil is 1.
	Default any
	// Step is added to the counter of an existing model; nil is 1.
	Step any
	// Extra are other values written in both cases.
	Extra map[string]any
}

// IncrementOrCreate increments the counter on the first model matching
// attrs, or creates one from attrs, the extra values and the default
// counter (the source framework's incrementOrCreate).
func (q *Q[T]) IncrementOrCreate(ctx context.Context, attrs map[string]any, opts IncrementOptions) (T, error) {
	column, def, step, extra := opts.Column, opts.Default, opts.Step, opts.Extra
	if column == "" {
		column = "count"
	}
	if def == nil {
		def = 1
	}
	if step == nil {
		step = 1
	}
	values := maps.Clone(extra)
	if values == nil {
		values = map[string]any{}
	}
	values[column] = def
	m, err := q.FirstOrCreate(ctx, attrs, values)
	if err != nil || q.meta.Model(m).st().wasRecentlyCreated {
		return m, err
	}
	_, err = q.meta.incDec(ctx, q.conn, m, map[string]any{column: step}, maps.Clone(extra), true)
	return m, err
}
