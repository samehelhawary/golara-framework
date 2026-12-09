package query

import (
	"context"
	"reflect"
	"testing"

	"github.com/samehelhawary/golara-framework/database"
)

// liteConn opens an in-memory SQLite database (pure Go, always available)
// with a users and a posts table.
func liteConn(t *testing.T) *database.Connection {
	t.Helper()
	cfg, err := database.ParseConnectionConfig("sqlite", map[string]any{"driver": "sqlite", "database": ":memory:", "foreign_key_constraints": true})
	if err != nil {
		t.Fatal(err)
	}
	c, err := database.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Disconnect() })
	ctx := context.Background()
	for _, s := range []string{
		`create table users (id integer primary key autoincrement, email varchar not null unique, name varchar collate nocase,
			votes integer not null default 0, options text not null default '{}', created_at datetime)`,
		"create index users_votes_index on users (votes)",
		"create table posts (id integer primary key autoincrement, user_id integer not null references users(id) on delete cascade, title varchar not null)",
	} {
		if err := c.Statement(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	return c
}

func litePluck(t *testing.T, b *Builder, column string, want ...any) {
	t.Helper()
	got, err := b.Pluck(context.Background(), column)
	if err != nil {
		t.Fatalf("Pluck: %v", err)
	}
	if want == nil {
		want = []any{}
	}
	if got == nil {
		got = []any{}
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Pluck = %#v, want %#v", got, want)
	}
}

func liteValue(t *testing.T, b *Builder, column string, want any) {
	t.Helper()
	got, err := b.Value(context.Background(), column)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("Value(%s) = %#v %v, want %#v", column, got, err, want)
	}
}

func TestSQLiteExecution(t *testing.T) {
	c := liteConn(t)
	ctx := context.Background()
	users := func() *Builder { return Table(c, "users") }
	posts := func() *Builder { return Table(c, "posts") }

	// Inserts and ids.
	id, err := users().InsertGetID(ctx, map[string]any{"email": "a@x", "name": "Ann", "votes": 3,
		"options": `{"lang":"en","tags":["a","b"],"active":true}`, "created_at": "2015-12-21 22:30:15"})
	if err != nil || id != 1 {
		t.Fatalf("InsertGetID = %d %v", id, err)
	}
	if err := users().Insert(ctx,
		map[string]any{"email": "b@x", "name": "Bob", "votes": 5, "created_at": "2016-05-01 08:00:00"},
		map[string]any{"email": "c@x", "name": "cy", "votes": 0, "created_at": "2014-05-21 23:59:59"}); err != nil {
		t.Fatal(err)
	}
	if n, err := users().InsertOrIgnore(ctx, map[string]any{"email": "a@x", "name": "dup"}); err != nil || n != 0 {
		t.Fatalf("InsertOrIgnore = %d %v", n, err)
	}
	ret, err := users().InsertOrIgnoreReturning(ctx, []map[string]any{{"email": "d@x", "name": "Di"}, {"email": "a@x", "name": "dup"}}, []any{"id", "email"}, []any{"email"})
	if err != nil || len(ret) != 1 || ret[0].Value("email") != "d@x" {
		t.Fatalf("InsertOrIgnoreReturning = %v %v", ret, err)
	}
	if n, err := Table(c, "posts").InsertOrIgnoreUsing(ctx, []any{"user_id", "title"}, func(q *Builder) {
		q.Select("id", Raw("'first'")).From("users").Where("votes", ">", 2)
	}); err != nil || n != 2 {
		t.Fatalf("InsertOrIgnoreUsing = %d %v", n, err)
	}

	// Reads: aggregates, dates, likes, JSON, unions, group limit, hints.
	if n, err := users().Count(ctx); err != nil || n != 4 {
		t.Fatalf("Count = %d %v", n, err)
	}
	if v, err := users().Sum(ctx, "votes"); err != nil || toInt64(v) != 8 {
		t.Fatalf("Sum = %v %v", v, err)
	}
	if v, err := users().Max(ctx, "votes"); err != nil || toInt64(v) != 5 {
		t.Fatalf("Max = %v %v", v, err)
	}
	litePluck(t, users().WhereDate("created_at", "2015-12-21"), "email", "a@x")
	litePluck(t, users().WhereYear("created_at", ">", 2014).OrderBy("id"), "email", "a@x", "b@x")
	litePluck(t, users().WhereMonth("created_at", 5).OrderBy("id"), "email", "b@x", "c@x")
	litePluck(t, users().WhereDay("created_at", 1), "email", "b@x")
	litePluck(t, users().WhereTime("created_at", ">=", "22:00:00").OrderBy("id"), "email", "a@x", "c@x")
	litePluck(t, users().WhereLike("name", "c%").OrderBy("id"), "email", "c@x")
	litePluck(t, users().WhereLike("name", "C%", true), "email")
	litePluck(t, users().WhereLike("name", "B_b", true), "email", "b@x")
	litePluck(t, users().WhereNotLike("name", "%n%", true).OrderBy("id"), "email", "b@x", "c@x", "d@x")
	litePluck(t, users().WhereNullSafeEquals("created_at", nil), "email", "d@x")
	litePluck(t, users().Where("options->lang", "en"), "email", "a@x")
	litePluck(t, users().Where("options->active", true), "email", "a@x")
	litePluck(t, users().WhereJSONContains("options->tags", "b"), "email", "a@x")
	litePluck(t, users().WhereJSONDoesntContain("options->tags", "b").OrderBy("id"), "email", "b@x", "c@x", "d@x")
	litePluck(t, users().WhereJSONContainsKey("options->tags[1]"), "email", "a@x")
	litePluck(t, users().WhereJSONLength("options->tags", 2), "email", "a@x")
	litePluck(t, users().Select("options->lang as lang").Where("id", 1), "lang", "en")
	litePluck(t, users().ForceIndex("users_votes_index").Where("votes", ">", 4), "email", "b@x")
	litePluck(t, users().LockForUpdate().Where("id", 2), "email", "b@x")
	u := users().Select("email").Where("votes", ">", 4)
	u.Union(users().Select("email").Where("votes", 0))
	litePluck(t, u.Clone().OrderBy("email"), "email", "b@x", "c@x", "d@x")
	if n, err := u.Count(ctx); err != nil || n != 3 {
		t.Fatalf("union Count = %d %v", n, err)
	}
	litePluck(t, posts().OrderBy("id").GroupLimit(1, "user_id").OrderBy("user_id"), "title", "first", "first")

	// Chunking and streaming.
	var seen []any
	if _, err := users().OrderBy("id").Chunk(ctx, 3, func(rs []database.Record, _ int) error {
		for _, r := range rs {
			seen = append(seen, r.Value("email"))
		}
		return nil
	}); err != nil || len(seen) != 4 {
		t.Fatalf("Chunk = %v %v", seen, err)
	}
	seen = nil
	for r, err := range users().LazyByID(ctx, 3, "", "") {
		if err != nil {
			t.Fatal(err)
		}
		seen = append(seen, r.Value("email"))
	}
	if len(seen) != 4 {
		t.Fatalf("LazyByID = %v", seen)
	}
	n := 0
	for _, err := range users().OrderBy("id").Cursor(ctx) {
		if err != nil {
			t.Fatal(err)
		}
		n++
	}
	if n != 4 {
		t.Fatalf("Cursor rows = %d", n)
	}

	// Upserts.
	if _, err := users().Upsert(ctx, []map[string]any{{"email": "a@x", "name": "Anne", "votes": 7}, {"email": "e@x", "name": "Ed", "votes": 1}}, []string{"email"}, []any{"name"}); err != nil {
		t.Fatal(err)
	}
	litePluck(t, users().WhereIn("email", []string{"a@x", "e@x"}).OrderBy("email"), "name", "Anne", "Ed")
	litePluck(t, users().Where("email", "a@x"), "votes", int64(3))

	// Updates: JSON patches, joins and limits use rowid.
	if n, err := users().Where("email", "a@x").UpdatePairs(ctx, Pair{"options->lang", "fr"}, Pair{"options->prefs->dark", true}, Pair{"votes", 4}); err != nil || n != 1 {
		t.Fatalf("JSON Update = %d %v", n, err)
	}
	liteValue(t, users().Where("email", "a@x"), "options->lang", "fr")
	liteValue(t, users().Where("email", "a@x"), "options->prefs->dark", int64(1))
	litePluck(t, users().WhereJSONLength("options->tags", 2), "email", "a@x") // untouched keys survive
	if n, err := users().Where("email", "b@x").Update(ctx, map[string]any{"options->lang": "de"}); err != nil || n != 1 {
		t.Fatalf("JSON Update on default = %d %v", n, err)
	}
	liteValue(t, users().Where("email", "b@x"), "options->lang", "de")
	if n, err := users().Join("posts", "posts.user_id", "=", "users.id").Where("posts.title", "first").Update(ctx, map[string]any{"votes": 10}); err != nil || n != 2 {
		t.Fatalf("Update with join = %d %v", n, err)
	}
	if n, err := users().OrderBy("id").Limit(1).Update(ctx, map[string]any{"name": "First"}); err != nil || n != 1 {
		t.Fatalf("Update with limit = %d %v", n, err)
	}
	litePluck(t, users().Where("name", "First"), "email", "a@x")
	if n, err := users().Where("email", "c@x").Increment(ctx, "votes", 2); err != nil || n != 1 {
		t.Fatalf("Increment = %d %v", n, err)
	}

	// Deletes: joins and limits use rowid.
	if n, err := posts().Join("users", "users.id", "=", "posts.user_id").Where("users.email", "b@x").Delete(ctx); err != nil || n != 1 {
		t.Fatalf("Delete with join = %d %v", n, err)
	}
	if n, err := users().Where("votes", "<", 3).OrderByDesc("id").Limit(1).Delete(ctx); err != nil || n != 1 {
		t.Fatalf("Delete with limit = %d %v", n, err)
	}
	litePluck(t, users().OrderBy("id"), "email", "a@x", "b@x", "c@x", "d@x")

	// Truncate resets the autoincrement sequence.
	if err := posts().Truncate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := users().Truncate(ctx); err != nil {
		t.Fatal(err)
	}
	id, err = users().InsertGetID(ctx, map[string]any{"email": "z@x"})
	if err != nil || id != 1 {
		t.Fatalf("InsertGetID after truncate = %d %v", id, err)
	}
	raw, err := users().Where("email", "z@x").ToRawSQL()
	if err != nil || raw != `select * from "users" where "email" = 'z@x'` {
		t.Fatalf("ToRawSQL = %s %v", raw, err)
	}
}

// The processor reads SQLite's own schema listings.
func TestSQLiteProcessorAgainstPragmas(t *testing.T) {
	c := liteConn(t)
	ctx := context.Background()
	if err := c.Statement(ctx, `create table gen (id integer primary key, price numeric collate rtrim, total integer as (price * 2) stored)`); err != nil {
		t.Fatal(err)
	}
	recs, err := c.Select(ctx, `select name, type, not "notnull" as "nullable", dflt_value as "default", pk as "primary", hidden as "extra" from pragma_table_xinfo('gen') order by cid`)
	if err != nil {
		t.Fatal(err)
	}
	sql, err := c.Scalar(ctx, `select sql from sqlite_master where type = 'table' and name = 'gen'`)
	if err != nil {
		t.Fatal(err)
	}
	cols := (SQLiteProcessor{}).ProcessColumnsSQL(recs, toString(sql))
	if len(cols) != 3 || !cols[0].AutoIncrement || cols[1].Collation == nil || *cols[1].Collation != "rtrim" ||
		cols[2].Generation == nil || cols[2].Generation.Type != "stored" || *cols[2].Generation.Expression != "price * 2" {
		t.Fatalf("columns = %+v", cols)
	}
}

func toString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []byte:
		return string(x)
	}
	return ""
}
