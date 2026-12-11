package strata

import "github.com/samehelhawary/golara-framework/database/query"

// Clauses: the query builder methods Q applies with Apply rather than as
// methods of its own. Go compiles every method of a generic type for each
// model; a Clause is not generic, so these cost nothing per model.
//
//	strata.Query[*Post](ctx).Where("published", true).
//		Apply(strata.WhereJSONContains("tags", "go")).
//		Get(ctx)
//
// Nesting closures over *Q[T] passed to a clause are converted by Apply.

// OrWhereNot adds a negated "or" where clause.
func OrWhereNot(column any, args ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrWhereNot(arg(column), argsOf(arg, args)...)
	}}
}

// OrWhereColumn compares two columns with "or".
func OrWhereColumn(first any, args ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrWhereColumn(first, args...)
	}}
}

// OrWhereRaw adds a raw "or" where clause.
func OrWhereRaw(sql any, bindings ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrWhereRaw(sql, bindings...)
	}}
}

// OrWhereNotIn adds "or column not in (values)".
func OrWhereNotIn(column, values any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrWhereNotIn(column, arg(values))
	}}
}

// OrWhereNotNull adds "or column is not null".
func OrWhereNotNull(columns ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrWhereNotNull(columns...)
	}}
}

// WhereNotBetween adds "column not between a and b".
func WhereNotBetween(column, values any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.WhereNotBetween(column, values)
	}}
}

// WhereTime compares the time part of a column.
func WhereTime(column any, args ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.WhereTime(column, args...)
	}}
}

// WhereDay compares the day of a column.
func WhereDay(column any, args ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.WhereDay(column, args...)
	}}
}

// WhereMonth compares the month of a column.
func WhereMonth(column any, args ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.WhereMonth(column, args...)
	}}
}

// WhereYear compares the year of a column.
func WhereYear(column any, args ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.WhereYear(column, args...)
	}}
}

// WhereNotExists adds "not exists (subquery)".
func WhereNotExists(sub any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.WhereNotExists(arg(sub))
	}}
}

// WhereAny matches when any of the columns matches.
func WhereAny(columns []any, args ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.WhereAny(columns, args...)
	}}
}

// WhereAll matches when all the columns match.
func WhereAll(columns []any, args ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.WhereAll(columns, args...)
	}}
}

// WhereNone matches when none of the columns match.
func WhereNone(columns []any, args ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.WhereNone(columns, args...)
	}}
}

// WhereJSONContains adds a JSON contains clause.
func WhereJSONContains(column string, value any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.WhereJSONContains(column, value)
	}}
}

// Reorder replaces the orders.
func Reorder(column any, direction ...string) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.Reorder(column, direction...)
	}}
}

// SharedLock adds a shared lock.
func SharedLock() Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.SharedLock()
	}}
}

// CrossJoin is the builder's CrossJoin as a clause for Q.Apply.
func CrossJoin(table any, args ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.CrossJoin(table, args...)
	}}
}

// CrossJoinSub is the builder's CrossJoinSub as a clause for Q.Apply.
func CrossJoinSub(sub any, as string) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.CrossJoinSub(arg(sub), as)
	}}
}

// ForceIndex is the builder's ForceIndex as a clause for Q.Apply.
func ForceIndex(index string) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.ForceIndex(index)
	}}
}

// ForPageAfterID is the builder's ForPageAfterID as a clause for Q.Apply.
func ForPageAfterID(perPage int, lastID any, column ...string) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.ForPageAfterID(perPage, lastID, column...)
	}}
}

// ForPageBeforeID is the builder's ForPageBeforeID as a clause for Q.Apply.
func ForPageBeforeID(perPage int, lastID any, column ...string) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.ForPageBeforeID(perPage, lastID, column...)
	}}
}

// From is the builder's From as a clause for Q.Apply.
func From(table any, as ...string) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.From(table, as...)
	}}
}

// FromRaw is the builder's FromRaw as a clause for Q.Apply.
func FromRaw(expression string, bindings ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.FromRaw(expression, bindings...)
	}}
}

// FromSub is the builder's FromSub as a clause for Q.Apply.
func FromSub(sub any, as string) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.FromSub(arg(sub), as)
	}}
}

// GroupByRaw is the builder's GroupByRaw as a clause for Q.Apply.
func GroupByRaw(sql string, bindings ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.GroupByRaw(sql, bindings...)
	}}
}

// GroupLimit is the builder's GroupLimit as a clause for Q.Apply.
func GroupLimit(value int, column any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.GroupLimit(value, column)
	}}
}

// HavingBetween is the builder's HavingBetween as a clause for Q.Apply.
func HavingBetween(column, values any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.HavingBetween(column, values)
	}}
}

// HavingNotBetween is the builder's HavingNotBetween as a clause for Q.Apply.
func HavingNotBetween(column, values any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.HavingNotBetween(column, values)
	}}
}

// HavingNotNull is the builder's HavingNotNull as a clause for Q.Apply.
func HavingNotNull(columns ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.HavingNotNull(columns...)
	}}
}

// HavingNull is the builder's HavingNull as a clause for Q.Apply.
func HavingNull(columns ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.HavingNull(columns...)
	}}
}

// IgnoreIndex is the builder's IgnoreIndex as a clause for Q.Apply.
func IgnoreIndex(index string) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.IgnoreIndex(index)
	}}
}

// InOrderOf is the builder's InOrderOf as a clause for Q.Apply.
func InOrderOf(column, values any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.InOrderOf(column, values)
	}}
}

// JoinLateral is the builder's JoinLateral as a clause for Q.Apply.
func JoinLateral(sub any, as string, typ ...string) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.JoinLateral(arg(sub), as, typ...)
	}}
}

// JoinSub is the builder's JoinSub as a clause for Q.Apply.
func JoinSub(sub any, as string, first any, args ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.JoinSub(arg(sub), as, first, args...)
	}}
}

// JoinWhere is the builder's JoinWhere as a clause for Q.Apply.
func JoinWhere(table, first any, operator string, second any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.JoinWhere(table, first, operator, second)
	}}
}

// LeftJoinLateral is the builder's LeftJoinLateral as a clause for Q.Apply.
func LeftJoinLateral(sub any, as string) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.LeftJoinLateral(arg(sub), as)
	}}
}

// LeftJoinSub is the builder's LeftJoinSub as a clause for Q.Apply.
func LeftJoinSub(sub any, as string, first any, args ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.LeftJoinSub(arg(sub), as, first, args...)
	}}
}

// LeftJoinWhere is the builder's LeftJoinWhere as a clause for Q.Apply.
func LeftJoinWhere(table, first any, operator string, second any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.LeftJoinWhere(table, first, operator, second)
	}}
}

// LockForNoKeyUpdate is the builder's LockForNoKeyUpdate as a clause for Q.Apply.
func LockForNoKeyUpdate() Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.LockForNoKeyUpdate()
	}}
}

// OrderByVectorDistance is the builder's OrderByVectorDistance as a clause for Q.Apply.
func OrderByVectorDistance(column string, vector any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrderByVectorDistance(column, vector)
	}}
}

// OrHaving is the builder's OrHaving as a clause for Q.Apply.
func OrHaving(column any, args ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrHaving(column, args...)
	}}
}

// OrHavingBetween is the builder's OrHavingBetween as a clause for Q.Apply.
func OrHavingBetween(column, values any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrHavingBetween(column, values)
	}}
}

// OrHavingNotBetween is the builder's OrHavingNotBetween as a clause for Q.Apply.
func OrHavingNotBetween(column, values any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrHavingNotBetween(column, values)
	}}
}

// OrHavingNotNull is the builder's OrHavingNotNull as a clause for Q.Apply.
func OrHavingNotNull(columns ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrHavingNotNull(columns...)
	}}
}

// OrHavingNull is the builder's OrHavingNull as a clause for Q.Apply.
func OrHavingNull(columns ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrHavingNull(columns...)
	}}
}

// OrHavingRaw is the builder's OrHavingRaw as a clause for Q.Apply.
func OrHavingRaw(sql string, bindings ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrHavingRaw(sql, bindings...)
	}}
}

// OrWhereAfterToday is the builder's OrWhereAfterToday as a clause for Q.Apply.
func OrWhereAfterToday(columns ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrWhereAfterToday(columns...)
	}}
}

// OrWhereAll is the builder's OrWhereAll as a clause for Q.Apply.
func OrWhereAll(columns []any, args ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrWhereAll(columns, args...)
	}}
}

// OrWhereAny is the builder's OrWhereAny as a clause for Q.Apply.
func OrWhereAny(columns []any, args ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrWhereAny(columns, args...)
	}}
}

// OrWhereBeforeToday is the builder's OrWhereBeforeToday as a clause for Q.Apply.
func OrWhereBeforeToday(columns ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrWhereBeforeToday(columns...)
	}}
}

// OrWhereBetween is the builder's OrWhereBetween as a clause for Q.Apply.
func OrWhereBetween(column, values any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrWhereBetween(column, values)
	}}
}

// OrWhereBetweenColumns is the builder's OrWhereBetweenColumns as a clause for Q.Apply.
func OrWhereBetweenColumns(column any, columns []any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrWhereBetweenColumns(column, columns)
	}}
}

// OrWhereBinary is the builder's OrWhereBinary as a clause for Q.Apply.
func OrWhereBinary(column string, value any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrWhereBinary(column, value)
	}}
}

// OrWhereDate is the builder's OrWhereDate as a clause for Q.Apply.
func OrWhereDate(column any, args ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrWhereDate(column, args...)
	}}
}

// OrWhereDay is the builder's OrWhereDay as a clause for Q.Apply.
func OrWhereDay(column any, args ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrWhereDay(column, args...)
	}}
}

// OrWhereExists is the builder's OrWhereExists as a clause for Q.Apply.
func OrWhereExists(sub any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrWhereExists(arg(sub))
	}}
}

// OrWhereFullText is the builder's OrWhereFullText as a clause for Q.Apply.
func OrWhereFullText(columns, value any, options ...query.FullTextOptions) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrWhereFullText(columns, value, options...)
	}}
}

// OrWhereFuture is the builder's OrWhereFuture as a clause for Q.Apply.
func OrWhereFuture(columns ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrWhereFuture(columns...)
	}}
}

// OrWhereIntegerInRaw is the builder's OrWhereIntegerInRaw as a clause for Q.Apply.
func OrWhereIntegerInRaw(column, values any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrWhereIntegerInRaw(column, values)
	}}
}

// OrWhereIntegerNotInRaw is the builder's OrWhereIntegerNotInRaw as a clause for Q.Apply.
func OrWhereIntegerNotInRaw(column, values any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrWhereIntegerNotInRaw(column, values)
	}}
}

// OrWhereJSONContains is the builder's OrWhereJSONContains as a clause for Q.Apply.
func OrWhereJSONContains(column string, value any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrWhereJSONContains(column, value)
	}}
}

// OrWhereJSONContainsKey is the builder's OrWhereJSONContainsKey as a clause for Q.Apply.
func OrWhereJSONContainsKey(column string) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrWhereJSONContainsKey(column)
	}}
}

// OrWhereJSONDoesntContain is the builder's OrWhereJSONDoesntContain as a clause for Q.Apply.
func OrWhereJSONDoesntContain(column string, value any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrWhereJSONDoesntContain(column, value)
	}}
}

// OrWhereJSONDoesntContainKey is the builder's OrWhereJSONDoesntContainKey as a clause for Q.Apply.
func OrWhereJSONDoesntContainKey(column string) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrWhereJSONDoesntContainKey(column)
	}}
}

// OrWhereJSONDoesntOverlap is the builder's OrWhereJSONDoesntOverlap as a clause for Q.Apply.
func OrWhereJSONDoesntOverlap(column string, value any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrWhereJSONDoesntOverlap(column, value)
	}}
}

// OrWhereJSONLength is the builder's OrWhereJSONLength as a clause for Q.Apply.
func OrWhereJSONLength(column string, args ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrWhereJSONLength(column, args...)
	}}
}

// OrWhereJSONOverlaps is the builder's OrWhereJSONOverlaps as a clause for Q.Apply.
func OrWhereJSONOverlaps(column string, value any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrWhereJSONOverlaps(column, value)
	}}
}

// OrWhereLike is the builder's OrWhereLike as a clause for Q.Apply.
func OrWhereLike(column, value any, caseSensitive ...bool) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrWhereLike(column, value, caseSensitive...)
	}}
}

// OrWhereMonth is the builder's OrWhereMonth as a clause for Q.Apply.
func OrWhereMonth(column any, args ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrWhereMonth(column, args...)
	}}
}

// OrWhereNone is the builder's OrWhereNone as a clause for Q.Apply.
func OrWhereNone(columns []any, args ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrWhereNone(columns, args...)
	}}
}

// OrWhereNotBetween is the builder's OrWhereNotBetween as a clause for Q.Apply.
func OrWhereNotBetween(column, values any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrWhereNotBetween(column, values)
	}}
}

// OrWhereNotBetweenColumns is the builder's OrWhereNotBetweenColumns as a clause for Q.Apply.
func OrWhereNotBetweenColumns(column any, columns []any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrWhereNotBetweenColumns(column, columns)
	}}
}

// OrWhereNotBinary is the builder's OrWhereNotBinary as a clause for Q.Apply.
func OrWhereNotBinary(column string, value any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrWhereNotBinary(column, value)
	}}
}

// OrWhereNotExists is the builder's OrWhereNotExists as a clause for Q.Apply.
func OrWhereNotExists(sub any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrWhereNotExists(arg(sub))
	}}
}

// OrWhereNotLike is the builder's OrWhereNotLike as a clause for Q.Apply.
func OrWhereNotLike(column, value any, caseSensitive ...bool) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrWhereNotLike(column, value, caseSensitive...)
	}}
}

// OrWhereNowOrFuture is the builder's OrWhereNowOrFuture as a clause for Q.Apply.
func OrWhereNowOrFuture(columns ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrWhereNowOrFuture(columns...)
	}}
}

// OrWhereNowOrPast is the builder's OrWhereNowOrPast as a clause for Q.Apply.
func OrWhereNowOrPast(columns ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrWhereNowOrPast(columns...)
	}}
}

// OrWhereNullSafeEquals is the builder's OrWhereNullSafeEquals as a clause for Q.Apply.
func OrWhereNullSafeEquals(column, value any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrWhereNullSafeEquals(column, value)
	}}
}

// OrWherePast is the builder's OrWherePast as a clause for Q.Apply.
func OrWherePast(columns ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrWherePast(columns...)
	}}
}

// OrWhereRowValues is the builder's OrWhereRowValues as a clause for Q.Apply.
func OrWhereRowValues(columns []any, operator string, values []any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrWhereRowValues(columns, operator, values)
	}}
}

// OrWhereTime is the builder's OrWhereTime as a clause for Q.Apply.
func OrWhereTime(column any, args ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrWhereTime(column, args...)
	}}
}

// OrWhereToday is the builder's OrWhereToday as a clause for Q.Apply.
func OrWhereToday(columns ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrWhereToday(columns...)
	}}
}

// OrWhereTodayOrAfter is the builder's OrWhereTodayOrAfter as a clause for Q.Apply.
func OrWhereTodayOrAfter(columns ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrWhereTodayOrAfter(columns...)
	}}
}

// OrWhereTodayOrBefore is the builder's OrWhereTodayOrBefore as a clause for Q.Apply.
func OrWhereTodayOrBefore(columns ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrWhereTodayOrBefore(columns...)
	}}
}

// OrWhereValueBetween is the builder's OrWhereValueBetween as a clause for Q.Apply.
func OrWhereValueBetween(value any, columns []any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrWhereValueBetween(value, columns)
	}}
}

// OrWhereValueNotBetween is the builder's OrWhereValueNotBetween as a clause for Q.Apply.
func OrWhereValueNotBetween(value any, columns []any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrWhereValueNotBetween(value, columns)
	}}
}

// OrWhereVectorDistanceLessThan is the builder's OrWhereVectorDistanceLessThan as a clause for Q.Apply.
func OrWhereVectorDistanceLessThan(column string, vector any, maxDistance float64) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrWhereVectorDistanceLessThan(column, vector, maxDistance)
	}}
}

// OrWhereYear is the builder's OrWhereYear as a clause for Q.Apply.
func OrWhereYear(column any, args ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.OrWhereYear(column, args...)
	}}
}

// ReorderDesc is the builder's ReorderDesc as a clause for Q.Apply.
func ReorderDesc(column any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.ReorderDesc(column)
	}}
}

// RightJoin is the builder's RightJoin as a clause for Q.Apply.
func RightJoin(table, first any, args ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.RightJoin(table, first, args...)
	}}
}

// RightJoinSub is the builder's RightJoinSub as a clause for Q.Apply.
func RightJoinSub(sub any, as string, first any, args ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.RightJoinSub(arg(sub), as, first, args...)
	}}
}

// RightJoinWhere is the builder's RightJoinWhere as a clause for Q.Apply.
func RightJoinWhere(table, first any, operator string, second any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.RightJoinWhere(table, first, operator, second)
	}}
}

// SelectExpression is the builder's SelectExpression as a clause for Q.Apply.
func SelectExpression(expression any, as string) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.SelectExpression(expression, as)
	}}
}

// SelectSub is the builder's SelectSub as a clause for Q.Apply.
func SelectSub(sub any, as string) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.SelectSub(arg(sub), as)
	}}
}

// SelectVectorDistance is the builder's SelectVectorDistance as a clause for Q.Apply.
func SelectVectorDistance(column string, vector any, as ...string) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.SelectVectorDistance(column, vector, as...)
	}}
}

// StraightJoin is the builder's StraightJoin as a clause for Q.Apply.
func StraightJoin(table, first any, args ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.StraightJoin(table, first, args...)
	}}
}

// StraightJoinSub is the builder's StraightJoinSub as a clause for Q.Apply.
func StraightJoinSub(sub any, as string, first any, args ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.StraightJoinSub(arg(sub), as, first, args...)
	}}
}

// StraightJoinWhere is the builder's StraightJoinWhere as a clause for Q.Apply.
func StraightJoinWhere(table, first any, operator string, second any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.StraightJoinWhere(table, first, operator, second)
	}}
}

// Timeout is the builder's Timeout as a clause for Q.Apply.
func Timeout(seconds int) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.Timeout(seconds)
	}}
}

// Union is the builder's Union as a clause for Q.Apply.
func Union(sub any, all ...bool) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.Union(arg(sub), all...)
	}}
}

// UnionAll is the builder's UnionAll as a clause for Q.Apply.
func UnionAll(sub any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.UnionAll(arg(sub))
	}}
}

// UseIndex is the builder's UseIndex as a clause for Q.Apply.
func UseIndex(index string) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.UseIndex(index)
	}}
}

// WhereAfterToday is the builder's WhereAfterToday as a clause for Q.Apply.
func WhereAfterToday(columns ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.WhereAfterToday(columns...)
	}}
}

// WhereBeforeToday is the builder's WhereBeforeToday as a clause for Q.Apply.
func WhereBeforeToday(columns ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.WhereBeforeToday(columns...)
	}}
}

// WhereBetweenColumns is the builder's WhereBetweenColumns as a clause for Q.Apply.
func WhereBetweenColumns(column any, columns []any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.WhereBetweenColumns(column, columns)
	}}
}

// WhereBinary is the builder's WhereBinary as a clause for Q.Apply.
func WhereBinary(column string, value any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.WhereBinary(column, value)
	}}
}

// WhereFullText is the builder's WhereFullText as a clause for Q.Apply.
func WhereFullText(columns, value any, options ...query.FullTextOptions) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.WhereFullText(columns, value, options...)
	}}
}

// WhereFuture is the builder's WhereFuture as a clause for Q.Apply.
func WhereFuture(columns ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.WhereFuture(columns...)
	}}
}

// WhereIntegerInRaw is the builder's WhereIntegerInRaw as a clause for Q.Apply.
func WhereIntegerInRaw(column, values any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.WhereIntegerInRaw(column, values)
	}}
}

// WhereIntegerNotInRaw is the builder's WhereIntegerNotInRaw as a clause for Q.Apply.
func WhereIntegerNotInRaw(column, values any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.WhereIntegerNotInRaw(column, values)
	}}
}

// WhereJSONContainsKey is the builder's WhereJSONContainsKey as a clause for Q.Apply.
func WhereJSONContainsKey(column string) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.WhereJSONContainsKey(column)
	}}
}

// WhereJSONDoesntContain is the builder's WhereJSONDoesntContain as a clause for Q.Apply.
func WhereJSONDoesntContain(column string, value any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.WhereJSONDoesntContain(column, value)
	}}
}

// WhereJSONDoesntContainKey is the builder's WhereJSONDoesntContainKey as a clause for Q.Apply.
func WhereJSONDoesntContainKey(column string) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.WhereJSONDoesntContainKey(column)
	}}
}

// WhereJSONDoesntOverlap is the builder's WhereJSONDoesntOverlap as a clause for Q.Apply.
func WhereJSONDoesntOverlap(column string, value any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.WhereJSONDoesntOverlap(column, value)
	}}
}

// WhereJSONLength is the builder's WhereJSONLength as a clause for Q.Apply.
func WhereJSONLength(column string, args ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.WhereJSONLength(column, args...)
	}}
}

// WhereJSONOverlaps is the builder's WhereJSONOverlaps as a clause for Q.Apply.
func WhereJSONOverlaps(column string, value any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.WhereJSONOverlaps(column, value)
	}}
}

// WhereNotBetweenColumns is the builder's WhereNotBetweenColumns as a clause for Q.Apply.
func WhereNotBetweenColumns(column any, columns []any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.WhereNotBetweenColumns(column, columns)
	}}
}

// WhereNotBinary is the builder's WhereNotBinary as a clause for Q.Apply.
func WhereNotBinary(column string, value any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.WhereNotBinary(column, value)
	}}
}

// WhereNotLike is the builder's WhereNotLike as a clause for Q.Apply.
func WhereNotLike(column, value any, caseSensitive ...bool) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.WhereNotLike(column, value, caseSensitive...)
	}}
}

// WhereNowOrFuture is the builder's WhereNowOrFuture as a clause for Q.Apply.
func WhereNowOrFuture(columns ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.WhereNowOrFuture(columns...)
	}}
}

// WhereNowOrPast is the builder's WhereNowOrPast as a clause for Q.Apply.
func WhereNowOrPast(columns ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.WhereNowOrPast(columns...)
	}}
}

// WhereNullSafeEquals is the builder's WhereNullSafeEquals as a clause for Q.Apply.
func WhereNullSafeEquals(column, value any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.WhereNullSafeEquals(column, value)
	}}
}

// WherePast is the builder's WherePast as a clause for Q.Apply.
func WherePast(columns ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.WherePast(columns...)
	}}
}

// WhereRowValues is the builder's WhereRowValues as a clause for Q.Apply.
func WhereRowValues(columns []any, operator string, values []any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.WhereRowValues(columns, operator, values)
	}}
}

// WhereToday is the builder's WhereToday as a clause for Q.Apply.
func WhereToday(columns ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.WhereToday(columns...)
	}}
}

// WhereTodayOrAfter is the builder's WhereTodayOrAfter as a clause for Q.Apply.
func WhereTodayOrAfter(columns ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.WhereTodayOrAfter(columns...)
	}}
}

// WhereTodayOrBefore is the builder's WhereTodayOrBefore as a clause for Q.Apply.
func WhereTodayOrBefore(columns ...any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.WhereTodayOrBefore(columns...)
	}}
}

// WhereValueBetween is the builder's WhereValueBetween as a clause for Q.Apply.
func WhereValueBetween(value any, columns []any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.WhereValueBetween(value, columns)
	}}
}

// WhereValueNotBetween is the builder's WhereValueNotBetween as a clause for Q.Apply.
func WhereValueNotBetween(value any, columns []any) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.WhereValueNotBetween(value, columns)
	}}
}

// WhereVectorDistanceLessThan is the builder's WhereVectorDistanceLessThan as a clause for Q.Apply.
func WhereVectorDistanceLessThan(column string, vector any, maxDistance float64) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.WhereVectorDistanceLessThan(column, vector, maxDistance)
	}}
}

// WhereVectorSimilarTo is the builder's WhereVectorSimilarTo as a clause for Q.Apply.
func WhereVectorSimilarTo(column string, vector any, minSimilarity float64, order bool) Clause {
	return Clause{func(b *query.Builder, arg func(any) any) {
		b.WhereVectorSimilarTo(column, vector, minSimilarity, order)
	}}
}

// Clause is a query operation for Q.Apply: one of the builder methods
// above. It is not generic, so it adds nothing to the code compiled for
// each model.
type Clause struct {
	fn func(b *query.Builder, arg func(any) any)
}

// Apply applies clauses to the query in order and returns it. A clause
// argument that is a nesting closure over *Q[T] is passed to the builder
// as a closure over the builder, as Q's own methods do.
func (q *Q[T]) Apply(clauses ...Clause) *Q[T] {
	arg := func(v any) any { return qArg(q, v) }
	for _, c := range clauses {
		if c.fn != nil {
			c.fn(q.b, arg)
		}
	}
	return q
}

// argsOf converts the nesting closures among vs.
func argsOf(arg func(any) any, vs []any) []any {
	for i, v := range vs {
		vs[i] = arg(v)
	}
	return vs
}
