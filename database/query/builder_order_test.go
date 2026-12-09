package query

import (
	"testing"

	"github.com/samehelhawary/golara-framework/database"
)

type condExpr string

func (c condExpr) Value(Grammar) string { return string(c) }
func (condExpr) IsCondition() bool      { return true }

// Source: DatabaseQueryBuilderTest::testSubSelectWhereIns
func TestSubSelectWhereIns(t *testing.T) {
	sub := func(q *Builder) { q.Select("id").From("users").Where("age", ">", 25).Limit(3) }
	eq(t, base().Select("*").From("users").WhereIn("id", sub), `select * from "users" where "id" in (select "id" from "users" where "age" > ? limit 3)`, 25)
	eq(t, base().Select("*").From("users").WhereNotIn("id", sub), `select * from "users" where "id" not in (select "id" from "users" where "age" > ? limit 3)`, 25)
}

// Source: DatabaseQueryBuilderTest::testBasicWhereNulls, testArrayWhereNulls,
// testBasicWhereNotNulls, testArrayWhereNotNulls
func TestWhereNulls(t *testing.T) {
	eqNoBind(t, base().Select("*").From("users").WhereNull("id"), `select * from "users" where "id" is null`)
	eq(t, base().Select("*").From("users").Where("id", "=", 1).OrWhereNull("id"), `select * from "users" where "id" = ? or "id" is null`, 1)
	eqNoBind(t, base().Select("*").From("users").WhereNull([]string{"id", "expires_at"}), `select * from "users" where "id" is null and "expires_at" is null`)
	eq(t, base().Select("*").From("users").Where("id", "=", 1).OrWhereNull([]string{"id", "expires_at"}), `select * from "users" where "id" = ? or "id" is null or "expires_at" is null`, 1)
	eqNoBind(t, base().Select("*").From("users").WhereNotNull("id"), `select * from "users" where "id" is not null`)
	eq(t, base().Select("*").From("users").Where("id", ">", 1).OrWhereNotNull("id"), `select * from "users" where "id" > ? or "id" is not null`, 1)
	eqNoBind(t, base().Select("*").From("users").WhereNotNull([]string{"id", "expires_at"}), `select * from "users" where "id" is not null and "expires_at" is not null`)
	eq(t, base().Select("*").From("users").Where("id", ">", 1).OrWhereNotNull([]string{"id", "expires_at"}), `select * from "users" where "id" > ? or "id" is not null or "expires_at" is not null`, 1)
	eqNoBind(t, base().Select("*").From("users").WhereNull(Raw("id")), `select * from "users" where id is null`)
}

// Source: DatabaseQueryBuilderTest::testGroupBys
func TestGroupBys(t *testing.T) {
	eq(t, base().Select("*").From("users").GroupBy("email"), `select * from "users" group by "email"`)
	eq(t, base().Select("*").From("users").GroupBy("id", "email"), `select * from "users" group by "id", "email"`)
	eq(t, base().Select("*").From("users").GroupBy([]string{"id", "email"}), `select * from "users" group by "id", "email"`)
	eq(t, base().Select("*").From("users").GroupBy(Raw("DATE(created_at)")), `select * from "users" group by DATE(created_at)`)
	eq(t, base().Select("*").From("users").GroupByRaw("DATE(created_at), ? DESC", "foo"), `select * from "users" group by DATE(created_at), ? DESC`, "foo")
	binds(t, base().HavingRaw("?", "havingRawBinding").GroupByRaw("?", "groupByRawBinding").WhereRaw("?", "whereRawBinding"),
		"whereRawBinding", "groupByRawBinding", "havingRawBinding")
}

// Source: DatabaseQueryBuilderTest::testOrderBys
func TestOrderBys(t *testing.T) {
	b := base().Select("*").From("users").OrderBy("email").OrderBy("age", "desc")
	eq(t, b, `select * from "users" order by "email" asc, "age" desc`)
	b.Reorder(nil)
	eq(t, b, `select * from "users"`)
	eq(t, base().Select("*").From("users").OrderBy("email").OrderByRaw(`"age" ? desc`, "foo"), `select * from "users" order by "email" asc, "age" ? desc`, "foo")
	eq(t, base().Select("*").From("users").OrderByDesc("name"), `select * from "users" order by "name" desc`)
	b = base().Select("*").From("posts").Where("public", 1).
		UnionAll(base().Select("*").From("videos").Where("public", 1)).
		OrderByRaw("field(category, ?, ?) asc", "news", "opinion")
	eq(t, b, `(select * from "posts" where "public" = ?) union all (select * from "videos" where "public" = ?) order by field(category, ?, ?) asc`, 1, 1, "news", "opinion")
}

// Source: DatabaseQueryBuilderTest::testLatest, testOldest
func TestLatestOldest(t *testing.T) {
	eq(t, base().Select("*").From("users").Latest(), `select * from "users" order by "created_at" desc`)
	eq(t, base().Select("*").From("users").Latest().Limit(1), `select * from "users" order by "created_at" desc limit 1`)
	eq(t, base().Select("*").From("users").Latest("updated_at"), `select * from "users" order by "updated_at" desc`)
	eq(t, base().Select("*").From("users").Oldest(), `select * from "users" order by "created_at" asc`)
	eq(t, base().Select("*").From("users").Oldest().Limit(1), `select * from "users" order by "created_at" asc limit 1`)
	eq(t, base().Select("*").From("users").Oldest("updated_at"), `select * from "users" order by "updated_at" asc`)
}

// Source: DatabaseQueryBuilderTest::testInRandomOrderMySql (base grammar), testInRandomOrderPostgres
func TestInRandomOrder(t *testing.T) {
	eq(t, base().Select("*").From("users").InRandomOrder(), `select * from "users" order by RANDOM()`)
	eq(t, pg().Select("*").From("users").InRandomOrder(), `select * from "users" order by RANDOM()`)
}

type stringStatus string

// Source: DatabaseQueryBuilderTest::testInOrderOf, testInOrderOfWithExistingOrders,
// testInOrderOfWithEmptyValues, testInOrderOfWithSingleValue, testInOrderOfPostgres,
// testInOrderOfWithIntegerValues, testInOrderOfWithWhereClause, testInOrderOfWithBackedEnumValues
func TestInOrderOf(t *testing.T) {
	eq(t, base().Select("*").From("users").InOrderOf("status", []string{"active", "pending", "inactive"}),
		`select * from "users" order by case when "status" = ? then 0 when "status" = ? then 1 when "status" = ? then 2 else 3 end`, "active", "pending", "inactive")
	eq(t, base().Select("*").From("users").InOrderOf("status", []string{"active", "pending"}).OrderBy("name"),
		`select * from "users" order by case when "status" = ? then 0 when "status" = ? then 1 else 2 end, "name" asc`, "active", "pending")
	eqNoBind(t, base().Select("*").From("users").InOrderOf("status", []string{}), `select * from "users"`)
	eq(t, base().Select("*").From("users").InOrderOf("status", []string{"active"}), `select * from "users" order by case when "status" = ? then 0 else 1 end`, "active")
	eq(t, pg().Select("*").From("users").InOrderOf("status", []string{"active", "pending"}),
		`select * from "users" order by case when "status" = ? then 0 when "status" = ? then 1 else 2 end`, "active", "pending")
	eq(t, base().Select("*").From("users").InOrderOf("id", []int{5, 2, 8}),
		`select * from "users" order by case when "id" = ? then 0 when "id" = ? then 1 when "id" = ? then 2 else 3 end`, 5, 2, 8)
	eq(t, base().Select("*").From("users").Where("active", true).InOrderOf("status", []string{"pending", "approved"}),
		`select * from "users" where "active" = ? order by case when "status" = ? then 0 when "status" = ? then 1 else 2 end`, true, "pending", "approved")
	eq(t, base().Select("*").From("users").InOrderOf("status", []any{stringStatus("pending"), stringStatus("done")}),
		`select * from "users" order by case when "status" = ? then 0 when "status" = ? then 1 else 2 end`, stringStatus("pending"), stringStatus("done"))
}

// Source: DatabaseQueryBuilderTest::testReorder
func TestReorder(t *testing.T) {
	b := base().Select("*").From("users").OrderBy("name")
	eq(t, b, `select * from "users" order by "name" asc`)
	eq(t, b.Reorder(nil), `select * from "users"`)
	b = base().Select("*").From("users").OrderBy("name")
	eq(t, b.Reorder("email", "desc"), `select * from "users" order by "email" desc`)
	b = base().Select("*").From("first")
	b.Union(base().Select("*").From("second"))
	b.OrderBy("name")
	eq(t, b, `(select * from "first") union (select * from "second") order by "name" asc`)
	eq(t, b.Reorder(nil), `(select * from "first") union (select * from "second")`)
	b = base().Select("*").From("users").OrderByRaw("?", true)
	binds(t, b, true)
	binds(t, b.Reorder(nil))
}

// Source: DatabaseQueryBuilderTest::testOrderBySubQueries
func TestOrderBySubQueries(t *testing.T) {
	const want = `select * from "users" order by (select "created_at" from "logins" where "user_id" = "users"."id" limit 1)`
	sub := func(q *Builder) { q.Select("created_at").From("logins").WhereColumn("user_id", "users.id").Limit(1) }
	eq(t, base().Select("*").From("users").OrderBy(sub), want+" asc")
	eq(t, base().Select("*").From("users").OrderBy(sub, "desc"), want+" desc")
	eq(t, base().Select("*").From("users").OrderByDesc(sub), want+" desc")
	b := base().Select("*").From("posts").Where("public", 1).
		UnionAll(base().Select("*").From("videos").Where("public", 1)).
		OrderBy(base().SelectRaw("field(category, ?, ?)", "news", "opinion"))
	eq(t, b, `(select * from "posts" where "public" = ?) union all (select * from "videos" where "public" = ?) order by (select field(category, ?, ?)) asc`, 1, 1, "news", "opinion")
}

// Source: DatabaseQueryBuilderTest::testOrderByInvalidDirectionParam
func TestOrderByInvalidDirectionParam(t *testing.T) {
	sqlErr(t, base().Select("*").From("users").OrderBy("age", "asec"), "direction")
}

// Source: DatabaseQueryBuilderTest::testHavings
func TestHavings(t *testing.T) {
	eq(t, base().Select("*").From("users").Having("email", ">", 1), `select * from "users" having "email" > ?`)
	eq(t, base().Select("*").From("users").OrHaving("email", "=", "test@example.com").OrHaving("email", "=", "test2@example.com"),
		`select * from "users" having "email" = ? or "email" = ?`)
	eq(t, base().Select("*").From("users").GroupBy("email").Having("email", ">", 1), `select * from "users" group by "email" having "email" > ?`)
	eq(t, base().Select("email as foo_email").From("users").Having("foo_email", ">", 1), `select "email" as "foo_email" from "users" having "foo_email" > ?`)
	item := func() *Builder {
		return base().Select([]any{"category", Raw(`count(*) as "total"`)}).From("item").Where("department", "=", "popular").GroupBy("category")
	}
	eq(t, item().Having("total", ">", Raw("3")), `select "category", count(*) as "total" from "item" where "department" = ? group by "category" having "total" > 3`)
	eq(t, item().Having("total", ">", 3), `select "category", count(*) as "total" from "item" where "department" = ? group by "category" having "total" > ?`)
}

// Source: DatabaseQueryBuilderTest::testNestedHavings, testNestedHavingBindings
func TestNestedHavings(t *testing.T) {
	b := base().Select("*").From("users").Having("email", "=", "foo").OrHaving(func(q *Builder) {
		q.Having("name", "=", "bar").Having("age", "=", 25)
	})
	eq(t, b, `select * from "users" having "email" = ? or ("name" = ? and "age" = ?)`, "foo", "bar", 25)
	b = base().Having("email", "=", "foo").Having(func(q *Builder) {
		q.SelectRaw("?", "ignore").Having("name", "=", "bar")
	})
	binds(t, b, "foo", "bar")
}

// Source: DatabaseQueryBuilderTest::testHavingBetweens
func TestHavingBetweens(t *testing.T) {
	eq(t, base().Select("*").From("users").HavingBetween("id", []int{1, 2, 3}), `select * from "users" having "id" between ? and ?`, 1, 2)
	eq(t, base().Select("*").From("users").HavingBetween("id", []any{[]int{1, 2}, []int{3, 4}}), `select * from "users" having "id" between ? and ?`, 1, 2)
}

// Source: DatabaseQueryBuilderTest::testHavingNull, testHavingNotNull
func TestHavingNulls(t *testing.T) {
	for _, not := range []bool{false, true} {
		and, or, word := (*Builder).HavingNull, (*Builder).OrHavingNull, "is null"
		if not {
			and, or, word = (*Builder).HavingNotNull, (*Builder).OrHavingNotNull, "is not null"
		}
		eq(t, and(base().Select("*").From("users"), "email"), `select * from "users" having "email" `+word)
		eq(t, and(and(base().Select("*").From("users"), "email"), "phone"), `select * from "users" having "email" `+word+` and "phone" `+word)
		eq(t, or(or(base().Select("*").From("users"), "email"), "phone"), `select * from "users" having "email" `+word+` or "phone" `+word)
		eq(t, and(base().Select("*").From("users").GroupBy("email"), "email"), `select * from "users" group by "email" having "email" `+word)
		eq(t, and(base().Select("email as foo_email").From("users"), "foo_email"), `select "email" as "foo_email" from "users" having "foo_email" `+word)
		eq(t, and(base().Select([]any{"category", Raw(`count(*) as "total"`)}).From("item").Where("department", "=", "popular").GroupBy("category"), "total"),
			`select "category", count(*) as "total" from "item" where "department" = ? group by "category" having "total" `+word)
	}
}

// Source: DatabaseQueryBuilderTest::testHavingExpression
func TestHavingExpression(t *testing.T) {
	eqNoBind(t, base().Select("*").From("users").Having(condExpr("1 = 1")), `select * from "users" having 1 = 1`)
}

// Source: DatabaseQueryBuilderTest::testHavingShortcut
func TestHavingShortcut(t *testing.T) {
	eq(t, base().Select("*").From("users").Having("email", 1).OrHaving("email", 2), `select * from "users" having "email" = ? or "email" = ?`)
}

// Source: DatabaseQueryBuilderTest::testHavingFollowedBySelectGet
func TestHavingFollowedBySelectGet(t *testing.T) {
	for _, c := range []struct {
		val  any
		sql  string
		bind []any
	}{
		{3, `select "category", count(*) as "total" from "item" where "department" = ? group by "category" having "total" > ?`, []any{"popular", 3}},
		{Raw("3"), `select "category", count(*) as "total" from "item" where "department" = ? group by "category" having "total" > 3`, []any{"popular"}},
	} {
		b := base()
		f := fake(b)
		f.selectFn = func(string, []any) []database.Record { return []database.Record{rec("category", "rock", "total", 5)} }
		b.From("item")
		got, err := b.Select([]any{"category", Raw(`count(*) as "total"`)}).Where("department", "=", "popular").GroupBy("category").Having("total", ">", c.val).Get(bg)
		if err != nil {
			t.Fatal(err)
		}
		eqCall(t, f.last(t), c.sql, c.bind...)
		if len(got) != 1 || got[0].Value("category") != "rock" || got[0].Value("total") != 5 {
			t.Fatalf("results = %v", got)
		}
	}
}

// Source: DatabaseQueryBuilderTest::testRawHavings
func TestRawHavings(t *testing.T) {
	eq(t, base().Select("*").From("users").HavingRaw("user_foo < user_bar"), `select * from "users" having user_foo < user_bar`)
	eq(t, base().Select("*").From("users").Having("baz", "=", 1).OrHavingRaw("user_foo < user_bar"), `select * from "users" having "baz" = ? or user_foo < user_bar`)
	eq(t, base().Select("*").From("users").HavingBetween("last_login_date", []string{"2018-11-16", "2018-12-16"}).OrHavingRaw("user_foo < user_bar"),
		`select * from "users" having "last_login_date" between ? and ? or user_foo < user_bar`)
}

// Source: DatabaseQueryBuilderTest::testLimitsAndOffsets
func TestLimitsAndOffsets(t *testing.T) {
	eq(t, base().Select("*").From("users").Offset(5).Limit(10), `select * from "users" limit 10 offset 5`)
	eq(t, base().Select("*").From("users"), `select * from "users"`)
	eq(t, base().Select("*").From("users").Limit(0), `select * from "users" limit 0`)
	eq(t, base().Select("*").From("users").Offset(0).Limit(0), `select * from "users" limit 0 offset 0`)
	eq(t, base().Select("*").From("users").Offset(-5).Limit(-10), `select * from "users" offset 0`)
	eq(t, base().Select("*").From("users").Offset(5), `select * from "users" offset 5`)
}

// Source: DatabaseQueryBuilderTest::testForPage
func TestForPage(t *testing.T) {
	for _, c := range []struct {
		page, per int
		want      string
	}{
		{2, 15, "limit 15 offset 15"}, {0, 15, "limit 15 offset 0"}, {-2, 15, "limit 15 offset 0"},
		{2, 0, "limit 0 offset 0"}, {0, 0, "limit 0 offset 0"}, {-2, 0, "limit 0 offset 0"},
	} {
		eq(t, base().Select("*").From("users").ForPage(c.page, c.per), `select * from "users" `+c.want)
	}
}

// Source: DatabaseQueryBuilderTest::testForPageBeforeId, testForPageAfterId
func TestForPageBeforeAfterID(t *testing.T) {
	eq(t, base().Select("*").From("users").ForPageBeforeID(15, nil), `select * from "users" where "id" is not null order by "id" desc limit 15`)
	eq(t, base().Select("*").From("users").ForPageBeforeID(15, 0), `select * from "users" where "id" < ? order by "id" desc limit 15`)
	eq(t, base().Select("*").From("users").ForPageAfterID(15, nil), `select * from "users" where "id" is not null order by "id" asc limit 15`)
	eq(t, base().Select("*").From("users").ForPageAfterID(15, 0), `select * from "users" where "id" > ? order by "id" asc limit 15`)
}

// Source: DatabaseQueryBuilderTest::testWhereShortcut
func TestWhereShortcut(t *testing.T) {
	eq(t, base().Select("*").From("users").Where("id", 1).OrWhere("name", "foo"), `select * from "users" where "id" = ? or "name" = ?`, 1, "foo")
}

// Source: DatabaseQueryBuilderTest::testOrWheresHaveConsistentResults
func TestOrWheresHaveConsistentResults(t *testing.T) {
	const want = `select * from "users" where "xxxx" = ? or ("bar" = ? or "foo" = ?)`
	eq(t, base().Select("*").From("users").Where("xxxx", "xxxx").OrWhere(map[string]any{"foo": 1, "bar": 2}), want) // maps are sorted
	eq(t, base().Select("*").From("users").Where("xxxx", "xxxx").OrWhere([][]any{{"bar", 2}, {"foo", 1}}), want)
	const wantCol = `select * from "users" where "xxxx" = ? or ("bar" = "_bar" or "foo" = "_foo")`
	eq(t, base().Select("*").From("users").Where("xxxx", "xxxx").OrWhereColumn(map[string]any{"foo": "_foo", "bar": "_bar"}), wantCol)
	eq(t, base().Select("*").From("users").Where("xxxx", "xxxx").OrWhereColumn([][]any{{"bar", "_bar"}, {"foo", "_foo"}}), wantCol)
}
