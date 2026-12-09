package query

import (
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/support/chrono"
)

// Golden tests ported from tests/Database/DatabaseQueryBuilderTest.php.
// Each test names its source; assertions on the MySQL, MariaDB, SQLite and
// SQL Server grammars are ported with those grammars (Phase 3 slice 3).

// Source: DatabaseQueryBuilderTest::testBasicSelect
func TestBasicSelect(t *testing.T) {
	eq(t, base().Select("*").From("users"), `select * from "users"`)
}

// Source: DatabaseQueryBuilderTest::testBasicSelectWithGetColumns
func TestBasicSelectWithGetColumns(t *testing.T) {
	b := base()
	f := fake(b)
	b.From("users")
	for _, cols := range [][]any{nil, {"foo", "bar"}, {"baz"}} {
		if _, err := b.Get(bg, cols...); err != nil {
			t.Fatal(err)
		}
		if b.Clauses().Columns != nil {
			t.Fatal("columns leaked into the builder")
		}
	}
	want := []string{`select * from "users"`, `select "foo", "bar" from "users"`, `select "baz" from "users"`}
	for i, w := range want {
		if f.calls[i].sql != w {
			t.Fatalf("query %d = %s, want %s", i, f.calls[i].sql, w)
		}
	}
	eq(t, b, `select * from "users"`)
	if b.Clauses().Columns != nil {
		t.Fatal("columns leaked into the builder")
	}
}

// Source: DatabaseQueryBuilderTest::testBasicTableWrappingProtectsQuotationMarks
func TestBasicTableWrappingProtectsQuotationMarks(t *testing.T) {
	eq(t, base().Select("*").From(`some"table`), `select * from "some""table"`)
}

// Source: DatabaseQueryBuilderTest::testAliasWrappingAsWholeConstant
func TestAliasWrappingAsWholeConstant(t *testing.T) {
	eq(t, base().Select("x.y as foo.bar").From("baz"), `select "x"."y" as "foo.bar" from "baz"`)
}

// Source: DatabaseQueryBuilderTest::testAliasWrappingWithSpacesInDatabaseName
func TestAliasWrappingWithSpacesInDatabaseName(t *testing.T) {
	eq(t, base().Select("w x.y.z as foo.bar").From("baz"), `select "w x"."y"."z" as "foo.bar" from "baz"`)
}

// Source: DatabaseQueryBuilderTest::testAddingSelects
func TestAddingSelects(t *testing.T) {
	b := base().Select("foo").AddSelect("bar").AddSelect([]string{"baz", "boom"}).AddSelect("bar").From("users")
	eq(t, b, `select "foo", "bar", "baz", "boom" from "users"`)
}

// Source: DatabaseQueryBuilderTest::testBasicSelectWithPrefix
func TestBasicSelectWithPrefix(t *testing.T) {
	eq(t, base("prefix_").Select("*").From("users"), `select * from "prefix_users"`)
}

// Source: DatabaseQueryBuilderTest::testBasicSelectDistinct
func TestBasicSelectDistinct(t *testing.T) {
	eq(t, base().Distinct().Select("foo", "bar").From("users"), `select distinct "foo", "bar" from "users"`)
}

// Source: DatabaseQueryBuilderTest::testBasicSelectDistinctOnColumns
func TestBasicSelectDistinctOnColumns(t *testing.T) {
	eq(t, base().Distinct("foo").Select("foo", "bar").From("users"), `select distinct "foo", "bar" from "users"`)
	eq(t, pg().Distinct("foo").Select("foo", "bar").From("users"), `select distinct on ("foo") "foo", "bar" from "users"`)
}

// Source: DatabaseQueryBuilderTest::testBasicAlias
func TestBasicAlias(t *testing.T) {
	eq(t, base().Select("foo as bar").From("users"), `select "foo" as "bar" from "users"`)
}

// Source: DatabaseQueryBuilderTest::testAliasWithPrefix
func TestAliasWithPrefix(t *testing.T) {
	eq(t, base("prefix_").Select("*").From("users as people"), `select * from "prefix_users" as "prefix_people"`)
}

// Source: DatabaseQueryBuilderTest::testJoinAliasesWithPrefix
func TestJoinAliasesWithPrefix(t *testing.T) {
	b := base("prefix_").Select("*").From("services").Join("translations AS t", "t.item_id", "=", "services.id")
	eq(t, b, `select * from "prefix_services" inner join "prefix_translations" as "prefix_t" on "prefix_t"."item_id" = "prefix_services"."id"`)
}

// Source: DatabaseQueryBuilderTest::testBasicTableWrapping
func TestBasicTableWrapping(t *testing.T) {
	eq(t, base().Select("*").From("public.users"), `select * from "public"."users"`)
}

// Source: DatabaseQueryBuilderTest::testWhenCallback, testWhenCallbackWithReturn
func TestWhenCallback(t *testing.T) {
	cb := func(q *Builder) { q.Where("id", "=", 1) }
	eq(t, base().Select("*").From("users").When(true, cb).Where("email", "foo"), `select * from "users" where "id" = ? and "email" = ?`)
	eq(t, base().Select("*").From("users").When(false, cb).Where("email", "foo"), `select * from "users" where "email" = ?`)
}

// Source: DatabaseQueryBuilderTest::testWhenCallbackWithDefault
func TestWhenCallbackWithDefault(t *testing.T) {
	cb := func(q *Builder) { q.Where("id", "=", 1) }
	def := func(q *Builder) { q.Where("id", "=", 2) }
	eq(t, base().Select("*").From("users").When(true, cb, def).Where("email", "foo"), `select * from "users" where "id" = ? and "email" = ?`, 1, "foo")
	eq(t, base().Select("*").From("users").When(false, cb, def).Where("email", "foo"), `select * from "users" where "id" = ? and "email" = ?`, 2, "foo")
}

// Source: DatabaseQueryBuilderTest::testUnlessCallback, testUnlessCallbackWithReturn
func TestUnlessCallback(t *testing.T) {
	cb := func(q *Builder) { q.Where("id", "=", 1) }
	eq(t, base().Select("*").From("users").Unless(false, cb).Where("email", "foo"), `select * from "users" where "id" = ? and "email" = ?`)
	eq(t, base().Select("*").From("users").Unless(true, cb).Where("email", "foo"), `select * from "users" where "email" = ?`)
}

// Source: DatabaseQueryBuilderTest::testUnlessCallbackWithDefault
func TestUnlessCallbackWithDefault(t *testing.T) {
	cb := func(q *Builder) { q.Where("id", "=", 1) }
	def := func(q *Builder) { q.Where("id", "=", 2) }
	eq(t, base().Select("*").From("users").Unless(false, cb, def).Where("email", "foo"), `select * from "users" where "id" = ? and "email" = ?`, 1, "foo")
	eq(t, base().Select("*").From("users").Unless(true, cb, def).Where("email", "foo"), `select * from "users" where "id" = ? and "email" = ?`, 2, "foo")
}

// Source: DatabaseQueryBuilderTest::testTapCallback
func TestTapCallback(t *testing.T) {
	b := base().Select("*").From("users").Tap(func(q *Builder) { q.Where("id", "=", 1) }).Where("email", "foo")
	eq(t, b, `select * from "users" where "id" = ? and "email" = ?`)
}

// Source: DatabaseQueryBuilderTest::testBasicWheres
func TestBasicWheres(t *testing.T) {
	eq(t, base().Select("*").From("users").Where("id", "=", 1), `select * from "users" where "id" = ?`, 1)
}

// Source: DatabaseQueryBuilderTest::testBasicWhereNot
func TestBasicWhereNot(t *testing.T) {
	b := base().Select("*").From("users").WhereNot("name", "foo").WhereNot("name", "<>", "bar")
	eq(t, b, `select * from "users" where not "name" = ? and not "name" <> ?`, "foo", "bar")
}

// Source: DatabaseQueryBuilderTest::testWheresWithArrayValue
func TestWheresWithArrayValue(t *testing.T) {
	eq(t, base().Select("*").From("users").Where("id", []int{12}), `select * from "users" where "id" = ?`, 12)
	eq(t, base().Select("*").From("users").Where("id", "=", []int{12, 30}), `select * from "users" where "id" = ?`, 12)
	eq(t, base().Select("*").From("users").Where("id", "!=", []int{12, 30}), `select * from "users" where "id" != ?`, 12)
	eq(t, base().Select("*").From("users").Where("id", "<>", []int{12, 30}), `select * from "users" where "id" <> ?`, 12)
	eq(t, base().Select("*").From("users").Where("id", "=", []any{[]int{12, 30}}), `select * from "users" where "id" = ?`, 12)
}

// Source: DatabaseQueryBuilderTest::testDateBasedWheresExpressionIsNotBound
func TestDateBasedWheresExpressionIsNotBound(t *testing.T) {
	binds(t, base().Select("*").From("users").WhereDate("created_at", Raw("NOW()")).Where("admin", true), true)
	binds(t, base().Select("*").From("users").WhereDay("created_at", Raw("NOW()")))
	binds(t, base().Select("*").From("users").WhereMonth("created_at", Raw("NOW()")))
	binds(t, base().Select("*").From("users").WhereYear("created_at", Raw("NOW()")))
}

// Source: DatabaseQueryBuilderTest::testOrWhereDayPostgres, testOrWhereMonthPostgres, testOrWhereYearPostgres
func TestOrWhereDatePartsPostgres(t *testing.T) {
	eq(t, pg().Select("*").From("users").WhereDay("created_at", "=", 1).OrWhereDay("created_at", "=", 2),
		`select * from "users" where extract(day from "created_at") = ? or extract(day from "created_at") = ?`, "01", "02")
	eq(t, pg().Select("*").From("users").WhereMonth("created_at", "=", 5).OrWhereMonth("created_at", "=", 6),
		`select * from "users" where extract(month from "created_at") = ? or extract(month from "created_at") = ?`, "05", "06")
	eq(t, pg().Select("*").From("users").WhereYear("created_at", "=", 2014).OrWhereYear("created_at", "=", 2015),
		`select * from "users" where extract(year from "created_at") = ? or extract(year from "created_at") = ?`, 2014, 2015)
}

// Source: DatabaseQueryBuilderTest::testWhereTimeOperatorOptionalPostgres, testOrWhereTimePostgres
func TestWhereTimePostgresForms(t *testing.T) {
	eq(t, pg().Select("*").From("users").WhereTime("created_at", "22:00"), `select * from "users" where "created_at"::time = ?`, "22:00")
	eq(t, pg().Select("*").From("users").WhereTime("created_at", "<=", "10:00").OrWhereTime("created_at", ">=", "22:00"),
		`select * from "users" where "created_at"::time <= ? or "created_at"::time >= ?`, "10:00", "22:00")
}

type stringable string

func (s stringable) String() string { return string(s) }

// Source: DatabaseQueryBuilderTest::testWhereDatePostgres
func TestWhereDatePostgres(t *testing.T) {
	eq(t, pg().Select("*").From("users").WhereDate("created_at", "=", "2015-12-21"), `select * from "users" where "created_at"::date = ?`, "2015-12-21")
	eq(t, pg().Select("*").From("users").WhereDate("created_at", Raw("NOW()")), `select * from "users" where "created_at"::date = NOW()`)
	eq(t, pg().Select("*").From("users").WhereDate("result->created_at", Raw("NOW()")), `select * from "users" where ("result"->>'created_at')::date = NOW()`)
	eq(t, pg().Select("*").From("users").WhereDate(Raw("COALESCE(created_at, updated_at)"), Raw("NOW()")), `select * from "users" where COALESCE(created_at, updated_at)::date = NOW()`)
	eq(t, pg().Select("*").From("users").WhereDate(stringable("result->created_at"), Raw("NOW()")), `select * from "users" where ("result"->>'created_at')::date = NOW()`)
}

// Source: DatabaseQueryBuilderTest::testWhereDayPostgres, testWhereMonthPostgres, testWhereYearPostgres
func TestWhereDatePartsPostgres(t *testing.T) {
	eq(t, pg().Select("*").From("users").WhereDay("created_at", "=", 1), `select * from "users" where extract(day from "created_at") = ?`, "01")
	eq(t, pg().Select("*").From("users").WhereMonth("created_at", "=", 5), `select * from "users" where extract(month from "created_at") = ?`, "05")
	eq(t, pg().Select("*").From("users").WhereYear("created_at", "=", 2014), `select * from "users" where extract(year from "created_at") = ?`, 2014)
}

// Source: DatabaseQueryBuilderTest::testWhereTimePostgres
func TestWhereTimePostgres(t *testing.T) {
	eq(t, pg().Select("*").From("users").WhereTime("created_at", ">=", "22:00"), `select * from "users" where "created_at"::time >= ?`, "22:00")
	eq(t, pg().Select("*").From("users").WhereTime("result->created_at", ">=", "22:00"), `select * from "users" where ("result"->>'created_at')::time >= ?`, "22:00")
	eq(t, pg().Select("*").From("users").WhereTime(Raw("COALESCE(created_at, updated_at)"), ">=", "22:00"), `select * from "users" where COALESCE(created_at, updated_at)::time >= ?`, "22:00")
	eq(t, pg().Select("*").From("users").WhereTime(stringable("result->created_at"), ">=", "22:00"), `select * from "users" where ("result"->>'created_at')::time >= ?`, "22:00")
}

func freeze(t *testing.T, s string) time.Time {
	t.Helper()
	now, err := time.Parse("2006-01-02 15:04:05.999999", s)
	if err != nil {
		t.Fatal(err)
	}
	chrono.SetDefault(t, chrono.NewFake(now))
	return now
}

// Source: DatabaseQueryBuilderTest::testWherePast, testWherePastUsesArray, testWhereFuture,
// testPassingArrayToWhereFuture, testWhereNowOrPast, testWhereNowOrPastUsesArray,
// testWhereNowOrFuture, testWhereNowOrFutureUsesArray
func TestWherePastAndFuture(t *testing.T) {
	now := freeze(t, "2022-04-20 23:45:06.123456")
	cases := []struct {
		and, or func(*Builder, ...any) *Builder
		op      string
	}{
		{(*Builder).WherePast, (*Builder).OrWherePast, "<"},
		{(*Builder).WhereFuture, (*Builder).OrWhereFuture, ">"},
		{(*Builder).WhereNowOrPast, (*Builder).OrWhereNowOrPast, "<="},
		{(*Builder).WhereNowOrFuture, (*Builder).OrWhereNowOrFuture, ">="},
	}
	for _, c := range cases {
		op := c.op
		eq(t, c.and(base().Select("*").From("posts"), "published_at"), `select * from "posts" where "published_at" `+op+` ?`, now)
		eq(t, c.or(base().Select("*").From("posts").Where("id", "=", 1), "published_at"), `select * from "posts" where "id" = ? or "published_at" `+op+` ?`, 1, now)
		eq(t, c.and(base().Select("*").From("posts"), []string{"published_at", "held_at"}), `select * from "posts" where "published_at" `+op+` ? and "held_at" `+op+` ?`, now, now)
		eq(t, c.or(base().Select("*").From("posts").Where("id", "=", 1), []string{"published_at", "held_at"}),
			`select * from "posts" where "id" = ? or "published_at" `+op+` ? or "held_at" `+op+` ?`, 1, now, now)
	}
}

// Source: DatabaseQueryBuilderTest::testWhereBinaryClausePostgres
func TestWhereBinaryClausePostgres(t *testing.T) {
	sqlErr(t, pg().Select("*").From("users").WhereBinary("name", "john"), "does not support binary comparison operations")
}

// Source: DatabaseQueryBuilderTest::testWhereLikePostgres
func TestWhereLikePostgres(t *testing.T) {
	for _, op := range []string{"like", "LIKE", "ilike", "not like", "not ilike"} {
		eq(t, pg().Select("*").From("users").Where("id", op, "1"), `select * from "users" where "id"::text `+op+` ?`, "1")
	}
}

// Source: DatabaseQueryBuilderTest::testWhereLikeClausePostgres
func TestWhereLikeClausePostgres(t *testing.T) {
	eq(t, pg().Select("*").From("users").WhereLike("id", "1"), `select * from "users" where "id"::text ilike ?`, "1")
	eq(t, pg().Select("*").From("users").WhereLike("id", "1", false), `select * from "users" where "id"::text ilike ?`, "1")
	eq(t, pg().Select("*").From("users").WhereLike("id", "1", true), `select * from "users" where "id"::text like ?`, "1")
	eq(t, pg().Select("*").From("users").WhereNotLike("id", "1"), `select * from "users" where "id"::text not ilike ?`, "1")
	eq(t, pg().Select("*").From("users").WhereNotLike("id", "1", false), `select * from "users" where "id"::text not ilike ?`, "1")
	eq(t, pg().Select("*").From("users").WhereNotLike("id", "1", true), `select * from "users" where "id"::text not like ?`, "1")
}

// Source: DatabaseQueryBuilderTest::testWhereNullSafeEquals, testOrWhereNullSafeEquals,
// testWhereNullSafeEqualsViaNullSafeOperator, testWhereNullSafeEqualsWithNullViaOperator,
// testWhereNullSafeEqualsPostgres
func TestWhereNullSafeEquals(t *testing.T) {
	eq(t, base().Select("*").From("users").WhereNullSafeEquals("foo", "bar"), `select * from "users" where "foo" is not distinct from ?`, "bar")
	eq(t, base().Select("*").From("users").WhereNullSafeEquals("foo", "bar").WhereNullSafeEquals("baz", "qux"),
		`select * from "users" where "foo" is not distinct from ? and "baz" is not distinct from ?`, "bar", "qux")
	eq(t, base().Select("*").From("users").Where("foo", "bar").OrWhereNullSafeEquals("baz", "qux"),
		`select * from "users" where "foo" = ? or "baz" is not distinct from ?`, "bar", "qux")
	eq(t, base().Select("*").From("users").Where("foo", "<=>", "bar"), `select * from "users" where "foo" is not distinct from ?`, "bar")
	eq(t, base().Select("*").From("users").Where("foo", "<=>", nil), `select * from "users" where "foo" is null`)
	eq(t, pg().Select("*").From("users").WhereNullSafeEquals("foo", "bar"), `select * from "users" where "foo" is not distinct from ?`, "bar")
	eq(t, pg().Select("*").From("users").Where("foo", "<=>", "bar"), `select * from "users" where "foo" is not distinct from ?`, "bar")
}

// Source: DatabaseQueryBuilderTest::testWhereBetweens
func TestWhereBetweens(t *testing.T) {
	eq(t, base().Select("*").From("users").WhereBetween("id", []int{1, 2}), `select * from "users" where "id" between ? and ?`, 1, 2)
	eq(t, base().Select("*").From("users").WhereBetween("id", []any{[]int{1, 2, 3}}), `select * from "users" where "id" between ? and ?`, 1, 2)
	eq(t, base().Select("*").From("users").WhereBetween("id", []any{[]int{1}, []int{2, 3}}), `select * from "users" where "id" between ? and ?`, 1, 2)
	eq(t, base().Select("*").From("users").WhereNotBetween("id", []int{1, 2}), `select * from "users" where "id" not between ? and ?`, 1, 2)
	eqNoBind(t, base().Select("*").From("users").WhereBetween("id", []any{Raw("1"), Raw("2")}), `select * from "users" where "id" between 1 and 2`)

	today := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	tomorrow := today.AddDate(0, 0, 1)
	eq(t, base().Select("*").From("users").WhereBetween("created_at", DatePeriod{today, tomorrow}), `select * from "users" where "created_at" between ? and ?`, today, tomorrow)
	eq(t, base().Select("*").From("users").WhereBetween("created_at", [2]time.Time{today, tomorrow}), `select * from "users" where "created_at" between ? and ?`, today, tomorrow)

	sub := base().Select("id").From("posts").Where("status", "published").OrderByDesc("created_at").Limit(1)
	eq(t, base().Select("*").From("users").WhereBetween(sub, []int{1, 2}),
		`select * from "users" where (select "id" from "posts" where "status" = ? order by "created_at" desc limit 1) between ? and ?`, "published", 1, 2)
}

// Source: DatabaseQueryBuilderTest::testOrWhereBetween, testOrWhereNotBetween
func TestOrWhereBetween(t *testing.T) {
	for _, not := range []bool{false, true} {
		fn, word := (*Builder).OrWhereBetween, "between"
		if not {
			fn, word = (*Builder).OrWhereNotBetween, "not between"
		}
		want := `select * from "users" where "id" = ? or "id" ` + word + ` ? and ?`
		eq(t, fn(base().Select("*").From("users").Where("id", "=", 1), "id", []int{3, 5}), want, 1, 3, 5)
		eq(t, fn(base().Select("*").From("users").Where("id", "=", 1), "id", []any{[]int{3, 4, 5}}), want, 1, 3, 4)
		eq(t, fn(base().Select("*").From("users").Where("id", "=", 1), "id", []any{[]int{3, 5}}), want, 1, 3, 5)
		eq(t, fn(base().Select("*").From("users").Where("id", "=", 1), "id", []any{[]int{4}, []int{6, 8}}), want, 1, 4, 6)
		eq(t, fn(base().Select("*").From("users").Where("id", "=", 1), "id", []any{Raw("3"), Raw("4")}),
			`select * from "users" where "id" = ? or "id" `+word+` 3 and 4`, 1)
	}
}

// Source: DatabaseQueryBuilderTest::testWhereBetweenColumns
func TestWhereBetweenColumns(t *testing.T) {
	eqNoBind(t, base().Select("*").From("users").WhereBetweenColumns("id", []any{"users.created_at", "users.updated_at"}),
		`select * from "users" where "id" between "users"."created_at" and "users"."updated_at"`)
	eqNoBind(t, base().Select("*").From("users").WhereNotBetweenColumns("id", []any{"created_at", "updated_at"}),
		`select * from "users" where "id" not between "created_at" and "updated_at"`)
	eqNoBind(t, base().Select("*").From("users").WhereBetweenColumns("id", []any{Raw("1"), Raw("2")}),
		`select * from "users" where "id" between 1 and 2`)
	sub := base().Select("created_at").From("posts").Where("status", "published").OrderByDesc("created_at").Limit(1)
	eq(t, base().Select("*").From("users").WhereBetweenColumns(sub, []any{"created_at", "updated_at"}),
		`select * from "users" where (select "created_at" from "posts" where "status" = ? order by "created_at" desc limit 1) between "created_at" and "updated_at"`, "published")
}
