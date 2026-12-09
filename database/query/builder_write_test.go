package query

import (
	"strings"
	"testing"
)

func errContains(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("err = %v, want containing %q", err, want)
	}
}

// Source: DatabaseQueryBuilderTest::testInsertOrIgnoreReturningWithEmptyUniqueByArray,
// testInsertOrIgnoreReturningWithEmptyUniqueByString (uniqueBy is a slice, so the
// empty-string form is the same empty slice),
// testInsertOrIgnoreReturningWithEmptyReturning,
// testInsertOrIgnoreReturningDoesNotMarkRecordsModifiedWhenNoRowsWereInserted
func TestInsertOrIgnoreReturningValidation(t *testing.T) {
	vals := []map[string]any{{"email": "foo"}}
	_, err := pg().From("users").InsertOrIgnoreReturning(bg, vals, []any{"*"}, []any{})
	errContains(t, err, "the unique columns must not be empty")
	_, err = pg().From("users").InsertOrIgnoreReturning(bg, vals, []any{}, nil)
	errContains(t, err, "the returning columns must not be empty")

	b := pg()
	got, err := b.From("users").InsertOrIgnoreReturning(bg, vals, nil, nil)
	if err != nil || len(got) != 0 {
		t.Fatalf("got %v %v", got, err)
	}
	eqCall(t, fake(b).last(t), `insert into "users" ("email") values (?) on conflict do nothing returning *`, "foo")
	if fake(b).modified != 0 {
		t.Fatal("records marked modified although nothing was inserted")
	}
}

// Source: DatabaseQueryBuilderTest::testInsertOrIgnoreUsingMethod, testPostgresInsertOrIgnoreUsingMethod,
// testPostgresInsertOrIgnoreUsingWithEmptyColumns, testPostgresInsertOrIgnoreUsingInvalidSubquery
func TestInsertOrIgnoreUsing(t *testing.T) {
	_, err := base().From("users").InsertOrIgnoreUsing(bg, []any{"email"}, "bar")
	errContains(t, err, "does not support")

	b := pg()
	if _, err := b.From("table1").InsertOrIgnoreUsing(bg, []any{"foo"}, func(q *Builder) { q.Select([]any{"bar"}).From("table2").Where("foreign_id", "=", 5) }); err != nil {
		t.Fatal(err)
	}
	eqCall(t, fake(b).last(t), `insert into "table1" ("foo") select "bar" from "table2" where "foreign_id" = ? on conflict do nothing`, 5)

	b = pg()
	if _, err := b.From("table1").InsertOrIgnoreUsing(bg, nil, func(q *Builder) { q.From("table2").Where("foreign_id", "=", 5) }); err != nil {
		t.Fatal(err)
	}
	eqCall(t, fake(b).last(t), `insert into "table1" select * from "table2" where "foreign_id" = ? on conflict do nothing`, 5)

	if _, err := pg().From("table1").InsertOrIgnoreUsing(bg, []any{"foo"}, []string{"bar"}); err == nil {
		t.Fatal("invalid subquery accepted")
	}
}

// Source: DatabaseQueryBuilderTest::testInsertGetIdMethod, testInsertGetIdMethodRemovesExpressions,
// testInsertGetIdWithEmptyValues (Postgres part)
func TestInsertGetID(t *testing.T) {
	b := base()
	fake(b).lastID = 1
	id, err := b.From("users").InsertGetID(bg, map[string]any{"email": "foo"}, "id")
	if err != nil || id != 1 {
		t.Fatalf("InsertGetID = %d %v", id, err)
	}
	eqCall(t, fake(b).last(t), `insert into "users" ("email") values (?)`, "foo")

	b = base()
	if _, err := b.From("users").InsertGetID(bg, map[string]any{"email": "foo", "bar": Raw("bar")}, "id"); err != nil {
		t.Fatal(err)
	}
	eqCall(t, fake(b).last(t), `insert into "users" ("bar", "email") values (bar, ?)`, "foo") // map keys sorted

	b = pgProc()
	returns(b, rec("id", int64(7)))
	id, err = b.From("users").InsertGetID(bg, map[string]any{})
	if err != nil || id != 7 {
		t.Fatalf("InsertGetID = %d %v", id, err)
	}
	eqCall(t, fake(b).last(t), `insert into "users" default values returning "id"`)
}

// Source: DatabaseQueryBuilderTest::testInsertMethodRespectsRawBindings, testMultipleInsertsWithExpressionValues
func TestInsertRawValues(t *testing.T) {
	b := base()
	if err := b.From("users").Insert(bg, map[string]any{"email": Raw("CURRENT TIMESTAMP")}); err != nil {
		t.Fatal(err)
	}
	eqCall(t, fake(b).last(t), `insert into "users" ("email") values (CURRENT TIMESTAMP)`)

	b = base()
	if err := b.From("users").Insert(bg, map[string]any{"email": Raw("UPPER('Foo')")}, map[string]any{"email": Raw("LOWER('Foo')")}); err != nil {
		t.Fatal(err)
	}
	eqCall(t, fake(b).last(t), `insert into "users" ("email") values (UPPER('Foo')), (LOWER('Foo'))`)
}

// Source: DatabaseQueryBuilderTest::testUpdateMethod (base part)
func TestUpdateMethod(t *testing.T) {
	b := base()
	fake(b).affected = 1
	n, err := b.From("users").Where("id", "=", 1).Update(bg, map[string]any{"email": "foo", "name": "bar"})
	if err != nil || n != 1 {
		t.Fatalf("Update = %d %v", n, err)
	}
	c := fake(b).last(t)
	if c.method != "update" {
		t.Fatalf("method = %s", c.method)
	}
	eqCall(t, c, `update "users" set "email" = ?, "name" = ? where "id" = ?`, "foo", "bar", 1)
}

var upsertRows = []map[string]any{{"email": "foo", "name": "bar"}, {"name": "bar2", "email": "foo2"}}

// Source: DatabaseQueryBuilderTest::testUpsertMethod, testUpsertMethodWithUpdateColumns (Postgres parts)
func TestUpsertMethod(t *testing.T) {
	b := pg()
	fake(b).affected = 2
	n, err := b.From("users").Upsert(bg, upsertRows, []string{"email"}, nil)
	if err != nil || n != 2 {
		t.Fatalf("Upsert = %d %v", n, err)
	}
	eqCall(t, fake(b).last(t), `insert into "users" ("email", "name") values (?, ?), (?, ?) on conflict ("email") do update set "email" = "excluded"."email", "name" = "excluded"."name"`, "foo", "bar", "foo2", "bar2")

	b = pg()
	if _, err := b.From("users").Upsert(bg, upsertRows, []string{"email"}, []any{"name"}); err != nil {
		t.Fatal(err)
	}
	eqCall(t, fake(b).last(t), `insert into "users" ("email", "name") values (?, ?), (?, ?) on conflict ("email") do update set "name" = "excluded"."name"`, "foo", "bar", "foo2", "bar2")
}

// Source: DatabaseQueryBuilderTest::testUpsertMethodWithEmptyUniqueByArray, testUpsertMethodWithEmptyUniqueByString
func TestUpsertMethodWithEmptyUniqueBy(t *testing.T) {
	_, err := pg().From("users").Upsert(bg, upsertRows[:1], nil, nil)
	errContains(t, err, "the unique columns must not be empty")
}

func updated(t *testing.T, b *Builder, run func(*Builder) (int64, error), wantSQL string, want ...any) {
	t.Helper()
	if _, err := run(b); err != nil {
		t.Fatal(err)
	}
	eqCall(t, fake(b).last(t), wantSQL, want...)
}

func setFooBar(b *Builder) (int64, error) {
	return b.Update(bg, map[string]any{"email": "foo", "name": "bar"})
}

func joinOrdersWhere(j *JoinClause) {
	j.On("users.id", "=", "orders.user_id").Where("users.id", "=", 1)
}

// Source: DatabaseQueryBuilderTest::testUpdateMethodWithJoins
func TestUpdateMethodWithJoins(t *testing.T) {
	updated(t, base().From("users").Join("orders", "users.id", "=", "orders.user_id").Where("users.id", "=", 1), setFooBar,
		`update "users" inner join "orders" on "users"."id" = "orders"."user_id" set "email" = ?, "name" = ? where "users"."id" = ?`, "foo", "bar", 1)
	updated(t, base().From("users").Join("orders", joinOrdersWhere), setFooBar,
		`update "users" inner join "orders" on "users"."id" = "orders"."user_id" and "users"."id" = ? set "email" = ?, "name" = ?`, 1, "foo", "bar")
}

// Source: DatabaseQueryBuilderTest::testUpdateMethodWithoutJoinsOnPostgres
func TestUpdateMethodWithoutJoinsOnPostgres(t *testing.T) {
	run := func(b *Builder) (int64, error) {
		return b.UpdatePairs(bg, Pair{"users.email", "foo"}, Pair{"name", "bar"})
	}
	updated(t, pg().From("users").Where("id", "=", 1), run, `update "users" set "email" = ?, "name" = ? where "id" = ?`, "foo", "bar", 1)
	updated(t, pg().From("users").Where("id", "=", 1).SelectRaw("?", "ignore"), run, `update "users" set "email" = ?, "name" = ? where "id" = ?`, "foo", "bar", 1)
	run2 := func(b *Builder) (int64, error) {
		return b.UpdatePairs(bg, Pair{"users.users.email", "foo"}, Pair{"name", "bar"})
	}
	updated(t, pg().From("users.users").Where("id", "=", 1).SelectRaw("?", "ignore"), run2, `update "users"."users" set "email" = ?, "name" = ? where "id" = ?`, "foo", "bar", 1)
}

// Source: DatabaseQueryBuilderTest::testUpdateMethodWithJoinsOnPostgres
func TestUpdateMethodWithJoinsOnPostgres(t *testing.T) {
	updated(t, pg().From("users").Join("orders", "users.id", "=", "orders.user_id").Where("users.id", "=", 1), setFooBar,
		`update "users" set "email" = ?, "name" = ? where "ctid" in (select "users"."ctid" from "users" inner join "orders" on "users"."id" = "orders"."user_id" where "users"."id" = ?)`, "foo", "bar", 1)
	updated(t, pg().From("users").Join("orders", joinOrdersWhere), setFooBar,
		`update "users" set "email" = ?, "name" = ? where "ctid" in (select "users"."ctid" from "users" inner join "orders" on "users"."id" = "orders"."user_id" and "users"."id" = ?)`, "foo", "bar", 1)
	updated(t, pg().From("users").Join("orders", joinOrdersWhere).Where("name", "baz"), setFooBar,
		`update "users" set "email" = ?, "name" = ? where "ctid" in (select "users"."ctid" from "users" inner join "orders" on "users"."id" = "orders"."user_id" and "users"."id" = ? where "name" = ?)`, "foo", "bar", 1, "baz")
}

// Source: DatabaseQueryBuilderTest::testUpdateFromMethodWithJoinsOnPostgres
func TestUpdateFromMethodWithJoinsOnPostgres(t *testing.T) {
	run := func(b *Builder) (int64, error) {
		return b.UpdateFrom(bg, map[string]any{"email": "foo", "name": "bar"})
	}
	updated(t, pg().From("users").Join("orders", "users.id", "=", "orders.user_id").Where("users.id", "=", 1), run,
		`update "users" set "email" = ?, "name" = ? from "orders" where "users"."id" = ? and "users"."id" = "orders"."user_id"`, "foo", "bar", 1)
	updated(t, pg().From("users").Join("orders", joinOrdersWhere), run,
		`update "users" set "email" = ?, "name" = ? from "orders" where "users"."id" = "orders"."user_id" and "users"."id" = ?`, "foo", "bar", 1)
	updated(t, pg().From("users").Join("orders", joinOrdersWhere).Where("name", "baz"), run,
		`update "users" set "email" = ?, "name" = ? from "orders" where "name" = ? and "users"."id" = "orders"."user_id" and "users"."id" = ?`, "foo", "bar", "baz", 1)
}

// Source: DatabaseQueryBuilderTest::testUpdateMethodRespectsRaw, testUpdateMethodWorksWithQueryAsValue
func TestUpdateMethodRespectsRaw(t *testing.T) {
	updated(t, base().From("users").Where("id", "=", 1), func(b *Builder) (int64, error) {
		return b.Update(bg, map[string]any{"email": Raw("foo"), "name": "bar"})
	}, `update "users" set "email" = foo, "name" = ? where "id" = ?`, "bar", 1)

	sub := base().From("transactions").SelectRaw("sum(credits)").WhereColumn("transactions.user_id", "users.id").Where("type", "foo")
	updated(t, base().From("users").Where("id", "=", 1), func(b *Builder) (int64, error) {
		return b.Update(bg, map[string]any{"credits": sub})
	}, `update "users" set "credits" = (select sum(credits) from "transactions" where "transactions"."user_id" = "users"."id" and "type" = ?) where "id" = ?`, "foo", 1)
}

// Source: DatabaseQueryBuilderTest::testUpdateOrInsertMethod, testUpdateOrInsertMethodWorksWithEmptyUpdateValues
func TestUpdateOrInsert(t *testing.T) {
	b := base().From("users")
	f := returns(b, rec("exists", false))
	ok, err := b.UpdateOrInsert(bg, map[string]any{"email": "foo"}, map[string]any{"name": "bar"})
	if err != nil || !ok {
		t.Fatalf("UpdateOrInsert = %v %v", ok, err)
	}
	eqCall(t, f.last(t), `insert into "users" ("email", "name") values (?, ?)`, "foo", "bar")

	b = base().From("users")
	f = returns(b, rec("exists", true))
	f.affected = 1
	if ok, err := b.UpdateOrInsert(bg, map[string]any{"email": "foo"}, map[string]any{"name": "bar"}); err != nil || !ok {
		t.Fatalf("UpdateOrInsert = %v %v", ok, err)
	}
	eqCall(t, f.last(t), `update "users" set "name" = ? where ("email" = ?)`, "bar", "foo")

	b = base().From("users")
	f = returns(b, rec("exists", true))
	if ok, err := b.UpdateOrInsert(bg, map[string]any{"email": "foo"}, nil); err != nil || !ok {
		t.Fatalf("UpdateOrInsert = %v %v", ok, err)
	}
	if c := f.last(t); c.method != "select" {
		t.Fatalf("an update ran with no values: %s", c.sql)
	}
}

// Source: DatabaseQueryBuilderTest::testDeleteMethod (base part)
func TestDeleteMethod(t *testing.T) {
	del := func(id ...any) func(*Builder) (int64, error) {
		return func(b *Builder) (int64, error) { return b.Delete(bg, id...) }
	}
	updated(t, base().From("users").Where("email", "=", "foo"), del(), `delete from "users" where "email" = ?`, "foo")
	updated(t, base().From("users"), del(1), `delete from "users" where "users"."id" = ?`, 1)
	updated(t, base().From("users").SelectRaw("?", "ignore"), del(1), `delete from "users" where "users"."id" = ?`, 1)
}

// Source: DatabaseQueryBuilderTest::testDeleteWithJoinMethod (Postgres part)
func TestDeleteWithJoinMethodPostgres(t *testing.T) {
	del := func(id ...any) func(*Builder) (int64, error) {
		return func(b *Builder) (int64, error) { return b.Delete(bg, id...) }
	}
	updated(t, pg().From("users").Join("contacts", "users.id", "=", "contacts.id").Where("users.email", "=", "foo"), del(),
		`delete from "users" where "ctid" in (select "users"."ctid" from "users" inner join "contacts" on "users"."id" = "contacts"."id" where "users"."email" = ?)`, "foo")
	updated(t, pg().From("users AS a").Join("users AS b", "a.id", "=", "b.user_id").Where("email", "=", "foo").OrderBy("id").Limit(1), del(),
		`delete from "users" as "a" where "ctid" in (select "a"."ctid" from "users" as "a" inner join "users" as "b" on "a"."id" = "b"."user_id" where "email" = ? order by "id" asc limit 1)`, "foo")
	updated(t, pg().From("users").Join("contacts", "users.id", "=", "contacts.id").OrderBy("id").Limit(1), del(1),
		`delete from "users" where "ctid" in (select "users"."ctid" from "users" inner join "contacts" on "users"."id" = "contacts"."id" where "users"."id" = ? order by "id" asc limit 1)`, 1)
	updated(t, pg().From("users").Join("contacts", func(j *JoinClause) { j.On("users.id", "=", "contacts.user_id").Where("users.id", "=", 1) }).Where("name", "baz"), del(),
		`delete from "users" where "ctid" in (select "users"."ctid" from "users" inner join "contacts" on "users"."id" = "contacts"."user_id" and "users"."id" = ? where "name" = ?)`, 1, "baz")
	updated(t, pg().From("users").Join("contacts", "users.id", "=", "contacts.id"), del(),
		`delete from "users" where "ctid" in (select "users"."ctid" from "users" inner join "contacts" on "users"."id" = "contacts"."id")`)
}

// Source: DatabaseQueryBuilderTest::testTruncateMethod, testTruncateMethodWithPrefix,
// testTruncateMethodWithPrefixAndSchema (base parts)
func TestTruncateMethod(t *testing.T) {
	for _, c := range []struct{ prefix, table, want string }{
		{"", "users", `truncate table "users"`},
		{"prefix_", "users", `truncate table "prefix_users"`},
		{"prefix_", "my_schema.users", `truncate table "my_schema"."prefix_users"`},
	} {
		b := base(c.prefix).From(c.table)
		if err := b.Truncate(bg); err != nil {
			t.Fatal(err)
		}
		call := fake(b).last(t)
		if call.method != "statement" {
			t.Fatalf("method = %s", call.method)
		}
		eqCall(t, call, c.want)
	}
}

// Source: DatabaseQueryBuilderTest::testPreserveAddsClosureToArray, testApplyPreserveCleansArray,
// testPreservedAreAppliedByToSql
func TestBeforeQueryCallbacks(t *testing.T) {
	b := base()
	n := 0
	b.BeforeQuery(func(*Builder) { n++ })
	b.ApplyBeforeQueryCallbacks()
	b.ApplyBeforeQueryCallbacks()
	if n != 1 {
		t.Fatalf("callback ran %d times", n)
	}
	b = base().BeforeQuery(func(q *Builder) { q.Where("foo", "bar") })
	eq(t, b, `select * where "foo" = ?`, "bar")
}

// Source: DatabaseQueryBuilderTest::testPreservedAreAppliedByInsert, testPreservedAreAppliedByInsertGetId,
// testPreservedAreAppliedByInsertUsing, testPreservedAreAppliedByUpdate, testPreservedAreAppliedByDelete,
// testPreservedAreAppliedByTruncate
func TestBeforeQueryAppliedByWrites(t *testing.T) {
	from := func(q *Builder) { q.From("users") }
	cases := []struct {
		run  func(*Builder) error
		sql  string
		args []any
	}{
		{func(b *Builder) error { return b.Insert(bg, map[string]any{"email": "foo"}) }, `insert into "users" ("email") values (?)`, []any{"foo"}},
		{func(b *Builder) error { _, err := b.InsertGetID(bg, map[string]any{"email": "foo"}, "id"); return err }, `insert into "users" ("email") values (?)`, []any{"foo"}},
		{func(b *Builder) error { _, err := b.InsertUsing(bg, []any{"email"}, base()); return err }, `insert into "users" ("email") select *`, nil},
		{func(b *Builder) error { _, err := b.Delete(bg); return err }, `delete from "users"`, nil},
		{func(b *Builder) error { return b.Truncate(bg) }, `truncate table "users"`, nil},
	}
	for _, c := range cases {
		b := base().BeforeQuery(from)
		if err := c.run(b); err != nil {
			t.Fatal(err)
		}
		eqCall(t, fake(b).last(t), c.sql, c.args...)
	}
	b := base().From("users").BeforeQuery(func(q *Builder) { q.Where("id", 1) })
	if _, err := b.Update(bg, map[string]any{"email": "foo"}); err != nil {
		t.Fatal(err)
	}
	eqCall(t, fake(b).last(t), `update "users" set "email" = ? where "id" = ?`, "foo", 1)
}
