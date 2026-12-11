package strata

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
)

// This file implements one-of-many relations (the source framework's
// CanBeOneOfMany): a HasOne, MorphOne or HasOneThrough whose related row
// is the one with the greatest or least value of a column per parent.
//
//	//golara:model
//	type User struct {
//		strata.IDModel
//		LatestLogin *Login `rel:"hasOne,latestOfMany"`
//		TopPrice    *Price `rel:"hasOne,ofMany=price:max"`
//	}
//
// The related query is joined to an aggregate subquery grouped by the
// foreign key:
//
//	select "logins".* from "logins" inner join (select max("logins"."id")
//	as "id_aggregate", "logins"."user_id" from "logins" where
//	"logins"."user_id" = ? and "logins"."user_id" is not null group by
//	"logins"."user_id") as "latestLogin" on "latestLogin"."id_aggregate" =
//	"logins"."id" and "latestLogin"."user_id" = "logins"."user_id" ...
//
// When the column is not R's key a second level breaks ties on the key
// with the same aggregate, as the source framework does, so every parent
// gets exactly one row. OfManyColumn may list several columns separated
// by "|" (the source's ofMany(['updated_at' => 'max', 'created_at' =>
// 'max'])): one level per column, innermost first, then the key.
//
// A HasOneThrough relation groups by the intermediate model's first key
// instead, and every subquery joins the intermediate table, as the
// source framework's HasOneThrough::addOneOfManySubQueryConstraints:
//
//	select "logins".*, "intermediates"."user_id" as "laravel_through_key"
//	from "logins" inner join "intermediates" on "intermediates"."id" =
//	"logins"."intermediate_id" inner join (select max("logins"."id") as
//	"id_aggregate", "intermediates"."user_id" from "logins" inner join
//	"intermediates" on ... where "intermediates"."user_id" = ? group by
//	"intermediates"."user_id") as "latestLogin" on
//	"latestLogin"."id_aggregate" = "logins"."id" and
//	"latestLogin"."user_id" = "intermediates"."user_id" where
//	"intermediates"."user_id" = ?

// resolveOfMany checks and defaults the one-of-many options of a resolved
// relation: OfMany must be "max" or "min" (any case) and OfManyColumn,
// R's key by default, columns of R separated by "|". Only HasOne,
// MorphOne and HasOneThrough relations may be one of many.
func relResolveOfMany[P, R any](r *Relation[P, R]) error {
	if r.OfMany == "" {
		if r.OfManyColumn != "" {
			return fmt.Errorf("strata: relation %s.%s: OfManyColumn is set without OfMany", r.pm.Name, r.Name)
		}
		return nil
	}
	if r.Kind != HasOne && r.Kind != MorphOne && r.Kind != HasOneThrough {
		return fmt.Errorf("strata: relation %s.%s: a %s relation cannot be one of many", r.pm.Name, r.Name, r.Kind)
	}
	agg := strings.ToLower(r.OfMany)
	if agg != "max" && agg != "min" {
		return fmt.Errorf("strata: relation %s.%s: invalid aggregate [%s] used within ofMany relation. Available aggregates: MIN, MAX", r.pm.Name, r.Name, r.OfMany)
	}
	r.OfMany = agg
	if r.OfManyColumn == "" {
		r.OfManyColumn = r.rm.PrimaryKey
	}
	for c := range strings.SplitSeq(r.OfManyColumn, "|") {
		if _, ok := r.rm.column(c); !ok {
			return fmt.Errorf("strata: relation %s.%s: %s has no column %q", r.pm.Name, r.Name, r.rm.Name, c)
		}
	}
	return nil
}

// ofManyColumns returns the aggregated columns, innermost level first:
// OfManyColumn's columns, then R's key unless listed.
func relOfManyColumns[P, R any](r *Relation[P, R]) []string {
	columns := strings.Split(r.OfManyColumn, "|")
	if !slices.Contains(columns, r.rm.PrimaryKey) {
		columns = append(columns, r.rm.PrimaryKey)
	}
	return columns
}

// isOneOfMany reports whether the relation is one of many.
func relIsOneOfMany[P, R any](r *Relation[P, R]) bool { return r.OfMany != "" }

// ofManyAlias is the alias of the aggregate subquery: the relation name,
// or name + "_of_many" when it equals R's table (the source framework's
// getDefaultOneOfManyJoinAlias).
func relOfManyAlias[P, R any](r *Relation[P, R]) string {
	if r.Name == r.rm.Table {
		return r.Name + "_of_many"
	}
	return r.Name
}

// aggregateColumn is "agg(column) as alias", wrapped by the grammar that
// compiles it.
type aggregateColumn struct {
	fn, column, alias, prefix string
}

// Value implements query.GrammarExpression.
func (a aggregateColumn) Value(g query.Grammar) string {
	c := query.NewCompiler(g, a.prefix)
	return a.fn + "(" + c.Wrap(a.column) + ") as " + c.Wrap(a.alias)
}

// ofManyGroup is a column the aggregate subqueries group by and the
// joins match on: sel is the qualified column a subquery selects and
// groups by, name its name in the subquery's result, and outer the
// qualified column of the outer query it matches.
type ofManyGroup struct{ sel, name, outer string }

// ofManySpec shapes the one-of-many subqueries of a relation kind.
type ofManySpec[R any] struct {
	group []ofManyGroup
	// related is the table or alias R is selected as in the outer
	// query ("" is R's table).
	related string
	// prep, when set, adds the relation's joins to every subquery.
	prep func(sub *Q[R])
}

// applyOneOfMany joins q, a query for R on conn, to the one-of-many
// aggregate subqueries and returns it. group are R's columns the
// aggregate groups by and the join matches on (HasOne: the foreign key;
// MorphOne: the morph id and type columns); constrain adds the parent
// constraint (a where on one parent's key, or the eager whereIn) to the
// innermost subquery, as the source framework's getRelationQuery. The
// subqueries keep R's global scopes, except those removed from q. q
// selects R's columns when it selects nothing.
func relApplyOneOfMany[P, R any](ctx context.Context, r *Relation[P, R], conn *database.Connection, q *Q[R], group []string, constrain func(sub *Q[R])) *Q[R] {
	gs := make([]ofManyGroup, len(group))
	for i, g := range group {
		gs[i] = ofManyGroup{sel: r.rm.qualify(g), name: g, outer: r.rm.qualify(g)}
	}
	return relOneOfMany(ctx, r, conn, q, ofManySpec[R]{group: gs}, constrain)
}

// throughOneOfMany is applyOneOfMany for a HasOneThrough relation: the
// subqueries join the intermediate table and group by its first key,
// matched to outerFirstKey; related is the table or alias of R in q.
func relThroughOneOfMany[P, R any](ctx context.Context, r *Relation[P, R], conn *database.Connection, q *Q[R], outerFirstKey, related string, constrain func(sub *Q[R])) *Q[R] {
	return relOneOfMany(ctx, r, conn, q, ofManySpec[R]{
		group:   []ofManyGroup{{sel: r.tm.qualify(r.FirstKey), name: r.FirstKey, outer: outerFirstKey}},
		related: related,
		prep:    func(sub *Q[R]) { relThroughSubJoin(r, sub) },
	}, constrain)
}

// oneOfMany implements applyOneOfMany for any spec.
func relOneOfMany[P, R any](ctx context.Context, r *Relation[P, R], conn *database.Connection, q *Q[R], spec ofManySpec[R], constrain func(sub *Q[R])) *Q[R] {
	if q.err != nil {
		return q
	}
	type level struct {
		column string
		sub    *Q[R]
		cols   []string // the aggregated columns of the level, newest first
	}
	columns := relOfManyColumns(r)
	alias := relOfManyAlias(r)
	prefix := conn.TablePrefix()
	related := spec.related
	if related == "" {
		related = r.rm.Table
	}
	on := func(cols []string, outer bool) func(*query.JoinClause) {
		return func(j *query.JoinClause) {
			for _, c := range cols {
				rc := r.rm.qualify(c)
				if outer {
					rc = related + "." + c
				}
				j.On(alias+"."+c+"_aggregate", "=", rc)
			}
			for _, g := range spec.group {
				gc := g.sel
				if outer {
					gc = g.outer
				}
				j.On(alias+"."+g.name, "=", gc)
			}
		}
	}
	var prev *level
	for i, column := range columns {
		sub := relRelatedQ(ctx, r, conn)
		sub.removed, sub.removeAll = slices.Clone(q.removed), q.removeAll
		cols := []string{column}
		if prev != nil {
			cols = append(cols, prev.cols...)
		}
		for k, c := range cols {
			fn := r.OfMany
			if k > 0 {
				fn = "min"
			}
			sub.b.AddSelect(aggregateColumn{fn: fn, column: r.rm.qualify(c), alias: c + "_aggregate", prefix: prefix})
		}
		for _, g := range spec.group {
			sub.b.AddSelect(g.sel)
			sub.b.GroupBy(g.sel)
		}
		if spec.prep != nil {
			spec.prep(sub)
		}
		if prev != nil {
			if err := prev.sub.Err(); err != nil {
				q.err = err
				return q
			}
			sub.b.JoinSub(prev.sub.ToBase(), alias, on(prev.cols, false))
		}
		if i == 0 && constrain != nil {
			constrain(sub)
		}
		prev = &level{column: column, sub: sub, cols: cols}
	}
	if err := prev.sub.Err(); err != nil {
		q.err = err
		return q
	}
	q.b.JoinSub(prev.sub.ToBase(), alias, on(prev.cols, true))
	if q.b.Clauses().Columns == nil {
		q.b.Select(r.rm.qualify("*"))
	}
	return q
}

// RelIsCurrent reports whether m is the model the one relation returns for
// p, with a query where Is compares keys alone (the source framework's
// is() on a one-of-many or a HasOneThrough relation): for a one-of-many
// HasOne or MorphOne, the keys must match and m must be the row the
// aggregate picks; for a HasOneThrough, p's key must be set and m must
// be among the relation's rows. Other relations answer as Is.
func RelIsCurrent[P, R any](ctx context.Context, r *Relation[P, R], p *P, m *R) (bool, error) {
	if m == nil {
		return false, nil
	}
	if err := r.Resolve(); err != nil {
		return false, err
	}
	switch {
	case r.Kind == HasOneThrough:
		if _, _, ok := matchKey(r.pm.Value(p, r.pCol)); !ok {
			return false, nil
		}
	case !relIsOneOfMany(r) || !RelIs(r, p, m):
		return RelIs(r, p, m), nil
	}
	return r.Query(ctx, p).WhereKey(r.rm.key(m)).Exists(ctx)
}
