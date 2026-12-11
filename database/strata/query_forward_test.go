package strata

import (
	"context"
	"testing"

	"github.com/samehelhawary/golara-framework/database/query"
)

var _ = query.NewBuilder

// Every builder forward applies the builder method and returns the query.
func TestQueryForwards(t *testing.T) {
	setup(t)
	ctx := context.Background()
	for i, f := range []func(*Q[*rlUser]) *Q[*rlUser]{
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(CrossJoin("c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] {
			return q.Apply(CrossJoinSub(func(q *Q[*rlUser]) { q.Where("a", 1) }, "c"))
		},
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(ForceIndex("c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(ForPageAfterID(1, "c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(ForPageBeforeID(1, "c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(From("c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(FromRaw("c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(FromSub(func(q *Q[*rlUser]) { q.Where("a", 1) }, "c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(GroupByRaw("c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(GroupLimit(1, "c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(HavingBetween("c", "c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(HavingNotBetween("c", "c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(HavingNotNull()) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(HavingNull()) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.HavingRaw("c") },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(IgnoreIndex("c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(InOrderOf("c", "c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] {
			return q.Apply(JoinLateral(func(q *Q[*rlUser]) { q.Where("a", 1) }, "c"))
		},
		func(q *Q[*rlUser]) *Q[*rlUser] {
			return q.Apply(JoinSub(func(q *Q[*rlUser]) { q.Where("a", 1) }, "c", "c"))
		},
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(JoinWhere("c", "c", "c", "c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] {
			return q.Apply(LeftJoinLateral(func(q *Q[*rlUser]) { q.Where("a", 1) }, "c"))
		},
		func(q *Q[*rlUser]) *Q[*rlUser] {
			return q.Apply(LeftJoinSub(func(q *Q[*rlUser]) { q.Where("a", 1) }, "c", "c"))
		},
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(LeftJoinWhere("c", "c", "c", "c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Lock("c") },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(LockForNoKeyUpdate()) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.OrderByRaw("c") },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(OrderByVectorDistance("c", "c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(OrHaving("c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(OrHavingBetween("c", "c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(OrHavingNotBetween("c", "c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(OrHavingNotNull()) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(OrHavingNull()) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(OrHavingRaw("c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(OrWhereAfterToday()) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(OrWhereAll([]any{"a", "b"})) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(OrWhereAny([]any{"a", "b"})) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(OrWhereBeforeToday()) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(OrWhereBetween("c", "c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(OrWhereBetweenColumns("c", []any{"a", "b"})) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(OrWhereBinary("c", "c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(OrWhereDate("c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(OrWhereDay("c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] {
			return q.Apply(OrWhereExists(func(q *Q[*rlUser]) { q.Where("a", 1) }))
		},
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(OrWhereFullText("c", "c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(OrWhereFuture()) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(OrWhereIntegerInRaw("c", "c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(OrWhereIntegerNotInRaw("c", "c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(OrWhereJSONContains("c", "c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(OrWhereJSONContainsKey("c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(OrWhereJSONDoesntContain("c", "c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(OrWhereJSONDoesntContainKey("c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(OrWhereJSONDoesntOverlap("c", "c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(OrWhereJSONLength("c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(OrWhereJSONOverlaps("c", "c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(OrWhereLike("c", "c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(OrWhereMonth("c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(OrWhereNone([]any{"a", "b"})) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(OrWhereNotBetween("c", "c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(OrWhereNotBetweenColumns("c", []any{"a", "b"})) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(OrWhereNotBinary("c", "c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] {
			return q.Apply(OrWhereNotExists(func(q *Q[*rlUser]) { q.Where("a", 1) }))
		},
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(OrWhereNotLike("c", "c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(OrWhereNowOrFuture()) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(OrWhereNowOrPast()) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(OrWhereNullSafeEquals("c", "c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(OrWherePast()) },
		func(q *Q[*rlUser]) *Q[*rlUser] {
			return q.Apply(OrWhereRowValues([]any{"a", "b"}, "c", []any{"a", "b"}))
		},
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(OrWhereTime("c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(OrWhereToday()) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(OrWhereTodayOrAfter()) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(OrWhereTodayOrBefore()) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(OrWhereValueBetween("c", []any{"a", "b"})) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(OrWhereValueNotBetween("c", []any{"a", "b"})) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(OrWhereVectorDistanceLessThan("c", "c", 1.0)) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(OrWhereYear("c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(ReorderDesc("c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(RightJoin("c", "c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] {
			return q.Apply(RightJoinSub(func(q *Q[*rlUser]) { q.Where("a", 1) }, "c", "c"))
		},
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(RightJoinWhere("c", "c", "c", "c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(SelectExpression("c", "c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] {
			return q.Apply(SelectSub(func(q *Q[*rlUser]) { q.Where("a", 1) }, "c"))
		},
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(SelectVectorDistance("c", "c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(StraightJoin("c", "c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] {
			return q.Apply(StraightJoinSub(func(q *Q[*rlUser]) { q.Where("a", 1) }, "c", "c"))
		},
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(StraightJoinWhere("c", "c", "c", "c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(Timeout(1)) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(Union(func(q *Q[*rlUser]) { q.Where("a", 1) })) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(UnionAll(func(q *Q[*rlUser]) { q.Where("a", 1) })) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(UseIndex("c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(WhereAfterToday()) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(WhereBeforeToday()) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(WhereBetweenColumns("c", []any{"a", "b"})) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(WhereBinary("c", "c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(WhereFullText("c", "c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(WhereFuture()) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(WhereIntegerInRaw("c", "c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(WhereIntegerNotInRaw("c", "c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(WhereJSONContainsKey("c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(WhereJSONDoesntContain("c", "c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(WhereJSONDoesntContainKey("c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(WhereJSONDoesntOverlap("c", "c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(WhereJSONLength("c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(WhereJSONOverlaps("c", "c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(WhereNotBetweenColumns("c", []any{"a", "b"})) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(WhereNotBinary("c", "c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(WhereNotLike("c", "c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(WhereNowOrFuture()) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(WhereNowOrPast()) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(WhereNullSafeEquals("c", "c")) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(WherePast()) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(WhereRowValues([]any{"a", "b"}, "c", []any{"a", "b"})) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(WhereToday()) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(WhereTodayOrAfter()) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(WhereTodayOrBefore()) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(WhereValueBetween("c", []any{"a", "b"})) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(WhereValueNotBetween("c", []any{"a", "b"})) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(WhereVectorDistanceLessThan("c", "c", 1.0)) },
		func(q *Q[*rlUser]) *Q[*rlUser] { return q.Apply(WhereVectorSimilarTo("c", "c", 1.0, false)) },
	} {
		q := Query[*rlUser](ctx)
		if got := f(q); got != q {
			t.Errorf("forward %d returned another query", i)
		}
	}
	sql, err := Query[*rlUser](ctx).OrderByRaw("name desc").Apply(GroupByRaw("name")).HavingRaw("count(*) > ?", 1).ToSQL()
	if err != nil || sql != `select * from "rl_users" group by name having count(*) > ? order by name desc` {
		t.Errorf("raw clauses: %s, %v", sql, err)
	}
	sql, err = Query[*rlUser](ctx).Apply(WhereBetweenColumns("id", []any{"a", "b"})).Apply(OrWhereLike("name", "x%")).ToSQL()
	if err != nil || sql != `select * from "rl_users" where "id" between "a" and "b" or "name" like ?` {
		t.Errorf("forwards: %s, %v", sql, err)
	}
}
