package query

import (
	"errors"
	"testing"
	"time"
)

// Source: DatabaseQueryBuilderTest::testPreservedAreAppliedByExists
func TestBeforeQueryAppliedByExists(t *testing.T) {
	b := base().BeforeQuery(func(q *Builder) { q.From("users") })
	if _, err := b.Exists(bg); err != nil {
		t.Fatal(err)
	}
	eqCall(t, fake(b).last(t), `select exists(select * from "users") as "exists"`)
}

// Source: DatabaseQueryBuilderTest::testPostgresInsertGetId
func TestPostgresInsertGetID(t *testing.T) {
	b := pgProc()
	f := returns(b, rec("id", int64(1)))
	id, err := b.From("users").InsertGetID(bg, map[string]any{"email": "foo"}, "id")
	if err != nil || id != 1 {
		t.Fatalf("InsertGetID = %d %v", id, err)
	}
	c := f.last(t)
	if !c.write || f.modified != 1 {
		t.Fatalf("write=%v modified=%d", c.write, f.modified)
	}
	eqCall(t, c, `insert into "users" ("email") values (?) returning "id"`, "foo")
}

// Source: DatabaseQueryBuilderTest::testPostgresUpdateWrappingJson
func TestPostgresUpdateWrappingJSON(t *testing.T) {
	updated(t, pg().From("users"), func(b *Builder) (int64, error) {
		return b.Update(bg, map[string]any{"users.options->name->first_name": "John"})
	}, `update "users" set "options" = jsonb_set("options"::jsonb, '{"name","first_name"}', ?)`, `"John"`)
	updated(t, pg().From("users"), func(b *Builder) (int64, error) {
		return b.Update(bg, map[string]any{"options->language": Raw("'null'")})
	}, `update "users" set "options" = jsonb_set("options"::jsonb, '{"language"}', 'null')`)
}

// Source: DatabaseQueryBuilderTest::testPostgresUpdateWrappingJsonArray
func TestPostgresUpdateWrappingJSONArray(t *testing.T) {
	created := time.Date(2019, 8, 6, 0, 0, 0, 0, time.UTC)
	updated(t, pg().From("users"), func(b *Builder) (int64, error) {
		return b.UpdatePairs(bg,
			Pair{"options", map[string]any{"2fa": false, "presets": []string{"laravel", "vue"}}},
			Pair{"meta->tags", []string{"white", "large"}},
			Pair{"group_id", Raw("45")},
			Pair{"created_at", created},
		)
	}, `update "users" set "options" = ?, "meta" = jsonb_set("meta"::jsonb, '{"tags"}', ?), "group_id" = 45, "created_at" = ?`,
		`{"2fa":false,"presets":["laravel","vue"]}`, `["white","large"]`, created)
}

// Source: DatabaseQueryBuilderTest::testPostgresUpdateWrappingJsonPathArrayIndex
func TestPostgresUpdateWrappingJSONPathArrayIndex(t *testing.T) {
	updated(t, pg().From("users").Where("options->[1]->2fa", true), func(b *Builder) (int64, error) {
		return b.UpdatePairs(bg, Pair{"options->[1]->2fa", false}, Pair{"meta->tags[0][2]", "large"})
	}, `update "users" set "options" = jsonb_set("options"::jsonb, '{1,"2fa"}', ?), "meta" = jsonb_set("meta"::jsonb, '{"tags",0,2}', ?) where ("options"->1->'2fa')::jsonb = 'true'::jsonb`,
		"false", `"large"`)
}

// Source: DatabaseQueryBuilderTest::testPostgresJsonPathEscaping, testPostgresUpdateJsonPathEscaping
func TestPostgresJSONPathEscaping(t *testing.T) {
	eq(t, pg().Select("json->'))#"), `select "json"->>'''))#'`)
	eq(t, pg().Select("*").From("users").Where("json->'))#", "=", 1), `select * from "users" where "json"->>'''))#' = ?`)
	eq(t, pg().Select("*").From("users").OrderBy("json->'))#"), `select * from "users" order by "json"->>'''))#' asc`)
	eq(t, pg().Select("*").From("users").WhereJSONLength("json->'))#", 1), `select * from "users" where jsonb_array_length(("json"->'''))#')::jsonb) = ?`)
	updated(t, pg().From("users"), func(b *Builder) (int64, error) {
		return b.Update(bg, map[string]any{"options->'))#": "John"})
	}, `update "users" set "options" = jsonb_set("options"::jsonb, '{"''))#"}', ?)`, `"John"`)
}

// Source: DatabaseQueryBuilderTest::testPostgresWrappingJson
func TestPostgresWrappingJSON(t *testing.T) {
	eq(t, pg().Select("items->price").From("users").Where("users.items->price", "=", 1).OrderBy("items->price"),
		`select "items"->>'price' from "users" where "users"."items"->>'price' = ? order by "items"->>'price' asc`)
	eq(t, pg().Select("*").From("users").Where("items->price->in_usd", "=", 1), `select * from "users" where "items"->'price'->>'in_usd' = ?`)
	eq(t, pg().Select("*").From("users").Where("items->price->in_usd", "=", 1).Where("items->age", "=", 2),
		`select * from "users" where "items"->'price'->>'in_usd' = ? and "items"->>'age' = ?`)
	eq(t, pg().Select("*").From("users").Where("items->prices->0", "=", 1).Where("items->age", "=", 2),
		`select * from "users" where "items"->'prices'->>0 = ? and "items"->>'age' = ?`)
	eq(t, pg().Select("*").From("users").Where("items->available", "=", true), `select * from "users" where ("items"->'available')::jsonb = 'true'::jsonb`)
}

// Source: DatabaseQueryBuilderTest::testBitwiseOperators (base and Postgres parts)
func TestBitwiseOperators(t *testing.T) {
	const rng = "[2022-01-08 00:00:00,2022-01-09 00:00:00)"
	eq(t, base().Select("*").From("users").Where("bar", "&", 1), `select * from "users" where "bar" & ?`)
	eq(t, pg().Select("*").From("users").Where("bar", "#", 1), `select * from "users" where ("bar" # ?)::bool`)
	eq(t, pg().Select("*").From("users").Where("range", ">>", rng), `select * from "users" where ("range" >> ?)::bool`)
	eq(t, base().Select("*").From("users").Having("bar", "&", 1), `select * from "users" having "bar" & ?`)
	eq(t, pg().Select("*").From("users").Having("bar", "#", 1), `select * from "users" having ("bar" # ?)::bool`)
	eq(t, pg().Select("*").From("users").Having("range", ">>", rng), `select * from "users" having ("range" >> ?)::bool`)
}

// Source: DatabaseQueryBuilderTest::testPrepareValueAndOperatorExpectException
func TestIllegalOperatorAndValue(t *testing.T) {
	b := base().Select("*").From("users").Where("foo", "like", nil)
	if !errors.Is(b.Err(), ErrIllegalOperatorAndValue) {
		t.Fatalf("err = %v", b.Err())
	}
}

// Source: DatabaseQueryBuilderTest::testProvidingNullWithOperatorsBuildsCorrectly
func TestProvidingNullWithOperatorsBuildsCorrectly(t *testing.T) {
	eq(t, base().Select("*").From("users").Where("foo", nil), `select * from "users" where "foo" is null`)
	eq(t, base().Select("*").From("users").Where("foo", "=", nil), `select * from "users" where "foo" is null`)
	eq(t, base().Select("*").From("users").Where("foo", "!=", nil), `select * from "users" where "foo" is not null`)
	eq(t, base().Select("*").From("users").Where("foo", "<>", nil), `select * from "users" where "foo" is not null`)
	eq(t, base().Select("*").From("users").Where("foo", "<=>", nil), `select * from "users" where "foo" is null`)
}

// Source: DatabaseQueryBuilderTest::testDynamicWhere, testDynamicWhereIsNotGreedy, testCallTriggersDynamicWhere
func TestDynamicWhere(t *testing.T) {
	eq(t, base().Select("*").From("users").DynamicWhere("whereFooBarAndBazOrQux", "corge", "waldo", "fred"),
		`select * from "users" where "foo_bar" = ? and "baz" = ? or "qux" = ?`, "corge", "waldo", "fred")
	eq(t, base().Select("*").From("users").DynamicWhere("whereIosVersionAndAndroidVersionOrOrientation", "6.1", "4.2", "Vertical"),
		`select * from "users" where "ios_version" = ? and "android_version" = ? or "orientation" = ?`, "6.1", "4.2", "Vertical")
	if n := len(base().DynamicWhere("whereFooAndBar", "baz", "qux").Clauses().Wheres); n != 2 {
		t.Fatalf("wheres = %d", n)
	}
}

// Source: DatabaseQueryBuilderTest::testPostgresLock
func TestPostgresLock(t *testing.T) {
	q := func() *Builder { return pg().Select("*").From("foo").Where("bar", "=", "baz") }
	eq(t, q().Lock(true), `select * from "foo" where "bar" = ? for update`, "baz")
	eq(t, q().Lock(false), `select * from "foo" where "bar" = ? for share`, "baz")
	eq(t, q().Lock("for key share"), `select * from "foo" where "bar" = ? for key share`, "baz")
	eq(t, q().LockForNoKeyUpdate(), `select * from "foo" where "bar" = ? for no key update`, "baz")
}

// Source: DatabaseQueryBuilderTest::testBindingOrder
func TestBindingOrder(t *testing.T) {
	const want = `select * from "users" inner join "othertable" on "bar" = ? where "registered" = ? group by "city" having "population" > ? order by match ("foo") against(?)`
	join := func(j *JoinClause) { j.Where("bar", "=", "foo") }
	eq(t, base().Select("*").From("users").Join("othertable", join).Where("registered", 1).GroupBy("city").Having("population", ">", 3).OrderByRaw(`match ("foo") against(?)`, "bar"),
		want, "foo", 1, 3, "bar")
	eq(t, base().Select("*").From("users").OrderByRaw(`match ("foo") against(?)`, "bar").Having("population", ">", 3).GroupBy("city").Where("registered", 1).Join("othertable", join),
		want, "foo", 1, 3, "bar")
}

// Source: DatabaseQueryBuilderTest::testAddBindingWithArrayMergesBindings,
// testAddBindingWithArrayMergesBindingsInCorrectOrder, testMergeBuilders, testMergeBuildersBindingOrder
func TestAddAndMergeBindings(t *testing.T) {
	binds(t, base().AddBinding([]any{"foo", "bar"}, BindingWhere).AddBinding([]any{"baz"}, BindingWhere), "foo", "bar", "baz")
	binds(t, base().AddBinding([]any{"bar", "baz"}, BindingHaving).AddBinding([]any{"foo"}, BindingWhere), "foo", "bar", "baz")
	binds(t, base().AddBinding([]any{"foo", "bar"}, BindingWhere).MergeBindings(base().AddBinding([]any{"baz"}, BindingWhere)), "foo", "bar", "baz")
	b := base().AddBinding("foo", BindingWhere).AddBinding("baz", BindingHaving)
	binds(t, b.MergeBindings(base().AddBinding("bar", BindingWhere)), "foo", "bar", "baz")
}

// Source: DatabaseQueryBuilderTest::testSubSelect, testSubSelectResetBindings
func TestSubSelect(t *testing.T) {
	const want = `select "foo", "bar", (select "baz" from "two" where "subkey" = ?) as "sub" from "one" where "key" = ?`
	b := pg().From("one").Select([]any{"foo", "bar"}).Where("key", "=", "val")
	b.SelectSub(func(q *Builder) { q.From("two").Select("baz").Where("subkey", "=", "subval") }, "sub")
	eq(t, b, want, "subval", "val")
	b = pg().From("one").Select([]any{"foo", "bar"}).Where("key", "=", "val")
	b.SelectSub(pg().From("two").Select("baz").Where("subkey", "=", "subval"), "sub")
	eq(t, b, want, "subval", "val")
	if pg().SelectSub([]string{"foo"}, "sub").Err() == nil {
		t.Fatal("invalid subquery accepted")
	}

	b = pg().From("one").SelectSub(func(q *Builder) { q.From("two").Select("baz").Where("subkey", "=", "subval") }, "sub")
	eq(t, b, `select (select "baz" from "two" where "subkey" = ?) as "sub" from "one"`, "subval")
	eqNoBind(t, b.Select("*"), `select * from "one"`)
}

// Source: DatabaseQueryBuilderTest::testSelectExpression, testSelect
func TestSelectExpressionAndAliases(t *testing.T) {
	eq(t, base().From("one").SelectExpression(Raw("1 + 1"), "expr").SelectExpression("2 + 2", "expr2"),
		`select (1 + 1) as "expr", (2 + 2) as "expr2" from "one"`)
	eq(t, base().From("one").Select("two", "thr as three", As(base().From("tbl").Select("col"), "four"), Raw("1 + 1")),
		`select "two", "thr" as "three", (select "col" from "tbl") as "four", 1 + 1 from "one"`)
}

// Source: DatabaseQueryBuilderTest::testUppercaseLeadingBooleansAreRemoved,
// testLowercaseLeadingBooleansAreRemoved, testCaseInsensitiveLeadingBooleansAreRemoved
func TestLeadingBooleansAreRemoved(t *testing.T) {
	for _, boolean := range []string{"AND", "and", "And"} {
		eq(t, base().Select("*").From("users").WhereWith("name", "=", "Taylor", boolean), `select * from "users" where "name" = ?`)
	}
}
