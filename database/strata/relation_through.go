package strata

import (
	"bytes"
	"context"
	"fmt"
	"slices"

	"github.com/samehelhawary/golara-framework/database"
)

// This file implements HasOneThrough and HasManyThrough (the source
// framework's HasOneOrManyThrough): R reached through an intermediate
// model M, R joined to M's table and constrained on M's first key.
//
//	//golara:model
//	type Country struct {
//		strata.IDModel
//		Posts []*Post `rel:"hasManyThrough,through=User"`
//	}
//
// selects "posts".*, "users"."country_id" as "laravel_through_key" from
// "posts" inner join "users" on "users"."id" = "posts"."user_id" where
// "users"."country_id" = ?. The related models are scanned through a copy
// of R's Meta with the extra through key column, so the plain scan path
// pays nothing for it; the key lives in the model's State.

// ThroughModel describes the intermediate model of a HasOneThrough or
// HasManyThrough relation. The generator emits ThroughOf[M]() for the
// through=M option; M's Meta is looked up on first use, so M may live in
// another package.
type ThroughModel struct {
	meta func() (*throughMeta, error)
}

// throughMeta is the part of the intermediate model's Meta a through
// relation needs.
type throughMeta struct {
	Name, Table, PrimaryKey, SoftDelete string
	Columns                             []string
}

// ThroughOf returns the ThroughModel of model type M. It is for
// generated code, which uses it in the Through option of HasOneThrough and
// HasManyThrough relations.
func ThroughOf[M any]() *ThroughModel {
	return &ThroughModel{meta: func() (*throughMeta, error) {
		m, err := MetaOf[M]()
		if err != nil {
			return nil, err
		}
		return &throughMeta{Name: m.Name, Table: m.Table, PrimaryKey: m.PrimaryKey, SoftDelete: m.SoftDelete, Columns: m.Columns}, nil
	}}
}

// qualify returns "table.column".
func (tm *throughMeta) qualify(column string) string { return tm.Table + "." + column }

// throughKeyAlias is the alias of the selected through key, as the
// source framework's laravel_through_key.
const throughKeyAlias = "laravel_through_key"

// throughSoftDeleteScope names the scope that leaves out rows whose
// intermediate model is trashed (the source's SoftDeletableHasManyThrough).
const throughSoftDeleteScope = "SoftDeletableHasManyThrough"

// resolveThrough resolves a HasOneThrough or HasManyThrough relation with
// the source framework's defaults: FirstKey = snake(P) + "_" + P's key
// on M, SecondKey = snake(M) + "_" + M's key on R, LocalKey = P's key,
// SecondLocalKey = M's key.
func relResolveThrough[P, R any](r *Relation[P, R]) error {
	pm, err := MetaOf[P]()
	if err != nil {
		return err
	}
	rm, err := MetaOf[R]()
	if err != nil {
		return err
	}
	r.pm, r.rm, r.index = pm, rm, relationIndex(pm, r)
	fail := func(format string, args ...any) error {
		return fmt.Errorf("strata: relation %s.%s (%s): %s", pm.Name, r.Name, r.Kind, fmt.Sprintf(format, args...))
	}
	switch {
	case r.Through == nil || r.Through.meta == nil:
		return fail("Through is not set")
	case r.Kind.one() && r.One == nil:
		return fail("One is not set")
	case !r.Kind.one() && r.Many == nil:
		return fail("Many is not set")
	}
	tm, err := r.Through.meta()
	if err != nil {
		return err
	}
	if r.LocalKey == "" {
		r.LocalKey = pm.PrimaryKey
	}
	if r.SecondLocalKey == "" {
		r.SecondLocalKey = tm.PrimaryKey
	}
	if r.FirstKey == "" {
		r.FirstKey = snakeName(pm.Name) + "_" + pm.PrimaryKey
	}
	if r.SecondKey == "" {
		r.SecondKey = snakeName(tm.Name) + "_" + tm.PrimaryKey
	}
	for _, c := range []string{r.FirstKey, r.SecondLocalKey} {
		if !slices.Contains(tm.Columns, c) {
			return fail("%s has no column %q", tm.Name, c)
		}
	}
	var ok bool
	if r.pCol, ok = pm.column(r.LocalKey); !ok {
		return fail("%s has no column %q", pm.Name, r.LocalKey)
	}
	if r.rCol, ok = rm.column(r.SecondKey); !ok {
		return fail("%s has no column %q", rm.Name, r.SecondKey)
	}
	r.tm = tm
	r.tscan = throughScanMeta(rm)
	return relResolveOfMany(r)
}

// relationIndex returns the position of r in pm.Relations, or -1.
func relationIndex[P any](pm *Meta[P], r Relationship[P]) int {
	for i, rel := range pm.Relations {
		if rel == r {
			return i
		}
	}
	return -1
}

// throughScanMeta returns a copy of related with one more column,
// laravel_through_key, whose value lives in the model's State.
func throughScanMeta[R any](related *Meta[R]) *Meta[R] {
	n := len(related.Columns)
	cols := make([]string, n, n+1)
	copy(cols, related.Columns)
	cols = append(cols, throughKeyAlias)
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
			return &throughKeyDest{st: state(m).st()}
		},
		Value: func(m R, i int) any {
			if i < n {
				return related.Value(m, i)
			}
			return state(m).st().throughKeyValue()
		},
	}
}

// throughKeyDest scans the through key into the model's State.
type throughKeyDest struct{ st *modelState }

func (d *throughKeyDest) Scan(src any) error {
	if b, ok := src.([]byte); ok {
		// The driver may reuse the buffer.
		src = string(bytes.Clone(b))
	}
	d.st.more().throughKey = src
	return nil
}

// throughKeyValue returns the through key, or nil.
func (s *modelState) throughKeyValue() any {
	if s.extra == nil {
		return nil
	}
	return s.extra.throughKey
}

// throughSelect returns the through key select expression.
func relThroughSelect[P, R any](r *Relation[P, R]) string {
	return r.tm.qualify(r.FirstKey) + " as " + throughKeyAlias
}

// throughBase returns R's query on the through scan Meta, joined to the
// intermediate table, leaving out trashed intermediate rows, selecting
// R's columns and the through key.
func relThroughBase[P, R any](ctx context.Context, r *Relation[P, R], conn *database.Connection) *Q[R] {
	return relThroughJoin(r, relRelatedQ(ctx, r, conn))
}

// throughJoin turns q (a query for R) into the through query; the select
// list is set when q has none.
func relThroughJoin[P, R any](r *Relation[P, R], q *Q[R]) *Q[R] {
	if q.err != nil {
		return q
	}
	nq := *q
	nq.meta = r.tscan
	nq.b.Join(r.tm.Table, r.tm.qualify(r.SecondLocalKey), "=", r.rm.qualify(r.SecondKey))
	if r.tm.SoftDelete != "" {
		col := r.tm.qualify(r.tm.SoftDelete)
		nq.WithGlobalScope(throughSoftDeleteScope, func(q *Q[R]) { q.WhereNull(col) })
	}
	return relThroughColumns(r, &nq)
}

// throughSubJoin joins the intermediate table to sub, a one-of-many
// aggregate subquery, leaving out trashed intermediate rows (the source
// framework's performJoin on the one-of-many subqueries).
func relThroughSubJoin[P, R any](r *Relation[P, R], sub *Q[R]) {
	sub.b.Join(r.tm.Table, r.tm.qualify(r.SecondLocalKey), "=", r.rm.qualify(r.SecondKey))
	if r.tm.SoftDelete != "" {
		col := r.tm.qualify(r.tm.SoftDelete)
		sub.WithGlobalScope(throughSoftDeleteScope, func(q *Q[R]) { q.WhereNull(col) })
	}
}

// throughColumns selects R's columns and the through key when q selects
// nothing, and adds the through key when a select list lacks it (the
// source framework's shouldSelect).
func relThroughColumns[P, R any](r *Relation[P, R], q *Q[R]) *Q[R] {
	sel := relThroughSelect(r)
	cols := q.b.Clauses().Columns
	if cols == nil {
		q.b.Select(r.rm.qualify("*"), sel)
		return q
	}
	for _, c := range cols {
		if s, ok := c.(string); ok && s == sel {
			return q
		}
	}
	q.b.AddSelect(sel)
	return q
}

// WithTrashedParents includes the rows whose intermediate model of a
// through relation is soft deleted (the source framework's
// withTrashedParents).
func (q *Q[T]) WithTrashedParents() *Q[T] { return q.withoutGlobalScope(throughSoftDeleteScope) }

// throughQuery returns R joined to the intermediate table, constrained
// to p (the source framework's HasOneOrManyThrough::addConstraints).
func relThroughQuery[P, R any](ctx context.Context, r *Relation[P, R], p P) *Q[R] {
	conn, err := relParentConn(ctx, r)
	if err != nil {
		return errQ[R](err)
	}
	fk, key := r.tm.qualify(r.FirstKey), r.pm.Value(p, r.pCol)
	q := relThroughBase(ctx, r, conn)
	if relIsOneOfMany(r) {
		q = relThroughOneOfMany(ctx, r, conn, q, fk, "", func(sub *Q[R]) { sub.Where(fk, "=", key) })
	}
	return q.Where(fk, "=", key)
}

// throughEager loads the relation for all parents with one query,
// matching the related models by their through key.
func relThroughEager[P, R any](ctx context.Context, r *Relation[P, R], conn *database.Connection, parents []P, n *eagerNode[P]) error {
	rq := relThroughJoin(r, relEagerQuery(ctx, r, conn, n))
	relInitRelation(r, parents)
	keys := keysOf(r.pm, parents, r.pCol)
	if len(keys) == 0 {
		relMatchDefaults(r, parents)
		relMarkAll(r, parents)
		return nil
	}
	fk := r.tm.qualify(r.FirstKey)
	if relIsOneOfMany(r) {
		// The parent constraint goes into the aggregate subquery.
		rq = relThroughOneOfMany(ctx, r, conn, rq, fk, "", func(sub *Q[R]) { sub.WhereIn(fk, keys) })
	} else {
		rq.WhereIn(fk, keys)
	}
	if err := relConstrainEager(r, rq, n); err != nil {
		return err
	}
	results, err := relThroughColumns(r, rq).Get(ctx)
	if err != nil {
		return err
	}
	relMatchThrough(r, parents, results)
	relMarkAll(r, parents)
	return nil
}

// matchThrough assigns the results to their parents by through key: the
// first result of a key for HasOneThrough, all of them in order for
// HasManyThrough.
func relMatchThrough[P, R any](r *Relation[P, R], parents []P, results []R) {
	intKeys := relIntParentKeys(r, parents)
	key := func(m R) (any, bool) {
		v := r.rm.Model(m).st().throughKeyValue()
		if intKeys {
			if s, isStr := v.(string); isStr {
				n, err := asInt(s)
				if err != nil {
					return nil, false
				}
				v = n
			}
		}
		k, _, ok := matchKey(v)
		return k, ok
	}
	if r.Kind == HasOneThrough {
		dict := make(map[any]int, len(results))
		for i := range results {
			if k, ok := key(results[i]); ok {
				if _, seen := dict[k]; !seen {
					dict[k] = i
				}
			}
		}
		relAssignOne(r, parents, results, dict)
		return
	}
	groups := make(map[any][]R, len(parents))
	for i := range results {
		if k, ok := key(results[i]); ok {
			groups[k] = append(groups[k], results[i])
		}
	}
	for _, p := range parents {
		if k, _, ok := matchKey(r.pm.Value(p, r.pCol)); ok {
			if g, found := groups[k]; found {
				*r.Many(p) = g
			}
		}
	}
}

// intParentKeys reports whether the parents' keys are integers, so a
// through key a driver returned as text is matched as an integer.
func relIntParentKeys[P, R any](r *Relation[P, R], parents []P) bool {
	for _, p := range parents {
		if k, _, ok := matchKey(r.pm.Value(p, r.pCol)); ok {
			_, isInt := k.(int64)
			return isInt
		}
	}
	return false
}
