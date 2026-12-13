package strata

// Relation existence queries: the related subquery behind Has, WhereHas,
// WithCount and the rest (the source framework's
// getRelationExistenceQuery of each relation kind). The subquery selects
// from R, correlated to the parent query by a where on the parent's
// table: "select * from posts where users.id = posts.user_id". A
// relation from a table to itself aliases one side "laravel_reserved_N",
// as the source does, so both sides stay distinct.

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
)

// selfJoinCount numbers the aliases of self-relation subqueries (the
// source's Relation::$selfJoinCount).
var selfJoinCount atomic.Int64

// relationCountHash returns the alias of a self-relation subquery,
// "laravel_reserved_N", taking the next number when increment is set.
func relationCountHash(increment bool) string {
	n := selfJoinCount.Load()
	if increment {
		n = selfJoinCount.Add(1) - 1
	}
	return "laravel_reserved_" + strconv.FormatInt(n, 10)
}

// parentRef is the parent query of an existence subquery: the table it
// selects from (compared with R's table to detect a self-relation) and
// its model's table, which qualifies the parent's columns (an alias when
// the parent is itself the aliased side of a self-relation).
type parentRef struct {
	from, table string
	// ctx is the parent query's context, for the context scopes of the
	// related model.
	ctx context.Context
}

// qualify returns the parent's column.
func (p parentRef) qualify(column string) string {
	if strings.Contains(column, ".") {
		return column
	}
	return p.table + "." + column
}

// hasSpec is the count condition and constraint of one relation
// existence check.
type hasSpec struct {
	op    string
	count int
	// ctx is the parent query's context, for the context scopes of the
	// related model.
	ctx context.Context
	// fn constrains the related query: nil, a func(*Q[R]), a
	// func(*query.Builder) or one of the internal constraint types
	// (whereArgs, whereKeys, chain). With nested, it is the constraint of
	// the last relation of the path.
	fn any
	// nested is the rest of a dotted path ("comments.author" of
	// "posts.comments.author"), checked inside the subquery with
	// innerOp and innerCount (the source's hasNested).
	nested     string
	innerOp    string
	innerCount int
}

// canUseExists reports whether the check is a plain existence check,
// compiled as "exists (...)" rather than "(select count(*) ...) op n".
func canUseExists(op string, count int) bool {
	return (op == ">=" || op == "<") && count == 1
}

// addHasWhere adds the existence check of sub to b (the source's
// addHasWhere and addWhereCountQuery).
func addHasWhere(b, sub *query.Builder, op string, count int, boolean string) {
	if canUseExists(op, count) {
		b.AddWhereExistsQuery(sub, boolean, op == "<" && count == 1)
		return
	}
	n := query.Raw(strconv.Itoa(count))
	if boolean == "or" {
		b.OrWhere(sub, op, n)
		return
	}
	b.Where(sub, op, n)
}

// whereArgs is the constraint of WhereRelation: a where on the related
// query (the source's whereRelation closure).
type whereArgs struct {
	column any
	args   []any
}

// whereKeys is the constraint of WhereAttachedTo: the related key is one
// of keys.
type whereKeys struct{ keys []any }

// chain applies several constraints in order.
type chain []any

// constraintOf returns fn as a constraint of a query for R.
func constraintOf[R any](fn any) (func(*Q[R]), error) {
	switch c := fn.(type) {
	case nil:
		return nil, nil
	case func(*Q[R]):
		return c, nil
	case func(*query.Builder):
		return func(q *Q[R]) { c(q.b) }, nil
	case whereArgs:
		return func(q *Q[R]) { q.Where(c.column, c.args...) }, nil
	case whereKeys:
		return func(q *Q[R]) { q.WhereKey(c.keys) }, nil
	case chain:
		fns := make([]func(*Q[R]), 0, len(c))
		for _, x := range c {
			f, err := constraintOf[R](x)
			if err != nil {
				return nil, err
			}
			if f != nil {
				fns = append(fns, f)
			}
		}
		return func(q *Q[R]) {
			for _, f := range fns {
				f(q)
			}
		}, nil
	}
	name := fmt.Sprintf("%T", *new(R))
	if m, err := MetaOf[R](); err == nil {
		name = m.Name
	}
	return nil, fmt.Errorf("strata: a constraint on %s must be a func(*strata.Q[%s]) or a func(*query.Builder), not %T", name, name, fn)
}

// combine joins two optional constraints.
func combine(a, b any) any {
	switch {
	case a == nil:
		return b
	case b == nil:
		return a
	}
	return chain{a, b}
}

// aliasMeta returns a copy of meta whose table is alias, for the aliased
// side of a self-relation subquery: its qualified columns (the
// soft-delete scope's included) use the alias, as the source's
// setTable($hash).
func aliasMeta[R any](meta *Meta[R], alias string) *Meta[R] {
	return &Meta[R]{
		Name: meta.Name, Table: alias, Connection: meta.Connection,
		PrimaryKey: meta.PrimaryKey, KeyType: meta.KeyType, Incrementing: meta.Incrementing,
		Timestamps: meta.Timestamps, CreatedAt: meta.CreatedAt, UpdatedAt: meta.UpdatedAt,
		Columns: meta.Columns, Track: meta.Track,
		SoftDelete: meta.SoftDelete, UniqueIDs: meta.UniqueIDs, UniqueIDColumns: meta.UniqueIDColumns,
		Relations: meta.Relations, Fillable: meta.Fillable, Guarded: meta.Guarded, ReadOnly: meta.ReadOnly,
		Ptr: meta.Ptr, Value: meta.Value, Model: meta.Model,
		New: meta.New, Copy: meta.Copy, NewN: meta.NewN, size: meta.size,
	}
}

// existsQ starts an existence subquery for R selecting "*": from R's
// table, or from "table as alias" when alias is set.
func existsQ[R any](meta *Meta[R], conn *database.Connection, alias string) *Q[R] {
	var q *Q[R]
	if alias == "" {
		q = newQ(meta, conn)
	} else {
		q = &Q[R]{meta: aliasMeta(meta, alias), conn: conn, b: table(conn, meta.Table, alias)}
	}
	q.b.Select("*")
	return q
}

// belongsToExistence is the existence query of a BelongsTo relation: R
// where R's owner key is the parent's foreignKey (a qualified column).
// It returns R's table or alias.
func belongsToExistence[R any](meta *Meta[R], conn *database.Connection, from, foreignKey, ownerKey string) (*Q[R], string) {
	if from == meta.Table {
		hash := relationCountHash(true)
		q := existsQ(meta, conn, hash)
		q.b.WhereColumn(hash+"."+ownerKey, "=", foreignKey)
		return q, hash
	}
	q := existsQ(meta, conn, "")
	q.b.WhereColumn(foreignKey, "=", meta.qualify(ownerKey))
	return q, meta.Table
}

// finishHas turns an existence query into the subquery of a has check:
// it selects count(*) unless the check is a plain existence check, and
// applies the constraint (or the nested check) as a scope, so its wheres
// are grouped (the source's has and callScope).
func finishHas[R any](q *Q[R], s hasSpec) (*query.Builder, error) {
	q.ctx = s.ctx
	if !canUseExists(s.op, s.count) {
		q.b.Select(query.Raw("count(*)"))
		q.b.SetBindings(nil, query.BindingSelect)
	}
	if s.nested != "" {
		qCallScope(q, func(q *Q[R]) { qHas(q, s.nested, s.innerOp, s.innerCount, "and", s.fn) })
	} else {
		fn, err := constraintOf[R](s.fn)
		if err != nil {
			return nil, err
		}
		if fn != nil {
			qCallScope(q, fn)
		}
	}
	if err := q.Err(); err != nil {
		return nil, err
	}
	return q.ToBase(), nil
}

// existenceQuery returns the relation's existence query for a parent
// query selecting from from (the source's getRelationExistenceQuery),
// selecting "*", and the table or alias R is selected as.
func relExistenceQuery[P, R any](r *Relation[P, R], conn *database.Connection, p parentRef) (*Q[R], string, error) {
	q, rt, err := relExistenceBase(r, conn, p)
	if err != nil {
		return nil, "", err
	}
	return relAttributeConditions(r, q, rt), rt, nil
}

// existenceBase is existenceQuery without the relation's pending
// attribute conditions.
func relExistenceBase[P, R any](r *Relation[P, R], conn *database.Connection, p parentRef) (*Q[R], string, error) {
	if err := r.Resolve(); err != nil {
		return nil, "", err
	}
	switch {
	case r.Kind == MorphTo:
		return nil, "", fmt.Errorf("strata: %s.%s is a morphTo relation: query its existence with HasMorph or WhereHasMorph", r.pm.Name, r.Name)
	case r.Kind == BelongsTo:
		q, rt := belongsToExistence(r.rm, conn, p.from, p.qualify(r.ForeignKey), r.OwnerKey)
		return q, rt, nil
	case r.Kind.through():
		q, rt := relThroughExistence(r, conn, p)
		if err := q.Err(); err != nil {
			return nil, "", err
		}
		return q, rt, nil
	case r.Kind.pivoted():
		return relPivotExistence(r, conn, p)
	}
	return relHasOneOrManyExistence(r, conn, p)
}

// hasOneOrManyExistence is the existence query of HasOne, HasMany,
// MorphOne and MorphMany: R where R's foreign key is the parent's local
// key, and for the morph kinds R's type column is the parent's alias. A
// one-of-many relation also joins its aggregate subquery, without a
// parent constraint (the source's mergeOneOfManyJoinsTo).
func relHasOneOrManyExistence[P, R any](r *Relation[P, R], conn *database.Connection, p parentRef) (*Q[R], string, error) {
	alias, rt := "", r.rm.Table
	if p.from == r.rm.Table {
		alias = relationCountHash(true)
		rt = alias
	}
	q := existsQ(r.rm, conn, alias)
	fk := r.ForeignKey
	if r.Kind.morph() {
		fk = r.MorphID
	}
	q.b.WhereColumn(p.qualify(r.LocalKey), "=", rt+"."+fk)
	group := []string{fk}
	if r.Kind.morph() {
		class, err := relMorphClass(r)
		if err != nil {
			return nil, "", err
		}
		q.b.Where(rt+"."+r.MorphType, "=", class)
		group = append(group, r.MorphType)
	}
	if relIsOneOfMany(r) {
		q = relApplyOneOfMany(context.Background(), r, conn, q, group, nil)
		if err := q.Err(); err != nil {
			return nil, "", err
		}
	}
	return q, rt, nil
}

// pivotExistence is the existence query of BelongsToMany, MorphToMany
// and MorphedByMany: R joined to the pivot table where the pivot's
// foreign key is the parent's key (and the pivot's type column is the
// morph alias). Outside a self-relation the query is a pivot query, so
// its constraints may use WherePivot.
func relPivotExistence[P, R any](r *Relation[P, R], conn *database.Connection, p parentRef) (*Q[R], string, error) {
	pr, err := relPivot(r)
	if err != nil {
		return nil, "", err
	}
	k := &pr.keys
	var q *Q[R]
	rt := r.rm.Table
	if p.from == r.rm.Table {
		rt = relationCountHash(true)
		q = existsQ(r.rm, conn, rt)
	} else {
		q = existsQ(r.rm, conn, "")
		q.meta = pr.scan
	}
	q.b.Join(k.table, rt+"."+k.relatedKey, "=", k.qualify(k.relatedPivotKey))
	q.b.WhereColumn(p.qualify(r.ParentKey), "=", k.qualify(k.foreignPivotKey))
	if k.morphType != "" {
		q.b.Where(k.qualify(k.morphType), "=", k.morphClass)
	}
	k.whereValues(func(c, op string, v any) { q.b.Where(c, op, v) }, true)
	return q, rt, nil
}

// throughExistence is the existence query of HasOneThrough and
// HasManyThrough: R joined to the intermediate table M where M's first
// key is the parent's local key. A parent query on R's table aliases R,
// one on M's table aliases M (the source's
// getRelationExistenceQueryForSelfRelation and ForThroughSelfRelation).
// A one-of-many HasOneThrough also joins its aggregate subquery, matched
// to the (possibly aliased) intermediate table's first key, as the
// source's qualifyOneOfManyJoinWithThroughParentAlias.
func relThroughExistence[P, R any](r *Relation[P, R], conn *database.Connection, p parentRef) (*Q[R], string) {
	q, rt, firstKey := relThroughExistenceBase(r, conn, p)
	if relIsOneOfMany(r) {
		q = relThroughOneOfMany(context.Background(), r, conn, q, firstKey, rt, nil)
	}
	return q, rt
}

// throughExistenceBase is throughExistence without the one-of-many join;
// it also returns the qualified first key of the intermediate table.
func relThroughExistenceBase[P, R any](r *Relation[P, R], conn *database.Connection, p parentRef) (*Q[R], string, string) {
	tm := r.tm
	from := p.from
	switch from {
	case r.rm.Table:
		hash := relationCountHash(true)
		q := existsQ(r.rm, conn, hash)
		q.b.Join(tm.Table, tm.qualify(r.SecondLocalKey), "=", hash+"."+r.SecondKey)
		if tm.SoftDelete != "" {
			q.b.WhereNull(tm.qualify(tm.SoftDelete))
		}
		q.b.WhereColumn(from+"."+r.LocalKey, "=", tm.qualify(r.FirstKey))
		return q, hash, tm.qualify(r.FirstKey)
	case tm.Table:
		hash := relationCountHash(true)
		q := existsQ(r.rm, conn, "")
		q.b.Join(tm.Table+" as "+hash, hash+"."+r.SecondLocalKey, "=", r.rm.qualify(r.SecondKey))
		if tm.SoftDelete != "" {
			q.b.WhereNull(hash + "." + tm.SoftDelete)
		}
		q.b.WhereColumn(from+"."+r.LocalKey, "=", hash+"."+r.FirstKey)
		return q, r.rm.Table, hash + "." + r.FirstKey
	}
	q := existsQ(r.rm, conn, "")
	q.b.Join(tm.Table, tm.qualify(r.SecondLocalKey), "=", r.rm.qualify(r.SecondKey))
	if tm.SoftDelete != "" {
		col := tm.qualify(tm.SoftDelete)
		q.WithGlobalScope(throughSoftDeleteScope, func(q *Q[R]) { q.b.WhereNull(col) })
	}
	q.b.WhereColumn(p.qualify(r.LocalKey), "=", tm.qualify(r.FirstKey))
	return q, r.rm.Table, tm.qualify(r.FirstKey)
}

// hasQuery returns the subquery of a has check of the relation for the
// parent query p.
func (r *Relation[P, R]) hasQuery(conn *database.Connection, p parentRef, s hasSpec) (*query.Builder, error) {
	q, _, err := relExistenceQuery(r, conn, p)
	if err != nil {
		return nil, err
	}
	return finishHas(q, s)
}

// relatedKeySet is the keys of related models given to WhereBelongsTo or
// WhereAttachedTo.
type relatedKeySet struct {
	keys []any
	// model is R's model name, for the default relation name.
	model string
	// column is the parent's qualified foreign key (BelongsTo).
	column string
}

// relatedKeys returns the keys of the R models in v (an R, a R, a []R
// or a []R): the owner key values for BelongsTo, the primary key values
// otherwise. ok is false when v holds no R.
func (r *Relation[P, R]) relatedKeys(v any) (relatedKeySet, bool, error) {
	models, ok := modelsOf[R](v)
	if !ok {
		return relatedKeySet{}, false, nil
	}
	if err := r.Resolve(); err != nil {
		return relatedKeySet{}, true, err
	}
	if len(models) == 0 {
		return relatedKeySet{}, true, fmt.Errorf("strata: no %s models given", r.rm.Name)
	}
	set := relatedKeySet{model: r.rm.Name}
	col := r.rCol
	if r.Kind == BelongsTo {
		set.column = r.pm.qualify(r.ForeignKey)
	} else {
		var found bool
		if col, found = r.rm.column(r.rm.PrimaryKey); !found {
			return set, true, fmt.Errorf("strata: %s has no primary key column", r.rm.Name)
		}
	}
	set.keys = make([]any, len(models))
	for i, m := range models {
		set.keys[i] = r.rm.Value(m, col)
	}
	return set, true, nil
}

// modelsOf returns the models in v: an R, a R, a []R or a []R.
func modelsOf[R any](v any) ([]R, bool) {
	switch x := v.(type) {
	case R:
		if isNil(x) {
			return nil, true
		}
		return []R{x}, true
	case []R:
		out := make([]R, 0, len(x))
		for _, m := range x {
			if !isNil(m) {
				out = append(out, m)
			}
		}
		return out, true
	}
	return nil, false
}

// morphParts returns the type and id columns and the owner key of a
// MorphTo relation.
func (r *Relation[P, R]) morphParts() (typeColumn, idColumn, ownerKey string, err error) {
	if err := r.Resolve(); err != nil {
		return "", "", "", err
	}
	if r.Kind != MorphTo {
		return "", "", "", fmt.Errorf("strata: %s.%s is a %s relation, not morphTo", r.pm.Name, r.Name, r.Kind)
	}
	return r.MorphType, r.MorphID, r.OwnerKey, nil
}

// morphValue returns p's loaded MorphTo model, or nil.
func (r *Relation[P, R]) morphValue(p P) *Morph {
	if r.Kind != MorphTo || r.One == nil {
		return nil
	}
	return relMorphField(r, p)
}

// eagerConstraint returns fn as the eager-load constraint of the
// relation: a func(*Q[R]).
func (r *Relation[P, R]) eagerConstraint(fn any) (any, error) {
	if r.Kind == MorphTo {
		return fn, nil
	}
	c, err := constraintOf[R](fn)
	if err != nil || c == nil {
		return nil, err
	}
	return c, nil
}

// --- morph types ------------------------------------------------------------------

// hasQuery returns the subquery of a has check of a MorphTo relation for
// the models of T: T where T's owner key is the parent's foreignKey (the
// source's getBelongsToRelation).
func (m *morphOf[T]) hasQuery(conn *database.Connection, from, foreignKey, ownerKey string, s hasSpec) (*query.Builder, error) {
	meta, _, ownerKey, err := m.ownerColumn(ownerKey)
	if err != nil {
		return nil, err
	}
	q, _ := belongsToExistence(meta, conn, from, foreignKey, ownerKey)
	return finishHas(q, s)
}

// ownerKeys returns the ownerKey values of the T models in v (a T, a T,
// a []T or a []T); ok is false when v holds no T.
func (m *morphOf[T]) ownerKeys(v any, ownerKey string) ([]any, bool, error) {
	models, ok := modelsOf[T](v)
	if !ok {
		return nil, false, nil
	}
	meta, col, _, err := m.ownerColumn(ownerKey)
	if err != nil {
		return nil, true, err
	}
	keys := make([]any, len(models))
	for i, x := range models {
		keys[i] = meta.Value(x, col)
	}
	return keys, true, nil
}

// morphConstraint returns the constraint of a HasMorph check for the
// models of alias: fn itself, or its entry for alias when fn is per type
// (a map[string]any or MorphTypes), or fn bound to alias when it is a
// func(*query.Builder, string) (the source's callback($query, $type)).
func morphConstraint(fn any, alias string) any {
	switch c := fn.(type) {
	case func(*query.Builder, string):
		return func(b *query.Builder) { c(b, alias) }
	case map[string]any:
		return c[alias]
	case MorphTypes:
		return c.Constrain[alias]
	case *MorphTypes:
		if c == nil {
			return nil
		}
		return c.Constrain[alias]
	case chain:
		out := make(chain, len(c))
		for i, x := range c {
			out[i] = morphConstraint(x, alias)
		}
		return out
	}
	return fn
}
