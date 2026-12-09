package query

import (
	"errors"
	"testing"
	"time"
)

// lite returns a builder with the SQLite grammar (getSQLiteBuilder).
func lite(prefix ...string) *Builder {
	return NewBuilder(newFake(optPrefix(prefix)), SQLiteGrammar{}, BaseProcessor{})
}

// Source: DatabaseQueryBuilderTest::testWhereBinaryClauseSqlite
func TestSQLiteWhereBinary(t *testing.T) {
	sqlErr(t, lite().Select("*").From("users").WhereBinary("name", "john"), "does not support binary comparison operations")
}

// Source: DatabaseQueryBuilderTest::testWhereLikeClauseSqlite
func TestSQLiteWhereLike(t *testing.T) {
	eq(t, lite().Select("*").From("users").WhereLike("id", "1"), `select * from "users" where "id" like ?`, "1")
	eq(t, lite().Select("*").From("users").WhereLike("id", "1", true), `select * from "users" where "id" glob ?`, "1")
	eq(t, lite().Select("*").From("users").WhereLike("description", "Hell* _orld?%", true), `select * from "users" where "description" glob ?`, "Hell[*] ?orld[?]*")
	eq(t, lite().Select("*").From("users").WhereNotLike("id", "1"), `select * from "users" where "id" not like ?`, "1")
	eq(t, lite().Select("*").From("users").WhereNotLike("description", "Hell* _orld?%", true), `select * from "users" where "description" not glob ?`, "Hell[*] ?orld[?]*")
	eq(t, lite().Select("*").From("users").WhereLike("name", "John%", true).WhereNotLike("name", "%Doe%", true),
		`select * from "users" where "name" glob ? and "name" not glob ?`, "John*", "*Doe*")
	eq(t, lite().Select("*").From("users").WhereLike("name", "John%").OrWhereLike("name", "Jane%", true),
		`select * from "users" where "name" like ? or "name" glob ?`, "John%", "Jane*")
	// Non-string patterns are converted like PHP's str_replace does.
	eq(t, lite().Select("*").From("users").WhereLike("id", 1, true), `select * from "users" where "id" glob ?`, "1")
	eq(t, lite().Select("*").From("users").WhereLike("id", Raw("'x'"), true), `select * from "users" where "id" glob 'x'`)
}

// Source: DatabaseQueryBuilderTest::testWhereDateSqlite, testWhereDaySqlite, testWhereMonthSqlite,
// testWhereYearSqlite, testWhereTimeSqlite, testWhereTimeOperatorOptionalSqlite
func TestSQLiteDateWheres(t *testing.T) {
	eq(t, lite().Select("*").From("users").WhereDate("created_at", "=", "2015-12-21"),
		`select * from "users" where strftime('%Y-%m-%d', "created_at") = cast(? as text)`, "2015-12-21")
	eqNoBind(t, lite().Select("*").From("users").WhereDate("created_at", Raw("NOW()")),
		`select * from "users" where strftime('%Y-%m-%d', "created_at") = cast(NOW() as text)`)
	eq(t, lite().Select("*").From("users").WhereDay("created_at", "=", 1),
		`select * from "users" where strftime('%d', "created_at") = cast(? as text)`, "01")
	eq(t, lite().Select("*").From("users").WhereMonth("created_at", "=", 5),
		`select * from "users" where strftime('%m', "created_at") = cast(? as text)`, "05")
	eq(t, lite().Select("*").From("users").WhereYear("created_at", "=", 2014),
		`select * from "users" where strftime('%Y', "created_at") = cast(? as text)`, 2014)
	eq(t, lite().Select("*").From("users").WhereTime("created_at", ">=", "22:00"),
		`select * from "users" where strftime('%H:%M:%S', "created_at") >= cast(? as text)`, "22:00")
	eq(t, lite().Select("*").From("users").WhereTime("created_at", "22:00"),
		`select * from "users" where strftime('%H:%M:%S', "created_at") = cast(? as text)`, "22:00")
}

// Source: DatabaseQueryBuilderTest::testWhereNullSafeEqualsSQLite
func TestSQLiteWhereNullSafeEquals(t *testing.T) {
	eq(t, lite().Select("*").From("users").WhereNullSafeEquals("foo", "bar"), `select * from "users" where "foo" is ?`, "bar")
	eq(t, lite().Select("*").From("users").Where("foo", "<=>", "bar"), `select * from "users" where "foo" is ?`, "bar")
}

// Source: DatabaseQueryBuilderTest::testUnions (SQLite part)
func TestSQLiteUnions(t *testing.T) {
	b := lite().Select("name").From("users").Where("id", "=", 1)
	b.Union(lite().Select("name").From("users").Where("id", "=", 2))
	eq(t, b, `select * from (select "name" from "users" where "id" = ?) union select * from (select "name" from "users" where "id" = ?)`, 1, 2)
}

// Source: DatabaseQueryBuilderTest::testUnionAggregate (SQLite part)
func TestSQLiteUnionAggregate(t *testing.T) {
	b := lite().From("posts")
	b.Union(lite().From("videos"))
	if _, err := b.Count(bg); err != nil {
		t.Fatal(err)
	}
	eqCall(t, fake(b).last(t), `select count(*) as "aggregate" from (select * from (select * from "posts") union select * from (select * from "videos")) as "temp_table"`)
}

// Source: DatabaseQueryBuilderTest::testJoinLateralSQLite
func TestSQLiteJoinLateral(t *testing.T) {
	b := lite().From("users").JoinLateral(func(q *Builder) { q.From("contacts").WhereColumn("contracts.user_id", "users.id") }, "sub")
	sqlErr(t, b, "does not support")
}

// Source: DatabaseQueryBuilderTest::testSQLiteInsertOrIgnoreMethod
func TestSQLiteInsertOrIgnore(t *testing.T) {
	b := lite()
	fake(b).affected = 1
	n, err := b.From("users").InsertOrIgnore(bg, map[string]any{"email": "foo"})
	if err != nil || n != 1 {
		t.Fatalf("InsertOrIgnore = %d %v", n, err)
	}
	c := fake(b).last(t)
	if c.method != "affectingStatement" {
		t.Fatalf("method = %s", c.method)
	}
	eqCall(t, c, `insert or ignore into "users" ("email") values (?)`, "foo")
}

// Source: DatabaseQueryBuilderTest::testSqliteInsertOrIgnoreReturningMethod,
// testSqliteInsertOrIgnoreReturningMethodWithUniqueByColumn,
// testSqliteInsertOrIgnoreReturningMethodWithUniqueByColumns,
// testSqliteInsertOrIgnoreReturningMethodWithMultipleRecords
func TestSQLiteInsertOrIgnoreReturning(t *testing.T) {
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
		b := lite()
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

// Source: DatabaseQueryBuilderTest::testSQLiteInsertOrIgnoreUsingMethod,
// testSQLiteInsertOrIgnoreUsingWithEmptyColumns, testSQLiteInsertOrIgnoreUsingInvalidSubquery
func TestSQLiteInsertOrIgnoreUsing(t *testing.T) {
	b := lite()
	if _, err := b.From("table1").InsertOrIgnoreUsing(bg, []any{"foo"}, func(q *Builder) { q.Select([]any{"bar"}).From("table2").Where("foreign_id", "=", 5) }); err != nil {
		t.Fatal(err)
	}
	eqCall(t, fake(b).last(t), `insert or ignore into "table1" ("foo") select "bar" from "table2" where "foreign_id" = ?`, 5)

	b = lite()
	if _, err := b.From("table1").InsertOrIgnoreUsing(bg, nil, func(q *Builder) { q.From("table2").Where("foreign_id", "=", 5) }); err != nil {
		t.Fatal(err)
	}
	eqCall(t, fake(b).last(t), `insert or ignore into "table1" select * from "table2" where "foreign_id" = ?`, 5)

	if _, err := lite().From("table1").InsertOrIgnoreUsing(bg, []any{"foo"}, []string{"bar"}); err == nil {
		t.Fatal("invalid subquery accepted")
	}
}

// Source: DatabaseQueryBuilderTest::testInsertGetIdWithEmptyValues (SQLite part)
func TestSQLiteInsertGetIDWithEmptyValues(t *testing.T) {
	b := NewBuilder(newFake(""), SQLiteGrammar{}, SQLiteProcessor{})
	fake(b).lastID = 3
	id, err := b.From("users").InsertGetID(bg, map[string]any{})
	if err != nil || id != 3 {
		t.Fatalf("InsertGetID = %d %v", id, err)
	}
	eqCall(t, fake(b).last(t), `insert into "users" default values`)
}

// Source: DatabaseQueryBuilderTest::testUpsertMethod, testUpsertMethodWithUpdateColumns (SQLite parts)
func TestSQLiteUpsert(t *testing.T) {
	b := lite()
	fake(b).affected = 2
	n, err := b.From("users").Upsert(bg, upsertRows, []string{"email"}, nil)
	if err != nil || n != 2 {
		t.Fatalf("Upsert = %d %v", n, err)
	}
	eqCall(t, fake(b).last(t), `insert into "users" ("email", "name") values (?, ?), (?, ?) on conflict ("email") do update set "email" = "excluded"."email", "name" = "excluded"."name"`, "foo", "bar", "foo2", "bar2")

	b = lite()
	if _, err := b.From("users").Upsert(bg, upsertRows, []string{"email"}, []any{"name"}); err != nil {
		t.Fatal(err)
	}
	eqCall(t, fake(b).last(t), `insert into "users" ("email", "name") values (?, ?), (?, ?) on conflict ("email") do update set "name" = "excluded"."name"`, "foo", "bar", "foo2", "bar2")

	// A Golara addition: explicit update values.
	b = lite()
	if _, err := b.From("users").Upsert(bg, upsertRows[:1], []string{"email"}, []any{Pair{"name", "baz"}}); err != nil {
		t.Fatal(err)
	}
	eqCall(t, fake(b).last(t), `insert into "users" ("email", "name") values (?, ?) on conflict ("email") do update set "name" = ?`, "foo", "bar", "baz")
}

// Source: DatabaseQueryBuilderTest::testUpdateMethodWithJoinsOnSQLite
func TestSQLiteUpdateWithJoinsOrLimit(t *testing.T) {
	updated(t, lite().From("users").Where("users.id", ">", 1).Limit(3).Oldest("id"), setFooBar,
		`update "users" set "email" = ?, "name" = ? where "rowid" in (select "users"."rowid" from "users" where "users"."id" > ? order by "id" asc limit 3)`, "foo", "bar", 1)
	updated(t, lite().From("users").Join("orders", "users.id", "=", "orders.user_id").Where("users.id", "=", 1), setFooBar,
		`update "users" set "email" = ?, "name" = ? where "rowid" in (select "users"."rowid" from "users" inner join "orders" on "users"."id" = "orders"."user_id" where "users"."id" = ?)`, "foo", "bar", 1)
	updated(t, lite().From("users").Join("orders", joinOrdersWhere), setFooBar,
		`update "users" set "email" = ?, "name" = ? where "rowid" in (select "users"."rowid" from "users" inner join "orders" on "users"."id" = "orders"."user_id" and "users"."id" = ?)`, "foo", "bar", 1)
	updated(t, lite().From("users as u").Join("orders as o", "u.id", "=", "o.user_id"), setFooBar,
		`update "users" as "u" set "email" = ?, "name" = ? where "rowid" in (select "u"."rowid" from "users" as "u" inner join "orders" as "o" on "u"."id" = "o"."user_id")`, "foo", "bar")
	// Without joins or a limit it is a plain update.
	updated(t, lite().From("users").Where("id", 1), setFooBar, `update "users" set "email" = ?, "name" = ? where "id" = ?`, "foo", "bar", 1)
}

// Source: DatabaseQueryBuilderTest::testDeleteMethod, testDeleteWithJoinMethod (SQLite parts)
func TestSQLiteDeleteWithJoinsOrLimit(t *testing.T) {
	del := func(id ...any) func(*Builder) (int64, error) {
		return func(b *Builder) (int64, error) { return b.Delete(bg, id...) }
	}
	updated(t, lite().From("users").Where("email", "=", "foo").OrderBy("id").Limit(1), del(),
		`delete from "users" where "rowid" in (select "users"."rowid" from "users" where "email" = ? order by "id" asc limit 1)`, "foo")
	updated(t, lite().From("users").Join("contacts", "users.id", "=", "contacts.id").Where("users.email", "=", "foo").OrderBy("users.id").Limit(1), del(),
		`delete from "users" where "rowid" in (select "users"."rowid" from "users" inner join "contacts" on "users"."id" = "contacts"."id" where "users"."email" = ? order by "users"."id" asc limit 1)`, "foo")
	updated(t, lite().From("users as u").Join("contacts as c", "u.id", "=", "c.id"), del(),
		`delete from "users" as "u" where "rowid" in (select "u"."rowid" from "users" as "u" inner join "contacts" as "c" on "u"."id" = "c"."id")`)
	updated(t, lite().From("users").Where("email", "foo"), del(), `delete from "users" where "email" = ?`, "foo")
}

// Source: DatabaseQueryBuilderTest::testTruncateMethod, testTruncateMethodWithPrefix,
// testTruncateMethodWithPrefixAndSchema (SQLite parts)
func TestSQLiteTruncate(t *testing.T) {
	for _, c := range []struct {
		prefix, table string
		want          []Statement
	}{
		{"", "users", []Statement{{`delete from sqlite_sequence where name = ?`, []any{"users"}}, {`delete from "users"`, nil}}},
		{"prefix_", "users", []Statement{{`delete from sqlite_sequence where name = ?`, []any{"prefix_users"}}, {`delete from "prefix_users"`, nil}}},
		{"prefix_", "my_schema.users", []Statement{{`delete from "my_schema".sqlite_sequence where name = ?`, []any{"prefix_users"}}, {`delete from "my_schema"."prefix_users"`, nil}}},
	} {
		b := lite(c.prefix).From(c.table)
		if err := b.Truncate(bg); err != nil {
			t.Fatal(err)
		}
		calls := fake(b).calls
		if len(calls) != 2 {
			t.Fatalf("%d statements", len(calls))
		}
		for i, w := range c.want {
			if calls[i].method != "statement" {
				t.Fatalf("method = %s", calls[i].method)
			}
			eqCall(t, calls[i], w.SQL, w.Bindings...)
		}
	}
	if err := lite().From("a.b.c").Truncate(bg); err == nil {
		t.Fatal("three-part reference accepted")
	}
}

// Source: DatabaseQueryBuilderTest::testSQLiteUpdateWrappingJsonArray
func TestSQLiteUpdateWrappingJSONArray(t *testing.T) {
	created := time.Date(2019, 8, 6, 0, 0, 0, 0, time.UTC)
	updated(t, lite().From("users"), func(b *Builder) (int64, error) {
		return b.UpdatePairs(bg,
			Pair{"options", map[string]any{"2fa": false, "presets": []string{"laravel", "vue"}}},
			Pair{"group_id", Raw("45")},
			Pair{"created_at", created},
		)
	}, `update "users" set "options" = ?, "group_id" = 45, "created_at" = ?`, `{"2fa":false,"presets":["laravel","vue"]}`, created)
}

// Source: DatabaseQueryBuilderTest::testSQLiteUpdateWrappingNestedJsonArray
func TestSQLiteUpdateWrappingNestedJSONArray(t *testing.T) {
	created := time.Date(2019, 8, 6, 0, 0, 0, 0, time.UTC)
	updated(t, lite().From("users"), func(b *Builder) (int64, error) {
		return b.UpdatePairs(bg,
			Pair{"options->name", "Taylor"},
			Pair{"group_id", Raw("45")},
			Pair{"options->security", map[string]any{"2fa": false, "presets": []string{"laravel", "vue"}}},
			Pair{"options->sharing->twitter", "username"},
			Pair{"created_at", created},
		)
	}, `update "users" set "group_id" = 45, "created_at" = ?, "options" = json_patch(ifnull("options", json('{}')), json(?))`,
		created, `{"name":"Taylor","security":{"2fa":false,"presets":["laravel","vue"]},"sharing":{"twitter":"username"}}`)
}

// Source: DatabaseQueryBuilderTest::testSQLiteUpdateWrappingJsonPathArrayIndex
func TestSQLiteUpdateWrappingJSONPathArrayIndex(t *testing.T) {
	updated(t, lite().From("users").Where("options->[1]->2fa", true), func(b *Builder) (int64, error) {
		return b.UpdatePairs(bg, Pair{"options->[1]->2fa", false}, Pair{"meta->tags[0][2]", "large"})
	}, `update "users" set "options" = json_patch(ifnull("options", json('{}')), json(?)), "meta" = json_patch(ifnull("meta", json('{}')), json(?)) where json_extract("options", '$[1]."2fa"') = true`,
		`{"[1]":{"2fa":false}}`, `{"tags[0][2]":"large"}`)
}

// JSON update details beyond the source tests: a plain column merged with
// its JSON group, qualified selectors, numeric keys and later paths that
// replace scalar values.
func TestSQLiteUpdateJSONGroups(t *testing.T) {
	updated(t, lite().From("users"), func(b *Builder) (int64, error) {
		return b.UpdatePairs(bg, Pair{"options", "ignored"}, Pair{"name", "n"}, Pair{"users.options->a", 1})
	}, `update "users" set "options" = json_patch(ifnull("options", json('{}')), json(?)), "name" = ?`, `{"a":1}`, "n")
	updated(t, lite().From("users"), func(b *Builder) (int64, error) {
		return b.UpdatePairs(bg, Pair{"list->0", "a"}, Pair{"list->1", "b"})
	}, `update "users" set "list" = json_patch(ifnull("list", json('{}')), json(?))`, `["a","b"]`)
	updated(t, lite().From("users"), func(b *Builder) (int64, error) {
		return b.UpdatePairs(bg, Pair{"o->a", 1}, Pair{"o->a->b", 2})
	}, `update "users" set "o" = json_patch(ifnull("o", json('{}')), json(?))`, `{"a":{"b":2}}`)
	updated(t, lite().From("users"), func(b *Builder) (int64, error) {
		return b.UpdatePairs(bg, Pair{"tags", []string{"x"}}, Pair{"data", []byte("raw")})
	}, `update "users" set "tags" = ?, "data" = ?`, `["x"]`, []byte("raw"))
	// A selector whose path holds a dot keeps the source framework's
	// Str::after behaviour: the value is patched as is.
	updated(t, lite().From("users"), func(b *Builder) (int64, error) {
		return b.UpdatePairs(bg, Pair{"a->b.c", "v"})
	}, `update "users" set "c" = json_patch(ifnull("c", json('{}')), json(?))`, "v")
	_, err := lite().From("users").UpdatePairs(bg, Pair{"o->a", func() {}})
	errContains(t, err, "json")
}

// Source: DatabaseQueryBuilderTest::testSqliteWrappingJson
func TestSQLiteWrappingJSON(t *testing.T) {
	eq(t, lite().Select("items->price").From("users").Where("users.items->price", "=", 1).OrderBy("items->price"),
		`select json_extract("items", '$."price"') from "users" where json_extract("users"."items", '$."price"') = ? order by json_extract("items", '$."price"') asc`, 1)
	eq(t, lite().Select("*").From("users").Where("items->price->in_usd", "=", 1),
		`select * from "users" where json_extract("items", '$."price"."in_usd"') = ?`)
	eq(t, lite().Select("*").From("users").Where("items->price->in_usd", "=", 1).Where("items->age", "=", 2),
		`select * from "users" where json_extract("items", '$."price"."in_usd"') = ? and json_extract("items", '$."age"') = ?`)
	eq(t, lite().Select("*").From("users").Where("items->available", "=", true),
		`select * from "users" where json_extract("items", '$."available"') = true`)
}

// Source: DatabaseQueryBuilderTest::testSQLiteOrderBy
func TestSQLiteOrderBy(t *testing.T) {
	eq(t, lite().Select("*").From("users").OrderBy("email", "desc"), `select * from "users" order by "email" desc`)
}

// Source: DatabaseQueryBuilderTest::testWhereJsonContainsSqlite, testWhereJsonDoesntContainSqlite
func TestSQLiteWhereJSONContains(t *testing.T) {
	eq(t, lite().Select("*").From("users").WhereJSONContains("options", "en"),
		`select * from "users" where exists (select 1 from json_each("options") where "json_each"."value" is ?)`, "en")
	eq(t, lite().Select("*").From("users").WhereJSONContains("users.options->language", "en"),
		`select * from "users" where exists (select 1 from json_each("users"."options", '$."language"') where "json_each"."value" is ?)`, "en")
	eq(t, lite().Select("*").From("users").WhereJSONDoesntContain("options", "en"),
		`select * from "users" where not exists (select 1 from json_each("options") where "json_each"."value" is ?)`, "en")
	eq(t, lite().Select("*").From("users").WhereJSONDoesntContain("users.options->language", "en"),
		`select * from "users" where not exists (select 1 from json_each("users"."options", '$."language"') where "json_each"."value" is ?)`, "en")
}

// Source: DatabaseQueryBuilderTest::testWhereJsonContainsKeySqlite, testWhereJsonDoesntContainKeySqlite
func TestSQLiteWhereJSONContainsKey(t *testing.T) {
	eqNoBind(t, lite().Select("*").From("users").WhereJSONContainsKey("users.options->languages"),
		`select * from "users" where json_type("users"."options", '$."languages"') is not null`)
	eqNoBind(t, lite().Select("*").From("users").WhereJSONContainsKey("options->language->primary"),
		`select * from "users" where json_type("options", '$."language"."primary"') is not null`)
	eq(t, lite().Select("*").From("users").Where("id", "=", 1).OrWhereJSONContainsKey("options->languages"),
		`select * from "users" where "id" = ? or json_type("options", '$."languages"') is not null`, 1)
	eqNoBind(t, lite().Select("*").From("users").WhereJSONContainsKey("options->languages[0][1]"),
		`select * from "users" where json_type("options", '$."languages"[0][1]') is not null`)
	eqNoBind(t, lite().Select("*").From("users").WhereJSONDoesntContainKey("options->languages"),
		`select * from "users" where not json_type("options", '$."languages"') is not null`)
	eq(t, lite().Select("*").From("users").Where("id", "=", 1).OrWhereJSONDoesntContainKey("options->languages"),
		`select * from "users" where "id" = ? or not json_type("options", '$."languages"') is not null`, 1)
	eq(t, lite().Select("*").From("users").Where("id", "=", 1).OrWhereJSONDoesntContainKey("options->languages[0][1]"),
		`select * from "users" where "id" = ? or not json_type("options", '$."languages"[0][1]') is not null`, 1)
}

// Source: DatabaseQueryBuilderTest::testWhereJsonLengthSqlite
func TestSQLiteWhereJSONLength(t *testing.T) {
	eq(t, lite().Select("*").From("users").WhereJSONLength("options", 0),
		`select * from "users" where json_array_length("options") = ?`, int64(0))
	eq(t, lite().Select("*").From("users").WhereJSONLength("users.options->languages", ">", 0),
		`select * from "users" where json_array_length("users"."options", '$."languages"') > ?`, int64(0))
	eq(t, lite().Select("*").From("users").Where("id", "=", 1).OrWhereJSONLength("options->languages", Raw("0")),
		`select * from "users" where "id" = ? or json_array_length("options", '$."languages"') = 0`, 1)
	eq(t, lite().Select("*").From("users").Where("id", "=", 1).OrWhereJSONLength("options->languages", ">", Raw("0")),
		`select * from "users" where "id" = ? or json_array_length("options", '$."languages"') > 0`, 1)
}

// Source: DatabaseQueryBuilderTest::testUseIndexSqlite, testForceIndexSqlite,
// testForceIndexSqliteIgnoresPrimaryKey, testForceIndexSqliteIgnoresMultipleIndexes,
// testForceIndexSqliteRejectsInvalidIndexNames, testIgnoreIndexSqlite
func TestSQLiteIndexHints(t *testing.T) {
	eq(t, lite().Select("foo").From("users").UseIndex("test_index"), `select "foo" from "users"`)
	eq(t, lite().Select("foo").From("users").ForceIndex("test_index"), `select "foo" from "users" indexed by test_index`)
	eq(t, lite().Select("foo").From("users").ForceIndex("PRIMARY"), `select "foo" from "users"`)
	eq(t, lite().Select("foo").From("users").ForceIndex("test_index, other_index"), `select "foo" from "users"`)
	sqlErr(t, lite().Select("foo").From("users").ForceIndex("test_index, other index"), "index name contains invalid characters")
	eq(t, lite().Select("foo").From("users").IgnoreIndex("test_index"), `select "foo" from "users"`)
	_, err := lite().Select("foo").From("users").ForceIndex("bad name").ToSQL()
	if !errors.Is(err, errInvalidIndexName) {
		t.Fatalf("err = %v", err)
	}
}

// SQLite has no row locks: lock clauses compile to nothing.
func TestSQLiteLocks(t *testing.T) {
	eq(t, lite().Select("*").From("foo").Where("bar", "=", "baz").LockForUpdate(), `select * from "foo" where "bar" = ?`, "baz")
	eq(t, lite().Select("*").From("foo").Where("bar", "=", "baz").SharedLock(), `select * from "foo" where "bar" = ?`, "baz")
	eq(t, lite().Select("*").From("foo").Where("bar", "=", "baz").Lock("for update skip locked"), `select * from "foo" where "bar" = ?`, "baz")
}

// The grammar is registered for the sqlite driver.
func TestSQLiteRegistered(t *testing.T) {
	d, ok := GrammarFor("sqlite")
	if !ok {
		t.Fatal("sqlite not registered")
	}
	if _, ok := d.Grammar.(SQLiteGrammar); !ok {
		t.Fatalf("grammar = %T", d.Grammar)
	}
	if _, ok := d.Processor.(SQLiteProcessor); !ok {
		t.Fatalf("processor = %T", d.Processor)
	}
	if ops := (SQLiteGrammar{}).Operators(); len(ops) != len(sqliteOperators) {
		t.Fatalf("operators = %v", ops)
	}
}
