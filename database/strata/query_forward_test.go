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
	for i, f := range []func(*Q[rlUser]) *Q[rlUser]{
		func(q *Q[rlUser]) *Q[rlUser] { return q.CrossJoin("c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.CrossJoinSub(func(q *Q[rlUser]) { q.Where("a", 1) }, "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.ForceIndex("c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.ForPageAfterID(1, "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.ForPageBeforeID(1, "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.From("c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.FromRaw("c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.FromSub(func(q *Q[rlUser]) { q.Where("a", 1) }, "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.GroupByRaw("c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.GroupLimit(1, "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.HavingBetween("c", "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.HavingNotBetween("c", "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.HavingNotNull() },
		func(q *Q[rlUser]) *Q[rlUser] { return q.HavingNull() },
		func(q *Q[rlUser]) *Q[rlUser] { return q.HavingRaw("c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.IgnoreIndex("c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.InOrderOf("c", "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.JoinLateral(func(q *Q[rlUser]) { q.Where("a", 1) }, "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.JoinSub(func(q *Q[rlUser]) { q.Where("a", 1) }, "c", "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.JoinWhere("c", "c", "c", "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.LeftJoinLateral(func(q *Q[rlUser]) { q.Where("a", 1) }, "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.LeftJoinSub(func(q *Q[rlUser]) { q.Where("a", 1) }, "c", "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.LeftJoinWhere("c", "c", "c", "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.Lock("c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.LockForNoKeyUpdate() },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrderByRaw("c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrderByVectorDistance("c", "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrHaving("c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrHavingBetween("c", "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrHavingNotBetween("c", "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrHavingNotNull() },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrHavingNull() },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrHavingRaw("c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrWhereAfterToday() },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrWhereAll([]any{"a", "b"}) },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrWhereAny([]any{"a", "b"}) },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrWhereBeforeToday() },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrWhereBetween("c", "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrWhereBetweenColumns("c", []any{"a", "b"}) },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrWhereBinary("c", "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrWhereDate("c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrWhereDay("c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrWhereExists(func(q *Q[rlUser]) { q.Where("a", 1) }) },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrWhereFullText("c", "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrWhereFuture() },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrWhereIntegerInRaw("c", "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrWhereIntegerNotInRaw("c", "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrWhereJSONContains("c", "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrWhereJSONContainsKey("c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrWhereJSONDoesntContain("c", "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrWhereJSONDoesntContainKey("c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrWhereJSONDoesntOverlap("c", "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrWhereJSONLength("c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrWhereJSONOverlaps("c", "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrWhereLike("c", "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrWhereMonth("c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrWhereNone([]any{"a", "b"}) },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrWhereNotBetween("c", "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrWhereNotBetweenColumns("c", []any{"a", "b"}) },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrWhereNotBinary("c", "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrWhereNotExists(func(q *Q[rlUser]) { q.Where("a", 1) }) },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrWhereNotLike("c", "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrWhereNowOrFuture() },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrWhereNowOrPast() },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrWhereNullSafeEquals("c", "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrWherePast() },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrWhereRowValues([]any{"a", "b"}, "c", []any{"a", "b"}) },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrWhereTime("c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrWhereToday() },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrWhereTodayOrAfter() },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrWhereTodayOrBefore() },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrWhereValueBetween("c", []any{"a", "b"}) },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrWhereValueNotBetween("c", []any{"a", "b"}) },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrWhereVectorDistanceLessThan("c", "c", 1.0) },
		func(q *Q[rlUser]) *Q[rlUser] { return q.OrWhereYear("c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.ReorderDesc("c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.RightJoin("c", "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.RightJoinSub(func(q *Q[rlUser]) { q.Where("a", 1) }, "c", "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.RightJoinWhere("c", "c", "c", "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.SelectExpression("c", "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.SelectSub(func(q *Q[rlUser]) { q.Where("a", 1) }, "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.SelectVectorDistance("c", "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.StraightJoin("c", "c") },
		func(q *Q[rlUser]) *Q[rlUser] {
			return q.StraightJoinSub(func(q *Q[rlUser]) { q.Where("a", 1) }, "c", "c")
		},
		func(q *Q[rlUser]) *Q[rlUser] { return q.StraightJoinWhere("c", "c", "c", "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.Timeout(1) },
		func(q *Q[rlUser]) *Q[rlUser] { return q.Union(func(q *Q[rlUser]) { q.Where("a", 1) }) },
		func(q *Q[rlUser]) *Q[rlUser] { return q.UnionAll(func(q *Q[rlUser]) { q.Where("a", 1) }) },
		func(q *Q[rlUser]) *Q[rlUser] { return q.UseIndex("c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.WhereAfterToday() },
		func(q *Q[rlUser]) *Q[rlUser] { return q.WhereBeforeToday() },
		func(q *Q[rlUser]) *Q[rlUser] { return q.WhereBetweenColumns("c", []any{"a", "b"}) },
		func(q *Q[rlUser]) *Q[rlUser] { return q.WhereBinary("c", "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.WhereFullText("c", "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.WhereFuture() },
		func(q *Q[rlUser]) *Q[rlUser] { return q.WhereIntegerInRaw("c", "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.WhereIntegerNotInRaw("c", "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.WhereJSONContainsKey("c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.WhereJSONDoesntContain("c", "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.WhereJSONDoesntContainKey("c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.WhereJSONDoesntOverlap("c", "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.WhereJSONLength("c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.WhereJSONOverlaps("c", "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.WhereNotBetweenColumns("c", []any{"a", "b"}) },
		func(q *Q[rlUser]) *Q[rlUser] { return q.WhereNotBinary("c", "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.WhereNotLike("c", "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.WhereNowOrFuture() },
		func(q *Q[rlUser]) *Q[rlUser] { return q.WhereNowOrPast() },
		func(q *Q[rlUser]) *Q[rlUser] { return q.WhereNullSafeEquals("c", "c") },
		func(q *Q[rlUser]) *Q[rlUser] { return q.WherePast() },
		func(q *Q[rlUser]) *Q[rlUser] { return q.WhereRowValues([]any{"a", "b"}, "c", []any{"a", "b"}) },
		func(q *Q[rlUser]) *Q[rlUser] { return q.WhereToday() },
		func(q *Q[rlUser]) *Q[rlUser] { return q.WhereTodayOrAfter() },
		func(q *Q[rlUser]) *Q[rlUser] { return q.WhereTodayOrBefore() },
		func(q *Q[rlUser]) *Q[rlUser] { return q.WhereValueBetween("c", []any{"a", "b"}) },
		func(q *Q[rlUser]) *Q[rlUser] { return q.WhereValueNotBetween("c", []any{"a", "b"}) },
		func(q *Q[rlUser]) *Q[rlUser] { return q.WhereVectorDistanceLessThan("c", "c", 1.0) },
		func(q *Q[rlUser]) *Q[rlUser] { return q.WhereVectorSimilarTo("c", "c", 1.0, false) },
	} {
		q := Query[rlUser](ctx)
		if got := f(q); got != q {
			t.Errorf("forward %d returned another query", i)
		}
	}
	sql, err := Query[rlUser](ctx).OrderByRaw("name desc").GroupByRaw("name").HavingRaw("count(*) > ?", 1).ToSQL()
	if err != nil || sql != `select * from "rl_users" group by name having count(*) > ? order by name desc` {
		t.Errorf("raw clauses: %s, %v", sql, err)
	}
	sql, err = Query[rlUser](ctx).WhereBetweenColumns("id", []any{"a", "b"}).OrWhereLike("name", "x%").ToSQL()
	if err != nil || sql != `select * from "rl_users" where "id" between "a" and "b" or "name" like ?` {
		t.Errorf("forwards: %s, %v", sql, err)
	}
}
