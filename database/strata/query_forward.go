package strata

import "github.com/samehelhawary/golara-framework/database/query"

// Forwards of the query builder methods not wrapped elsewhere. Each one
// applies the builder method of the same name and returns the query; see
// the query package for their documentation. Subqueries may be closures
// over *Q[T], other queries or builders.

// CrossJoin applies the builder's CrossJoin.
func (q *Q[T]) CrossJoin(table any, args ...any) *Q[T] { q.b.CrossJoin(table, args...); return q }

// CrossJoinSub applies the builder's CrossJoinSub.
func (q *Q[T]) CrossJoinSub(sub any, as string) *Q[T] { q.b.CrossJoinSub(qArg(q, sub), as); return q }

// ForceIndex applies the builder's ForceIndex.
func (q *Q[T]) ForceIndex(index string) *Q[T] { q.b.ForceIndex(index); return q }

// ForPageAfterID applies the builder's ForPageAfterID.
func (q *Q[T]) ForPageAfterID(perPage int, lastID any, column ...string) *Q[T] {
	q.b.ForPageAfterID(perPage, lastID, column...)
	return q
}

// ForPageBeforeID applies the builder's ForPageBeforeID.
func (q *Q[T]) ForPageBeforeID(perPage int, lastID any, column ...string) *Q[T] {
	q.b.ForPageBeforeID(perPage, lastID, column...)
	return q
}

// From applies the builder's From.
func (q *Q[T]) From(table any, as ...string) *Q[T] { q.b.From(table, as...); return q }

// FromRaw applies the builder's FromRaw.
func (q *Q[T]) FromRaw(expression string, bindings ...any) *Q[T] {
	q.b.FromRaw(expression, bindings...)
	return q
}

// FromSub applies the builder's FromSub.
func (q *Q[T]) FromSub(sub any, as string) *Q[T] { q.b.FromSub(qArg(q, sub), as); return q }

// GroupByRaw applies the builder's GroupByRaw.
func (q *Q[T]) GroupByRaw(sql string, bindings ...any) *Q[T] {
	q.b.GroupByRaw(sql, bindings...)
	return q
}

// GroupLimit applies the builder's GroupLimit.
func (q *Q[T]) GroupLimit(value int, column any) *Q[T] { q.b.GroupLimit(value, column); return q }

// HavingBetween applies the builder's HavingBetween.
func (q *Q[T]) HavingBetween(column, values any) *Q[T] { q.b.HavingBetween(column, values); return q }

// HavingNotBetween applies the builder's HavingNotBetween.
func (q *Q[T]) HavingNotBetween(column, values any) *Q[T] {
	q.b.HavingNotBetween(column, values)
	return q
}

// HavingNotNull applies the builder's HavingNotNull.
func (q *Q[T]) HavingNotNull(columns ...any) *Q[T] { q.b.HavingNotNull(columns...); return q }

// HavingNull applies the builder's HavingNull.
func (q *Q[T]) HavingNull(columns ...any) *Q[T] { q.b.HavingNull(columns...); return q }

// HavingRaw applies the builder's HavingRaw.
func (q *Q[T]) HavingRaw(sql string, bindings ...any) *Q[T] {
	q.b.HavingRaw(sql, bindings...)
	return q
}

// IgnoreIndex applies the builder's IgnoreIndex.
func (q *Q[T]) IgnoreIndex(index string) *Q[T] { q.b.IgnoreIndex(index); return q }

// InOrderOf applies the builder's InOrderOf.
func (q *Q[T]) InOrderOf(column, values any) *Q[T] { q.b.InOrderOf(column, values); return q }

// JoinLateral applies the builder's JoinLateral.
func (q *Q[T]) JoinLateral(sub any, as string, typ ...string) *Q[T] {
	q.b.JoinLateral(qArg(q, sub), as, typ...)
	return q
}

// JoinSub applies the builder's JoinSub.
func (q *Q[T]) JoinSub(sub any, as string, first any, args ...any) *Q[T] {
	q.b.JoinSub(qArg(q, sub), as, first, args...)
	return q
}

// JoinWhere applies the builder's JoinWhere.
func (q *Q[T]) JoinWhere(table, first any, operator string, second any) *Q[T] {
	q.b.JoinWhere(table, first, operator, second)
	return q
}

// LeftJoinLateral applies the builder's LeftJoinLateral.
func (q *Q[T]) LeftJoinLateral(sub any, as string) *Q[T] {
	q.b.LeftJoinLateral(qArg(q, sub), as)
	return q
}

// LeftJoinSub applies the builder's LeftJoinSub.
func (q *Q[T]) LeftJoinSub(sub any, as string, first any, args ...any) *Q[T] {
	q.b.LeftJoinSub(qArg(q, sub), as, first, args...)
	return q
}

// LeftJoinWhere applies the builder's LeftJoinWhere.
func (q *Q[T]) LeftJoinWhere(table, first any, operator string, second any) *Q[T] {
	q.b.LeftJoinWhere(table, first, operator, second)
	return q
}

// Lock applies the builder's Lock.
func (q *Q[T]) Lock(value any) *Q[T] { q.b.Lock(value); return q }

// LockForNoKeyUpdate applies the builder's LockForNoKeyUpdate.
func (q *Q[T]) LockForNoKeyUpdate() *Q[T] { q.b.LockForNoKeyUpdate(); return q }

// OrderByRaw applies the builder's OrderByRaw.
func (q *Q[T]) OrderByRaw(sql string, bindings ...any) *Q[T] {
	q.b.OrderByRaw(sql, bindings...)
	return q
}

// OrderByVectorDistance applies the builder's OrderByVectorDistance.
func (q *Q[T]) OrderByVectorDistance(column string, vector any) *Q[T] {
	q.b.OrderByVectorDistance(column, vector)
	return q
}

// OrHaving applies the builder's OrHaving.
func (q *Q[T]) OrHaving(column any, args ...any) *Q[T] { q.b.OrHaving(column, args...); return q }

// OrHavingBetween applies the builder's OrHavingBetween.
func (q *Q[T]) OrHavingBetween(column, values any) *Q[T] {
	q.b.OrHavingBetween(column, values)
	return q
}

// OrHavingNotBetween applies the builder's OrHavingNotBetween.
func (q *Q[T]) OrHavingNotBetween(column, values any) *Q[T] {
	q.b.OrHavingNotBetween(column, values)
	return q
}

// OrHavingNotNull applies the builder's OrHavingNotNull.
func (q *Q[T]) OrHavingNotNull(columns ...any) *Q[T] { q.b.OrHavingNotNull(columns...); return q }

// OrHavingNull applies the builder's OrHavingNull.
func (q *Q[T]) OrHavingNull(columns ...any) *Q[T] { q.b.OrHavingNull(columns...); return q }

// OrHavingRaw applies the builder's OrHavingRaw.
func (q *Q[T]) OrHavingRaw(sql string, bindings ...any) *Q[T] {
	q.b.OrHavingRaw(sql, bindings...)
	return q
}

// OrWhereAfterToday applies the builder's OrWhereAfterToday.
func (q *Q[T]) OrWhereAfterToday(columns ...any) *Q[T] { q.b.OrWhereAfterToday(columns...); return q }

// OrWhereAll applies the builder's OrWhereAll.
func (q *Q[T]) OrWhereAll(columns []any, args ...any) *Q[T] {
	q.b.OrWhereAll(columns, args...)
	return q
}

// OrWhereAny applies the builder's OrWhereAny.
func (q *Q[T]) OrWhereAny(columns []any, args ...any) *Q[T] {
	q.b.OrWhereAny(columns, args...)
	return q
}

// OrWhereBeforeToday applies the builder's OrWhereBeforeToday.
func (q *Q[T]) OrWhereBeforeToday(columns ...any) *Q[T] { q.b.OrWhereBeforeToday(columns...); return q }

// OrWhereBetween applies the builder's OrWhereBetween.
func (q *Q[T]) OrWhereBetween(column, values any) *Q[T] { q.b.OrWhereBetween(column, values); return q }

// OrWhereBetweenColumns applies the builder's OrWhereBetweenColumns.
func (q *Q[T]) OrWhereBetweenColumns(column any, columns []any) *Q[T] {
	q.b.OrWhereBetweenColumns(column, columns)
	return q
}

// OrWhereBinary applies the builder's OrWhereBinary.
func (q *Q[T]) OrWhereBinary(column string, value any) *Q[T] {
	q.b.OrWhereBinary(column, value)
	return q
}

// OrWhereDate applies the builder's OrWhereDate.
func (q *Q[T]) OrWhereDate(column any, args ...any) *Q[T] { q.b.OrWhereDate(column, args...); return q }

// OrWhereDay applies the builder's OrWhereDay.
func (q *Q[T]) OrWhereDay(column any, args ...any) *Q[T] { q.b.OrWhereDay(column, args...); return q }

// OrWhereExists applies the builder's OrWhereExists.
func (q *Q[T]) OrWhereExists(sub any) *Q[T] { q.b.OrWhereExists(qArg(q, sub)); return q }

// OrWhereFullText applies the builder's OrWhereFullText.
func (q *Q[T]) OrWhereFullText(columns, value any, options ...query.FullTextOptions) *Q[T] {
	q.b.OrWhereFullText(columns, value, options...)
	return q
}

// OrWhereFuture applies the builder's OrWhereFuture.
func (q *Q[T]) OrWhereFuture(columns ...any) *Q[T] { q.b.OrWhereFuture(columns...); return q }

// OrWhereIntegerInRaw applies the builder's OrWhereIntegerInRaw.
func (q *Q[T]) OrWhereIntegerInRaw(column, values any) *Q[T] {
	q.b.OrWhereIntegerInRaw(column, values)
	return q
}

// OrWhereIntegerNotInRaw applies the builder's OrWhereIntegerNotInRaw.
func (q *Q[T]) OrWhereIntegerNotInRaw(column, values any) *Q[T] {
	q.b.OrWhereIntegerNotInRaw(column, values)
	return q
}

// OrWhereJSONContains applies the builder's OrWhereJSONContains.
func (q *Q[T]) OrWhereJSONContains(column string, value any) *Q[T] {
	q.b.OrWhereJSONContains(column, value)
	return q
}

// OrWhereJSONContainsKey applies the builder's OrWhereJSONContainsKey.
func (q *Q[T]) OrWhereJSONContainsKey(column string) *Q[T] {
	q.b.OrWhereJSONContainsKey(column)
	return q
}

// OrWhereJSONDoesntContain applies the builder's OrWhereJSONDoesntContain.
func (q *Q[T]) OrWhereJSONDoesntContain(column string, value any) *Q[T] {
	q.b.OrWhereJSONDoesntContain(column, value)
	return q
}

// OrWhereJSONDoesntContainKey applies the builder's OrWhereJSONDoesntContainKey.
func (q *Q[T]) OrWhereJSONDoesntContainKey(column string) *Q[T] {
	q.b.OrWhereJSONDoesntContainKey(column)
	return q
}

// OrWhereJSONDoesntOverlap applies the builder's OrWhereJSONDoesntOverlap.
func (q *Q[T]) OrWhereJSONDoesntOverlap(column string, value any) *Q[T] {
	q.b.OrWhereJSONDoesntOverlap(column, value)
	return q
}

// OrWhereJSONLength applies the builder's OrWhereJSONLength.
func (q *Q[T]) OrWhereJSONLength(column string, args ...any) *Q[T] {
	q.b.OrWhereJSONLength(column, args...)
	return q
}

// OrWhereJSONOverlaps applies the builder's OrWhereJSONOverlaps.
func (q *Q[T]) OrWhereJSONOverlaps(column string, value any) *Q[T] {
	q.b.OrWhereJSONOverlaps(column, value)
	return q
}

// OrWhereLike applies the builder's OrWhereLike.
func (q *Q[T]) OrWhereLike(column, value any, caseSensitive ...bool) *Q[T] {
	q.b.OrWhereLike(column, value, caseSensitive...)
	return q
}

// OrWhereMonth applies the builder's OrWhereMonth.
func (q *Q[T]) OrWhereMonth(column any, args ...any) *Q[T] {
	q.b.OrWhereMonth(column, args...)
	return q
}

// OrWhereNone applies the builder's OrWhereNone.
func (q *Q[T]) OrWhereNone(columns []any, args ...any) *Q[T] {
	q.b.OrWhereNone(columns, args...)
	return q
}

// OrWhereNotBetween applies the builder's OrWhereNotBetween.
func (q *Q[T]) OrWhereNotBetween(column, values any) *Q[T] {
	q.b.OrWhereNotBetween(column, values)
	return q
}

// OrWhereNotBetweenColumns applies the builder's OrWhereNotBetweenColumns.
func (q *Q[T]) OrWhereNotBetweenColumns(column any, columns []any) *Q[T] {
	q.b.OrWhereNotBetweenColumns(column, columns)
	return q
}

// OrWhereNotBinary applies the builder's OrWhereNotBinary.
func (q *Q[T]) OrWhereNotBinary(column string, value any) *Q[T] {
	q.b.OrWhereNotBinary(column, value)
	return q
}

// OrWhereNotExists applies the builder's OrWhereNotExists.
func (q *Q[T]) OrWhereNotExists(sub any) *Q[T] { q.b.OrWhereNotExists(qArg(q, sub)); return q }

// OrWhereNotLike applies the builder's OrWhereNotLike.
func (q *Q[T]) OrWhereNotLike(column, value any, caseSensitive ...bool) *Q[T] {
	q.b.OrWhereNotLike(column, value, caseSensitive...)
	return q
}

// OrWhereNowOrFuture applies the builder's OrWhereNowOrFuture.
func (q *Q[T]) OrWhereNowOrFuture(columns ...any) *Q[T] { q.b.OrWhereNowOrFuture(columns...); return q }

// OrWhereNowOrPast applies the builder's OrWhereNowOrPast.
func (q *Q[T]) OrWhereNowOrPast(columns ...any) *Q[T] { q.b.OrWhereNowOrPast(columns...); return q }

// OrWhereNullSafeEquals applies the builder's OrWhereNullSafeEquals.
func (q *Q[T]) OrWhereNullSafeEquals(column, value any) *Q[T] {
	q.b.OrWhereNullSafeEquals(column, value)
	return q
}

// OrWherePast applies the builder's OrWherePast.
func (q *Q[T]) OrWherePast(columns ...any) *Q[T] { q.b.OrWherePast(columns...); return q }

// OrWhereRowValues applies the builder's OrWhereRowValues.
func (q *Q[T]) OrWhereRowValues(columns []any, operator string, values []any) *Q[T] {
	q.b.OrWhereRowValues(columns, operator, values)
	return q
}

// OrWhereTime applies the builder's OrWhereTime.
func (q *Q[T]) OrWhereTime(column any, args ...any) *Q[T] { q.b.OrWhereTime(column, args...); return q }

// OrWhereToday applies the builder's OrWhereToday.
func (q *Q[T]) OrWhereToday(columns ...any) *Q[T] { q.b.OrWhereToday(columns...); return q }

// OrWhereTodayOrAfter applies the builder's OrWhereTodayOrAfter.
func (q *Q[T]) OrWhereTodayOrAfter(columns ...any) *Q[T] {
	q.b.OrWhereTodayOrAfter(columns...)
	return q
}

// OrWhereTodayOrBefore applies the builder's OrWhereTodayOrBefore.
func (q *Q[T]) OrWhereTodayOrBefore(columns ...any) *Q[T] {
	q.b.OrWhereTodayOrBefore(columns...)
	return q
}

// OrWhereValueBetween applies the builder's OrWhereValueBetween.
func (q *Q[T]) OrWhereValueBetween(value any, columns []any) *Q[T] {
	q.b.OrWhereValueBetween(value, columns)
	return q
}

// OrWhereValueNotBetween applies the builder's OrWhereValueNotBetween.
func (q *Q[T]) OrWhereValueNotBetween(value any, columns []any) *Q[T] {
	q.b.OrWhereValueNotBetween(value, columns)
	return q
}

// OrWhereVectorDistanceLessThan applies the builder's OrWhereVectorDistanceLessThan.
func (q *Q[T]) OrWhereVectorDistanceLessThan(column string, vector any, maxDistance float64) *Q[T] {
	q.b.OrWhereVectorDistanceLessThan(column, vector, maxDistance)
	return q
}

// OrWhereYear applies the builder's OrWhereYear.
func (q *Q[T]) OrWhereYear(column any, args ...any) *Q[T] { q.b.OrWhereYear(column, args...); return q }

// ReorderDesc applies the builder's ReorderDesc.
func (q *Q[T]) ReorderDesc(column any) *Q[T] { q.b.ReorderDesc(column); return q }

// RightJoin applies the builder's RightJoin.
func (q *Q[T]) RightJoin(table, first any, args ...any) *Q[T] {
	q.b.RightJoin(table, first, args...)
	return q
}

// RightJoinSub applies the builder's RightJoinSub.
func (q *Q[T]) RightJoinSub(sub any, as string, first any, args ...any) *Q[T] {
	q.b.RightJoinSub(qArg(q, sub), as, first, args...)
	return q
}

// RightJoinWhere applies the builder's RightJoinWhere.
func (q *Q[T]) RightJoinWhere(table, first any, operator string, second any) *Q[T] {
	q.b.RightJoinWhere(table, first, operator, second)
	return q
}

// SelectExpression applies the builder's SelectExpression.
func (q *Q[T]) SelectExpression(expression any, as string) *Q[T] {
	q.b.SelectExpression(expression, as)
	return q
}

// SelectSub applies the builder's SelectSub.
func (q *Q[T]) SelectSub(sub any, as string) *Q[T] { q.b.SelectSub(qArg(q, sub), as); return q }

// SelectVectorDistance applies the builder's SelectVectorDistance.
func (q *Q[T]) SelectVectorDistance(column string, vector any, as ...string) *Q[T] {
	q.b.SelectVectorDistance(column, vector, as...)
	return q
}

// StraightJoin applies the builder's StraightJoin.
func (q *Q[T]) StraightJoin(table, first any, args ...any) *Q[T] {
	q.b.StraightJoin(table, first, args...)
	return q
}

// StraightJoinSub applies the builder's StraightJoinSub.
func (q *Q[T]) StraightJoinSub(sub any, as string, first any, args ...any) *Q[T] {
	q.b.StraightJoinSub(qArg(q, sub), as, first, args...)
	return q
}

// StraightJoinWhere applies the builder's StraightJoinWhere.
func (q *Q[T]) StraightJoinWhere(table, first any, operator string, second any) *Q[T] {
	q.b.StraightJoinWhere(table, first, operator, second)
	return q
}

// Timeout applies the builder's Timeout.
func (q *Q[T]) Timeout(seconds int) *Q[T] { q.b.Timeout(seconds); return q }

// Union applies the builder's Union.
func (q *Q[T]) Union(sub any, all ...bool) *Q[T] { q.b.Union(qArg(q, sub), all...); return q }

// UnionAll applies the builder's UnionAll.
func (q *Q[T]) UnionAll(sub any) *Q[T] { q.b.UnionAll(qArg(q, sub)); return q }

// UseIndex applies the builder's UseIndex.
func (q *Q[T]) UseIndex(index string) *Q[T] { q.b.UseIndex(index); return q }

// WhereAfterToday applies the builder's WhereAfterToday.
func (q *Q[T]) WhereAfterToday(columns ...any) *Q[T] { q.b.WhereAfterToday(columns...); return q }

// WhereBeforeToday applies the builder's WhereBeforeToday.
func (q *Q[T]) WhereBeforeToday(columns ...any) *Q[T] { q.b.WhereBeforeToday(columns...); return q }

// WhereBetweenColumns applies the builder's WhereBetweenColumns.
func (q *Q[T]) WhereBetweenColumns(column any, columns []any) *Q[T] {
	q.b.WhereBetweenColumns(column, columns)
	return q
}

// WhereBinary applies the builder's WhereBinary.
func (q *Q[T]) WhereBinary(column string, value any) *Q[T] { q.b.WhereBinary(column, value); return q }

// WhereFullText applies the builder's WhereFullText.
func (q *Q[T]) WhereFullText(columns, value any, options ...query.FullTextOptions) *Q[T] {
	q.b.WhereFullText(columns, value, options...)
	return q
}

// WhereFuture applies the builder's WhereFuture.
func (q *Q[T]) WhereFuture(columns ...any) *Q[T] { q.b.WhereFuture(columns...); return q }

// WhereIntegerInRaw applies the builder's WhereIntegerInRaw.
func (q *Q[T]) WhereIntegerInRaw(column, values any) *Q[T] {
	q.b.WhereIntegerInRaw(column, values)
	return q
}

// WhereIntegerNotInRaw applies the builder's WhereIntegerNotInRaw.
func (q *Q[T]) WhereIntegerNotInRaw(column, values any) *Q[T] {
	q.b.WhereIntegerNotInRaw(column, values)
	return q
}

// WhereJSONContainsKey applies the builder's WhereJSONContainsKey.
func (q *Q[T]) WhereJSONContainsKey(column string) *Q[T] { q.b.WhereJSONContainsKey(column); return q }

// WhereJSONDoesntContain applies the builder's WhereJSONDoesntContain.
func (q *Q[T]) WhereJSONDoesntContain(column string, value any) *Q[T] {
	q.b.WhereJSONDoesntContain(column, value)
	return q
}

// WhereJSONDoesntContainKey applies the builder's WhereJSONDoesntContainKey.
func (q *Q[T]) WhereJSONDoesntContainKey(column string) *Q[T] {
	q.b.WhereJSONDoesntContainKey(column)
	return q
}

// WhereJSONDoesntOverlap applies the builder's WhereJSONDoesntOverlap.
func (q *Q[T]) WhereJSONDoesntOverlap(column string, value any) *Q[T] {
	q.b.WhereJSONDoesntOverlap(column, value)
	return q
}

// WhereJSONLength applies the builder's WhereJSONLength.
func (q *Q[T]) WhereJSONLength(column string, args ...any) *Q[T] {
	q.b.WhereJSONLength(column, args...)
	return q
}

// WhereJSONOverlaps applies the builder's WhereJSONOverlaps.
func (q *Q[T]) WhereJSONOverlaps(column string, value any) *Q[T] {
	q.b.WhereJSONOverlaps(column, value)
	return q
}

// WhereNotBetweenColumns applies the builder's WhereNotBetweenColumns.
func (q *Q[T]) WhereNotBetweenColumns(column any, columns []any) *Q[T] {
	q.b.WhereNotBetweenColumns(column, columns)
	return q
}

// WhereNotBinary applies the builder's WhereNotBinary.
func (q *Q[T]) WhereNotBinary(column string, value any) *Q[T] {
	q.b.WhereNotBinary(column, value)
	return q
}

// WhereNotLike applies the builder's WhereNotLike.
func (q *Q[T]) WhereNotLike(column, value any, caseSensitive ...bool) *Q[T] {
	q.b.WhereNotLike(column, value, caseSensitive...)
	return q
}

// WhereNowOrFuture applies the builder's WhereNowOrFuture.
func (q *Q[T]) WhereNowOrFuture(columns ...any) *Q[T] { q.b.WhereNowOrFuture(columns...); return q }

// WhereNowOrPast applies the builder's WhereNowOrPast.
func (q *Q[T]) WhereNowOrPast(columns ...any) *Q[T] { q.b.WhereNowOrPast(columns...); return q }

// WhereNullSafeEquals applies the builder's WhereNullSafeEquals.
func (q *Q[T]) WhereNullSafeEquals(column, value any) *Q[T] {
	q.b.WhereNullSafeEquals(column, value)
	return q
}

// WherePast applies the builder's WherePast.
func (q *Q[T]) WherePast(columns ...any) *Q[T] { q.b.WherePast(columns...); return q }

// WhereRowValues applies the builder's WhereRowValues.
func (q *Q[T]) WhereRowValues(columns []any, operator string, values []any) *Q[T] {
	q.b.WhereRowValues(columns, operator, values)
	return q
}

// WhereToday applies the builder's WhereToday.
func (q *Q[T]) WhereToday(columns ...any) *Q[T] { q.b.WhereToday(columns...); return q }

// WhereTodayOrAfter applies the builder's WhereTodayOrAfter.
func (q *Q[T]) WhereTodayOrAfter(columns ...any) *Q[T] { q.b.WhereTodayOrAfter(columns...); return q }

// WhereTodayOrBefore applies the builder's WhereTodayOrBefore.
func (q *Q[T]) WhereTodayOrBefore(columns ...any) *Q[T] { q.b.WhereTodayOrBefore(columns...); return q }

// WhereValueBetween applies the builder's WhereValueBetween.
func (q *Q[T]) WhereValueBetween(value any, columns []any) *Q[T] {
	q.b.WhereValueBetween(value, columns)
	return q
}

// WhereValueNotBetween applies the builder's WhereValueNotBetween.
func (q *Q[T]) WhereValueNotBetween(value any, columns []any) *Q[T] {
	q.b.WhereValueNotBetween(value, columns)
	return q
}

// WhereVectorDistanceLessThan applies the builder's WhereVectorDistanceLessThan.
func (q *Q[T]) WhereVectorDistanceLessThan(column string, vector any, maxDistance float64) *Q[T] {
	q.b.WhereVectorDistanceLessThan(column, vector, maxDistance)
	return q
}

// WhereVectorSimilarTo applies the builder's WhereVectorSimilarTo.
func (q *Q[T]) WhereVectorSimilarTo(column string, vector any, minSimilarity float64, order bool) *Q[T] {
	q.b.WhereVectorSimilarTo(column, vector, minSimilarity, order)
	return q
}
