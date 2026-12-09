package query

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/database"
)

func returns(b *Builder, recs ...database.Record) *fakeConn {
	f := fake(b)
	f.selectFn = func(string, []any) []database.Record { return recs }
	return f
}

// Source: DatabaseQueryBuilderTest::testJoinsWithSubqueryCondition
func TestJoinsWithSubqueryCondition(t *testing.T) {
	b := base().Select("*").From("users").LeftJoin("contacts", func(j *JoinClause) {
		j.On("users.id", "contacts.id").WhereIn("contact_type_id", func(q *Builder) {
			q.Select("id").From("contact_types").Where("category_id", "1").WhereNull("deleted_at")
		})
	})
	eq(t, b, `select * from "users" left join "contacts" on "users"."id" = "contacts"."id" and "contact_type_id" in (select "id" from "contact_types" where "category_id" = ? and "deleted_at" is null)`, "1")
	b = base().Select("*").From("users").LeftJoin("contacts", func(j *JoinClause) {
		j.On("users.id", "contacts.id").WhereExists(func(q *Builder) {
			q.SelectRaw("1").From("contact_types").WhereRaw("contact_types.id = contacts.contact_type_id").Where("category_id", "1").WhereNull("deleted_at")
		})
	})
	eq(t, b, `select * from "users" left join "contacts" on "users"."id" = "contacts"."id" and exists (select 1 from "contact_types" where contact_types.id = contacts.contact_type_id and "category_id" = ? and "deleted_at" is null)`, "1")
}

// Source: DatabaseQueryBuilderTest::testJoinsWithAdvancedSubqueryCondition
func TestJoinsWithAdvancedSubqueryCondition(t *testing.T) {
	b := base().Select("*").From("users").LeftJoin("contacts", func(j *JoinClause) {
		j.On("users.id", "contacts.id").WhereExists(func(q *Builder) {
			q.SelectRaw("1").From("contact_types").WhereRaw("contact_types.id = contacts.contact_type_id").
				Where("category_id", "1").WhereNull("deleted_at").
				WhereIn("level_id", func(q *Builder) { q.Select("id").From("levels").Where("is_active", true) })
		})
	})
	eq(t, b, `select * from "users" left join "contacts" on "users"."id" = "contacts"."id" and exists (select 1 from "contact_types" where contact_types.id = contacts.contact_type_id and "category_id" = ? and "deleted_at" is null and "level_id" in (select "id" from "levels" where "is_active" = ?))`, "1", true)
}

// Source: DatabaseQueryBuilderTest::testJoinsWithNestedJoins
func TestJoinsWithNestedJoins(t *testing.T) {
	b := base().Select("users.id", "contacts.id", "contact_types.id").From("users").LeftJoin("contacts", func(j *JoinClause) {
		j.On("users.id", "contacts.id").Join("contact_types", "contacts.contact_type_id", "=", "contact_types.id")
	})
	eq(t, b, `select "users"."id", "contacts"."id", "contact_types"."id" from "users" left join ("contacts" inner join "contact_types" on "contacts"."contact_type_id" = "contact_types"."id") on "users"."id" = "contacts"."id"`)
}

// Source: DatabaseQueryBuilderTest::testJoinsWithMultipleNestedJoins
func TestJoinsWithMultipleNestedJoins(t *testing.T) {
	b := base().Select("users.id", "contacts.id", "contact_types.id", "countries.id", "planets.id").From("users").LeftJoin("contacts", func(j *JoinClause) {
		j.On("users.id", "contacts.id").
			Join("contact_types", "contacts.contact_type_id", "=", "contact_types.id").
			LeftJoin("countries", func(q *JoinClause) {
				q.On("contacts.country", "=", "countries.country").Join("planets", func(q *JoinClause) {
					q.On("countries.planet_id", "=", "planet.id").Where("planet.is_settled", "=", 1).Where("planet.population", ">=", 10000)
				})
			})
	})
	eq(t, b, `select "users"."id", "contacts"."id", "contact_types"."id", "countries"."id", "planets"."id" from "users" left join ("contacts" inner join "contact_types" on "contacts"."contact_type_id" = "contact_types"."id" left join ("countries" inner join "planets" on "countries"."planet_id" = "planet"."id" and "planet"."is_settled" = ? and "planet"."population" >= ?) on "contacts"."country" = "countries"."country") on "users"."id" = "contacts"."id"`, 1, 10000)
}

// Source: DatabaseQueryBuilderTest::testJoinsWithNestedJoinWithAdvancedSubqueryCondition
func TestJoinsWithNestedJoinWithAdvancedSubqueryCondition(t *testing.T) {
	b := base().Select("users.id", "contacts.id", "contact_types.id").From("users").LeftJoin("contacts", func(j *JoinClause) {
		j.On("users.id", "contacts.id").
			Join("contact_types", "contacts.contact_type_id", "=", "contact_types.id").
			WhereExists(func(q *Builder) {
				q.Select("*").From("countries").WhereColumn("contacts.country", "=", "countries.country").
					Join("planets", func(q *JoinClause) { q.On("countries.planet_id", "=", "planet.id").Where("planet.is_settled", "=", 1) }).
					Where("planet.population", ">=", 10000)
			})
	})
	eq(t, b, `select "users"."id", "contacts"."id", "contact_types"."id" from "users" left join ("contacts" inner join "contact_types" on "contacts"."contact_type_id" = "contact_types"."id") on "users"."id" = "contacts"."id" and exists (select * from "countries" inner join "planets" on "countries"."planet_id" = "planet"."id" and "planet"."is_settled" = ? where "contacts"."country" = "countries"."country" and "planet"."population" >= ?)`, 1, 10000)
}

// Source: DatabaseQueryBuilderTest::testJoinWithNestedOnCondition
func TestJoinWithNestedOnCondition(t *testing.T) {
	b := base().Select("users.id").From("users").Join("contacts", func(j *JoinClause) {
		j.On("users.id", "contacts.id").AddNestedWhereQuery(base().Where("contacts.id", 1))
	})
	eq(t, b, `select "users"."id" from "users" inner join "contacts" on "users"."id" = "contacts"."id" and ("contacts"."id" = ?)`, 1)
}

// Source: DatabaseQueryBuilderTest::testJoinSub, testJoinSubWithPrefix, testLeftJoinSub, testRightJoinSub
func TestJoinSub(t *testing.T) {
	const want = `select * from "users" inner join (select * from "contacts") as "sub" on "users"."id" = "sub"."id"`
	eq(t, base().From("users").JoinSub(`select * from "contacts"`, "sub", "users.id", "=", "sub.id"), want)
	eq(t, base().From("users").JoinSub(func(q *Builder) { q.From("contacts") }, "sub", "users.id", "=", "sub.id"), want)
	eq(t, base().From("users").JoinSub(base().From("contacts"), "sub", "users.id", "=", "sub.id"), want)

	b := base().From("users").
		JoinSub(base().From("contacts").Where("name", "foo"), "sub1", "users.id", "=", 1, "inner", true).
		JoinSub(base().From("contacts").Where("name", "bar"), "sub2", "users.id", "=", "sub2.user_id")
	eq(t, b, `select * from "users" inner join (select * from "contacts" where "name" = ?) as "sub1" on "users"."id" = ? inner join (select * from "contacts" where "name" = ?) as "sub2" on "users"."id" = "sub2"."user_id"`)
	if got := b.RawBindings()[BindingJoin]; !reflect.DeepEqual(got, []any{"foo", 1, "bar"}) {
		t.Fatalf("join bindings = %v", got)
	}
	if base().From("users").JoinSub([]string{"foo"}, "sub", "users.id", "=", "sub.id").Err() == nil {
		t.Fatal("invalid subquery accepted")
	}

	eq(t, base("prefix_").From("users").JoinSub(`select * from "contacts"`, "sub", "users.id", "=", "sub.id"),
		`select * from "prefix_users" inner join (select * from "contacts") as "prefix_sub" on "prefix_users"."id" = "prefix_sub"."id"`)
	eq(t, base().From("users").LeftJoinSub(base().From("contacts"), "sub", "users.id", "=", "sub.id"),
		`select * from "users" left join (select * from "contacts") as "sub" on "users"."id" = "sub"."id"`)
	eq(t, base().From("users").RightJoinSub(base().From("contacts"), "sub", "users.id", "=", "sub.id"),
		`select * from "users" right join (select * from "contacts") as "sub" on "users"."id" = "sub"."id"`)
	for _, b := range []*Builder{
		base().From("users").LeftJoinSub([]string{"foo"}, "sub", "users.id", "=", "sub.id"),
		base().From("users").RightJoinSub([]string{"foo"}, "sub", "users.id", "=", "sub.id"),
		base().From("users").StraightJoinSub([]string{"foo"}, "sub", "users.id", "=", "sub.id"),
		base().From("users").LeftJoinLateral([]string{"foo"}, "sub"),
	} {
		if b.Err() == nil {
			t.Fatal("invalid subquery accepted")
		}
	}
}

// Source: DatabaseQueryBuilderTest::testStraightJoinNoSupport, testStraightJoinSubNoSupport
func TestStraightJoinNoSupport(t *testing.T) {
	sqlErr(t, base().Select("*").From("users").StraightJoin("contacts", "users.id", "contacts.id"), "does not support straight joins")
	sqlErr(t, base().From("users").StraightJoinSub(base().From("contacts"), "sub", "users.id", "=", "sub.id"), "does not support straight joins")
}

// Source: DatabaseQueryBuilderTest::testJoinLateralPostgres
func TestJoinLateralPostgres(t *testing.T) {
	b := pg().From("users").JoinLateral(func(q *Builder) { q.From("contacts").WhereColumn("contracts.user_id", "users.id") }, "sub")
	eq(t, b, `select * from "users" inner join lateral (select * from "contacts" where "contracts"."user_id" = "users"."id") as "sub" on true`)
	b = pg().From("users").LeftJoinLateral(pg().From("contacts").WhereColumn("contracts.user_id", "users.id"), "sub")
	eq(t, b, `select * from "users" left join lateral (select * from "contacts" where "contracts"."user_id" = "users"."id") as "sub" on true`)
}

// Source: DatabaseQueryBuilderTest::testRawExpressionsInSelect
func TestRawExpressionsInSelect(t *testing.T) {
	eq(t, base().Select(Raw("substr(foo, 6)")).From("users"), `select substr(foo, 6) from "users"`)
}

// Source: DatabaseQueryBuilderTest::testFindReturnsFirstResultByID
func TestFindReturnsFirstResultByID(t *testing.T) {
	b := base()
	f := returns(b, rec("foo", "bar"))
	r, ok, err := b.From("users").Find(bg, 1)
	if err != nil || !ok || r.Value("foo") != "bar" {
		t.Fatalf("Find = %v %v %v", r, ok, err)
	}
	eqCall(t, f.last(t), `select * from "users" where "id" = ? limit 1`, 1)
}

// Source: DatabaseQueryBuilderTest::testFirstMethodReturnsFirstResult, testFirstOrFailMethodReturnsFirstResult,
// testFirstOrFailMethodThrowsRecordNotFoundException
func TestFirst(t *testing.T) {
	b := base()
	f := returns(b, rec("foo", "bar"))
	r, ok, err := b.From("users").Where("id", "=", 1).First(bg)
	if err != nil || !ok || r.Value("foo") != "bar" {
		t.Fatalf("First = %v %v %v", r, ok, err)
	}
	eqCall(t, f.last(t), `select * from "users" where "id" = ? limit 1`, 1)

	b = base()
	returns(b, rec("foo", "bar"))
	if r, err := b.From("users").Where("id", "=", 1).FirstOrFail(bg); err != nil || r.Value("foo") != "bar" {
		t.Fatalf("FirstOrFail = %v %v", r, err)
	}

	b = base()
	_, err = b.From("users").Where("id", "=", 1).FirstOrFail(bg)
	if !errors.Is(err, ErrRecordNotFound) || !strings.Contains(err.Error(), "no record found for the given query") {
		t.Fatalf("FirstOrFail err = %v", err)
	}
	if _, ok, err := base().From("users").First(bg); ok || err != nil {
		t.Fatalf("First on empty = %v %v", ok, err)
	}
}

// Source: DatabaseQueryBuilderTest::testPluckMethodGetsCollectionOfColumnValues, testPluckAvoidsDuplicateColumnSelection
func TestPluck(t *testing.T) {
	b := base()
	returns(b, rec("foo", "bar"), rec("foo", "baz"))
	got, err := b.From("users").Where("id", "=", 1).Pluck(bg, "foo")
	if err != nil || !reflect.DeepEqual(got, []any{"bar", "baz"}) {
		t.Fatalf("Pluck = %v %v", got, err)
	}

	b = base()
	returns(b, rec("id", 1, "foo", "bar"), rec("id", 10, "foo", "baz"))
	m, err := b.From("users").Where("id", "=", 1).PluckMap(bg, "foo", "id")
	if err != nil || !reflect.DeepEqual(m, map[string]any{"1": "bar", "10": "baz"}) {
		t.Fatalf("PluckMap = %v %v", m, err)
	}

	b = base()
	f := returns(b, rec("foo", "bar"))
	m, err = b.From("users").Where("id", "=", 1).PluckMap(bg, "foo", "foo")
	if err != nil || !reflect.DeepEqual(m, map[string]any{"bar": "bar"}) {
		t.Fatalf("PluckMap = %v %v", m, err)
	}
	eqCall(t, f.last(t), `select "foo" from "users" where "id" = ?`, 1)
}

// Source: DatabaseQueryBuilderTest::testImplode
func TestImplode(t *testing.T) {
	for glue, want := range map[string]string{"": "barbaz", ",": "bar,baz"} {
		b := base()
		returns(b, rec("foo", "bar"), rec("foo", "baz"))
		got, err := b.From("users").Where("id", "=", 1).Implode(bg, "foo", glue)
		if err != nil || got != want {
			t.Fatalf("Implode(%q) = %q %v", glue, got, err)
		}
	}
}

// Source: DatabaseQueryBuilderTest::testValueMethodReturnsSingleColumn, testRawValueMethodReturnsSingleColumn
func TestValue(t *testing.T) {
	b := base()
	f := returns(b, rec("foo", "bar"))
	v, err := b.From("users").Where("id", "=", 1).Value(bg, "foo")
	if err != nil || v != "bar" {
		t.Fatalf("Value = %v %v", v, err)
	}
	eqCall(t, f.last(t), `select "foo" from "users" where "id" = ? limit 1`, 1)

	b = base()
	f = returns(b, rec(`UPPER("foo")`, "BAR"))
	v, err = b.From("users").Where("id", "=", 1).RawValue(bg, `UPPER("foo")`)
	if err != nil || v != "BAR" {
		t.Fatalf("RawValue = %v %v", v, err)
	}
	eqCall(t, f.last(t), `select UPPER("foo") from "users" where "id" = ? limit 1`, 1)
}

// Source: DatabaseQueryBuilderTest::testAggregateFunctions
func TestAggregateFunctions(t *testing.T) {
	b := base()
	f := returns(b, rec("aggregate", int64(1)))
	if n, err := b.From("users").Count(bg); err != nil || n != 1 {
		t.Fatalf("Count = %v %v", n, err)
	}
	eqCall(t, f.last(t), `select count(*) as "aggregate" from "users"`)

	b = base()
	f = returns(b, rec("exists", true))
	if ok, err := b.From("users").Exists(bg); err != nil || !ok {
		t.Fatalf("Exists = %v %v", ok, err)
	}
	eqCall(t, f.last(t), `select exists(select * from "users") as "exists"`)

	b = base()
	returns(b, rec("exists", int64(0)))
	if ok, err := b.From("users").DoesntExist(bg); err != nil || !ok {
		t.Fatalf("DoesntExist = %v %v", ok, err)
	}

	for name, fn := range map[string]func(*Builder) (any, error){
		"max": func(b *Builder) (any, error) { return b.Max(bg, "id") },
		"min": func(b *Builder) (any, error) { return b.Min(bg, "id") },
		"sum": func(b *Builder) (any, error) { return b.Sum(bg, "id") },
		"avg": func(b *Builder) (any, error) { return b.Avg(bg, "id") },
	} {
		b := base()
		f := returns(b, rec("aggregate", int64(1)))
		b.From("users")
		if v, err := fn(b); err != nil || v != int64(1) {
			t.Fatalf("%s = %v %v", name, v, err)
		}
		eqCall(t, f.last(t), `select `+name+`("id") as "aggregate" from "users"`)
	}
	b = base()
	f = returns(b, rec("aggregate", int64(1)))
	if _, err := b.From("users").Average(bg, "id"); err != nil {
		t.Fatal(err)
	}
	eqCall(t, f.last(t), `select avg("id") as "aggregate" from "users"`)
}

// Source: DatabaseQueryBuilderTest::testAggregateResetFollowedByGet
func TestAggregateResetFollowedByGet(t *testing.T) {
	b := base()
	f := fake(b)
	results := [][]database.Record{
		{rec("aggregate", int64(1))},
		{rec("aggregate", int64(2))},
		{rec("column1", "foo", "column2", "bar")},
	}
	f.selectFn = func(string, []any) []database.Record {
		r := results[0]
		results = results[1:]
		return r
	}
	b.From("users").Select("column1", "column2")
	if n, _ := b.Count(bg); n != 1 {
		t.Fatalf("count = %d", n)
	}
	if s, _ := b.Sum(bg, "id"); s != int64(2) {
		t.Fatalf("sum = %v", s)
	}
	got, err := b.Get(bg)
	if err != nil || len(got) != 1 || got[0].Value("column1") != "foo" {
		t.Fatalf("Get = %v %v", got, err)
	}
	want := []string{`select count(*) as "aggregate" from "users"`, `select sum("id") as "aggregate" from "users"`, `select "column1", "column2" from "users"`}
	for i, w := range want {
		if f.calls[i].sql != w {
			t.Fatalf("query %d = %s, want %s", i, f.calls[i].sql, w)
		}
	}
}

// Source: DatabaseQueryBuilderTest::testAggregateResetFollowedBySelectGet, testAggregateResetFollowedByGetWithColumns
func TestAggregateResetFollowedBySelectGet(t *testing.T) {
	for _, withColumns := range []bool{false, true} {
		b := base()
		f := returns(b, rec("aggregate", int64(1)))
		b.From("users")
		if n, err := b.Count(bg, "column1"); err != nil || n != 1 {
			t.Fatalf("count = %d %v", n, err)
		}
		eqCall(t, f.last(t), `select count("column1") as "aggregate" from "users"`)
		var err error
		if withColumns {
			_, err = b.Get(bg, "column2", "column3")
		} else {
			_, err = b.Select("column2", "column3").Get(bg)
		}
		if err != nil {
			t.Fatal(err)
		}
		eqCall(t, f.last(t), `select "column2", "column3" from "users"`)
	}
}

// Source: DatabaseQueryBuilderTest::testAggregateWithSubSelect
func TestAggregateWithSubSelect(t *testing.T) {
	b := base()
	f := returns(b, rec("aggregate", int64(1)))
	b.From("users").SelectSub(func(q *Builder) { q.From("posts").Select("foo", "bar").Where("title", "foo") }, "post")
	if n, err := b.Count(bg); err != nil || n != 1 {
		t.Fatalf("count = %d %v", n, err)
	}
	eqCall(t, f.last(t), `select count(*) as "aggregate" from "users"`)
	col, _ := expressionValue(b.Grammar(), b.Clauses().Columns[0])
	if col != `(select "foo", "bar" from "posts" where "title" = ?) as "post"` {
		t.Fatalf("column = %s", col)
	}
	binds(t, b, "foo")
}

// Source: DatabaseQueryBuilderTest::testSubqueriesBindings
func TestSubqueriesBindings(t *testing.T) {
	second := base().Select("*").From("users").OrderByRaw("id = ?", 2)
	third := base().Select("*").From("users").Where("id", 3).GroupBy("id").Having("id", "!=", 4)
	b := base().GroupBy("a").Having("a", "=", 1).Union(second).Union(third)
	binds(t, b, 1, 2, 3, 4)

	b = base().Select("*").From("users").Where("email", "=", func(q *Builder) {
		q.Select(Raw("max(id)")).From("users").Where("email", "=", "bar").
			OrderByRaw("email like ?", "%.com").GroupBy("id").Having("id", "=", 4)
	}).OrWhere("id", "=", "foo").GroupBy("id").Having("id", "=", 5)
	binds(t, b, "bar", 4, "%.com", "foo", 5)
}

// Source: DatabaseQueryBuilderTest::testInsertMethod
func TestInsertMethod(t *testing.T) {
	b := base()
	if err := b.From("users").Insert(bg, map[string]any{"email": "foo"}); err != nil {
		t.Fatal(err)
	}
	c := fake(b).last(t)
	if c.method != "insert" {
		t.Fatalf("method = %s", c.method)
	}
	eqCall(t, c, `insert into "users" ("email") values (?)`, "foo")
}

// Source: DatabaseQueryBuilderTest::testInsertUsingMethod, testInsertUsingWithEmptyColumns, testInsertUsingInvalidSubquery
func TestInsertUsing(t *testing.T) {
	b := base()
	f := fake(b)
	f.affected = 1
	n, err := b.From("table1").InsertUsing(bg, []any{"foo"}, func(q *Builder) { q.Select([]any{"bar"}).From("table2").Where("foreign_id", "=", 5) })
	if err != nil || n != 1 {
		t.Fatalf("InsertUsing = %d %v", n, err)
	}
	c := f.last(t)
	if c.method != "affectingStatement" {
		t.Fatalf("method = %s", c.method)
	}
	eqCall(t, c, `insert into "table1" ("foo") select "bar" from "table2" where "foreign_id" = ?`, 5)

	b = base()
	if _, err := b.From("table1").InsertUsing(bg, nil, func(q *Builder) { q.From("table2").Where("foreign_id", "=", 5) }); err != nil {
		t.Fatal(err)
	}
	eqCall(t, fake(b).last(t), `insert into "table1" select * from "table2" where "foreign_id" = ?`, 5)

	if _, err := base().From("table1").InsertUsing(bg, []any{"foo"}, []string{"bar"}); err == nil {
		t.Fatal("invalid subquery accepted")
	}
}

// Source: DatabaseQueryBuilderTest::testInsertOrIgnoreMethod, testPostgresInsertOrIgnoreMethod,
// testInsertOrIgnoreReturningMethod, testInsertOrIgnoreReturningMethodWithEmptyValues
func TestInsertOrIgnore(t *testing.T) {
	if _, err := base().From("users").InsertOrIgnore(bg, map[string]any{"email": "foo"}); err == nil || !strings.Contains(err.Error(), "does not support") {
		t.Fatalf("err = %v", err)
	}
	b := pg()
	fake(b).affected = 1
	if n, err := b.From("users").InsertOrIgnore(bg, map[string]any{"email": "foo"}); err != nil || n != 1 {
		t.Fatalf("InsertOrIgnore = %d %v", n, err)
	}
	eqCall(t, fake(b).last(t), `insert into "users" ("email") values (?) on conflict do nothing`, "foo")

	if _, err := base().From("users").InsertOrIgnoreReturning(bg, []map[string]any{{"email": "foo"}}, nil, nil); err == nil || !strings.Contains(err.Error(), "does not support") {
		t.Fatalf("err = %v", err)
	}
	b = pg()
	got, err := b.From("users").InsertOrIgnoreReturning(bg, nil, nil, nil)
	if err != nil || len(got) != 0 || len(fake(b).calls) != 0 {
		t.Fatalf("empty InsertOrIgnoreReturning = %v %v", got, err)
	}
}

// Source: DatabaseQueryBuilderTest::testPostgresInsertOrIgnoreReturningMethod,
// testPostgresInsertOrIgnoreReturningMethodWithUniqueByColumn,
// testPostgresInsertOrIgnoreReturningMethodWithUniqueByColumns,
// testPostgresInsertOrIgnoreReturningMethodWithMultipleRecords
func TestPostgresInsertOrIgnoreReturning(t *testing.T) {
	for _, c := range []struct {
		values    []map[string]any
		returning []any
		uniqueBy  []any
		sql       string
		bindings  []any
	}{
		{[]map[string]any{{"email": "foo"}}, []any{"id"}, nil, `insert into "users" ("email") values (?) on conflict do nothing returning "id"`, []any{"foo"}},
		{[]map[string]any{{"email": "foo", "name": "bar"}}, []any{"*"}, []any{"email"}, `insert into "users" ("email", "name") values (?, ?) on conflict ("email") do nothing returning *`, []any{"foo", "bar"}},
		{[]map[string]any{{"email": "foo", "name": "bar"}}, []any{"*"}, []any{"email", "name"}, `insert into "users" ("email", "name") values (?, ?) on conflict ("email", "name") do nothing returning *`, []any{"foo", "bar"}},
		{[]map[string]any{{"email": "foo"}, {"email": "bar"}}, []any{"id", "email"}, nil, `insert into "users" ("email") values (?), (?) on conflict do nothing returning "id", "email"`, []any{"foo", "bar"}},
	} {
		b := pg()
		f := returns(b, rec("id", int64(1)))
		got, err := b.From("users").InsertOrIgnoreReturning(bg, c.values, c.returning, c.uniqueBy)
		if err != nil || len(got) != 1 {
			t.Fatalf("InsertOrIgnoreReturning = %v %v", got, err)
		}
		call := f.last(t)
		if !call.write || f.modified != 1 {
			t.Fatalf("write=%v modified=%d", call.write, f.modified)
		}
		eqCall(t, call, c.sql, c.bindings...)
	}
}
