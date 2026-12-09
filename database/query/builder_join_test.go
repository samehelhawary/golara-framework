package query

import (
	"strings"
	"testing"
)

// Source: DatabaseQueryBuilderTest::testWhereWithArrayConditions, testWhereNotWithArrayConditions
func TestWhereWithArrayConditions(t *testing.T) {
	u := func() *Builder { return base().Select("*").From("users") }
	pairs := [][]any{{"foo", 1}, {"bar", 2}}
	lt := [][]any{{"foo", 1}, {"bar", "<", 2}}
	m := map[string]any{"bar": 2, "foo": 1} // sorted: bar, foo

	eq(t, u().Where(pairs), `select * from "users" where ("foo" = ? and "bar" = ?)`, 1, 2)
	eq(t, u().WhereWith(pairs, nil, nil, "or"), `select * from "users" where ("foo" = ? or "bar" = ?)`, 1, 2)
	eq(t, u().WhereWith(pairs, nil, nil, "and"), `select * from "users" where ("foo" = ? and "bar" = ?)`, 1, 2)
	eq(t, u().Where(m), `select * from "users" where ("bar" = ? and "foo" = ?)`, 2, 1)
	eq(t, u().WhereWith(m, nil, nil, "or"), `select * from "users" where ("bar" = ? or "foo" = ?)`, 2, 1)
	eq(t, u().Where(lt), `select * from "users" where ("foo" = ? and "bar" < ?)`, 1, 2)
	eq(t, u().WhereWith(lt, nil, nil, "or"), `select * from "users" where ("foo" = ? or "bar" < ?)`, 1, 2)

	eq(t, u().WhereNot(pairs), `select * from "users" where not (("foo" = ? and "bar" = ?))`, 1, 2)
	eq(t, u().OrWhereNot(pairs), `select * from "users" where not (("foo" = ? or "bar" = ?))`, 1, 2)
	eq(t, u().WhereNot(m), `select * from "users" where not (("bar" = ? and "foo" = ?))`, 2, 1)
	eq(t, u().OrWhereNot(m), `select * from "users" where not (("bar" = ? or "foo" = ?))`, 2, 1)
	eq(t, u().WhereNot(lt), `select * from "users" where not (("foo" = ? and "bar" < ?))`, 1, 2)
	eq(t, u().OrWhereNot(lt), `select * from "users" where not (("foo" = ? or "bar" < ?))`, 1, 2)

	cols := [][]any{{"foo", "_foo"}, {"bar", "_bar"}}
	eqNoBind(t, u().WhereColumn(cols), `select * from "users" where ("foo" = "_foo" and "bar" = "_bar")`)
	eqNoBind(t, u().OrWhereColumn(cols), `select * from "users" where ("foo" = "_foo" or "bar" = "_bar")`)
	eqNoBind(t, u().WhereColumn(map[string]any{"foo": "_foo", "bar": "_bar"}), `select * from "users" where ("bar" = "_bar" and "foo" = "_foo")`)
	eqNoBind(t, u().WhereColumn([][]any{{"foo", "_foo"}, {"bar", "<", "_bar"}}), `select * from "users" where ("foo" = "_foo" and "bar" < "_bar")`)
	eqNoBind(t, u().OrWhereColumn([][]any{{"foo", "_foo"}, {"bar", "<", "_bar"}}), `select * from "users" where ("foo" = "_foo" or "bar" < "_bar")`)

	eq(t, u().WhereAll([]any{"foo", "bar"}, 2), `select * from "users" where ("foo" = ? and "bar" = ?)`, 2, 2)
	eq(t, u().WhereAny([]any{"foo", "bar"}, 2), `select * from "users" where ("foo" = ? or "bar" = ?)`, 2, 2)
	eq(t, u().WhereNone([]any{"foo", "bar"}, 2), `select * from "users" where not ("foo" = ? or "bar" = ?)`, 2, 2)

	x := func() *Builder { return u().Where("xxxx", "xxxx") }
	eq(t, x().OrWhere(pairs), `select * from "users" where "xxxx" = ? or ("foo" = ? or "bar" = ?)`, "xxxx", 1, 2)
	eq(t, x().OrWhere(lt), `select * from "users" where "xxxx" = ? or ("foo" = ? or "bar" < ?)`, "xxxx", 1, 2)
	eq(t, x().OrWhereColumn(cols), `select * from "users" where "xxxx" = ? or ("foo" = "_foo" or "bar" = "_bar")`, "xxxx")
	eq(t, x().OrWhereNot(pairs), `select * from "users" where "xxxx" = ? or not (("foo" = ? or "bar" = ?))`, "xxxx", 1, 2)
	eq(t, x().OrWhereNot(lt), `select * from "users" where "xxxx" = ? or not (("foo" = ? or "bar" < ?))`, "xxxx", 1, 2)
	eq(t, x().OrWhereAll([]any{"foo", "bar"}, 2), `select * from "users" where "xxxx" = ? or ("foo" = ? and "bar" = ?)`, "xxxx", 2, 2)
	eq(t, x().OrWhereAny([]any{"foo", "bar"}, 2), `select * from "users" where "xxxx" = ? or ("foo" = ? or "bar" = ?)`, "xxxx", 2, 2)
	eq(t, x().OrWhereNone([]any{"foo", "bar"}, 2), `select * from "users" where "xxxx" = ? or not ("foo" = ? or "bar" = ?)`, "xxxx", 2, 2)
}

// Source: DatabaseQueryBuilderTest::testNestedWheres, testNestedWhereBindings
func TestNestedWheres(t *testing.T) {
	b := base().Select("*").From("users").Where("email", "=", "foo").OrWhere(func(q *Builder) {
		q.Where("name", "=", "bar").Where("age", "=", 25)
	})
	eq(t, b, `select * from "users" where "email" = ? or ("name" = ? and "age" = ?)`, "foo", "bar", 25)
	b = base().Where("email", "=", "foo").Where(func(q *Builder) {
		q.SelectRaw("?", "ignore").Where("name", "=", "bar")
	})
	binds(t, b, "foo", "bar")
}

// Source: DatabaseQueryBuilderTest::testWhereWithNamedValueAndNoOperator,
// testHavingWithNamedValueAndNoOperator, testWhereColumnWithNamedSecondAndNoOperator
func TestWhereWithNilOperator(t *testing.T) {
	eq(t, base().Select("*").From("users").Where("email", nil, "foo"), `select * from "users" where "email" = ?`, "foo")
	eq(t, base().Select("*").From("users").Where("id", 1).OrWhere("email", nil, "foo"), `select * from "users" where "id" = ? or "email" = ?`, 1, "foo")
	eq(t, base().Select("*").From("users").WhereNot("email", nil, "foo"), `select * from "users" where not "email" = ?`, "foo")
	eqNoBind(t, base().Select("*").From("users").Where("email", nil, nil), `select * from "users" where "email" is null`)
	eq(t, base().Select("*").From("users").GroupBy("email").Having("email", nil, "foo"), `select * from "users" group by "email" having "email" = ?`, "foo")
	eq(t, base().Select("*").From("users").WhereColumn("first_name", nil, "last_name"), `select * from "users" where "first_name" = "last_name"`)
}

// Source: DatabaseQueryBuilderTest::testWhereNot
func TestWhereNotNested(t *testing.T) {
	sub := func(q *Builder) { q.Where("email", "=", "foo") }
	eq(t, base().Select("*").From("users").WhereNot(sub), `select * from "users" where not ("email" = ?)`, "foo")
	eq(t, base().Select("*").From("users").Where("name", "=", "bar").WhereNot(sub), `select * from "users" where "name" = ? and not ("email" = ?)`, "bar", "foo")
	eq(t, base().Select("*").From("users").Where("name", "=", "bar").OrWhereNot(sub), `select * from "users" where "name" = ? or not ("email" = ?)`, "bar", "foo")
}

// Source: DatabaseQueryBuilderTest::testShortFormWhereHelpersTreatSecondArgumentAsValue
func TestShortFormWhereHelpersTreatSecondArgumentAsValue(t *testing.T) {
	for _, v := range []any{"=", "<>", "like", ">", "foo"} {
		eq(t, base().Select("*").From("users").WhereNot("email", v), `select * from "users" where not "email" = ?`, v)
		eq(t, base().Select("*").From("users").Where("id", 1).OrWhereNot("email", v), `select * from "users" where "id" = ? or not "email" = ?`, 1, v)
		eq(t, base().Select("*").From("users").Where("id", 1).OrWhereAll([]any{"name", "email"}, v), `select * from "users" where "id" = ? or ("name" = ? and "email" = ?)`, 1, v, v)
		eq(t, base().Select("*").From("users").Where("id", 1).OrWhereAny([]any{"name", "email"}, v), `select * from "users" where "id" = ? or ("name" = ? or "email" = ?)`, 1, v, v)
		eq(t, base().Select("*").From("users").WhereNone([]any{"name", "email"}, v), `select * from "users" where not ("name" = ? or "email" = ?)`, v, v)
		eq(t, base().Select("*").From("users").Where("id", 1).OrWhereNone([]any{"name", "email"}, v), `select * from "users" where "id" = ? or not ("name" = ? or "email" = ?)`, 1, v, v)
	}
}

// Source: DatabaseQueryBuilderTest::testShortFormWhereNotTreatsNullAsValue
func TestShortFormWhereNotTreatsNullAsValue(t *testing.T) {
	eqNoBind(t, base().Select("*").From("users").WhereNot("email", nil), `select * from "users" where not "email" is null`)
}

// Source: DatabaseQueryBuilderTest::testIncrementManyArgumentValidation1
func TestIncrementManyArgumentValidation(t *testing.T) {
	_, err := base().From("users").IncrementEach(bg, map[string]any{"col": "a"})
	if err == nil || !strings.Contains(err.Error(), "non-numeric value passed as increment amount for column: 'col'") {
		t.Fatalf("err = %v", err)
	}
	// testIncrementManyArgumentValidation2 (a non-associative array) cannot be
	// expressed: IncrementEach takes a map[string]any.
}

// Source: DatabaseQueryBuilderTest::testFullSubSelects
func TestFullSubSelects(t *testing.T) {
	b := base().Select("*").From("users").Where("email", "=", "foo").OrWhere("id", "=", func(q *Builder) {
		q.Select(Raw("max(id)")).From("users").Where("email", "=", "bar")
	})
	eq(t, b, `select * from "users" where "email" = ? or "id" = (select max(id) from "users" where "email" = ?)`, "foo", "bar")
}

// Source: DatabaseQueryBuilderTest::testWhereExists
func TestWhereExists(t *testing.T) {
	const inner = `(select * from "products" where "products"."id" = "orders"."id")`
	fn := func(q *Builder) { q.Select("*").From("products").Where("products.id", "=", Raw(`"orders"."id"`)) }
	sub := func() *Builder {
		return base().Select("*").From("products").Where("products.id", "=", Raw(`"orders"."id"`))
	}
	o := func() *Builder { return base().Select("*").From("orders") }
	o1 := func() *Builder { return o().Where("id", "=", 1) }
	for _, q := range []any{fn, sub()} {
		eq(t, o().WhereExists(q), `select * from "orders" where exists `+inner)
		eq(t, o().WhereNotExists(q), `select * from "orders" where not exists `+inner)
		eq(t, o1().OrWhereExists(q), `select * from "orders" where "id" = ? or exists `+inner)
		eq(t, o1().OrWhereNotExists(q), `select * from "orders" where "id" = ? or not exists `+inner)
	}
}

// Source: DatabaseQueryBuilderTest::testBasicJoins
func TestBasicJoins(t *testing.T) {
	eq(t, base().Select("*").From("users").Join("contacts", "users.id", "contacts.id"), `select * from "users" inner join "contacts" on "users"."id" = "contacts"."id"`)
	eq(t, base().Select("*").From("users").Join("contacts", "users.id", "=", "contacts.id").LeftJoin("photos", "users.id", "=", "photos.id"),
		`select * from "users" inner join "contacts" on "users"."id" = "contacts"."id" left join "photos" on "users"."id" = "photos"."id"`)
	eq(t, base().Select("*").From("users").LeftJoinWhere("photos", "users.id", "=", "bar").JoinWhere("photos", "users.id", "=", "foo"),
		`select * from "users" left join "photos" on "users"."id" = ? inner join "photos" on "users"."id" = ?`, "bar", "foo")
}

// Source: DatabaseQueryBuilderTest::testCrossJoins, testCrossJoinSubs
func TestCrossJoins(t *testing.T) {
	eq(t, base().Select("*").From("sizes").CrossJoin("colors"), `select * from "sizes" cross join "colors"`)
	eq(t, base().Select("*").From("tableB").Join("tableA", "tableA.column1", "=", "tableB.column2", "cross"),
		`select * from "tableB" cross join "tableA" on "tableA"."column1" = "tableB"."column2"`)
	eq(t, base().Select("*").From("tableB").CrossJoin("tableA", "tableA.column1", "=", "tableB.column2"),
		`select * from "tableB" cross join "tableA" on "tableA"."column1" = "tableB"."column2"`)
	b := base().SelectRaw("(sale / overall.sales) * 100 AS percent_of_total").From("sales").
		CrossJoinSub(base().SelectRaw("SUM(sale) AS sales").From("sales"), "overall")
	eq(t, b, `select (sale / overall.sales) * 100 AS percent_of_total from "sales" cross join (select SUM(sale) AS sales from "sales") as "overall"`)
}

// Source: DatabaseQueryBuilderTest::testComplexJoin
func TestComplexJoin(t *testing.T) {
	eq(t, base().Select("*").From("users").Join("contacts", func(j *JoinClause) {
		j.On("users.id", "=", "contacts.id").OrOn("users.name", "=", "contacts.name")
	}), `select * from "users" inner join "contacts" on "users"."id" = "contacts"."id" or "users"."name" = "contacts"."name"`)
	b := base().Select("*").From("users").Join("contacts", func(j *JoinClause) {
		j.Where("users.id", "=", "foo").OrWhere("users.name", "=", "bar")
	})
	for range 2 { // compiling twice gives the same result
		eq(t, b, `select * from "users" inner join "contacts" on "users"."id" = ? or "users"."name" = ?`, "foo", "bar")
	}
}

// Source: DatabaseQueryBuilderTest::testJoinWhereNull, testJoinWhereNotNull
func TestJoinWhereNull(t *testing.T) {
	const on = `select * from "users" inner join "contacts" on "users"."id" = "contacts"."id" `
	eq(t, base().Select("*").From("users").Join("contacts", func(j *JoinClause) { j.On("users.id", "=", "contacts.id").WhereNull("contacts.deleted_at") }),
		on+`and "contacts"."deleted_at" is null`)
	eq(t, base().Select("*").From("users").Join("contacts", func(j *JoinClause) { j.On("users.id", "=", "contacts.id").OrWhereNull("contacts.deleted_at") }),
		on+`or "contacts"."deleted_at" is null`)
	eq(t, base().Select("*").From("users").Join("contacts", func(j *JoinClause) { j.On("users.id", "=", "contacts.id").WhereNotNull("contacts.deleted_at") }),
		on+`and "contacts"."deleted_at" is not null`)
	eq(t, base().Select("*").From("users").Join("contacts", func(j *JoinClause) { j.On("users.id", "=", "contacts.id").OrWhereNotNull("contacts.deleted_at") }),
		on+`or "contacts"."deleted_at" is not null`)
}

// Source: DatabaseQueryBuilderTest::testJoinWhereIn, testJoinWhereInSubquery, testJoinWhereNotIn
func TestJoinWhereIn(t *testing.T) {
	const on = `select * from "users" inner join "contacts" on "users"."id" = "contacts"."id" `
	vals := []any{48, "baz", nil}
	eq(t, base().Select("*").From("users").Join("contacts", func(j *JoinClause) { j.On("users.id", "=", "contacts.id").WhereIn("contacts.name", vals) }),
		on+`and "contacts"."name" in (?, ?, ?)`, 48, "baz", nil)
	eq(t, base().Select("*").From("users").Join("contacts", func(j *JoinClause) { j.On("users.id", "=", "contacts.id").OrWhereIn("contacts.name", vals) }),
		on+`or "contacts"."name" in (?, ?, ?)`, 48, "baz", nil)
	eq(t, base().Select("*").From("users").Join("contacts", func(j *JoinClause) { j.On("users.id", "=", "contacts.id").WhereNotIn("contacts.name", vals) }),
		on+`and "contacts"."name" not in (?, ?, ?)`, 48, "baz", nil)
	eq(t, base().Select("*").From("users").Join("contacts", func(j *JoinClause) { j.On("users.id", "=", "contacts.id").OrWhereNotIn("contacts.name", vals) }),
		on+`or "contacts"."name" not in (?, ?, ?)`, 48, "baz", nil)

	sub := func() *Builder { return base().Select("name").From("contacts").Where("name", "baz") }
	eq(t, base().Select("*").From("users").Join("contacts", func(j *JoinClause) { j.On("users.id", "=", "contacts.id").WhereIn("contacts.name", sub()) }),
		on+`and "contacts"."name" in (select "name" from "contacts" where "name" = ?)`, "baz")
	eq(t, base().Select("*").From("users").Join("contacts", func(j *JoinClause) { j.On("users.id", "=", "contacts.id").OrWhereIn("contacts.name", sub()) }),
		on+`or "contacts"."name" in (select "name" from "contacts" where "name" = ?)`, "baz")
}

// Source: DatabaseQueryBuilderTest::testJoinsWithNestedConditions
func TestJoinsWithNestedConditions(t *testing.T) {
	b := base().Select("*").From("users").LeftJoin("contacts", func(j *JoinClause) {
		j.On("users.id", "=", "contacts.id").Where(func(q *Builder) {
			q.Where("contacts.country", "=", "US").OrWhere("contacts.is_partner", "=", 1)
		})
	})
	eq(t, b, `select * from "users" left join "contacts" on "users"."id" = "contacts"."id" and ("contacts"."country" = ? or "contacts"."is_partner" = ?)`, "US", 1)

	b = base().Select("*").From("users").LeftJoin("contacts", func(j *JoinClause) {
		j.On("users.id", "=", "contacts.id").Where("contacts.is_active", "=", 1)
		j.OrOn(func(j *JoinClause) {
			j.OrWhere(func(j *JoinClause) {
				j.Where("contacts.country", "=", "UK")
				j.OrOn("contacts.type", "=", "users.type")
			})
			j.Where(func(q *Builder) {
				q.Where("contacts.country", "=", "US").OrWhereNull("contacts.is_partner")
			})
		})
	})
	eq(t, b, `select * from "users" left join "contacts" on "users"."id" = "contacts"."id" and "contacts"."is_active" = ? or (("contacts"."country" = ? or "contacts"."type" = "users"."type") and ("contacts"."country" = ? or "contacts"."is_partner" is null))`, 1, "UK", "US")
}

// Source: DatabaseQueryBuilderTest::testJoinsWithAdvancedConditions
func TestJoinsWithAdvancedConditions(t *testing.T) {
	b := base().Select("*").From("users").LeftJoin("contacts", func(j *JoinClause) {
		j.On("users.id", "contacts.id").Where(func(q *Builder) {
			q.DynamicWhere("whereRole", "admin").OrWhereNull("contacts.disabled").OrWhereRaw("year(contacts.created_at) = 2016")
		})
	})
	eq(t, b, `select * from "users" left join "contacts" on "users"."id" = "contacts"."id" and ("role" = ? or "contacts"."disabled" is null or year(contacts.created_at) = 2016)`, "admin")
}
