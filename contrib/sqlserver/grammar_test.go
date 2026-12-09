package sqlserver

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/database/query"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

func freeze(t *testing.T, s string) {
	t.Helper()
	now, err := time.Parse("2006-01-02 15:04:05.999999", s)
	if err != nil {
		t.Fatal(err)
	}
	chrono.SetDefault(t, chrono.NewFake(now))
}

// Source: DatabaseQueryBuilderTest::testOrWhereDaySqlServer, testOrWhereMonthSqlServer,
// testOrWhereYearSqlServer, testWhereDaySqlServer, testWhereMonthSqlServer, testWhereYearSqlServer
func TestDateParts(t *testing.T) {
	eq(t, ss().Select("*").From("users").WhereDay("created_at", "=", 1).OrWhereDay("created_at", "=", 2),
		"select * from [users] where day([created_at]) = ? or day([created_at]) = ?", "01", "02")
	eq(t, ss().Select("*").From("users").WhereMonth("created_at", "=", 5).OrWhereMonth("created_at", "=", 6),
		"select * from [users] where month([created_at]) = ? or month([created_at]) = ?", "05", "06")
	eq(t, ss().Select("*").From("users").WhereYear("created_at", "=", 2014).OrWhereYear("created_at", "=", 2015),
		"select * from [users] where year([created_at]) = ? or year([created_at]) = ?", 2014, 2015)
	eq(t, ss().Select("*").From("users").WhereDay("created_at", "=", 1), "select * from [users] where day([created_at]) = ?", "01")
	eq(t, ss().Select("*").From("users").WhereMonth("created_at", "=", 5), "select * from [users] where month([created_at]) = ?", "05")
	eq(t, ss().Select("*").From("users").WhereYear("created_at", "=", 2014), "select * from [users] where year([created_at]) = ?", 2014)
}

// Source: DatabaseQueryBuilderTest::testWhereTimeSqlServer, testOrWhereTimeSqlServer
func TestWhereTime(t *testing.T) {
	eq(t, ss().Select("*").From("users").WhereTime("created_at", "22:00"), "select * from [users] where cast([created_at] as time) = ?", "22:00")
	eq(t, ss().Select("*").From("users").WhereTime("created_at", query.Raw("NOW()")), "select * from [users] where cast([created_at] as time) = NOW()")
	eq(t, ss().Select("*").From("users").WhereTime("created_at", "<=", "10:00").OrWhereTime("created_at", ">=", "22:00"),
		"select * from [users] where cast([created_at] as time) <= ? or cast([created_at] as time) >= ?", "10:00", "22:00")
	eq(t, ss().Select("*").From("users").WhereTime("created_at", "<=", "10:00").OrWhereTime("created_at", query.Raw("NOW()")),
		"select * from [users] where cast([created_at] as time) <= ? or cast([created_at] as time) = NOW()", "10:00")
}

// Source: DatabaseQueryBuilderTest::testWhereTodaySqlServer, testPassingArrayToWhereTodaySqlServer,
// testTodayRelativeWhereClausesSqlServer, testPassingArrayToTodayRelativeWhereSqlServer
func TestTodayWheres(t *testing.T) {
	freeze(t, "2022-04-20 12:34:56.123456")
	p := func() *query.Builder { return ss().Select("*").From("posts") }
	day := "2022-04-20"
	eq(t, p().WhereToday("published_at"), "select * from [posts] where cast([published_at] as date) = ?", day)
	eq(t, p().Where("id", "=", 1).OrWhereToday("published_at"), "select * from [posts] where [id] = ? or cast([published_at] as date) = ?", 1, day)
	eq(t, p().WhereToday([]string{"published_at", "held_at"}),
		"select * from [posts] where cast([published_at] as date) = ? and cast([held_at] as date) = ?", day, day)
	eq(t, p().Where("id", "=", 1).OrWhereToday([]string{"published_at", "held_at"}),
		"select * from [posts] where [id] = ? or cast([published_at] as date) = ? or cast([held_at] as date) = ?", 1, day, day)
	eq(t, p().WhereBeforeToday("published_at"), "select * from [posts] where cast([published_at] as date) < ?", day)
	eq(t, p().WhereTodayOrBefore("published_at"), "select * from [posts] where cast([published_at] as date) <= ?", day)
	eq(t, p().WhereAfterToday("published_at"), "select * from [posts] where cast([published_at] as date) > ?", day)
	eq(t, p().Where("id", "=", 1).OrWhereTodayOrAfter("published_at"), "select * from [posts] where [id] = ? or cast([published_at] as date) >= ?", 1, day)
	eq(t, p().WhereBeforeToday([]string{"published_at", "held_at"}),
		"select * from [posts] where cast([published_at] as date) < ? and cast([held_at] as date) < ?", day, day)
}

// Source: DatabaseQueryBuilderTest::testWhereBinaryClauseSqlServer
func TestWhereBinaryUnsupported(t *testing.T) {
	_, err := ss().Select("*").From("users").WhereBinary("name", "john").ToSQL()
	var u *query.UnsupportedError
	if !errors.As(err, &u) || !strings.Contains(err.Error(), "binary comparison operations") {
		t.Fatalf("err = %v", err)
	}
}

// Source: DatabaseQueryBuilderTest::testWhereLikeClauseSqlServer
func TestWhereLike(t *testing.T) {
	eq(t, ss().Select("*").From("users").WhereLike("id", "1"), "select * from [users] where [id] like ?", "1")
	eq(t, ss().Select("*").From("users").WhereLike("id", "1").OrWhereLike("id", "2"), "select * from [users] where [id] like ? or [id] like ?", "1", "2")
	eq(t, ss().Select("*").From("users").WhereNotLike("id", "1"), "select * from [users] where [id] not like ?", "1")
	if _, err := ss().From("users").WhereLike("id", "1", true).ToSQL(); err == nil {
		t.Fatal("case sensitive like compiled")
	}
}

// Source: DatabaseQueryBuilderTest::testWhereDateSqlServer, testSqlServerWhereDate
func TestWhereDate(t *testing.T) {
	eq(t, ss().Select("*").From("users").WhereDate("created_at", "=", "2015-12-21"), "select * from [users] where cast([created_at] as date) = ?", "2015-12-21")
	eq(t, ss().Select("*").From("users").WhereDate("created_at", query.Raw("NOW()")), "select * from [users] where cast([created_at] as date) = NOW()")
	eq(t, ss().Select("*").From("users").WhereDate("created_at", "=", "2015-09-23"), "select * from [users] where cast([created_at] as date) = ?", "2015-09-23")
}

// Source: DatabaseQueryBuilderTest::testWhereNullSafeEqualsSqlServer
func TestWhereNullSafeEquals(t *testing.T) {
	eq(t, ss().Select("*").From("users").WhereNullSafeEquals("foo", "bar"), "select * from [users] where exists (select [foo] intersect select ?)", "bar")
	eq(t, ss().Select("*").From("users").Where("foo", "<=>", "bar"), "select * from [users] where exists (select [foo] intersect select ?)", "bar")
}

// Source: DatabaseQueryBuilderTest::testUnions
func TestUnions(t *testing.T) {
	b := ss().Select("name").From("users").Where("id", "=", 1)
	b.Union(ss().Select("name").From("users").Where("id", "=", 2))
	eq(t, b, "select * from (select [name] from [users] where [id] = ?) as [temp_table] union select * from (select [name] from [users] where [id] = ?) as [temp_table]", 1, 2)
}

// Source: DatabaseQueryBuilderTest::testUnionAggregate
func TestUnionAggregate(t *testing.T) {
	b := ss()
	if _, err := b.From("posts").Union(ss().From("videos")).Count(bg); err != nil {
		t.Fatal(err)
	}
	eqCall(t, fake(b).last(t), "select count(*) as [aggregate] from (select * from (select * from [posts]) as [temp_table] union select * from (select * from [videos]) as [temp_table]) as [temp_table]")
}

// Source: DatabaseQueryBuilderTest::testInRandomOrderSqlServer, testInOrderOfSqlServer
func TestRandomAndInOrderOf(t *testing.T) {
	eq(t, ss().Select("*").From("users").InRandomOrder(), "select * from [users] order by NEWID()")
	eq(t, ss().Select("*").From("users").InOrderOf("status", []string{"active", "pending"}),
		"select * from [users] order by case when [status] = ? then 0 when [status] = ? then 1 else 2 end", "active", "pending")
}

// Source: DatabaseQueryBuilderTest::testOrderBysSqlServer
func TestOrderBys(t *testing.T) {
	b := ss().Select("*").From("users").OrderBy("email").OrderBy("age", "desc")
	eqSQL(t, b, "select * from [users] order by [email] asc, [age] desc")
	b.Clauses().Orders = nil
	eqSQL(t, b, "select * from [users]")
	b.Clauses().Orders = []query.Order{}
	eqSQL(t, b, "select * from [users]")
	eqSQL(t, ss().Select("*").From("users").OrderBy("email"), "select * from [users] order by [email] asc")
	eqSQL(t, ss().Select("*").From("users").OrderByDesc("name"), "select * from [users] order by [name] desc")
	eqSQL(t, ss().Select("*").From("users").OrderByRaw("[age] asc"), "select * from [users] order by [age] asc")
	eq(t, ss().Select("*").From("users").OrderBy("email").OrderByRaw("[age] ? desc", "foo"), "select * from [users] order by [email] asc, [age] ? desc", "foo")
	eqSQL(t, ss().Select("*").From("users").Offset(25).Limit(10).OrderByRaw("[email] desc"),
		"select * from [users] order by [email] desc offset 25 rows fetch next 10 rows only")
}

// Source: DatabaseQueryBuilderTest::testJoinLateralSqlServer, testLeftJoinLateralSqlServer
func TestJoinLateral(t *testing.T) {
	sub := func(q *query.Builder) { q.From("contacts").WhereColumn("contracts.user_id", "users.id") }
	eqSQL(t, ss().From("users").JoinLateral(sub, "sub"),
		"select * from [users] cross apply (select * from [contacts] where [contracts].[user_id] = [users].[id]) as [sub]")
	eqSQL(t, ss().From("users").LeftJoinLateral(sub, "sub"),
		"select * from [users] outer apply (select * from [contacts] where [contracts].[user_id] = [users].[id]) as [sub]")
}

// Source: DatabaseQueryBuilderTest::testSqlServerExists
func TestExists(t *testing.T) {
	f := &fakeConn{records: nil}
	f.records = append(f.records, rec("exists", int64(1)))
	b := ssConn(f)
	ok, err := b.From("users").Exists(bg)
	if err != nil || !ok {
		t.Fatalf("Exists = %v %v", ok, err)
	}
	eqCall(t, f.last(t), "select top 1 1 [exists] from [users]")
	eqSQL(t, b, "select * from [users]") // the original builder is unchanged
	f.records = nil
	if ok, _ := ssConn(f).From("users").Exists(bg); ok {
		t.Fatal("no row must mean false")
	}
}

// Source: DatabaseQueryBuilderTest::testSqlServerInsertOrIgnoreMethod,
// testSqlServerInsertOrIgnoreReturningMethod, testSqlServerInsertOrIgnoreUsingMethod
func TestInsertOrIgnoreUnsupported(t *testing.T) {
	if _, err := ss().From("users").InsertOrIgnore(bg, map[string]any{"email": "foo"}); err == nil || !strings.Contains(err.Error(), "does not support") {
		t.Errorf("InsertOrIgnore err = %v", err)
	}
	if _, err := ss().From("users").InsertOrIgnoreReturning(bg, []map[string]any{{"email": "foo"}}, nil, nil); err == nil || !strings.Contains(err.Error(), "does not support") {
		t.Errorf("InsertOrIgnoreReturning err = %v", err)
	}
	if _, err := ss().From("users").InsertOrIgnoreUsing(bg, []any{"email"}, ss().From("bar")); err == nil || !strings.Contains(err.Error(), "does not support") {
		t.Errorf("InsertOrIgnoreUsing err = %v", err)
	}
}

// Source: DatabaseQueryBuilderTest::testInsertGetIdWithEmptyValues
func TestInsertGetIDWithEmptyValues(t *testing.T) {
	f := &fakeConn{}
	f.records = append(f.records, rec("insertid", int64(7)))
	id, err := ssConn(f).From("users").InsertGetID(bg, map[string]any{})
	if err != nil || id != 7 {
		t.Fatalf("InsertGetID = %d %v", id, err)
	}
	c := f.last(t)
	eqCall(t, c, "insert into [users] default values"+insertIDQuery)
	if !c.write || f.modified != 1 {
		t.Fatalf("write=%v modified=%d", c.write, f.modified)
	}
}

func updated(t *testing.T, b *query.Builder, values map[string]any, want string, bindings ...any) {
	t.Helper()
	f := fake(b)
	f.affected = 1
	n, err := b.Update(bg, values)
	if err != nil || n != 1 {
		t.Fatalf("Update = %d %v", n, err)
	}
	c := f.last(t)
	if c.method != "update" {
		t.Fatalf("method = %s", c.method)
	}
	eqCall(t, c, want, bindings...)
}

// Source: DatabaseQueryBuilderTest::testUpdateMethod
func TestUpdate(t *testing.T) {
	v := map[string]any{"email": "foo", "name": "bar"}
	updated(t, ss().From("users").Where("id", "=", 1), v, "update [users] set [email] = ?, [name] = ? where [id] = ?", "foo", "bar", 1)
	updated(t, ss().From("users").Where("id", "=", 1).Limit(5), v, "update top (5) [users] set [email] = ?, [name] = ? where [id] = ?", "foo", "bar", 1)
	updated(t, ss().From("users").Where("id", "=", 1).Limit(5).Offset(5), v, "update [users] set [email] = ?, [name] = ? where [id] = ?", "foo", "bar", 1)
	updated(t, ss().From("users").Where("id", ">", 1).OrderBy("foo", "desc").Limit(5), v,
		"update [users] set [email] = ?, [name] = ? from (select top (5) * from [users] where [id] > ? order by [foo] desc) as [users]", "foo", "bar", 1)
}

// Source: DatabaseQueryBuilderTest::testUpdateMethodWithJoinsOnSqlServer,
// testUpdateMethodWithJoinsAndAliasesOnSqlServer
func TestUpdateWithJoins(t *testing.T) {
	v := map[string]any{"email": "foo", "name": "bar"}
	updated(t, ss().From("users").Join("orders", "users.id", "=", "orders.user_id").Where("users.id", "=", 1), v,
		"update [users] set [email] = ?, [name] = ? from [users] inner join [orders] on [users].[id] = [orders].[user_id] where [users].[id] = ?", "foo", "bar", 1)
	updated(t, ss().From("users").Join("orders", func(j *query.JoinClause) {
		j.On("users.id", "=", "orders.user_id").Where("users.id", "=", 1)
	}), v, "update [users] set [email] = ?, [name] = ? from [users] inner join [orders] on [users].[id] = [orders].[user_id] and [users].[id] = ?", "foo", "bar", 1)
	updated(t, ss().From("users as u").Join("orders", "u.id", "=", "orders.user_id").Where("u.id", "=", 1), v,
		"update [u] set [email] = ?, [name] = ? from [users] as [u] inner join [orders] on [u].[id] = [orders].[user_id] where [u].[id] = ?", "foo", "bar", 1)
}

// Source: DatabaseQueryBuilderTest::testUpsertMethod, testUpsertMethodWithUpdateColumns
func TestUpsert(t *testing.T) {
	rows := []map[string]any{{"email": "foo", "name": "bar"}, {"name": "bar2", "email": "foo2"}}
	f := &fakeConn{affected: 2}
	n, err := ssConn(f).From("users").Upsert(bg, rows, []string{"email"}, nil)
	if err != nil || n != 2 {
		t.Fatalf("Upsert = %d %v", n, err)
	}
	eqCall(t, f.last(t), "merge [users] using (values (?, ?), (?, ?)) [laravel_source] ([email], [name]) on [laravel_source].[email] = [users].[email] when matched then update set [email] = [laravel_source].[email], [name] = [laravel_source].[name] when not matched then insert ([email], [name]) values ([email], [name]);",
		"foo", "bar", "foo2", "bar2")

	f = &fakeConn{affected: 2}
	if _, err := ssConn(f).From("users").Upsert(bg, rows, []string{"email"}, []any{"name"}); err != nil {
		t.Fatal(err)
	}
	eqCall(t, f.last(t), "merge [users] using (values (?, ?), (?, ?)) [laravel_source] ([email], [name]) on [laravel_source].[email] = [users].[email] when matched then update set [name] = [laravel_source].[name] when not matched then insert ([email], [name]) values ([email], [name]);",
		"foo", "bar", "foo2", "bar2")

	// Golara: an explicit value in the update list is bound after the rows.
	f = &fakeConn{affected: 1}
	if _, err := ssConn(f).From("users").Upsert(bg, rows[:1], []string{"email", "name"}, []any{query.Pair{Column: "votes", Value: 5}}); err != nil {
		t.Fatal(err)
	}
	eqCall(t, f.last(t), "merge [users] using (values (?, ?)) [laravel_source] ([email], [name]) on [laravel_source].[email] = [users].[email] and [laravel_source].[name] = [users].[name] when matched then update set [votes] = ? when not matched then insert ([email], [name]) values ([email], [name]);",
		"foo", "bar", 5)
}

func deleted(t *testing.T, b *query.Builder, want string, bindings []any, id ...any) {
	t.Helper()
	f := fake(b)
	f.affected = 1
	n, err := b.Delete(bg, id...)
	if err != nil || n != 1 {
		t.Fatalf("Delete = %d %v", n, err)
	}
	eqCall(t, f.last(t), want, bindings...)
}

// Source: DatabaseQueryBuilderTest::testDeleteMethod
func TestDelete(t *testing.T) {
	deleted(t, ss().From("users").Where("email", "=", "foo"), "delete from [users] where [email] = ?", []any{"foo"})
	deleted(t, ss().From("users").Where("email", "=", "foo").Limit(1), "delete top (1) from [users] where [email] = ?", []any{"foo"})
	deleted(t, ss().From("users").Where("email", "=", "foo").OrderBy("id").Limit(1),
		"delete [users] from (select top (1) * from [users] where [email] = ? order by [id] asc) as [users]", []any{"foo"})
}

// Source: DatabaseQueryBuilderTest::testDeleteWithJoinMethod
func TestDeleteWithJoins(t *testing.T) {
	deleted(t, ss().From("users").Join("contacts", "users.id", "=", "contacts.id").Where("email", "=", "foo"),
		"delete [users] from [users] inner join [contacts] on [users].[id] = [contacts].[id] where [email] = ?", []any{"foo"})
	deleted(t, ss().From("users AS a").Join("users AS b", "a.id", "=", "b.user_id").Where("email", "=", "foo").OrderBy("id").Limit(1),
		"delete [a] from [users] as [a] inner join [users] as [b] on [a].[id] = [b].[user_id] where [email] = ?", []any{"foo"})
	deleted(t, ss().From("users").Join("contacts", "users.id", "=", "contacts.id"),
		"delete [users] from [users] inner join [contacts] on [users].[id] = [contacts].[id] where [users].[id] = ?", []any{1}, 1)
}

// Source: DatabaseQueryBuilderTest::testSqlServerWrappingJson
func TestWrappingJSON(t *testing.T) {
	eqSQL(t, ss().Select("items->price").From("users").Where("users.items->price", "=", 1).OrderBy("items->price"),
		`select json_value([items], '$."price"') from [users] where json_value([users].[items], '$."price"') = ? order by json_value([items], '$."price"') asc`)
	eqSQL(t, ss().Select("*").From("users").Where("items->price->in_usd", "=", 1),
		`select * from [users] where json_value([items], '$."price"."in_usd"') = ?`)
	eqSQL(t, ss().Select("*").From("users").Where("items->price->in_usd", "=", 1).Where("items->age", "=", 2),
		`select * from [users] where json_value([items], '$."price"."in_usd"') = ? and json_value([items], '$."age"') = ?`)
	eqSQL(t, ss().Select("*").From("users").Where("items->available", "=", true),
		`select * from [users] where json_value([items], '$."available"') = 'true'`)
}

// Source: DatabaseQueryBuilderTest::testSqlServerLimitsAndOffsets
func TestLimitsAndOffsets(t *testing.T) {
	eqSQL(t, ss().Select("*").From("users").Limit(10), "select top 10 * from [users]")
	eqSQL(t, ss().Select("*").From("users").Offset(10).OrderBy("email", "desc"), "select * from [users] order by [email] desc offset 10 rows")
	b := ss().Select("*").From("users").Offset(10).Limit(10)
	eqSQL(t, b, "select * from [users] order by (SELECT 0) offset 10 rows fetch next 10 rows only")
	eqSQL(t, b, "select * from [users] order by (SELECT 0) offset 10 rows fetch next 10 rows only") // compiling twice is stable
	if len(b.Clauses().Orders) != 0 {
		t.Fatal("compiling left the (SELECT 0) order on the builder")
	}
	eqSQL(t, ss().Select("*").From("users").Offset(11).Limit(10).OrderBy("email", "desc"),
		"select * from [users] order by [email] desc offset 11 rows fetch next 10 rows only")
	sub := func(q *query.Builder) {
		q.Select("created_at").From("logins").Where("users.name", "nameBinding").WhereColumn("user_id", "users.id").Limit(1)
	}
	eq(t, ss().Select("*").From("users").Where("email", "emailBinding").OrderBy(sub).Offset(10).Limit(10),
		"select * from [users] where [email] = ? order by (select top 1 [created_at] from [logins] where [users].[name] = ? and [user_id] = [users].[id]) asc offset 10 rows fetch next 10 rows only",
		"emailBinding", "nameBinding")
	eqSQL(t, ss().Select("*").From("users").Limit(0), "select * from [users]")
}

// Source: DatabaseQueryBuilderTest::testBitwiseOperators
func TestBitwiseOperators(t *testing.T) {
	eqSQL(t, ss().Select("*").From("users").Where("bar", "&", 1), "select * from [users] where ([bar] & ?) != 0")
	eqSQL(t, ss().Select("*").From("users").Having("bar", "&", 1), "select * from [users] having ([bar] & ?) != 0")
	eqSQL(t, ss().Select("*").From("users").Having("bar", "=", 1), "select * from [users] having [bar] = ?")
}

// Source: DatabaseQueryBuilderTest::testSqlServerLock
func TestLock(t *testing.T) {
	f := func() *query.Builder { return ss().Select("*").From("foo").Where("bar", "=", "baz") }
	eq(t, f().Lock(true), "select * from [foo] with(rowlock,updlock,holdlock) where [bar] = ?", "baz")
	eq(t, f().Lock(false), "select * from [foo] with(rowlock,holdlock) where [bar] = ?", "baz")
	eq(t, f().Lock("with(holdlock)"), "select * from [foo] with(holdlock) where [bar] = ?", "baz")
	eq(t, f().LockForNoKeyUpdate(), "select * from [foo] with(rowlock,updlock,holdlock) where [bar] = ?", "baz")
	eq(t, f().LockForUpdate(), "select * from [foo] with(rowlock,updlock,holdlock) where [bar] = ?", "baz")
	eq(t, f().SharedLock(), "select * from [foo] with(rowlock,holdlock) where [bar] = ?", "baz")
}

// Source: DatabaseQueryBuilderTest::testTableValuedFunctionAsTableInSqlServer
func TestTableValuedFunction(t *testing.T) {
	eqSQL(t, ss().Select("*").From("users()"), "select * from [users]()")
	eqSQL(t, ss().Select("*").From("users(1,2)"), "select * from [users](1,2)")
	eqSQL(t, ss().Select("*").From("dbo.users(1)"), "select * from [dbo].[users](1)")
}

// Source: DatabaseQueryBuilderTest::testWhereJsonContainsSqlServer, testWhereJsonDoesntContainSqlServer
func TestWhereJSONContains(t *testing.T) {
	eq(t, ss().Select("*").From("users").WhereJSONContains("options", true), "select * from [users] where ? in (select [value] from openjson([options]))", "true")
	eq(t, ss().Select("*").From("users").WhereJSONContains("users.options->languages", "en"),
		`select * from [users] where ? in (select [value] from openjson([users].[options], '$."languages"'))`, "en")
	eq(t, ss().Select("*").From("users").Where("id", "=", 1).OrWhereJSONContains("options->languages", query.Raw("'en'")),
		`select * from [users] where [id] = ? or 'en' in (select [value] from openjson([options], '$."languages"'))`, 1)
	eq(t, ss().Select("*").From("users").WhereJSONDoesntContain("options->languages", "en"),
		`select * from [users] where not ? in (select [value] from openjson([options], '$."languages"'))`, "en")
	eq(t, ss().Select("*").From("users").Where("id", "=", 1).OrWhereJSONDoesntContain("options->languages", query.Raw("'en'")),
		`select * from [users] where [id] = ? or not 'en' in (select [value] from openjson([options], '$."languages"'))`, 1)
}

// Source: DatabaseQueryBuilderTest::testWhereJsonContainsKeySqlServer, testWhereJsonDoesntContainKeySqlServer
func TestWhereJSONContainsKey(t *testing.T) {
	eqSQL(t, ss().Select("*").From("users").WhereJSONContainsKey("users.options->languages"),
		`select * from [users] where 'languages' in (select [key] from openjson([users].[options]))`)
	eqSQL(t, ss().Select("*").From("users").WhereJSONContainsKey("options->language->primary"),
		`select * from [users] where 'primary' in (select [key] from openjson([options], '$."language"'))`)
	eqSQL(t, ss().Select("*").From("users").Where("id", "=", 1).OrWhereJSONContainsKey("options->languages"),
		`select * from [users] where [id] = ? or 'languages' in (select [key] from openjson([options]))`)
	eqSQL(t, ss().Select("*").From("users").WhereJSONContainsKey("options->languages[0][1]"),
		`select * from [users] where 1 in (select [key] from openjson([options], '$."languages"[0]'))`)
	eqSQL(t, ss().Select("*").From("users").WhereJSONDoesntContainKey("options->languages"),
		`select * from [users] where not 'languages' in (select [key] from openjson([options]))`)
	eqSQL(t, ss().Select("*").From("users").Where("id", "=", 1).OrWhereJSONDoesntContainKey("options->languages"),
		`select * from [users] where [id] = ? or not 'languages' in (select [key] from openjson([options]))`)
	eqSQL(t, ss().Select("*").From("users").Where("id", "=", 1).OrWhereJSONDoesntContainKey("options->languages[0][1]"),
		`select * from [users] where [id] = ? or not 1 in (select [key] from openjson([options], '$."languages"[0]'))`)
	eqSQL(t, ss().Select("*").From("users").WhereJSONContainsKey("options->it's"),
		`select * from [users] where 'it''s' in (select [key] from openjson([options]))`)
}

// Source: DatabaseQueryBuilderTest::testWhereJsonLengthSqlServer
func TestWhereJSONLength(t *testing.T) {
	eq(t, ss().Select("*").From("users").WhereJSONLength("options", 0), "select * from [users] where (select count(*) from openjson([options])) = ?", int64(0))
	eq(t, ss().Select("*").From("users").WhereJSONLength("users.options->languages", ">", 0),
		`select * from [users] where (select count(*) from openjson([users].[options], '$."languages"')) > ?`, int64(0))
	eq(t, ss().Select("*").From("users").Where("id", "=", 1).OrWhereJSONLength("options->languages", query.Raw("0")),
		`select * from [users] where [id] = ? or (select count(*) from openjson([options], '$."languages"')) = 0`, 1)
	eq(t, ss().Select("*").From("users").Where("id", "=", 1).OrWhereJSONLength("options->languages", ">", query.Raw("0")),
		`select * from [users] where [id] = ? or (select count(*) from openjson([options], '$."languages"')) > 0`, 1)
}

// Source: DatabaseQueryBuilderTest::testFromRawOnSqlServer
func TestFromRaw(t *testing.T) {
	eqSQL(t, ss().FromRaw("dbo.[SomeNameWithRoundBrackets (test)]"), "select * from dbo.[SomeNameWithRoundBrackets (test)]")
}

// Source: DatabaseQueryBuilderTest::testUseIndexSqlServer, testForceIndexSqlServer, testIgnoreIndexSqlServer
func TestIndexHints(t *testing.T) {
	eqSQL(t, ss().Select("foo").From("users").UseIndex("test_index"), "select [foo] from [users]")
	eqSQL(t, ss().Select("foo").From("users").ForceIndex("test_index"), "select [foo] from [users] with (index([test_index]))")
	eqSQL(t, ss().Select("foo").From("users").IgnoreIndex("test_index"), "select [foo] from [users]")
	if _, err := ss().Select("foo").From("users").ForceIndex("bad index").ToSQL(); !errors.Is(err, ErrInvalidIndexName) {
		t.Fatalf("err = %v", err)
	}
}

// Source: DatabaseSqlServerQueryGrammarTest::testToRawSql
func TestToRawSQL(t *testing.T) {
	c := query.NewCompiler(Grammar{}, "")
	got := Grammar{}.SubstituteBindingsIntoRawSQL(c, "select * from [users] where 'Hello''World?' IS NOT NULL AND [email] = ?", []any{"foo"})
	if want := "select * from [users] where 'Hello''World?' IS NOT NULL AND [email] = 'foo'"; got != want {
		t.Fatalf("got %s", got)
	}
	raw, err := ss().From("users").Where("ok", true).Where("blob", []byte{0xde, 0xad}).Where("at", time.Date(2024, 1, 2, 3, 4, 5, 6e6, time.UTC)).ToRawSQL()
	if err != nil {
		t.Fatal(err)
	}
	if want := "select * from [users] where [ok] = 1 and [blob] = 0xdead and [at] = '2024-01-02 03:04:05.006'"; raw != want {
		t.Fatalf("raw = %s", raw)
	}
	if s, _ := (Grammar{}).Escape("ab", true); s != "0x6162" {
		t.Fatalf("binary escape = %s", s)
	}
}

// Source: DatabaseQueryBuilderTest::testGroupLimit-style row_number paging (Golara: the
// SQL Server row number orders by (select 0) when the query has no order).
func TestGroupLimit(t *testing.T) {
	eqSQL(t, ss().From("users").GroupLimit(2, "team_id"),
		"select * from (select *, row_number() over (partition by [team_id] order by (select 0)) as [laravel_row] from [users]) as [laravel_table] where [laravel_row] <= 2 order by [laravel_row]")
	eqSQL(t, ss().From("users").OrderBy("age").GroupLimit(2, "team_id"),
		"select * from (select *, row_number() over (partition by [team_id] order by [age] asc) as [laravel_row] from [users]) as [laravel_table] where [laravel_row] <= 2 order by [laravel_row]")
}

func TestMiscGrammar(t *testing.T) {
	g := Grammar{}
	if g.CompileExistsColumn("select 1") != "case when exists(select 1) then 1 else 0 end" {
		t.Error("exists column")
	}
	if g.CompileJSONValueCast("?") != "json_query(?)" {
		t.Error("json value cast")
	}
	if g.CompileSavepoint("trans2") != "SAVE TRANSACTION trans2" || g.CompileSavepointRollBack("trans2") != "ROLLBACK TRANSACTION trans2" {
		t.Error("savepoints")
	}
	if !strings.Contains(g.CompileThreadCount(), "sys.dm_exec_sessions") {
		t.Error("thread count")
	}
	if len(g.Operators()) == 0 || g.DateFormat() != "2006-01-02 15:04:05.000" {
		t.Error("operators/date format")
	}
	if v, _ := g.PrepareBindingForJSONContains("x"); v != "x" {
		t.Error("json contains binding")
	}
	if g.WrapValue("a]b") != "[a]]b]" || g.WrapValue("*") != "*" {
		t.Error("wrap value")
	}
	eqSQL(t, ss().Distinct().Select("a").From("users").Limit(3), "select distinct top 3 [a] from [users]")
	f := &fakeConn{}
	if err := ssConn(f).From("users").Truncate(bg); err != nil {
		t.Fatal(err)
	}
	eqCall(t, f.last(t), "truncate table [users]")
}
