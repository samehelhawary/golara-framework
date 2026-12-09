package strata

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
)

// Save inserts m when it does not exist yet, else updates its changed
// columns, maintaining the timestamps (the source framework's save).
//
// Inserts write every column: Go fields are always "set", so unlike the
// source framework a zero field is written as its zero value instead of
// leaving the column to its database default. An incrementing primary
// key that is zero is left out, and the key the database generates is
// stored in m. Updates write only the dirty columns, and do not query at
// all when nothing changed.
func Save[T any](ctx context.Context, m *T) error {
	meta, err := MetaOf[T]()
	if err != nil {
		return err
	}
	conn, err := meta.conn(ctx)
	if err != nil {
		return err
	}
	return meta.save(ctx, conn, m)
}

// Create inserts m (Save for a new model).
func Create[T any](ctx context.Context, m *T) error { return Save(ctx, m) }

func (meta *Meta[T]) save(ctx context.Context, conn *database.Connection, m *T) error {
	if meta.State(m).Exists {
		return meta.performUpdate(ctx, conn, m)
	}
	return meta.performInsert(ctx, conn, m)
}

func (meta *Meta[T]) performInsert(ctx context.Context, conn *database.Connection, m *T) error {
	if meta.usesTimestamps(ctx) {
		now := FreshTimestamp(ctx)
		for _, c := range []string{meta.UpdatedAt, meta.CreatedAt} {
			if i, ok := meta.column(c); ok && c != "" && isUnset(meta.Value(m, i)) {
				if err := meta.set(m, i, now); err != nil {
					return err
				}
			}
		}
	}
	pk := meta.keyIndex()
	getKey := meta.Incrementing && pk >= 0 && isZeroKey(meta.Value(m, pk))
	b := query.Table(conn, meta.Table)
	if getKey {
		values := make(map[string]any, len(meta.Columns))
		for i, c := range meta.Columns {
			if i != pk {
				values[c] = meta.Value(m, i)
			}
		}
		id, err := b.InsertGetKey(ctx, values, meta.PrimaryKey)
		if err != nil {
			return err
		}
		if err := meta.set(m, pk, id); err != nil {
			return err
		}
	} else {
		row := make(query.Row, len(meta.Columns))
		for i, c := range meta.Columns {
			row[i] = query.Pair{Column: c, Value: meta.Value(m, i)}
		}
		if err := b.InsertRows(ctx, row); err != nil {
			return err
		}
	}
	st := meta.State(m)
	st.Exists = true
	st.WasRecentlyCreated = true
	st.Changes = nil
	meta.syncOriginal(m)
	return nil
}

// saveKey returns the key the row was loaded with (the source framework's
// getKeyForSaveQuery), so a changed key still updates the right row.
func (meta *Meta[T]) saveKey(m *T) (any, error) {
	pk := meta.keyIndex()
	if pk < 0 {
		return nil, fmt.Errorf("strata: %s has no primary key", meta.Name)
	}
	if o := meta.orig(m); o != nil {
		return meta.Value(o, pk), nil
	}
	return meta.Value(m, pk), nil
}

func (meta *Meta[T]) performUpdate(ctx context.Context, conn *database.Connection, m *T) error {
	if len(meta.dirty(m)) == 0 {
		return nil
	}
	if meta.usesTimestamps(ctx) {
		if i, ok := meta.column(meta.UpdatedAt); ok && meta.UpdatedAt != "" && (!meta.Track || !meta.isDirtyColumn(m, i)) {
			if err := meta.set(m, i, FreshTimestamp(ctx)); err != nil {
				return err
			}
		}
	}
	key, err := meta.saveKey(m)
	if err != nil {
		return err
	}
	dirty := meta.dirty(m)
	pairs := make([]query.Pair, len(dirty))
	changes := make(map[string]any, len(dirty))
	for j, i := range dirty {
		v := meta.Value(m, i)
		pairs[j] = query.Pair{Column: meta.Columns[i], Value: v}
		changes[meta.Columns[i]] = v
	}
	if _, err := query.Table(conn, meta.Table).Where(meta.PrimaryKey, "=", key).UpdatePairs(ctx, pairs...); err != nil {
		return err
	}
	st := meta.State(m)
	st.Changes = changes
	meta.syncOriginal(m)
	return nil
}

// Delete deletes m by its key. A model that does not exist is left alone.
func Delete[T any](ctx context.Context, m *T) error {
	meta, err := MetaOf[T]()
	if err != nil {
		return err
	}
	if !meta.State(m).Exists {
		return nil
	}
	conn, err := meta.conn(ctx)
	if err != nil {
		return err
	}
	key, err := meta.saveKey(m)
	if err != nil {
		return err
	}
	if _, err := query.Table(conn, meta.Table).Where(meta.PrimaryKey, "=", key).Delete(ctx); err != nil {
		return err
	}
	meta.State(m).Exists = false
	return nil
}

// Fresh reloads m from the database into a new model; ok is false when m
// does not exist or its row is gone.
func Fresh[T any](ctx context.Context, m *T) (T, bool, error) {
	var zero T
	meta, err := MetaOf[T]()
	if err != nil {
		return zero, false, err
	}
	if !meta.State(m).Exists {
		return zero, false, nil
	}
	key, err := meta.saveKey(m)
	if err != nil {
		return zero, false, err
	}
	return Query[T](ctx).Find(ctx, key)
}

// Refresh reloads m's columns from the database. A model that does not
// exist is left alone; a deleted row is a *NotFoundError.
func Refresh[T any](ctx context.Context, m *T) error {
	meta, err := MetaOf[T]()
	if err != nil {
		return err
	}
	if !meta.State(m).Exists {
		return nil
	}
	fresh, ok, err := Fresh(ctx, m)
	if err != nil {
		return err
	}
	if !ok {
		key, _ := meta.saveKey(m)
		return meta.notFound(key)
	}
	*m = fresh
	return nil
}

// Replicate returns a new, unsaved copy of m without its key, its
// timestamps and the except columns.
func Replicate[T any](m *T, except ...string) (T, error) {
	c := *m
	meta, err := MetaOf[T]()
	if err != nil {
		return c, err
	}
	*meta.State(&c) = State{}
	skip := append([]string{meta.PrimaryKey, meta.CreatedAt, meta.UpdatedAt}, except...)
	for _, name := range skip {
		if i, ok := meta.column(name); ok && name != "" {
			if err := meta.set(&c, i, nil); err != nil {
				return c, err
			}
		}
	}
	return c, nil
}

// Touch sets the update timestamp (or the given columns) to now and
// saves m. Without timestamps and columns it does nothing.
func Touch[T any](ctx context.Context, m *T, columns ...string) error {
	meta, err := MetaOf[T]()
	if err != nil {
		return err
	}
	now := FreshTimestamp(ctx)
	if len(columns) == 0 {
		if !meta.usesTimestamps(ctx) || meta.UpdatedAt == "" {
			return nil
		}
		columns = []string{meta.UpdatedAt}
	}
	for _, c := range columns {
		i, ok := meta.column(c)
		if !ok {
			return fmt.Errorf("strata: %s has no column %q", meta.Name, c)
		}
		if err := meta.set(m, i, now); err != nil {
			return err
		}
	}
	return Save(WithoutTimestamps(ctx), m)
}

// Is reports whether a and b are the same row: the same non-nil key on
// the same table and connection.
func Is[T any](a, b *T) bool {
	if a == nil || b == nil {
		return false
	}
	meta, err := MetaOf[T]()
	if err != nil {
		return false
	}
	ka, kb := meta.key(a), meta.key(b)
	return !isZeroKey(ka) && equivalent(normalizeKey(ka), normalizeKey(kb))
}

// IsNot is the opposite of Is.
func IsNot[T any](a, b *T) bool { return !Is(a, b) }

// --- package-level queries ------------------------------------------------------

// Find returns the model with the key id; ok is false when there is none.
func Find[T any](ctx context.Context, id any) (T, bool, error) {
	return Query[T](ctx).Find(ctx, id)
}

// FindOrFail returns the model with the key id or a *NotFoundError.
func FindOrFail[T any](ctx context.Context, id any) (T, error) {
	return Query[T](ctx).FindOrFail(ctx, id)
}

// All returns every model.
func All[T any](ctx context.Context) ([]T, error) { return Query[T](ctx).Get(ctx) }

// --- create helpers ---------------------------------------------------------------

// newModel returns a model filled with the merged attribute maps.
func (q *Q[T]) newModel(sets ...map[string]any) (T, error) {
	var m T
	for _, attrs := range sets {
		if err := q.meta.fill(&m, attrs); err != nil {
			return m, err
		}
	}
	return m, nil
}

// Create fills a new model with attrs and inserts it.
func (q *Q[T]) Create(ctx context.Context, attrs map[string]any) (T, error) {
	if err := q.Err(); err != nil {
		var zero T
		return zero, err
	}
	m, err := q.newModel(attrs)
	if err != nil {
		return m, err
	}
	return m, q.meta.save(ctx, q.conn, &m)
}

// FirstOrNew returns the first model matching attrs, or a new unsaved
// model filled with attrs and values.
func (q *Q[T]) FirstOrNew(ctx context.Context, attrs, values map[string]any) (T, error) {
	if err := q.Err(); err != nil {
		var zero T
		return zero, err
	}
	m, ok, err := q.Clone().Where(attrs).First(ctx)
	if err != nil || ok {
		return m, err
	}
	return q.newModel(attrs, values)
}

// FirstOrCreate returns the first model matching attrs, or creates one
// from attrs and values (through CreateOrFirst).
func (q *Q[T]) FirstOrCreate(ctx context.Context, attrs, values map[string]any) (T, error) {
	if err := q.Err(); err != nil {
		var zero T
		return zero, err
	}
	m, ok, err := q.Clone().Where(attrs).First(ctx)
	if err != nil || ok {
		return m, err
	}
	return q.CreateOrFirst(ctx, attrs, values)
}

// CreateOrFirst tries to create a model from attrs and values; when a
// unique constraint rejects it, it returns the existing model matching
// attrs (read from the write connection). Inside a transaction the
// insert runs in a savepoint, so the failure does not abort it.
func (q *Q[T]) CreateOrFirst(ctx context.Context, attrs, values map[string]any) (T, error) {
	if err := q.Err(); err != nil {
		var zero T
		return zero, err
	}
	merged := maps.Clone(attrs)
	if merged == nil {
		merged = map[string]any{}
	}
	maps.Copy(merged, values)
	var m T
	create := func(ctx context.Context) error {
		var err error
		m, err = q.Create(ctx, merged)
		return err
	}
	var err error
	if q.conn.TransactionLevel(ctx) > 0 {
		err = q.conn.Transaction(ctx, create)
	} else {
		err = create(ctx)
	}
	if err == nil || !database.IsUniqueConstraintViolation(err) {
		return m, err
	}
	found, ok, ferr := q.Clone().UseWritePDO().Where(attrs).First(ctx)
	if ferr != nil {
		return found, ferr
	}
	if !ok {
		return found, err
	}
	return found, nil
}

// UpdateOrCreate updates the first model matching attrs with values, or
// creates one from attrs and values.
func (q *Q[T]) UpdateOrCreate(ctx context.Context, attrs, values map[string]any) (T, error) {
	m, err := q.FirstOrCreate(ctx, attrs, values)
	if err != nil || q.meta.State(&m).WasRecentlyCreated {
		return m, err
	}
	if err := q.meta.fill(&m, values); err != nil {
		return m, err
	}
	return m, q.meta.save(ctx, q.conn, &m)
}

// --- bulk writes -------------------------------------------------------------------

// Insert inserts rows as given, without models or timestamps (like the
// source framework, where insert goes straight to the query builder).
func (q *Q[T]) Insert(ctx context.Context, values ...map[string]any) error {
	if err := q.Err(); err != nil {
		return err
	}
	return q.b.Insert(ctx, values...)
}

// Upsert inserts rows or updates the update columns of rows that
// conflict on uniqueBy, adding the timestamps like the source framework.
// A nil update updates every column of the first row.
func (q *Q[T]) Upsert(ctx context.Context, values []map[string]any, uniqueBy []string, update []any) (int64, error) {
	if err := q.Err(); err != nil {
		return 0, err
	}
	if len(values) == 0 {
		return 0, nil
	}
	if update == nil {
		for _, k := range slices.Sorted(maps.Keys(values[0])) {
			update = append(update, k)
		}
	}
	if q.meta.usesTimestamps(ctx) {
		now := FreshTimestamp(ctx)
		rows := make([]map[string]any, len(values))
		for i, row := range values {
			r := make(map[string]any, len(row)+2)
			for _, c := range []string{q.meta.CreatedAt, q.meta.UpdatedAt} {
				if c != "" {
					r[c] = now
				}
			}
			maps.Copy(r, row)
			rows[i] = r
		}
		values = rows
		if c := q.meta.UpdatedAt; c != "" && !slices.ContainsFunc(update, func(v any) bool { s, ok := v.(string); return ok && s == c }) {
			update = append(update, c)
		}
	}
	return q.b.Upsert(ctx, values, uniqueBy, update)
}

// Update updates the matching rows, setting the update timestamp like the
// source framework.
func (q *Q[T]) Update(ctx context.Context, values map[string]any) (int64, error) {
	if err := q.Err(); err != nil {
		return 0, err
	}
	return q.b.UpdatePairs(ctx, q.withUpdatedAt(ctx, values)...)
}

// withUpdatedAt orders the values by column and adds the qualified update
// timestamp, as the source framework's addUpdatedAtColumn does.
func (q *Q[T]) withUpdatedAt(ctx context.Context, values map[string]any) []query.Pair {
	values = maps.Clone(values)
	var stamp *query.Pair
	if q.meta.usesTimestamps(ctx) && q.meta.UpdatedAt != "" {
		col := q.meta.UpdatedAt
		qualified := q.fromAlias() + "." + col
		v, ok := values[qualified]
		if !ok {
			if v, ok = values[col]; !ok {
				v = FreshTimestamp(ctx)
			}
		}
		delete(values, col)
		delete(values, qualified)
		stamp = &query.Pair{Column: qualified, Value: v}
	}
	pairs := make([]query.Pair, 0, len(values)+1)
	for _, k := range slices.Sorted(maps.Keys(values)) {
		pairs = append(pairs, query.Pair{Column: k, Value: values[k]})
	}
	if stamp != nil {
		pairs = append(pairs, *stamp)
	}
	return pairs
}

// fromAlias returns the alias of the from table ("users" for "users as u"
// is "u").
func (q *Q[T]) fromAlias() string {
	from, ok := q.b.Clauses().From.(string)
	if !ok {
		return q.meta.Table
	}
	lower := strings.ToLower(from)
	if i := strings.LastIndex(lower, " as "); i >= 0 {
		return strings.TrimSpace(from[i+4:])
	}
	return from
}

// Increment adds amount to a column of the matching rows, with optional
// extra column values, setting the update timestamp.
func (q *Q[T]) Increment(ctx context.Context, column string, amount any, extra ...map[string]any) (int64, error) {
	return q.incDec(ctx, column, amount, extra, true)
}

// Decrement subtracts amount from a column of the matching rows.
func (q *Q[T]) Decrement(ctx context.Context, column string, amount any, extra ...map[string]any) (int64, error) {
	return q.incDec(ctx, column, amount, extra, false)
}

func (q *Q[T]) incDec(ctx context.Context, column string, amount any, extra []map[string]any, inc bool) (int64, error) {
	if err := q.Err(); err != nil {
		return 0, err
	}
	values := map[string]any{}
	for _, e := range extra {
		maps.Copy(values, e)
	}
	ex := map[string]any{}
	for _, p := range q.withUpdatedAt(ctx, values) {
		ex[p.Column] = p.Value
	}
	if inc {
		return q.b.Increment(ctx, column, amount, ex)
	}
	return q.b.Decrement(ctx, column, amount, ex)
}

// Delete deletes the matching rows.
func (q *Q[T]) Delete(ctx context.Context) (int64, error) {
	if err := q.Err(); err != nil {
		return 0, err
	}
	return q.b.Delete(ctx)
}
