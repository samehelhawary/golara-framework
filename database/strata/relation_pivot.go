package strata

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
	"github.com/samehelhawary/golara-framework/support/str"
)

// This file implements BelongsToMany relations (the source framework's
// BelongsToMany and InteractsWithPivotTable): the related query joined to
// the pivot table, eager loading, pivot access and the pivot writes
// (attach, detach, sync, toggle, updateExistingPivot).
//
// The related models of a BelongsToMany query are scanned through a copy
// of the related Meta that has one extra column per selected pivot
// column ("pivot_<column>"); the scan destinations of those columns store
// the values in the model's State.pivot. The ordinary scan path is
// unchanged and pays nothing for it.

// pivotKeys are the resolved table and key names of a BelongsToMany
// relation.
type pivotKeys struct {
	table           string
	foreignPivotKey string
	relatedPivotKey string
	relatedKey      string
	createdAt       string
	updatedAt       string
	// morphType is the pivot's type column of MorphToMany and
	// MorphedByMany relations ("" for BelongsToMany) and morphClass the
	// alias every pivot row of the relation carries in it.
	morphType  string
	morphClass string
	// columns are the pivot columns selected with the related models:
	// the two pivot keys, PivotColumns and the timestamps when on.
	columns []string
	// aliases are the select expressions of the pivot columns:
	// "table.column as pivot_column".
	aliases []any
	// accessor is the key of the pivot in serialized output (the
	// relation's PivotAccessor); timestamps is set when the pivot keeps
	// created_at/updated_at.
	accessor   string
	timestamps bool
	// values are the relation's PivotValues (withPivotValue): where
	// conditions on the pivot and written on attach.
	values map[string]any
}

// whereValues adds the pivot values as where conditions, qualified with
// the pivot table when qualify is set.
func (k *pivotKeys) whereValues(where func(column string, op string, value any), qualify bool) {
	for _, c := range sortedKeys(k.values) {
		col := c
		if qualify {
			col = k.qualify(c)
		}
		where(col, "=", k.values[c])
	}
}

// pivotRelation is the per-relation runtime state of a BelongsToMany
// relation: its resolved keys and the related Meta that scans the pivot
// columns.
type pivotRelation[P, R any] struct {
	keys    pivotKeys
	parent  *Meta[P]
	related *Meta[R]
	// pCol is the parent key column of P, rCol the related key column of R.
	pCol, rCol int
	// conn returns the connection of the pivot writes: the related
	// query's (R's own, else the parent's).
	conn func(context.Context) (*database.Connection, error)
	// scan is related plus the "pivot_<column>" columns.
	scan *Meta[R]
}

var (
	// pivotRelations caches the pivotRelation of each *Relation.
	pivotRelations sync.Map // any(*Relation[P, R]) → *pivotRelation[P, R]
	// pivotScanMetas maps a pivot scan Meta to its keys, so the pivot
	// constraints of Q (WherePivot...) find the pivot table.
	pivotScanMetas sync.Map // any(*Meta[R]) → *pivotKeys
)

// pivot returns the resolved runtime state of the relation. The key names
// come from Resolve, which fills the empty ones with the source
// framework's defaults.
func relPivot[P, R any](r *Relation[P, R]) (*pivotRelation[P, R], error) {
	if v, ok := pivotRelations.Load(r); ok {
		return v.(*pivotRelation[P, R]), nil
	}
	if !r.Kind.pivoted() {
		return nil, fmt.Errorf("strata: relation %q is a %s relation, not belongsToMany", r.Name, r.Kind)
	}
	if err := r.Resolve(); err != nil {
		return nil, err
	}
	var class string
	if r.Kind.morph() {
		var err error
		if class, err = relMorphClass(r); err != nil {
			return nil, err
		}
	}
	pr := &pivotRelation[P, R]{keys: relPivotKeys(r, r.pm, class), parent: r.pm, related: r.rm, pCol: r.pCol, rCol: r.rCol, conn: func(ctx context.Context) (*database.Connection, error) { return relRelatedConn(ctx, r) }}
	pr.scan = pivotScanMeta(r.rm, &pr.keys)
	actual, _ := pivotRelations.LoadOrStore(r, pr)
	pr = actual.(*pivotRelation[P, R])
	pivotScanMetas.Store(pr.scan, &pr.keys)
	return pr, nil
}

// pivotKeys returns the pivot table, keys and selected pivot columns of
// the resolved relation. The pivot timestamps are the parent's timestamp
// column names, as the source's pivotCreatedAt/pivotUpdatedAt default.
//
// class is the morph alias of a MorphToMany or MorphedByMany relation,
// whose type column is selected with the keys (the source's
// MorphToMany::aliasedPivotColumns).
func relPivotKeys[P, R any](r *Relation[P, R], parent *Meta[P], class string) pivotKeys {
	k := pivotKeys{
		table: r.Table, foreignPivotKey: r.ForeignPivotKey, relatedPivotKey: r.RelatedPivotKey,
		relatedKey: r.RelatedKey, createdAt: parent.CreatedAt, updatedAt: parent.UpdatedAt,
	}
	if r.Kind.morph() {
		k.morphType, k.morphClass = r.MorphType, class
	}
	k.accessor, k.timestamps = r.PivotAccessor, r.PivotTimestamps
	k.values = r.PivotValues
	if k.accessor == "" {
		k.accessor = "pivot"
	}
	if k.createdAt == "" {
		k.createdAt = "created_at"
	}
	if k.updatedAt == "" {
		k.updatedAt = "updated_at"
	}
	k.columns = []string{k.foreignPivotKey, k.relatedPivotKey}
	if k.morphType != "" {
		k.columns = append(k.columns, k.morphType)
	}
	extra := r.PivotColumns
	if r.PivotTimestamps {
		extra = append(slices.Clip(extra), k.createdAt, k.updatedAt)
	}
	for _, c := range extra {
		if !slices.Contains(k.columns, c) {
			k.columns = append(k.columns, c)
		}
	}
	k.aliases = make([]any, len(k.columns))
	for i, c := range k.columns {
		k.aliases[i] = k.qualify(c) + " as pivot_" + c
	}
	return k
}

// hasPivotColumn reports whether column is one of the selected pivot
// columns (the source's hasPivotColumn).
func (k *pivotKeys) hasPivotColumn(column string) bool { return slices.Contains(k.columns, column) }

// qualify returns "pivot_table.column".
func (k *pivotKeys) qualify(column string) string {
	if strings.Contains(column, ".") {
		return column
	}
	return k.table + "." + column
}

// pivotScanMeta returns a copy of related with one more column per pivot
// column, "pivot_<column>", whose values live in State.pivot.
func pivotScanMeta[R any](related *Meta[R], k *pivotKeys) *Meta[R] {
	n := len(related.Columns)
	cols := make([]string, n, n+len(k.columns))
	copy(cols, related.Columns)
	for _, c := range k.columns {
		cols = append(cols, "pivot_"+c)
	}
	state := related.Model
	return &Meta[R]{
		Name: related.Name, Table: related.Table, Connection: related.Connection,
		PrimaryKey: related.PrimaryKey, KeyType: related.KeyType, Incrementing: related.Incrementing,
		Timestamps: related.Timestamps, CreatedAt: related.CreatedAt, UpdatedAt: related.UpdatedAt,
		Columns: cols, Track: related.Track,
		SoftDelete: related.SoftDelete, UniqueIDs: related.UniqueIDs, UniqueIDColumns: related.UniqueIDColumns,
		Relations: related.Relations, Fillable: related.Fillable, Guarded: related.Guarded,
		Model: state, New: related.New, Copy: related.Copy, NewN: related.NewN, size: related.size,
		Ptr: func(m R, i int) any {
			if i < n {
				return related.Ptr(m, i)
			}
			return &pivotDest{st: state(m).st(), column: k.columns[i-n], keys: k}
		},
		Value: func(m R, i int) any {
			if i < n {
				return related.Value(m, i)
			}
			return state(m).st().pivotRow()[k.columns[i-n]]
		},
	}
}

// pivotDest scans one pivot column into State.pivot.
type pivotDest struct {
	st     *modelState
	column string
	keys   *pivotKeys
}

func (d *pivotDest) Scan(src any) error {
	x := d.st.more()
	if x.pivot == nil {
		x.pivot = make(map[string]any, 4)
	}
	if d.keys != nil {
		x.pivotInfo = d.keys
	}
	if b, ok := src.([]byte); ok {
		// The driver may reuse the buffer; text is what the source holds.
		src = string(bytes.Clone(b))
	}
	x.pivot[d.column] = src
	return nil
}

// --- reading -------------------------------------------------------------------

// pivotQuery turns q (a query for R on R's Meta) into the BelongsToMany
// query: joined to the pivot table and selecting the pivot columns, on the
// pivot scan Meta. The join is added once; the pivot columns are added
// whenever they are missing from the select list (a Select after the
// query was turned replaces them).
func (pr *pivotRelation[P, R]) pivotQuery(q *Q[R]) *Q[R] {
	k := &pr.keys
	if q.meta != pr.scan {
		nq := *q
		nq.meta = pr.scan
		nq.b.Join(k.table, pr.related.qualify(k.relatedKey), "=", k.qualify(k.relatedPivotKey))
		if k.morphType != "" {
			// The source's MorphToMany::addWhereConstraints and
			// addEagerConstraints.
			nq.b.Where(k.qualify(k.morphType), "=", k.morphClass)
		}
		k.whereValues(func(c, op string, v any) { nq.b.Where(c, op, v) }, true)
		q = &nq
	}
	cols := q.b.Clauses().Columns
	if cols == nil {
		q.b.Select(pr.related.Table + ".*")
	}
	var missing []any
	for _, a := range k.aliases {
		if !slices.Contains(cols, a) {
			missing = append(missing, a)
		}
	}
	if len(missing) > 0 {
		q.b.AddSelect(missing...)
	}
	return q
}

// parentKey returns the value of p's ParentKey column.
func (pr *pivotRelation[P, R]) parentKey(p P) any { return pr.parent.Value(p, pr.pCol) }

// belongsToManyBase returns the related query of the relation without a
// parent constraint: R joined to the pivot table, selecting the pivot
// columns, on the parent's connection (or R's own). Eager loading should
// start from it (or turn its query with belongsToManyJoin) so that
// constraints may use the pivot (WherePivot...).
func relBelongsToManyBase[P, R any](ctx context.Context, r *Relation[P, R]) *Q[R] {
	pr, err := relPivot(r)
	if err != nil {
		return errQ[R](err)
	}
	conn, err := relParentConn(ctx, r)
	if err != nil {
		return errQ[R](err)
	}
	return pr.pivotQuery(relRelatedQ(ctx, r, conn))
}

// belongsToManyJoin turns a query for R into the relation's pivot query
// (see belongsToManyBase); errors are recorded on the query.
func relBelongsToManyJoin[P, R any](r *Relation[P, R], q *Q[R]) *Q[R] {
	pr, err := relPivot(r)
	if err != nil {
		if q.err == nil {
			q.err = err
		}
		return q
	}
	return pr.pivotQuery(q)
}

// belongsToManyQuery returns the query for the related models of p: R
// joined to the pivot table where the pivot's foreign key is p's key,
// selecting R's columns and the pivot columns (read them with PivotOf).
// Selecting other columns with Select drops the pivot columns; add
// columns with AddSelect instead.
func relBelongsToManyQuery[P, R any](ctx context.Context, r *Relation[P, R], p P) *Q[R] {
	q := relBelongsToManyBase(ctx, r)
	if q.err != nil {
		return q
	}
	pr, _ := relPivot(r)
	q.b.Where(pr.keys.qualify(pr.keys.foreignPivotKey), "=", pr.parentKey(p))
	return q
}

// belongsToManyEager loads the related models of all parents with one
// query: q is the related query with the eager constraints and nested
// loads already applied (normally started from belongsToManyBase). Each
// parent receives its models, in query order, in r.Many (nil when it has
// none); the caller marks the relation loaded.
func relBelongsToManyEager[P, R any](ctx context.Context, r *Relation[P, R], parents []P, q *Q[R]) error {
	pr, err := relPivot(r)
	if err != nil {
		return err
	}
	keyOf := pr.keyNormalizer()
	keys := make([]any, 0, len(parents))
	seen := make(map[any]bool, len(parents))
	for _, p := range parents {
		k := pr.parentKey(p)
		if isZeroKey(k) {
			continue
		}
		if nk := keyOf(k); !seen[nk] {
			seen[nk] = true
			keys = append(keys, k)
		}
	}
	groups := map[any][]R{}
	if len(keys) > 0 {
		q = pr.pivotQuery(q)
		q.b.WhereIn(pr.keys.qualify(pr.keys.foreignPivotKey), keys)
		models, err := q.Get(ctx)
		if err != nil {
			return err
		}
		for i := range models {
			fk := keyOf(pr.related.Model(models[i]).st().pivotRow()[pr.keys.foreignPivotKey])
			groups[fk] = append(groups[fk], models[i])
		}
	}
	for _, p := range parents {
		*r.Many(p) = groups[keyOf(pr.parentKey(p))]
	}
	return nil
}

// keyNormalizer returns a function that makes parent key values of
// different Go types (int64, int, "1") compare equal, by the parent's
// key type.
func (pr *pivotRelation[P, R]) keyNormalizer() func(any) any {
	if pr.parent.KeyType == KeyInt {
		return func(v any) any {
			if n, err := asInt(v); err == nil {
				return n
			}
			return normalizeKey(v)
		}
	}
	return func(v any) any {
		if s, err := asString(v); err == nil {
			return s
		}
		return normalizeKey(v)
	}
}

// PivotOf returns the pivot row of m, by column, when m was loaded
// through a belongsToMany relation (the source's $model->pivot); nil
// otherwise. The map is m's own: changing it does not write the pivot
// table (use UpdateExistingPivot).
func PivotOf[T any](m T) map[string]any {
	meta, err := MetaOf[T]()
	if err != nil {
		return nil
	}
	return meta.Model(m).st().pivotRow()
}

// PivotAs returns the pivot row of m as a V, a registered pivot model
// (the source's using()): the pivot columns that V has are assigned and
// the model is marked as existing. ok is false when m has no pivot row.
func PivotAs[V, T any](m T) (v V, ok bool, err error) {
	row := PivotOf(m)
	if row == nil {
		return v, false, nil
	}
	meta, err := MetaOf[V]()
	if err != nil {
		return v, false, err
	}
	v = meta.New()
	for c, val := range row {
		if i, ok := meta.column(c); ok {
			if err := meta.set(v, i, val); err != nil {
				return v, false, err
			}
		}
	}
	meta.Model(v).st().exists = true
	return v, true, nil
}

// --- pivot constraints -------------------------------------------------------------

// pivotKeysOf returns the pivot keys of a BelongsToMany query, recording
// an error on q when it is not one.
func qPivotKeysOf[T any](q *Q[T], method string) *pivotKeys {
	if q.meta != nil {
		if v, ok := pivotScanMetas.Load(q.meta); ok {
			return v.(*pivotKeys)
		}
	}
	if q.err == nil {
		q.err = fmt.Errorf("strata: %s needs a belongsToMany relation query", method)
	}
	return nil
}

// WherePivot adds a where clause on a pivot column of a belongsToMany
// relation query (the source's wherePivot).
func (q *Q[T]) WherePivot(column string, args ...any) *Q[T] {
	if k := qPivotKeysOf(q, "WherePivot"); k != nil {
		q.b.Where(k.qualify(column), qArgs(q, args)...)
	}
	return q
}

// OrWherePivot is WherePivot joined with "or".
func (q *Q[T]) OrWherePivot(column string, args ...any) *Q[T] {
	if k := qPivotKeysOf(q, "OrWherePivot"); k != nil {
		q.b.OrWhere(k.qualify(column), qArgs(q, args)...)
	}
	return q
}

// WherePivotNot adds a negated where clause on a pivot column.
func (q *Q[T]) WherePivotNot(column string, args ...any) *Q[T] {
	if k := qPivotKeysOf(q, "WherePivotNot"); k != nil {
		q.b.WhereNot(k.qualify(column), qArgs(q, args)...)
	}
	return q
}

// WherePivotIn adds a "where in" clause on a pivot column.
func (q *Q[T]) WherePivotIn(column string, values any) *Q[T] {
	if k := qPivotKeysOf(q, "WherePivotIn"); k != nil {
		q.b.WhereIn(k.qualify(column), qArg(q, values))
	}
	return q
}

// OrWherePivotIn is WherePivotIn joined with "or".
func (q *Q[T]) OrWherePivotIn(column string, values any) *Q[T] {
	if k := qPivotKeysOf(q, "OrWherePivotIn"); k != nil {
		q.b.OrWhereIn(k.qualify(column), qArg(q, values))
	}
	return q
}

// WherePivotNotIn adds a "where not in" clause on a pivot column.
func (q *Q[T]) WherePivotNotIn(column string, values any) *Q[T] {
	if k := qPivotKeysOf(q, "WherePivotNotIn"); k != nil {
		q.b.WhereNotIn(k.qualify(column), qArg(q, values))
	}
	return q
}

// OrWherePivotNotIn is WherePivotNotIn joined with "or".
func (q *Q[T]) OrWherePivotNotIn(column string, values any) *Q[T] {
	if k := qPivotKeysOf(q, "OrWherePivotNotIn"); k != nil {
		q.b.OrWhereNotIn(k.qualify(column), qArg(q, values))
	}
	return q
}

// WherePivotNull adds a "where null" clause on a pivot column.
func (q *Q[T]) WherePivotNull(column string) *Q[T] {
	if k := qPivotKeysOf(q, "WherePivotNull"); k != nil {
		q.b.WhereNull(k.qualify(column))
	}
	return q
}

// OrWherePivotNull is WherePivotNull joined with "or".
func (q *Q[T]) OrWherePivotNull(column string) *Q[T] {
	if k := qPivotKeysOf(q, "OrWherePivotNull"); k != nil {
		q.b.OrWhereNull(k.qualify(column))
	}
	return q
}

// WherePivotNotNull adds a "where not null" clause on a pivot column.
func (q *Q[T]) WherePivotNotNull(column string) *Q[T] {
	if k := qPivotKeysOf(q, "WherePivotNotNull"); k != nil {
		q.b.WhereNotNull(k.qualify(column))
	}
	return q
}

// OrWherePivotNotNull is WherePivotNotNull joined with "or".
func (q *Q[T]) OrWherePivotNotNull(column string) *Q[T] {
	if k := qPivotKeysOf(q, "OrWherePivotNotNull"); k != nil {
		q.b.OrWhereNotNull(k.qualify(column))
	}
	return q
}

// WherePivotBetween adds a "where between" clause on a pivot column.
func (q *Q[T]) WherePivotBetween(column string, values any) *Q[T] {
	if k := qPivotKeysOf(q, "WherePivotBetween"); k != nil {
		q.b.WhereBetween(k.qualify(column), values)
	}
	return q
}

// WherePivotNotBetween adds a "where not between" clause on a pivot
// column.
func (q *Q[T]) WherePivotNotBetween(column string, values any) *Q[T] {
	if k := qPivotKeysOf(q, "WherePivotNotBetween"); k != nil {
		q.b.WhereNotBetween(k.qualify(column), values)
	}
	return q
}

// OrderByPivot orders a belongsToMany relation query by a pivot column.
func (q *Q[T]) OrderByPivot(column string, direction ...string) *Q[T] {
	if k := qPivotKeysOf(q, "OrderByPivot"); k != nil {
		q.b.OrderBy(k.qualify(column), direction...)
	}
	return q
}

// --- writing -------------------------------------------------------------------

// PivotRecord is one related key with its pivot attributes, for Attach
// and the Sync methods (the source's [id => [attributes]] form).
type PivotRecord struct {
	ID    any
	Attrs map[string]any
}

// SyncChanges reports what Sync and Toggle changed, by related key (the
// source's ['attached' => [...], 'detached' => [...], 'updated' => [...]]).
type SyncChanges struct {
	Attached []any `json:"attached"`
	Detached []any `json:"detached"`
	Updated  []any `json:"updated"`
}

// relatedKeyOf returns the RelatedKey value of a related model.
func (pr *pivotRelation[P, R]) relatedKeyOf(m R) any { return pr.related.Value(m, pr.rCol) }

// records parses the ids accepted by the writes: a key, a related model
// (R or R), a PivotRecord, or a slice of them; nil is none.
func (pr *pivotRelation[P, R]) records(ids any, attrs map[string]any) ([]PivotRecord, error) {
	var out []PivotRecord
	add := func(id any) { out = append(out, PivotRecord{ID: id, Attrs: attrs}) }
	switch x := ids.(type) {
	case nil:
	case PivotRecord:
		out = append(out, x)
	case []PivotRecord:
		out = append(out, x...)
	case R:
		add(pr.relatedKeyOf(x))
	case []R:
		for _, m := range x {
			add(pr.relatedKeyOf(m))
		}
	case []any:
		for _, v := range x {
			rs, err := pr.records(v, attrs)
			if err != nil {
				return nil, err
			}
			out = append(out, rs...)
		}
	case []int64:
		for _, v := range x {
			add(v)
		}
	case []int:
		for _, v := range x {
			add(v)
		}
	case []int32:
		for _, v := range x {
			add(v)
		}
	case []uint64:
		for _, v := range x {
			add(v)
		}
	case []string:
		for _, v := range x {
			add(v)
		}
	default:
		add(x)
	}
	return out, nil
}

// castKey normalizes a related key by the related key type (the source's
// castKey), so keys from models, strings and integers compare equal.
func (pr *pivotRelation[P, R]) castKey(v any) any {
	if pr.related.KeyType == KeyInt {
		if n, err := asInt(v); err == nil {
			return n
		}
	}
	if s, err := asString(v); err == nil {
		return s
	}
	return normalizeKey(v)
}

// table returns a builder on the pivot table, on the connection of the
// related query (the source's newPivotStatement).
func (pr *pivotRelation[P, R]) table(ctx context.Context) (*query.Builder, error) {
	conn, err := pr.conn(ctx)
	if err != nil {
		return nil, err
	}
	return query.Table(conn, pr.keys.table), nil
}

// newPivotQuery returns a builder on the pivot rows of p (the source's
// newPivotQuery).
func (pr *pivotRelation[P, R]) newPivotQuery(ctx context.Context, p P) (*query.Builder, error) {
	b, err := pr.table(ctx)
	if err != nil {
		return nil, err
	}
	b.Where(pr.keys.foreignPivotKey, "=", pr.parentKey(p))
	if pr.keys.morphType != "" {
		// The source's MorphToMany::newPivotQuery.
		b.Where(pr.keys.morphType, "=", pr.keys.morphClass)
	}
	pr.keys.whereValues(func(c, op string, v any) { b.Where(c, op, v) }, false)
	return b, nil
}

// attachRecord returns the pivot row inserted for one record (the
// source's formatAttachRecord): the two keys, the timestamps, then the
// record's attributes, which override the rest.
func (pr *pivotRelation[P, R]) attachRecord(ctx context.Context, parentKey any, rec PivotRecord, timed bool) map[string]any {
	row := make(map[string]any, 4+len(rec.Attrs))
	row[pr.keys.foreignPivotKey] = parentKey
	row[pr.keys.relatedPivotKey] = rec.ID
	if pr.keys.morphType != "" {
		// The source's MorphToMany::baseAttachRecord.
		row[pr.keys.morphType] = pr.keys.morphClass
	}
	if timed {
		pr.addTimestamps(ctx, row, false)
	}
	for c, v := range pr.keys.values {
		row[c] = v
	}
	for c, v := range rec.Attrs {
		row[c] = v
	}
	return row
}

// addTimestamps sets the pivot timestamps of a row (the source's
// addTimestampsToAttachment); exists leaves created_at alone.
func (pr *pivotRelation[P, R]) addTimestamps(ctx context.Context, row map[string]any, exists bool) {
	now := FreshTimestamp(ctx)
	if !exists && pr.keys.hasPivotColumn(pr.keys.createdAt) {
		row[pr.keys.createdAt] = now
	}
	if pr.keys.hasPivotColumn(pr.keys.updatedAt) {
		row[pr.keys.updatedAt] = now
	}
}

// insert inserts pivot rows, one statement per distinct column set.
func (pr *pivotRelation[P, R]) insert(ctx context.Context, rows []map[string]any) error {
	if len(rows) == 0 {
		return nil
	}
	var groups [][]map[string]any
	var sigs []string
	for _, row := range rows {
		cols := make([]string, 0, len(row))
		for c := range row {
			cols = append(cols, c)
		}
		slices.Sort(cols)
		sig := strings.Join(cols, "\x00")
		if i := slices.Index(sigs, sig); i >= 0 {
			groups[i] = append(groups[i], row)
			continue
		}
		sigs = append(sigs, sig)
		groups = append(groups, []map[string]any{row})
	}
	for _, g := range groups {
		b, err := pr.table(ctx)
		if err != nil {
			return err
		}
		if err := b.Insert(ctx, g...); err != nil {
			return err
		}
	}
	return nil
}

// Attach inserts pivot rows linking p to the related models ids (keys,
// models or PivotRecords), with the attributes, and touches as the
// source's attach does.
func (r *Relation[P, R]) Attach(ctx context.Context, p P, ids any, attrs ...map[string]any) error {
	pr, err := relPivot(r)
	if err != nil {
		return err
	}
	recs, err := pr.records(ids, mergeAttrs(attrs))
	if err != nil {
		return err
	}
	if err := relAttach(ctx, r, pr, p, recs); err != nil {
		return err
	}
	return relTouchIfTouching(ctx, r, pr, p)
}

func relAttach[P, R any](ctx context.Context, r *Relation[P, R], pr *pivotRelation[P, R], p P, recs []PivotRecord) error {
	if len(recs) == 0 {
		return nil
	}
	parentKey := pr.parentKey(p)
	rows := make([]map[string]any, len(recs))
	for i, rec := range recs {
		rows[i] = pr.attachRecord(ctx, parentKey, rec, r.PivotTimestamps)
	}
	return pr.insert(ctx, rows)
}

func mergeAttrs(attrs []map[string]any) map[string]any {
	switch len(attrs) {
	case 0:
		return nil
	case 1:
		return attrs[0]
	}
	out := map[string]any{}
	for _, a := range attrs {
		for k, v := range a {
			out[k] = v
		}
	}
	return out
}

// Detach deletes the pivot rows linking p to ids (keys, models or a
// slice of them), or all of p's pivot rows when no ids are given, and
// returns the number deleted.
func (r *Relation[P, R]) Detach(ctx context.Context, p P, ids ...any) (int64, error) {
	pr, err := relPivot(r)
	if err != nil {
		return 0, err
	}
	n, err := relDetach(ctx, r, pr, p, ids, len(ids) == 0)
	if err != nil {
		return 0, err
	}
	return n, relTouchIfTouching(ctx, r, pr, p)
}

func relDetach[P, R any](ctx context.Context, r *Relation[P, R], pr *pivotRelation[P, R], p P, ids []any, all bool) (int64, error) {
	b, err := pr.newPivotQuery(ctx, p)
	if err != nil {
		return 0, err
	}
	if !all {
		recs, err := pr.records(ids, nil)
		if err != nil {
			return 0, err
		}
		if len(recs) == 0 {
			return 0, nil
		}
		keys := make([]any, len(recs))
		for i, rec := range recs {
			keys[i] = rec.ID
		}
		b.WhereIn(pr.keys.relatedPivotKey, keys)
	}
	return b.Delete(ctx)
}

// RelUpdateExistingPivot updates the pivot row linking p to id with attrs
// (and the pivot updated_at with timestamps) and returns the number of
// rows updated.
func RelUpdateExistingPivot[P, R any](ctx context.Context, r *Relation[P, R], p P, id any, attrs map[string]any) (int64, error) {
	pr, err := relPivot(r)
	if err != nil {
		return 0, err
	}
	n, err := relUpdateExisting(ctx, r, pr, p, id, attrs)
	if err != nil {
		return 0, err
	}
	return n, relTouchIfTouching(ctx, r, pr, p)
}

func relUpdateExisting[P, R any](ctx context.Context, r *Relation[P, R], pr *pivotRelation[P, R], p P, id any, attrs map[string]any) (int64, error) {
	recs, err := pr.records(id, nil)
	if err != nil {
		return 0, err
	}
	if len(recs) != 1 {
		return 0, fmt.Errorf("strata: UpdateExistingPivot needs one related key, got %d", len(recs))
	}
	values := make(map[string]any, len(attrs)+1)
	for c, v := range attrs {
		values[c] = v
	}
	if r.PivotTimestamps {
		pr.addTimestamps(ctx, values, true)
	}
	if len(values) == 0 {
		return 0, nil
	}
	b, err := pr.newPivotQuery(ctx, p)
	if err != nil {
		return 0, err
	}
	return b.Where(pr.keys.relatedPivotKey, "=", recs[0].ID).Update(ctx, values)
}

// RelAllRelatedIDs returns the related keys of p's pivot rows.
func RelAllRelatedIDs[P, R any](ctx context.Context, r *Relation[P, R], p P) ([]any, error) {
	pr, err := relPivot(r)
	if err != nil {
		return nil, err
	}
	return relAllRelatedIDs(ctx, r, pr, p)
}

func relAllRelatedIDs[P, R any](ctx context.Context, r *Relation[P, R], pr *pivotRelation[P, R], p P) ([]any, error) {
	b, err := pr.newPivotQuery(ctx, p)
	if err != nil {
		return nil, err
	}
	return b.Pluck(ctx, pr.keys.relatedPivotKey)
}

// Sync makes ids the only models linked to p: it detaches the others,
// attaches the missing ones and updates the attributes of the existing
// ones given with attributes (the source's sync).
func (r *Relation[P, R]) Sync(ctx context.Context, p P, ids any) (SyncChanges, error) {
	return relSync(ctx, r, p, ids, nil, true)
}

// RelSyncWithoutDetaching is Sync without detaching the models not in ids.
func RelSyncWithoutDetaching[P, R any](ctx context.Context, r *Relation[P, R], p P, ids any) (SyncChanges, error) {
	return relSync(ctx, r, p, ids, nil, false)
}

// RelSyncWithPivotValues is Sync with the same pivot attributes for every id.
func RelSyncWithPivotValues[P, R any](ctx context.Context, r *Relation[P, R], p P, ids any, values map[string]any, detaching bool) (SyncChanges, error) {
	return relSync(ctx, r, p, ids, values, detaching)
}

func relSync[P, R any](ctx context.Context, r *Relation[P, R], p P, ids any, values map[string]any, detaching bool) (SyncChanges, error) {
	changes := SyncChanges{Attached: []any{}, Detached: []any{}, Updated: []any{}}
	pr, err := relPivot(r)
	if err != nil {
		return changes, err
	}
	recs, err := pr.records(ids, nil)
	if err != nil {
		return changes, err
	}
	if values != nil {
		for i := range recs {
			recs[i].Attrs = mergeAttrs([]map[string]any{recs[i].Attrs, values})
		}
	}
	currentIDs, err := relAllRelatedIDs(ctx, r, pr, p)
	if err != nil {
		return changes, err
	}
	current := make(map[any]bool, len(currentIDs))
	for _, id := range currentIDs {
		current[pr.castKey(id)] = true
	}
	wanted := make(map[any]bool, len(recs))
	for _, rec := range recs {
		wanted[pr.castKey(rec.ID)] = true
	}
	if detaching {
		var detach []any
		for _, id := range currentIDs {
			if k := pr.castKey(id); !wanted[k] {
				detach = append(detach, id)
				changes.Detached = append(changes.Detached, k)
			}
		}
		if len(detach) > 0 {
			if _, err := relDetach(ctx, r, pr, p, detach, false); err != nil {
				return changes, err
			}
		}
	}
	var attach []PivotRecord
	attaching := map[any]bool{}
	for _, rec := range recs {
		k := pr.castKey(rec.ID)
		switch {
		case !current[k]:
			if attaching[k] {
				continue
			}
			attaching[k] = true
			attach = append(attach, rec)
			changes.Attached = append(changes.Attached, k)
		case len(rec.Attrs) > 0:
			n, err := relUpdateExisting(ctx, r, pr, p, rec.ID, rec.Attrs)
			if err != nil {
				return changes, err
			}
			if n > 0 {
				changes.Updated = append(changes.Updated, k)
			}
		}
	}
	if err := relAttach(ctx, r, pr, p, attach); err != nil {
		return changes, err
	}
	if len(changes.Attached)+len(changes.Updated)+len(changes.Detached) > 0 {
		if err := relTouchIfTouching(ctx, r, pr, p); err != nil {
			return changes, err
		}
	}
	return changes, nil
}

// RelToggle detaches the ids that are linked to p and attaches the others
// (the source's toggle).
func RelToggle[P, R any](ctx context.Context, r *Relation[P, R], p P, ids any, attrs ...map[string]any) (SyncChanges, error) {
	changes := SyncChanges{Attached: []any{}, Detached: []any{}, Updated: []any{}}
	pr, err := relPivot(r)
	if err != nil {
		return changes, err
	}
	recs, err := pr.records(ids, mergeAttrs(attrs))
	if err != nil {
		return changes, err
	}
	currentIDs, err := relAllRelatedIDs(ctx, r, pr, p)
	if err != nil {
		return changes, err
	}
	current := make(map[any]bool, len(currentIDs))
	for _, id := range currentIDs {
		current[pr.castKey(id)] = true
	}
	var detach []any
	var attach []PivotRecord
	seen := map[any]bool{}
	for _, rec := range recs {
		k := pr.castKey(rec.ID)
		if seen[k] {
			continue
		}
		seen[k] = true
		if current[k] {
			detach = append(detach, rec.ID)
			changes.Detached = append(changes.Detached, k)
		} else {
			attach = append(attach, rec)
			changes.Attached = append(changes.Attached, k)
		}
	}
	if len(detach) > 0 {
		if _, err := relDetach(ctx, r, pr, p, detach, false); err != nil {
			return changes, err
		}
	}
	if err := relAttach(ctx, r, pr, p, attach); err != nil {
		return changes, err
	}
	if len(changes.Attached)+len(changes.Detached) > 0 {
		if err := relTouchIfTouching(ctx, r, pr, p); err != nil {
			return changes, err
		}
	}
	return changes, nil
}

// belongsToManySave saves m and attaches it to p with the joining pivot
// attributes (the source's BelongsToMany::save; create is the same for a
// new m). The generic relation Save/Create dispatch here for
// BelongsToMany relations.
func relBelongsToManySave[P, R any](ctx context.Context, r *Relation[P, R], p P, m R, joining map[string]any) error {
	pr, err := relPivot(r)
	if err != nil {
		return err
	}
	if err := relSaveRelated(ctx, r, m); err != nil {
		return err
	}
	if err := relAttach(ctx, r, pr, p, []PivotRecord{{ID: pr.relatedKeyOf(m), Attrs: joining}}); err != nil {
		return err
	}
	return relTouchIfTouching(ctx, r, pr, p)
}

// --- touching ------------------------------------------------------------------------

// touchIfTouching touches p when the related model touches its inverse
// relation, and the related models when the relation touches (the
// source's touchIfTouching).
func relTouchIfTouching[P, R any](ctx context.Context, r *Relation[P, R], pr *pivotRelation[P, R], p P) error {
	if pr.touchingParent() {
		if err := Touch(ctx, p); err != nil {
			return err
		}
	}
	if r.Touch {
		return r.touch(ctx, pr, p)
	}
	return nil
}

// touchingParent reports whether R's inverse relation (the camel plural
// of P's name, as the source's guessInverseRelation) touches P.
func (pr *pivotRelation[P, R]) touchingParent() bool {
	inverse := str.Camel(str.PluralStudly(pr.parent.Name))
	for _, rel := range pr.related.Relations {
		if rel.RelationName() == inverse {
			// The interface, not rel.(*Relation[R, P]): see relInverseSetter.
			return rel.relatesTo(any(*new(P))) && rel.touches()
		}
	}
	return false
}

// touchBelongsToMany updates the update timestamp of the models related
// to p (the source's BelongsToMany::touch). Saving or deleting p calls it
// for relations with Touch.
func relTouchBelongsToMany[P, R any](ctx context.Context, r *Relation[P, R], p P) error {
	pr, err := relPivot(r)
	if err != nil {
		return err
	}
	return r.touch(ctx, pr, p)
}

func (r *Relation[P, R]) touch(ctx context.Context, pr *pivotRelation[P, R], p P) error {
	if !pr.related.Timestamps || pr.related.UpdatedAt == "" {
		return nil
	}
	ids, err := relAllRelatedIDs(ctx, r, pr, p)
	if err != nil || len(ids) == 0 {
		return err
	}
	conn, err := pr.conn(ctx)
	if err != nil {
		return err
	}
	_, err = query.Table(conn, pr.related.Table).WhereIn(pr.keys.relatedKey, ids).
		Update(ctx, map[string]any{pr.related.UpdatedAt: FreshTimestamp(ctx)})
	return err
}
