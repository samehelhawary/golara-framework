package query

import (
	"errors"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/database"
)

// my returns a builder with the MySQL grammar (getMySqlBuilder).
func my(prefix ...string) *Builder {
	return NewBuilder(newFake(optPrefix(prefix)), MySQLGrammar{}, BaseProcessor{})
}

// myMaria returns a builder with the MariaDB grammar (getMariaDbBuilder).
func myMaria(prefix ...string) *Builder {
	return NewBuilder(newFake(optPrefix(prefix)), MariaDBGrammar{}, BaseProcessor{})
}

// myProc returns a MySQL builder with the MySQL processor
// (getMySqlBuilderWithProcessor).
func myProc() *Builder {
	return NewBuilder(newFake(""), MySQLGrammar{}, MySQLProcessor{})
}

// myConn is a fake connection with a configuration and a server version.
type myConn struct {
	*fakeConn
	cfg     database.ConnectionConfig
	version string
}

func (m *myConn) Config() database.ConnectionConfig { return m.cfg }
func (m *myConn) ServerVersion() string             { return m.version }

// myWith returns a MySQL builder whose connection has the given options
// and server version.
func myWith(g Grammar, options map[string]any, version string) (*Builder, *fakeConn) {
	f := newFake("")
	return NewBuilder(&myConn{fakeConn: f, cfg: database.ConnectionConfig{Options: options}, version: version}, g, BaseProcessor{}), f
}

// myUpdated runs an update and asserts its statement.
func myUpdated(t *testing.T, b *Builder, values map[string]any, wantSQL string, want ...any) {
	t.Helper()
	if _, err := b.Update(bg, values); err != nil {
		t.Fatal(err)
	}
	eqCall(t, fake(b).last(t), wantSQL, want...)
}

// Source: DatabaseQueryBuilderTest::testMySqlWrapping, testMySqlWrappingProtectsQuotationMarks
func TestMySQLWrapping(t *testing.T) {
	eq(t, my().Select("*").From("users"), "select * from `users`")
	eq(t, my().Select("*").From("some`table"), "select * from `some``table`")
}

// Source: DatabaseQueryBuilderTest::testBasicSelectUseWritePdo
func TestMySQLBasicSelectUseWritePdo(t *testing.T) {
	b := myProc()
	if _, err := b.UseWriteConnection().Select("*").From("users").Get(bg); err != nil {
		t.Fatal(err)
	}
	if c := fake(b).last(t); !c.write || c.sql != "select * from `users`" {
		t.Fatalf("call = %+v", c)
	}
	b = myProc()
	if _, err := b.Select("*").From("users").Get(bg); err != nil {
		t.Fatal(err)
	}
	if c := fake(b).last(t); c.write {
		t.Fatalf("call = %+v", c)
	}
}

// Source: DatabaseQueryBuilderTest::testDateBasedWheresAcceptsTwoArguments, testDateBasedOrWheresAcceptsTwoArguments
func TestMySQLDateBasedWheresAcceptTwoArguments(t *testing.T) {
	eq(t, my().Select("*").From("users").WhereDate("created_at", 1), "select * from `users` where date(`created_at`) = ?")
	eq(t, my().Select("*").From("users").WhereDay("created_at", 1), "select * from `users` where day(`created_at`) = ?")
	eq(t, my().Select("*").From("users").WhereMonth("created_at", 1), "select * from `users` where month(`created_at`) = ?")
	eq(t, my().Select("*").From("users").WhereYear("created_at", 1), "select * from `users` where year(`created_at`) = ?")
	eq(t, my().Select("*").From("users").Where("id", 1).OrWhereDate("created_at", 1), "select * from `users` where `id` = ? or date(`created_at`) = ?")
	eq(t, my().Select("*").From("users").Where("id", 1).OrWhereDay("created_at", 1), "select * from `users` where `id` = ? or day(`created_at`) = ?")
	eq(t, my().Select("*").From("users").Where("id", 1).OrWhereMonth("created_at", 1), "select * from `users` where `id` = ? or month(`created_at`) = ?")
	eq(t, my().Select("*").From("users").Where("id", 1).OrWhereYear("created_at", 1), "select * from `users` where `id` = ? or year(`created_at`) = ?")
}

// Source: DatabaseQueryBuilderTest::testWhereDateMySql, testWhereDayMySql, testOrWhereDayMySql,
// testWhereMonthMySql, testOrWhereMonthMySql, testWhereYearMySql, testOrWhereYearMySql,
// testWhereTimeMySql, testWhereTimeOperatorOptionalMySql, testOrWhereTimeMySql
func TestMySQLDateWheres(t *testing.T) {
	eq(t, my().Select("*").From("users").WhereDate("created_at", "=", "2015-12-21"), "select * from `users` where date(`created_at`) = ?", "2015-12-21")
	eq(t, my().Select("*").From("users").WhereDate("created_at", "=", Raw("NOW()")), "select * from `users` where date(`created_at`) = NOW()")
	eq(t, my().Select("*").From("users").WhereDay("created_at", "=", 1), "select * from `users` where day(`created_at`) = ?", "01")
	eq(t, my().Select("*").From("users").WhereDay("created_at", "=", 1).OrWhereDay("created_at", "=", 2),
		"select * from `users` where day(`created_at`) = ? or day(`created_at`) = ?", "01", "02")
	eq(t, my().Select("*").From("users").WhereMonth("created_at", "=", 5), "select * from `users` where month(`created_at`) = ?", "05")
	eq(t, my().Select("*").From("users").WhereMonth("created_at", "=", 5).OrWhereMonth("created_at", "=", 6),
		"select * from `users` where month(`created_at`) = ? or month(`created_at`) = ?", "05", "06")
	eq(t, my().Select("*").From("users").WhereYear("created_at", "=", 2014), "select * from `users` where year(`created_at`) = ?", 2014)
	eq(t, my().Select("*").From("users").WhereYear("created_at", "=", 2014).OrWhereYear("created_at", "=", 2015),
		"select * from `users` where year(`created_at`) = ? or year(`created_at`) = ?", 2014, 2015)
	eq(t, my().Select("*").From("users").WhereTime("created_at", ">=", "22:00"), "select * from `users` where time(`created_at`) >= ?", "22:00")
	eq(t, my().Select("*").From("users").WhereTime("created_at", "22:00"), "select * from `users` where time(`created_at`) = ?", "22:00")
	eq(t, my().Select("*").From("users").WhereTime("created_at", "<=", "10:00").OrWhereTime("created_at", ">=", "22:00"),
		"select * from `users` where time(`created_at`) <= ? or time(`created_at`) >= ?", "10:00", "22:00")
}

// Source: DatabaseQueryBuilderTest::testWhereTodayMySQL, testPassingArrayToWhereTodayMySQL,
// testWhereBeforeTodayMySQL, testWhereTodayOrBeforeMySQL, testWhereAfterTodayMySQL,
// testWhereTodayOrAfterMySQL, testPassingArrayToTodayRelativeWhereMySQL
func TestMySQLWhereToday(t *testing.T) {
	freeze(t, "2022-04-20 12:34:56.123456")
	const d = "2022-04-20"
	eq(t, my().Select("*").From("posts").WhereToday("published_at"), "select * from `posts` where date(`published_at`) = ?", d)
	eq(t, my().Select("*").From("posts").Where("id", "=", 1).OrWhereToday("published_at"),
		"select * from `posts` where `id` = ? or date(`published_at`) = ?", 1, d)
	eq(t, my().Select("*").From("posts").WhereToday([]string{"published_at", "held_at"}),
		"select * from `posts` where date(`published_at`) = ? and date(`held_at`) = ?", d, d)
	eq(t, my().Select("*").From("posts").Where("id", "=", 1).OrWhereToday([]string{"published_at", "held_at"}),
		"select * from `posts` where `id` = ? or date(`published_at`) = ? or date(`held_at`) = ?", 1, d, d)
	eq(t, my().Select("*").From("posts").WhereBeforeToday("published_at"), "select * from `posts` where date(`published_at`) < ?", d)
	eq(t, my().Select("*").From("posts").Where("id", "=", 1).OrWhereBeforeToday("published_at"),
		"select * from `posts` where `id` = ? or date(`published_at`) < ?", 1, d)
	eq(t, my().Select("*").From("posts").WhereTodayOrBefore("published_at"), "select * from `posts` where date(`published_at`) <= ?", d)
	eq(t, my().Select("*").From("posts").Where("id", "=", 1).OrWhereTodayOrBefore("published_at"),
		"select * from `posts` where `id` = ? or date(`published_at`) <= ?", 1, d)
	eq(t, my().Select("*").From("posts").WhereAfterToday("published_at"), "select * from `posts` where date(`published_at`) > ?", d)
	eq(t, my().Select("*").From("posts").Where("id", "=", 1).OrWhereAfterToday("published_at"),
		"select * from `posts` where `id` = ? or date(`published_at`) > ?", 1, d)
	eq(t, my().Select("*").From("posts").WhereTodayOrAfter("published_at"), "select * from `posts` where date(`published_at`) >= ?", d)
	eq(t, my().Select("*").From("posts").Where("id", "=", 1).OrWhereTodayOrAfter("published_at"),
		"select * from `posts` where `id` = ? or date(`published_at`) >= ?", 1, d)
	eq(t, my().Select("*").From("posts").WhereBeforeToday([]string{"published_at", "held_at"}),
		"select * from `posts` where date(`published_at`) < ? and date(`held_at`) < ?", d, d)
	eq(t, my().Select("*").From("posts").WhereTodayOrAfter([]string{"published_at", "held_at"}),
		"select * from `posts` where date(`published_at`) >= ? and date(`held_at`) >= ?", d, d)
}

// Source: DatabaseQueryBuilderTest::testWhereBinaryClauseMysql, testWhereBinaryClauseMariaDb
func TestMySQLWhereBinary(t *testing.T) {
	for _, mk := range []func(...string) *Builder{my, myMaria} {
		eq(t, mk().Select("*").From("users").WhereBinary("name", "john"), "select * from `users` where `name` = binary ?", "john")
		eq(t, mk().Select("*").From("users").WhereNotBinary("name", "john"), "select * from `users` where `name` != binary ?", "john")
	}
	eq(t, my().Select("*").From("users").Where("id", "=", 1).OrWhereBinary("name", "john"),
		"select * from `users` where `id` = ? or `name` = binary ?", 1, "john")
	eq(t, my().Select("*").From("users").Where("id", "=", 1).OrWhereNotBinary("name", "john"),
		"select * from `users` where `id` = ? or `name` != binary ?", 1, "john")
}

// Source: DatabaseQueryBuilderTest::testWhereLikeClauseMysql
func TestMySQLWhereLike(t *testing.T) {
	eq(t, my().Select("*").From("users").WhereLike("id", "1"), "select * from `users` where `id` like ?", "1")
	eq(t, my().Select("*").From("users").WhereLike("id", "1", false), "select * from `users` where `id` like ?", "1")
	eq(t, my().Select("*").From("users").WhereLike("id", "1", true), "select * from `users` where `id` like binary ?", "1")
	eq(t, my().Select("*").From("users").WhereNotLike("id", "1"), "select * from `users` where `id` not like ?", "1")
	eq(t, my().Select("*").From("users").WhereNotLike("id", "1", false), "select * from `users` where `id` not like ?", "1")
	eq(t, my().Select("*").From("users").WhereNotLike("id", "1", true), "select * from `users` where `id` not like binary ?", "1")
}

// Source: DatabaseQueryBuilderTest::testWhereNullSafeEqualsMySql
func TestMySQLWhereNullSafeEquals(t *testing.T) {
	eq(t, my().Select("*").From("users").WhereNullSafeEquals("foo", "bar"), "select * from `users` where `foo` <=> ?", "bar")
	eq(t, my().Select("*").From("users").Where("foo", "<=>", "bar"), "select * from `users` where `foo` <=> ?", "bar")
}

// Source: DatabaseQueryBuilderTest::testWhereFulltextMySql
func TestMySQLWhereFullText(t *testing.T) {
	eq(t, myProc().Select("*").From("users").WhereFullText("body", "Hello World"),
		"select * from `users` where match (`body`) against (? in natural language mode)", "Hello World")
	eq(t, myProc().Select("*").From("users").WhereFullText("body", "Hello World", FullTextOptions{Expanded: true}),
		"select * from `users` where match (`body`) against (? in natural language mode with query expansion)", "Hello World")
	eq(t, myProc().Select("*").From("users").WhereFullText("body", "+Hello -World", FullTextOptions{Mode: "boolean"}),
		"select * from `users` where match (`body`) against (? in boolean mode)", "+Hello -World")
	eq(t, myProc().Select("*").From("users").WhereFullText("body", "+Hello -World", FullTextOptions{Mode: "boolean", Expanded: true}),
		"select * from `users` where match (`body`) against (? in boolean mode)", "+Hello -World")
	eq(t, myProc().Select("*").From("users").WhereFullText([]string{"body", "title"}, "Car,Plane"),
		"select * from `users` where match (`body`, `title`) against (? in natural language mode)", "Car,Plane")
}

// Source: DatabaseQueryBuilderTest::testUnions, testMySqlUnionOrderBys, testMySqlUnionLimitsAndOffsets (MySQL parts)
func TestMySQLUnions(t *testing.T) {
	b := my().Select("*").From("users").Where("id", "=", 1)
	b.Union(my().Select("*").From("users").Where("id", "=", 2))
	eq(t, b, "(select * from `users` where `id` = ?) union (select * from `users` where `id` = ?)", 1, 2)

	union := my().Select("a").From("t2").Where("a", 11).Where("b", 2)
	b = my().Select("a").From("t1").Where("a", 10).Where("b", 1).Union(union).OrderBy("a").Limit(10)
	eq(t, b, "(select `a` from `t1` where `a` = ? and `b` = ?) union (select `a` from `t2` where `a` = ? and `b` = ?) order by `a` asc limit 10", 10, 1, 11, 2)

	b = my().Select("*").From("users").Where("id", "=", 1)
	b.Union(my().Select("*").From("users").Where("id", "=", 2)).OrderBy("id", "desc")
	eq(t, b, "(select * from `users` where `id` = ?) union (select * from `users` where `id` = ?) order by `id` desc", 1, 2)

	b = my().Select("*").From("users")
	b.Union(my().Select("*").From("dogs")).Offset(5).Limit(10)
	eq(t, b, "(select * from `users`) union (select * from `dogs`) limit 10 offset 5")
}

// Source: DatabaseQueryBuilderTest::testUnionAggregate (MySQL parts)
func TestMySQLUnionAggregate(t *testing.T) {
	b := my().From("posts")
	b.Union(my().From("videos"))
	if _, err := b.Count(bg); err != nil {
		t.Fatal(err)
	}
	eqCall(t, fake(b).last(t), "select count(*) as `aggregate` from ((select * from `posts`) union (select * from `videos`)) as `temp_table`")

	b = my().From("posts").Select("id")
	b.Union(my().From("videos").Select("id"))
	if _, err := b.Count(bg); err != nil {
		t.Fatal(err)
	}
	eqCall(t, fake(b).last(t), "select count(*) as `aggregate` from ((select `id` from `posts`) union (select `id` from `videos`)) as `temp_table`")
}

// Source: DatabaseQueryBuilderTest::testHavingAggregate (MySQL part)
func TestMySQLHavingAggregate(t *testing.T) {
	b := my()
	returns(b, rec("aggregate", int64(1)))
	b.From("posts").SelectSub(func(q *Builder) {
		q.From("videos").Select("count(*)").WhereColumn("posts.id", "=", "videos.post_id")
	}, "videos_count").Having("videos_count", ">", 1)
	if n, err := b.Count(bg); err != nil || n != 1 {
		t.Fatalf("Count = %d %v", n, err)
	}
	eqCall(t, fake(b).last(t), "select count(*) as `aggregate` from (select (select `count(*)` from `videos` where `posts`.`id` = `videos`.`post_id`) as `videos_count` from `posts` having `videos_count` > ?) as `temp_table`", 1)
}

// Source: DatabaseQueryBuilderTest::testJsonWhereNullMysql, testJsonWhereNotNullMysql,
// testJsonWhereNullExpressionMysql, testJsonWhereNotNullExpressionMysql, testBasicWhereNullExpressionsMysql
func TestMySQLJSONWhereNull(t *testing.T) {
	isNull := "select * from `users` where (json_extract(`items`, '$.\"id\"') is null OR json_type(json_extract(`items`, '$.\"id\"')) = json_type('null'))"
	notNull := "select * from `users` where (json_extract(`items`, '$.\"id\"') is not null AND json_type(json_extract(`items`, '$.\"id\"')) != json_type('null'))"
	eq(t, my().Select("*").From("users").WhereNull("items->id"), isNull)
	eq(t, my().Select("*").From("users").WhereNotNull("items->id"), notNull)
	eq(t, my().Select("*").From("users").WhereNull(Raw("items->id")), isNull)
	eq(t, my().Select("*").From("users").WhereNotNull(Raw("items->id")), notNull)
	eq(t, my().Select("*").From("users").WhereNull("id"), "select * from `users` where `id` is null")
	eq(t, my().Select("*").From("users").WhereNotNull("id"), "select * from `users` where `id` is not null")
	eq(t, my().Select("*").From("users").WhereNull(Raw("id")), "select * from `users` where id is null")
}

// Source: DatabaseQueryBuilderTest::testInRandomOrderMySqlGrammarWithoutSeed, testInRandomOrderMySqlGrammarWithSeed
func TestMySQLInRandomOrder(t *testing.T) {
	eq(t, my().Select("*").From("users").InRandomOrder(), "select * from `users` order by RAND()")
	eq(t, my().Select("*").From("users").InRandomOrder("123"), "select * from `users` order by RAND(123)")
	eq(t, my().Select("*").From("users").InRandomOrder(" 1.5e1 "), "select * from `users` order by RAND(15)")
	sqlErr(t, my().Select("*").From("users").InRandomOrder("abc"), "the seed value must be numeric")
}

// Source: DatabaseQueryBuilderTest::testInOrderOfMySql
func TestMySQLInOrderOf(t *testing.T) {
	eq(t, my().Select("*").From("users").InOrderOf("status", []string{"active", "pending"}),
		"select * from `users` order by case when `status` = ? then 0 when `status` = ? then 1 else 2 end", "active", "pending")
}

// Source: DatabaseQueryBuilderTest::testStraightJoin, testStraightJoinSub
func TestMySQLStraightJoin(t *testing.T) {
	eq(t, my().Select("*").From("users").StraightJoin("contacts", "users.id", "contacts.id"),
		"select * from `users` straight_join `contacts` on `users`.`id` = `contacts`.`id`")
	eq(t, my().Select("*").From("users").Join("contacts", "users.id", "=", "contacts.id").StraightJoin("photos", "users.id", "=", "photos.id"),
		"select * from `users` inner join `contacts` on `users`.`id` = `contacts`.`id` straight_join `photos` on `users`.`id` = `photos`.`id`")
	eq(t, my().Select("*").From("users").StraightJoinWhere("photos", "users.id", "=", "bar").JoinWhere("photos", "users.id", "=", "foo"),
		"select * from `users` straight_join `photos` on `users`.`id` = ? inner join `photos` on `users`.`id` = ?", "bar", "foo")
	eq(t, my().From("users").StraightJoinSub(base().From("contacts"), "sub", "users.id", "=", "sub.id"),
		"select * from `users` straight_join (select * from \"contacts\") as `sub` on `users`.`id` = `sub`.`id`")
	sqlErr(t, my().From("users").StraightJoinSub([]string{"foo"}, "sub", "users.id", "=", "sub.id"), "")
}

// Source: DatabaseQueryBuilderTest::testJoinLateral, testJoinLateralWithPrefix, testLeftJoinLateral, testJoinLateralMariaDb
func TestMySQLJoinLateral(t *testing.T) {
	const want = "select * from `users` inner join lateral (select * from `contacts` where `contracts`.`user_id` = `users`.`id`) as `sub` on true"
	eq(t, my().From("users").JoinLateral("select * from `contacts` where `contracts`.`user_id` = `users`.`id`", "sub"), want)
	eq(t, my().From("users").JoinLateral(func(q *Builder) { q.From("contacts").WhereColumn("contracts.user_id", "users.id") }, "sub"), want)
	eq(t, my().From("users").JoinLateral(my().From("contacts").WhereColumn("contracts.user_id", "users.id"), "sub"), want)

	sub1 := my().From("contacts").WhereColumn("contracts.user_id", "users.id").Where("name", "foo")
	sub2 := my().From("contacts").WhereColumn("contracts.user_id", "users.id").Where("name", "bar")
	b := my().From("users").JoinLateral(sub1, "sub1").JoinLateral(sub2, "sub2")
	eq(t, b, "select * from `users` inner join lateral (select * from `contacts` where `contracts`.`user_id` = `users`.`id` and `name` = ?) as `sub1` on true "+
		"inner join lateral (select * from `contacts` where `contracts`.`user_id` = `users`.`id` and `name` = ?) as `sub2` on true", "foo", "bar")
	if got := b.RawBindings()[BindingJoin]; len(got) != 2 || got[0] != "foo" || got[1] != "bar" {
		t.Fatalf("join bindings = %v", got)
	}
	sqlErr(t, my().From("users").JoinLateral([]string{"foo"}, "sub"), "")

	eq(t, my("prefix_").From("users").JoinLateral("select * from `contacts` where `contracts`.`user_id` = `users`.`id`", "sub"),
		"select * from `prefix_users` inner join lateral (select * from `contacts` where `contracts`.`user_id` = `users`.`id`) as `prefix_sub` on true")
	eq(t, my().From("users").LeftJoinLateral(my().From("contacts").WhereColumn("contracts.user_id", "users.id"), "sub"),
		"select * from `users` left join lateral (select * from `contacts` where `contracts`.`user_id` = `users`.`id`) as `sub` on true")

	sqlErr(t, myMaria().From("users").JoinLateral(func(q *Builder) { q.From("contacts").WhereColumn("contracts.user_id", "users.id") }, "sub"),
		"does not support lateral joins")
}

// Source: DatabaseQueryBuilderTest::testMySqlInsertOrIgnoreMethod, testMySqlInsertOrIgnoreReturningMethod
func TestMySQLInsertOrIgnore(t *testing.T) {
	b := my()
	fake(b).affected = 1
	if n, err := b.From("users").InsertOrIgnore(bg, map[string]any{"email": "foo"}); err != nil || n != 1 {
		t.Fatalf("InsertOrIgnore = %d %v", n, err)
	}
	eqCall(t, fake(b).last(t), "insert ignore into `users` (`email`) values (?)", "foo")

	_, err := my().From("users").InsertOrIgnoreReturning(bg, []map[string]any{{"email": "foo"}}, nil, nil)
	errContains(t, err, "does not support")
}

// Source: DatabaseQueryBuilderTest::testMariaDbInsertOrIgnoreReturningMethod,
// testMariaDbInsertOrIgnoreReturningMethodWithMultipleRecords,
// testMariaDbInsertOrIgnoreReturningMethodWithUniqueByColumn
func TestMariaDBInsertOrIgnoreReturning(t *testing.T) {
	b := myMaria()
	f := returns(b, rec("id", int64(1)))
	got, err := b.From("users").InsertOrIgnoreReturning(bg, []map[string]any{{"email": "foo"}}, []any{"id"}, nil)
	if err != nil || len(got) != 1 || f.modified != 1 {
		t.Fatalf("got %v %v modified=%d", got, err, f.modified)
	}
	c := f.last(t)
	if !c.write {
		t.Fatal("insert or ignore returning must use the write connection")
	}
	eqCall(t, c, "insert ignore into `users` (`email`) values (?) returning `id`", "foo")

	b = myMaria()
	f = returns(b, rec("id", int64(1), "email", "foo", "name", "Foo"))
	if _, err := b.From("users").InsertOrIgnoreReturning(bg, []map[string]any{
		{"name": "Foo", "email": "foo"},
		{"email": "bar", "name": "Bar"},
	}, nil, nil); err != nil {
		t.Fatal(err)
	}
	eqCall(t, f.last(t), "insert ignore into `users` (`email`, `name`) values (?, ?), (?, ?) returning *", "foo", "Foo", "bar", "Bar")

	_, err = myMaria().From("users").InsertOrIgnoreReturning(bg, []map[string]any{{"email": "foo"}}, []any{"id"}, []any{"email"})
	if !errors.Is(err, ErrInsertOrIgnoreReturningUnique) {
		t.Fatalf("err = %v", err)
	}
	errContains(t, err, "does not support unique columns")
}

// Source: DatabaseQueryBuilderTest::testMySqlInsertOrIgnoreUsingMethod,
// testMySqlInsertOrIgnoreUsingWithEmptyColumns, testMySqlInsertOrIgnoreUsingInvalidSubquery
func TestMySQLInsertOrIgnoreUsing(t *testing.T) {
	b := my()
	fake(b).affected = 1
	n, err := b.From("table1").InsertOrIgnoreUsing(bg, []any{"foo"}, func(q *Builder) {
		q.Select("bar").From("table2").Where("foreign_id", "=", 5)
	})
	if err != nil || n != 1 {
		t.Fatalf("InsertOrIgnoreUsing = %d %v", n, err)
	}
	eqCall(t, fake(b).last(t), "insert ignore into `table1` (`foo`) select `bar` from `table2` where `foreign_id` = ?", 5)

	b = my()
	if _, err := b.From("table1").InsertOrIgnoreUsing(bg, nil, func(q *Builder) { q.From("table2").Where("foreign_id", "=", 5) }); err != nil {
		t.Fatal(err)
	}
	eqCall(t, fake(b).last(t), "insert ignore into `table1` select * from `table2` where `foreign_id` = ?", 5)

	if _, err := my().From("table1").InsertOrIgnoreUsing(bg, []any{"foo"}, []string{"bar"}); err == nil {
		t.Fatal("an invalid subquery must fail")
	}
}

// Source: DatabaseQueryBuilderTest::testInsertGetIdWithEmptyValues (MySQL part)
func TestMySQLInsertGetIDWithEmptyValues(t *testing.T) {
	b := myProc()
	fake(b).lastID = 7
	id, err := b.From("users").InsertGetID(bg, map[string]any{})
	if err != nil || id != 7 {
		t.Fatalf("InsertGetID = %d %v", id, err)
	}
	eqCall(t, fake(b).last(t), "insert into `users` () values ()")

	b = my()
	if err := b.From("users").Insert(bg); err != nil {
		t.Fatal(err)
	}
	b = my()
	if err := b.From("users").Insert(bg, map[string]any{}, map[string]any{}); err != nil {
		t.Fatal(err)
	}
	if c := fake(b).last(t); c.sql != "insert into `users` () values (), ()" && c.sql != "insert into `users` () values ()" {
		t.Fatalf("sql = %s", c.sql)
	}
}

// Source: DatabaseQueryBuilderTest::testUpdateMethod (MySQL part)
func TestMySQLUpdateWithOrderAndLimit(t *testing.T) {
	myUpdated(t, my().From("users").Where("id", "=", 1).OrderBy("foo", "desc").Limit(5), map[string]any{"email": "foo", "name": "bar"},
		"update `users` set `email` = ?, `name` = ? where `id` = ? order by `foo` desc limit 5", "foo", "bar", 1)
}

// Source: DatabaseQueryBuilderTest::testUpdateMethodWithJoinsOnMySql
func TestMySQLUpdateWithJoins(t *testing.T) {
	myUpdated(t, my().From("users").Join("orders", "users.id", "=", "orders.user_id").Where("users.id", "=", 1), map[string]any{"email": "foo", "name": "bar"},
		"update `users` inner join `orders` on `users`.`id` = `orders`.`user_id` set `email` = ?, `name` = ? where `users`.`id` = ?", "foo", "bar", 1)
	myUpdated(t, my().From("users").Join("orders", func(j *JoinClause) {
		j.On("users.id", "=", "orders.user_id").Where("users.id", "=", 1)
	}), map[string]any{"email": "foo", "name": "bar"},
		"update `users` inner join `orders` on `users`.`id` = `orders`.`user_id` and `users`.`id` = ? set `email` = ?, `name` = ?", 1, "foo", "bar")
}

// upsertRowsMy are the rows of the source's upsert tests.
var upsertRowsMy = []map[string]any{{"email": "foo", "name": "bar"}, {"name": "bar2", "email": "foo2"}}

// Source: DatabaseQueryBuilderTest::testUpsertMethod, testUpsertMethodWithUpdateColumns (MySQL parts)
func TestMySQLUpsert(t *testing.T) {
	cases := []struct {
		alias  bool
		update []any
		want   string
	}{
		{false, nil, "insert into `users` (`email`, `name`) values (?, ?), (?, ?) on duplicate key update `email` = values(`email`), `name` = values(`name`)"},
		{true, nil, "insert into `users` (`email`, `name`) values (?, ?), (?, ?) as laravel_upsert_alias on duplicate key update `email` = `laravel_upsert_alias`.`email`, `name` = `laravel_upsert_alias`.`name`"},
		{false, []any{"name"}, "insert into `users` (`email`, `name`) values (?, ?), (?, ?) on duplicate key update `name` = values(`name`)"},
		{true, []any{"name"}, "insert into `users` (`email`, `name`) values (?, ?), (?, ?) as laravel_upsert_alias on duplicate key update `name` = `laravel_upsert_alias`.`name`"},
	}
	for _, tc := range cases {
		b, f := myWith(MySQLGrammar{}, map[string]any{"use_upsert_alias": tc.alias}, "")
		f.affected = 2
		n, err := b.From("users").Upsert(bg, upsertRowsMy, []string{"email"}, tc.update)
		if err != nil || n != 2 {
			t.Fatalf("Upsert = %d %v", n, err)
		}
		eqCall(t, f.last(t), tc.want, "foo", "bar", "foo2", "bar2")
	}

	// Values for the update and connections without configuration.
	b := my()
	if _, err := b.From("users").Upsert(bg, upsertRowsMy[:1], []string{"email"}, []any{Pair{"name", "baz"}, Pair{"votes", Raw("votes + 1")}}); err != nil {
		t.Fatal(err)
	}
	eqCall(t, fake(b).last(t), "insert into `users` (`email`, `name`) values (?, ?) on duplicate key update `name` = ?, `votes` = votes + 1", "foo", "bar", "baz")
}

// Source: DatabaseQueryBuilderTest::testPreservedAreAppliedByUpsert (MySQL parts)
func TestMySQLPreservedAreAppliedByUpsert(t *testing.T) {
	for alias, want := range map[bool]string{
		false: "insert into `users` (`email`) values (?) on duplicate key update `email` = values(`email`)",
		true:  "insert into `users` (`email`) values (?) as laravel_upsert_alias on duplicate key update `email` = `laravel_upsert_alias`.`email`",
	} {
		b, f := myWith(MySQLGrammar{}, map[string]any{"use_upsert_alias": alias}, "")
		b.BeforeQuery(func(q *Builder) { q.From("users") })
		if _, err := b.Upsert(bg, []map[string]any{{"email": "foo"}}, []string{"id"}, nil); err != nil {
			t.Fatal(err)
		}
		eqCall(t, f.last(t), want, "foo")
	}
}

// Source: DatabaseQueryBuilderTest::testDeleteMethod (MySQL part)
func TestMySQLDeleteWithOrderAndLimit(t *testing.T) {
	b := my()
	if _, err := b.From("users").Where("email", "=", "foo").OrderBy("id").Limit(1).Delete(bg); err != nil {
		t.Fatal(err)
	}
	eqCall(t, fake(b).last(t), "delete from `users` where `email` = ? order by `id` asc limit 1", "foo")
}

// Source: DatabaseQueryBuilderTest::testDeleteWithJoinMethod (MySQL parts)
func TestMySQLDeleteWithJoins(t *testing.T) {
	b := my()
	if _, err := b.From("users").Join("contacts", "users.id", "=", "contacts.id").Where("email", "=", "foo").Delete(bg); err != nil {
		t.Fatal(err)
	}
	eqCall(t, fake(b).last(t), "delete `users` from `users` inner join `contacts` on `users`.`id` = `contacts`.`id` where `email` = ?", "foo")

	b = my()
	if _, err := b.From("users AS a").Join("users AS b", "a.id", "=", "b.user_id").Where("email", "=", "foo").Delete(bg); err != nil {
		t.Fatal(err)
	}
	eqCall(t, fake(b).last(t), "delete `a` from `users` as `a` inner join `users` as `b` on `a`.`id` = `b`.`user_id` where `email` = ?", "foo")

	b = my()
	if _, err := b.From("users").Join("contacts", "users.id", "=", "contacts.id").Delete(bg, 1); err != nil {
		t.Fatal(err)
	}
	eqCall(t, fake(b).last(t), "delete `users` from `users` inner join `contacts` on `users`.`id` = `contacts`.`id` where `users`.`id` = ?", 1)

	// Order and limit are kept for platforms that accept them (PlanetScale).
	// Without a where clause the source leaves a double space, as here.
	b = my()
	if _, err := b.From("users").Join("contacts", "users.id", "=", "contacts.id").OrderBy("users.id").Limit(1).Delete(bg); err != nil {
		t.Fatal(err)
	}
	eqCall(t, fake(b).last(t), "delete `users` from `users` inner join `contacts` on `users`.`id` = `contacts`.`id`  order by `users`.`id` asc limit 1")
}

// Source: DatabaseQueryBuilderTest::testMySqlUpdateWrappingJson, testMySqlUpdateWrappingNestedJson
func TestMySQLUpdateWrappingJSON(t *testing.T) {
	myUpdated(t, my().From("users").Where("active", "=", 1), map[string]any{"name->first_name": "John", "name->last_name": "Doe"},
		"update `users` set `name` = json_set(`name`, '$.\"first_name\"', ?), `name` = json_set(`name`, '$.\"last_name\"', ?) where `active` = ?", "John", "Doe", 1)
	myUpdated(t, my().From("users").Where("active", "=", 1), map[string]any{"meta->name->first_name": "John", "meta->name->last_name": "Doe"},
		"update `users` set `meta` = json_set(`meta`, '$.\"name\".\"first_name\"', ?), `meta` = json_set(`meta`, '$.\"name\".\"last_name\"', ?) where `active` = ?", "John", "Doe", 1)
}

// Source: DatabaseQueryBuilderTest::testMySqlUpdateWrappingJsonArray, testMariaDbUpdateWrappingJsonArray
func TestMySQLUpdateWrappingJSONArray(t *testing.T) {
	created := time.Date(2019, 8, 6, 0, 0, 0, 0, time.UTC)
	b := my().From("users").Where("active", 1)
	if _, err := b.UpdatePairs(bg,
		Pair{"options", map[string]any{"2fa": false, "presets": []string{"laravel", "vue"}}},
		Pair{"meta->tags", []string{"white", "large"}},
		Pair{"group_id", Raw("45")},
		Pair{"created_at", created},
	); err != nil {
		t.Fatal(err)
	}
	eqCall(t, fake(b).last(t), "update `users` set `options` = ?, `meta` = json_set(`meta`, '$.\"tags\"', cast(? as json)), `group_id` = 45, `created_at` = ? where `active` = ?",
		`{"2fa":false,"presets":["laravel","vue"]}`, `["white","large"]`, created, 1)

	myUpdated(t, myMaria().From("users").Where("active", 1), map[string]any{"meta->tags": []string{"white", "large"}},
		"update `users` set `meta` = json_set(`meta`, '$.\"tags\"', json_query(?, '$')) where `active` = ?", `["white","large"]`, 1)
}

// Source: DatabaseQueryBuilderTest::testMySqlUpdateWrappingJsonPathArrayIndex
func TestMySQLUpdateWrappingJSONPathArrayIndex(t *testing.T) {
	b := my().From("users").Where("active", 1)
	if _, err := b.UpdatePairs(bg, Pair{"options->[1]->2fa", false}, Pair{"meta->tags[0][2]", "large"}); err != nil {
		t.Fatal(err)
	}
	eqCall(t, fake(b).last(t), "update `users` set `options` = json_set(`options`, '$[1].\"2fa\"', false), `meta` = json_set(`meta`, '$.\"tags\"[0][2]', ?) where `active` = ?", "large", 1)
}

// Source: DatabaseQueryBuilderTest::testMySqlUpdateWithJsonPreparesBindingsCorrectly
func TestMySQLUpdateWithJSONPreparesBindings(t *testing.T) {
	b := my().From("users").Where("id", "=", 0)
	if _, err := b.UpdatePairs(bg, Pair{"options->enable", false}, Pair{"updated_at", "2015-05-26 22:02:06"}); err != nil {
		t.Fatal(err)
	}
	eqCall(t, fake(b).last(t), "update `users` set `options` = json_set(`options`, '$.\"enable\"', false), `updated_at` = ? where `id` = ?", "2015-05-26 22:02:06", 0)

	b = my().From("users").Where("id", "=", 0)
	if _, err := b.UpdatePairs(bg, Pair{"options->size", 45}, Pair{"updated_at", "2015-05-26 22:02:06"}); err != nil {
		t.Fatal(err)
	}
	eqCall(t, fake(b).last(t), "update `users` set `options` = json_set(`options`, '$.\"size\"', ?), `updated_at` = ? where `id` = ?", 45, "2015-05-26 22:02:06", 0)

	myUpdated(t, my().From("users"), map[string]any{"options->size": nil}, "update `users` set `options` = json_set(`options`, '$.\"size\"', ?)", nil)
	myUpdated(t, my().From("users"), map[string]any{"options->size": Raw("45")}, "update `users` set `options` = json_set(`options`, '$.\"size\"', 45)")
	myUpdated(t, my().From("users"), map[string]any{"options->on": true}, "update `users` set `options` = json_set(`options`, '$.\"on\"', true)")
}

// Source: DatabaseQueryBuilderTest::testMySqlWrappingJsonWithString, testMySqlWrappingJsonWithInteger,
// testMySqlWrappingJsonWithDouble, testMySqlWrappingJsonWithBoolean,
// testMySqlWrappingJsonWithBooleanAndIntegerThatLooksLikeOne, testMySqlWrappingJson
func TestMySQLWrappingJSON(t *testing.T) {
	b := my().Select("*").From("users").Where("items->sku", "=", "foo-bar")
	eq(t, b, "select * from `users` where json_unquote(json_extract(`items`, '$.\"sku\"')) = ?", "foo-bar")
	if w := b.RawBindings()[BindingWhere]; len(w) != 1 || w[0] != "foo-bar" {
		t.Fatalf("where bindings = %v", w)
	}
	eq(t, my().Select("*").From("users").Where("items->price", "=", 1), "select * from `users` where json_unquote(json_extract(`items`, '$.\"price\"')) = ?")
	eq(t, my().Select("*").From("users").Where("items->price", "=", 1.5), "select * from `users` where json_unquote(json_extract(`items`, '$.\"price\"')) = ?")
	eq(t, my().Select("*").From("users").Where("items->available", "=", true), "select * from `users` where json_extract(`items`, '$.\"available\"') = true")
	eq(t, my().Select("*").From("users").Where(Raw("items->'$.available'"), "=", true), "select * from `users` where items->'$.available' = true")
	eq(t, my().Select("*").From("users").Where("items->available", "=", true).Where("items->active", "=", false).Where("items->number_available", "=", 0),
		"select * from `users` where json_extract(`items`, '$.\"available\"') = true and json_extract(`items`, '$.\"active\"') = false and json_unquote(json_extract(`items`, '$.\"number_available\"')) = ?")

	eq(t, my().Select("*").From("users").WhereRaw(`items->'$."price"' = 1`), "select * from `users` where items->'$.\"price\"' = 1")
	eq(t, my().Select("items->price").From("users").Where("users.items->price", "=", 1).OrderBy("items->price"),
		"select json_unquote(json_extract(`items`, '$.\"price\"')) from `users` where json_unquote(json_extract(`users`.`items`, '$.\"price\"')) = ? order by json_unquote(json_extract(`items`, '$.\"price\"')) asc")
	eq(t, my().Select("*").From("users").Where("items->price->in_usd", "=", 1), "select * from `users` where json_unquote(json_extract(`items`, '$.\"price\".\"in_usd\"')) = ?")
	eq(t, my().Select("*").From("users").Where("items->price->in_usd", "=", 1).Where("items->age", "=", 2),
		"select * from `users` where json_unquote(json_extract(`items`, '$.\"price\".\"in_usd\"')) = ? and json_unquote(json_extract(`items`, '$.\"age\"')) = ?")

	// MariaDB reads JSON with json_value.
	eq(t, myMaria().Select("*").From("users").Where("items->sku", "=", "foo-bar"), "select * from `users` where json_value(`items`, '$.\"sku\"') = ?", "foo-bar")
	eq(t, myMaria().Select("*").From("users").Where("items->available", "=", true), "select * from `users` where json_extract(`items`, '$.\"available\"') = true")
}

// Source: DatabaseQueryBuilderTest::testJsonPathEscaping
func TestMySQLJSONPathEscaping(t *testing.T) {
	const want = "select json_unquote(json_extract(`json`, '$.\"''))#\"'))"
	for _, col := range []string{`json->'))#`, `json->\'))#`, `json->\\'))#`, `json->\\\'))#`} {
		eq(t, my().Select(col), want)
	}
}

// Source: DatabaseQueryBuilderTest::testMySqlSoundsLikeOperator
func TestMySQLSoundsLikeOperator(t *testing.T) {
	eq(t, my().Select("*").From("users").Where("name", "sounds like", "John Doe"), "select * from `users` where `name` sounds like ?", "John Doe")
}

// Source: DatabaseQueryBuilderTest::testMySqlLock, testSelectWithLockUsesWritePdo
func TestMySQLLock(t *testing.T) {
	eq(t, my().Select("*").From("foo").Where("bar", "=", "baz").Lock(true), "select * from `foo` where `bar` = ? for update", "baz")
	eq(t, my().Select("*").From("foo").Where("bar", "=", "baz").Lock(false), "select * from `foo` where `bar` = ? lock in share mode", "baz")
	eq(t, my().Select("*").From("foo").Where("bar", "=", "baz").Lock("lock in share mode"), "select * from `foo` where `bar` = ? lock in share mode", "baz")
	eq(t, my().Select("*").From("foo").Where("bar", "=", "baz").LockForNoKeyUpdate(), "select * from `foo` where `bar` = ? for update", "baz")
	eq(t, my().Select("*").From("foo").LockForUpdate(), "select * from `foo` for update")
	eq(t, my().Select("*").From("foo").SharedLock(), "select * from `foo` lock in share mode")

	for _, lock := range []any{true, false} {
		b := myProc()
		if _, err := b.Select("*").From("foo").Where("bar", "=", "baz").Lock(lock).Get(bg); err != nil {
			t.Fatal(err)
		}
		if !fake(b).last(t).write {
			t.Fatalf("lock(%v) must read from the write connection", lock)
		}
	}
}

// Source: DatabaseQueryBuilderTest::testWhereJsonContainsMySql, testWhereJsonDoesntContainMySql
func TestMySQLWhereJSONContains(t *testing.T) {
	eq(t, my().Select("*").From("users").WhereJSONContains("options", []string{"en"}), "select * from `users` where json_contains(`options`, ?)", `["en"]`)
	eq(t, my().Select("*").From("users").WhereJSONContains("users.options->languages", []string{"en"}),
		"select * from `users` where json_contains(`users`.`options`, ?, '$.\"languages\"')", `["en"]`)
	eq(t, my().Select("*").From("users").Where("id", "=", 1).OrWhereJSONContains("options->languages", Raw(`'["en"]'`)),
		"select * from `users` where `id` = ? or json_contains(`options`, '[\"en\"]', '$.\"languages\"')", 1)
	eq(t, my().Select("*").From("users").WhereJSONDoesntContain("options->languages", []string{"en"}),
		"select * from `users` where not json_contains(`options`, ?, '$.\"languages\"')", `["en"]`)
	eq(t, my().Select("*").From("users").Where("id", "=", 1).OrWhereJSONDoesntContain("options->languages", Raw(`'["en"]'`)),
		"select * from `users` where `id` = ? or not json_contains(`options`, '[\"en\"]', '$.\"languages\"')", 1)
}

// Source: DatabaseQueryBuilderTest::testWhereJsonOverlapsMySql, testWhereJsonDoesntOverlapMySql
func TestMySQLWhereJSONOverlaps(t *testing.T) {
	eq(t, my().Select("*").From("users").WhereJSONOverlaps("options", []string{"en", "fr"}), "select * from `users` where json_overlaps(`options`, ?)", `["en","fr"]`)
	eq(t, my().Select("*").From("users").WhereJSONOverlaps("users.options->languages", []string{"en", "fr"}),
		"select * from `users` where json_overlaps(json_extract(`users`.`options`, '$.\"languages\"'), ?)", `["en","fr"]`)
	eq(t, my().Select("*").From("users").Where("id", "=", 1).OrWhereJSONOverlaps("options->languages", Raw(`'["en", "fr"]'`)),
		"select * from `users` where `id` = ? or json_overlaps(json_extract(`options`, '$.\"languages\"'), '[\"en\", \"fr\"]')", 1)
	eq(t, my().Select("*").From("users").WhereJSONDoesntOverlap("options->languages", []string{"en", "fr"}),
		"select * from `users` where not json_overlaps(json_extract(`options`, '$.\"languages\"'), ?)", `["en","fr"]`)
	eq(t, my().Select("*").From("users").Where("id", "=", 1).OrWhereJSONDoesntOverlap("options->languages", Raw(`'["en", "fr"]'`)),
		"select * from `users` where `id` = ? or not json_overlaps(json_extract(`options`, '$.\"languages\"'), '[\"en\", \"fr\"]')", 1)
}

// Source: DatabaseQueryBuilderTest::testWhereJsonContainsKeyMySql, testWhereJsonDoesntContainKeyMySql
func TestMySQLWhereJSONContainsKey(t *testing.T) {
	eqNoBind(t, my().Select("*").From("users").WhereJSONContainsKey("users.options->languages"),
		"select * from `users` where ifnull(json_contains_path(`users`.`options`, 'one', '$.\"languages\"'), 0)")
	eqNoBind(t, my().Select("*").From("users").WhereJSONContainsKey("options->language->primary"),
		"select * from `users` where ifnull(json_contains_path(`options`, 'one', '$.\"language\".\"primary\"'), 0)")
	eq(t, my().Select("*").From("users").Where("id", "=", 1).OrWhereJSONContainsKey("options->languages"),
		"select * from `users` where `id` = ? or ifnull(json_contains_path(`options`, 'one', '$.\"languages\"'), 0)")
	eqNoBind(t, my().Select("*").From("users").WhereJSONContainsKey("options->languages[0][1]"),
		"select * from `users` where ifnull(json_contains_path(`options`, 'one', '$.\"languages\"[0][1]'), 0)")
	eqNoBind(t, my().Select("*").From("users").WhereJSONDoesntContainKey("options->languages"),
		"select * from `users` where not ifnull(json_contains_path(`options`, 'one', '$.\"languages\"'), 0)")
	eq(t, my().Select("*").From("users").Where("id", "=", 1).OrWhereJSONDoesntContainKey("options->languages"),
		"select * from `users` where `id` = ? or not ifnull(json_contains_path(`options`, 'one', '$.\"languages\"'), 0)")
	eqNoBind(t, my().Select("*").From("users").WhereJSONDoesntContainKey("options->languages[0][1]"),
		"select * from `users` where not ifnull(json_contains_path(`options`, 'one', '$.\"languages\"[0][1]'), 0)")
}

// Source: DatabaseQueryBuilderTest::testWhereJsonLengthMySql
func TestMySQLWhereJSONLength(t *testing.T) {
	eq(t, my().Select("*").From("users").WhereJSONLength("options", 0), "select * from `users` where json_length(`options`) = ?", int64(0))
	eq(t, my().Select("*").From("users").WhereJSONLength("users.options->languages", ">", 0),
		"select * from `users` where json_length(`users`.`options`, '$.\"languages\"') > ?", int64(0))
	eq(t, my().Select("*").From("users").Where("id", "=", 1).OrWhereJSONLength("options->languages", Raw("0")),
		"select * from `users` where `id` = ? or json_length(`options`, '$.\"languages\"') = 0", 1)
	eq(t, my().Select("*").From("users").Where("id", "=", 1).OrWhereJSONLength("options->languages", ">", Raw("0")),
		"select * from `users` where `id` = ? or json_length(`options`, '$.\"languages\"') > 0", 1)
}

// Source: DatabaseQueryBuilderTest::testFromSubWithoutAlias (MySQL part)
func TestMySQLFromSubWithoutAlias(t *testing.T) {
	eq(t, my().SelectRaw("1").From(my().SelectRaw("1 as a")), "select 1 from (select 1 as a) as ``")
}

// Source: DatabaseQueryBuilderTest::testUseIndexMySql, testForceIndexMySql, testIgnoreIndexMySql
func TestMySQLIndexHints(t *testing.T) {
	eq(t, my().Select("foo").From("users").UseIndex("test_index"), "select `foo` from `users` use index (test_index)")
	eq(t, my().Select("foo").From("users").ForceIndex("test_index"), "select `foo` from `users` force index (test_index)")
	eq(t, my().Select("foo").From("users").IgnoreIndex("test_index"), "select `foo` from `users` ignore index (test_index)")
	eq(t, my().Select("foo").From("users").UseIndex("a, b$"), "select `foo` from `users` use index (a, b$)")
	sqlErr(t, my().Select("foo").From("users").UseIndex("a; drop table users"), "index name contains invalid characters")
}

// Source: DatabaseQueryBuilderTest::testWhereVectorSimilarToOnMariaDb, testWhereVectorDistanceLessThanOnMariaDb,
// testOrderByVectorDistanceOnMariaDb, testSelectVectorDistanceOnMariaDb,
// testWhereVectorSimilarToThrowsOnUnsupportedGrammar
func TestMariaDBVectors(t *testing.T) {
	v := []float64{1, 2, 3}
	eq(t, myMaria().Select("*").From("documents").WhereVectorSimilarTo("embedding", v, 0.4, true).Limit(10),
		"select * from `documents` where vec_distance_cosine(`embedding`, vec_fromtext(?)) <= ? order by vec_distance_cosine(`embedding`, vec_fromtext(?)) asc limit 10",
		"[1,2,3]", 0.6, "[1,2,3]")
	eq(t, myMaria().Select("*").From("documents").WhereVectorDistanceLessThan("embedding", v, 0.5),
		"select * from `documents` where vec_distance_cosine(`embedding`, vec_fromtext(?)) <= ?", "[1,2,3]", 0.5)
	eq(t, myMaria().Select("*").From("documents").OrderByVectorDistance("embedding", v),
		"select * from `documents` order by vec_distance_cosine(`embedding`, vec_fromtext(?)) asc", "[1,2,3]")
	eq(t, myMaria().From("documents").SelectVectorDistance("embedding", v),
		"select vec_distance_cosine(`embedding`, vec_fromtext(?)) as `embedding_distance` from `documents`", "[1,2,3]")

	b := my().Select("*").From("documents").WhereVectorSimilarTo("embedding", v, 0.4, true)
	if !errors.Is(b.Err(), ErrVectorsUnsupported) {
		t.Fatalf("err = %v", b.Err())
	}
}

// Source: DatabaseMySqlQueryGrammarTest::testToRawSql, DatabaseMariaDbQueryGrammarTest::testToRawSql
func TestMySQLSubstituteBindingsIntoRawSQL(t *testing.T) {
	for _, g := range []Grammar{MySQLGrammar{}, MariaDBGrammar{}} {
		c := NewCompiler(g, "")
		got := g.SubstituteBindingsIntoRawSQL(c, `select * from "users" where 'Hello\'World?' IS NOT NULL AND "email" = ?`, []any{"foo"})
		if want := `select * from "users" where 'Hello\'World?' IS NOT NULL AND "email" = 'foo'`; got != want || c.Err() != nil {
			t.Fatalf("got %s (%v)", got, c.Err())
		}
	}
}

// Go-specific: MySQL's quoting of raw values.
func TestMySQLEscape(t *testing.T) {
	g := MySQLGrammar{}
	cases := []struct {
		in     any
		binary bool
		want   string
	}{
		{"O'Reilly \"x\" \\ \n\r\x1a", false, `'O\'Reilly \"x\" \\ \n\r\Z'`},
		{true, false, "1"},
		{false, false, "0"},
		{nil, false, "null"},
		{42, false, "42"},
		{Raw("NOW()"), false, "NOW()"},
		{[]byte{0xde, 0xad}, true, "x'dead'"},
		{"ab", true, "x'6162'"},
		{stringer("st"), false, "'st'"},
	}
	for _, tc := range cases {
		got, err := g.Escape(tc.in, tc.binary)
		if err != nil || got != tc.want {
			t.Errorf("Escape(%#v) = %q %v, want %q", tc.in, got, err, tc.want)
		}
	}
	if _, err := g.Escape("a\x00b", false); err == nil {
		t.Error("null bytes must not be escaped as strings")
	}
	got, err := my().Select("*").From("users").Where("name", "O'Reilly").ToRawSQL()
	if err != nil || got != "select * from `users` where `name` = 'O\\'Reilly'" {
		t.Fatalf("ToRawSQL = %s %v", got, err)
	}
}

// Source: DatabaseMySqlQueryGrammarTest::testTimeout, testTimeoutWithDistinct, testTimeoutWithAggregate,
// testTimeoutNullRemovesTimeout, testTimeoutThrowsExceptionForNegativeValue
func TestMySQLTimeout(t *testing.T) {
	eq(t, my().Select("*").From("users").Where("email", "like", "%test%").Timeout(60),
		"select /*+ MAX_EXECUTION_TIME(60000) */ * from `users` where `email` like ?")
	eq(t, my().Distinct().Select("*").From("users").Timeout(30), "select /*+ MAX_EXECUTION_TIME(30000) */ distinct * from `users`")
	b := my().From("users").Timeout(10)
	if _, err := b.Count(bg); err != nil {
		t.Fatal(err)
	}
	eqCall(t, fake(b).last(t), "select /*+ MAX_EXECUTION_TIME(10000) */ count(*) as `aggregate` from `users`")
	eq(t, my().Select("*").From("users").Timeout(60).Timeout(0), "select * from `users`")
	sqlErr(t, my().Select("*").From("users").Timeout(-1), "timeout must be greater than zero")
	// A union wrapped in parentheses does not start with select.
	b = my().From("users").Timeout(5)
	b.Union(my().From("dogs"))
	eq(t, b, "(select * from `users`) union (select * from `dogs`)")
}

// Go-specific: the group limit, with window functions and, before MySQL
// 8.0.11, with user variables.
func TestMySQLGroupLimit(t *testing.T) {
	eq(t, my().From("posts").GroupLimit(2, "user_id").OrderBy("id"),
		"select * from (select *, row_number() over (partition by `user_id` order by `id` asc) as `laravel_row` from `posts`) as `laravel_table` where `laravel_row` <= 2 order by `laravel_row`")

	b, _ := myWith(MySQLGrammar{}, nil, "5.7.44-log")
	b.From("posts").GroupLimit(2, "posts.user_id").OrderBy("id").Offset(1)
	eq(t, b, "select `laravel_table`.*, @laravel_row := if(@laravel_group = `user_id`, @laravel_row + 1, 1) as `laravel_row`, @laravel_group := `user_id` "+
		"from (select @laravel_row := 0, @laravel_group := 0) as `laravel_vars`, (select * from `posts` order by `posts`.`user_id` asc, `id` asc) as `laravel_table` "+
		"having `laravel_row` <= 3 and `laravel_row` > 1 order by `laravel_row`")
	// Compiling twice gives the same SQL.
	eq(t, b, "select `laravel_table`.*, @laravel_row := if(@laravel_group = `user_id`, @laravel_row + 1, 1) as `laravel_row`, @laravel_group := `user_id` "+
		"from (select @laravel_row := 0, @laravel_group := 0) as `laravel_vars`, (select * from `posts` order by `posts`.`user_id` asc, `id` asc) as `laravel_table` "+
		"having `laravel_row` <= 3 and `laravel_row` > 1 order by `laravel_row`")

	for _, v := range []string{"8.0.11", "8.4.3", "10.11.2-MariaDB", "5.5.5-10.6.0-MariaDB"} {
		b, _ := myWith(MySQLGrammar{}, nil, v)
		eq(t, b.From("posts").GroupLimit(2, "user_id"),
			"select * from (select *, row_number() over (partition by `user_id`) as `laravel_row` from `posts`) as `laravel_table` where `laravel_row` <= 2 order by `laravel_row`")
	}
	b, _ = myWith(MariaDBGrammar{}, nil, "5.7.0")
	eq(t, b.From("posts").GroupLimit(2, "user_id"),
		"select * from (select *, row_number() over (partition by `user_id`) as `laravel_row` from `posts`) as `laravel_table` where `laravel_row` <= 2 order by `laravel_row`")
}

func TestMySQLCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"8.0.11", "8.0.11", 0}, {"8.0.10", "8.0.11", -1}, {"8.0.34-0ubuntu", "8.0.11", 1},
		{"5.7", "8.0.11", -1}, {"9", "8.0.11", 1}, {"", "8.0.11", -1}, {"8.0", "8.0.0", 0},
	}
	for _, tc := range cases {
		if got := compareVersions(tc.a, tc.b); got != tc.want {
			t.Errorf("compareVersions(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

// Go-specific: the remaining grammar statements.
func TestMySQLStatements(t *testing.T) {
	if got := (MySQLGrammar{}).CompileThreadCount(); got != "select variable_value as `Value` from performance_schema.session_status where variable_name = 'threads_connected'" {
		t.Errorf("mysql thread count = %s", got)
	}
	if got := (MariaDBGrammar{}).CompileThreadCount(); got != "select variable_value as `Value` from information_schema.global_status where variable_name = 'THREADS_CONNECTED'" {
		t.Errorf("mariadb thread count = %s", got)
	}
	b := my().From("users")
	if err := b.Truncate(bg); err != nil {
		t.Fatal(err)
	}
	eqCall(t, fake(b).last(t), "truncate table `users`")
	for _, d := range []string{"mysql", "mariadb"} {
		if _, ok := GrammarFor(d); !ok {
			t.Errorf("no grammar registered for %s", d)
		}
	}
	if !isNumeric("-1.5E+3") || isNumeric("1e") || isNumeric(".") || isNumeric("0x1A") || isNumeric("1 2") {
		t.Error("isNumeric")
	}
	if isJSONArrayValue("s") || isJSONArrayValue([]byte("x")) || !isJSONArrayValue([]int{1}) || !isJSONArrayValue(map[string]any{}) {
		t.Error("isJSONArrayValue")
	}
}

// Source: DatabaseMySqlProcessorTest::testProcessColumns, DatabaseMariaDbProcessorTest::testProcessColumns
func TestMySQLProcessColumns(t *testing.T) {
	records := []database.Record{
		rec("name", "id", "type_name", "bigint", "type", "bigint", "collation", "collate", "nullable", "YES", "default", "", "extra", "auto_increment", "comment", "bar", "expression", nil),
		rec("name", "name", "type_name", "varchar", "type", "varchar(100)", "collation", "collate", "nullable", "NO", "default", "foo", "extra", "", "comment", "", "expression", nil),
		rec("name", "email", "type_name", "varchar", "type", "varchar(100)", "collation", "collate", "nullable", "YES", "default", "NULL", "extra", "on update CURRENT_TIMESTAMP", "comment", "NULL", "expression", nil),
		rec("name", "total", "type_name", "int", "type", "int", "collation", nil, "nullable", "NO", "default", nil, "extra", "STORED GENERATED", "comment", nil, "expression", "a + b"),
		rec("name", "half", "type_name", "int", "type", "int", "collation", nil, "nullable", "NO", "default", nil, "extra", "VIRTUAL GENERATED", "comment", nil, "expression", "a / 2"),
	}
	for _, p := range []Processor{MySQLProcessor{}, MariaDBProcessor{}} {
		got := p.ProcessColumns(records)
		if c := got[0]; c.Name != "id" || !c.Nullable || c.Default == nil || *c.Default != "" || !c.AutoIncrement || c.Comment == nil || *c.Comment != "bar" || c.Generation != nil || *c.Collation != "collate" {
			t.Errorf("id = %+v", c)
		}
		if c := got[1]; c.Nullable || *c.Default != "foo" || c.AutoIncrement || c.Comment != nil || c.Type != "varchar(100)" {
			t.Errorf("name = %+v", c)
		}
		if c := got[2]; !c.Nullable || *c.Default != "NULL" || c.AutoIncrement || *c.Comment != "NULL" {
			t.Errorf("email = %+v", c)
		}
		if g := got[3].Generation; g == nil || g.Type != "stored" || *g.Expression != "a + b" || got[3].Collation != nil {
			t.Errorf("total = %+v", got[3])
		}
		if g := got[4].Generation; g == nil || g.Type != "virtual" || *g.Expression != "a / 2" {
			t.Errorf("half = %+v", got[4])
		}
	}
}

// Go-specific: the MySQL index and foreign key listings.
func TestMySQLProcessIndexesAndForeignKeys(t *testing.T) {
	idx := MySQLProcessor{}.ProcessIndexes([]database.Record{
		rec("name", "PRIMARY", "columns", "id", "type", "BTREE", "unique", int64(1)),
		rec("name", "users_email_name", "columns", "email,name", "type", "BTREE", "unique", int64(0)),
		rec("name", "empty", "columns", nil, "type", "FULLTEXT", "unique", "0"),
	})
	if i := idx[0]; i.Name != "primary" || !i.Primary || !i.Unique || i.Type != "btree" || len(i.Columns) != 1 {
		t.Errorf("primary = %+v", i)
	}
	if i := idx[1]; i.Primary || i.Unique || len(i.Columns) != 2 || i.Columns[1] != "name" {
		t.Errorf("index = %+v", i)
	}
	if i := idx[2]; len(i.Columns) != 0 || i.Type != "fulltext" {
		t.Errorf("empty = %+v", i)
	}
	fks := MariaDBProcessor{}.ProcessForeignKeys([]database.Record{
		rec("name", "posts_user_id_foreign", "columns", "user_id", "foreign_schema", "golara", "foreign_table", "users",
			"foreign_columns", "id", "on_update", "NO ACTION", "on_delete", "CASCADE"),
	})
	if f := fks[0]; f.Name != "posts_user_id_foreign" || f.Columns[0] != "user_id" || f.ForeignTable != "users" || f.OnUpdate != "no action" || f.OnDelete != "cascade" {
		t.Errorf("fk = %+v", f)
	}
}
