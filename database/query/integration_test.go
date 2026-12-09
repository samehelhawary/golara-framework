package query

import (
	"context"
	"errors"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/database"
)

// The Postgres integration tests run against the docker compose service:
//
//	docker compose up -d postgres
//	GOLARA_DB_INTEGRATION=1 go test ./database/query/
//
// GOLARA_DB_PGSQL_URL overrides the default URL.
func pgConn(t *testing.T) *database.Connection {
	t.Helper()
	if os.Getenv("GOLARA_DB_INTEGRATION") == "" {
		t.Skip("set GOLARA_DB_INTEGRATION=1 to run against docker compose")
	}
	u := os.Getenv("GOLARA_DB_PGSQL_URL")
	if u == "" {
		u = "postgres://golara:secret@127.0.0.1:5432/golara?sslmode=disable"
	}
	cfg, err := database.ParseConnectionConfig("pgsql", map[string]any{"url": u, "timezone": "UTC", "search_path": "public"})
	if err != nil {
		t.Fatal(err)
	}
	c, err := database.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := c.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Disconnect() })
	return c
}

func setupPG(t *testing.T, c *database.Connection) {
	t.Helper()
	ctx := context.Background()
	stmts := []string{
		"drop table if exists golara_q_posts",
		"drop table if exists golara_q_users",
		`create table golara_q_users (id serial primary key, email varchar(100) not null unique, name varchar(100), votes integer not null default 0,
			options jsonb not null default '{}', created_at timestamp)`,
		"create table golara_q_posts (id serial primary key, user_id integer not null references golara_q_users(id), title varchar(100) not null)",
	}
	for _, s := range stmts {
		if err := c.Statement(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		_ = c.Statement(ctx, "drop table if exists golara_q_posts")
		_ = c.Statement(ctx, "drop table if exists golara_q_users")
	})
}

func TestPostgresIntegration(t *testing.T) {
	c := pgConn(t)
	setupPG(t, c)
	ctx := context.Background()
	users := func() *Builder { return Table(c, "golara_q_users") }
	posts := func() *Builder { return Table(c, "golara_q_posts") }

	// Inserts and ids.
	id, err := users().InsertGetID(ctx, map[string]any{"email": "a@x", "name": "Ann", "votes": 3, "options": `{"lang":"en","tags":["a","b"]}`})
	if err != nil || id != 1 {
		t.Fatalf("InsertGetID = %d %v", id, err)
	}
	if err := users().Insert(ctx, map[string]any{"email": "b@x", "name": "Bob", "votes": 5}, map[string]any{"email": "c@x", "name": "Cy", "votes": 0}); err != nil {
		t.Fatal(err)
	}
	if n, err := users().InsertOrIgnore(ctx, map[string]any{"email": "a@x", "name": "dup"}); err != nil || n != 0 {
		t.Fatalf("InsertOrIgnore = %d %v", n, err)
	}
	ret, err := users().InsertOrIgnoreReturning(ctx, []map[string]any{{"email": "d@x", "name": "Di"}, {"email": "a@x", "name": "dup"}}, []any{"id", "email"}, []any{"email"})
	if err != nil || len(ret) != 1 || ret[0].Value("email") != "d@x" {
		t.Fatalf("InsertOrIgnoreReturning = %v %v", ret, err)
	}
	if err := posts().Insert(ctx, map[string]any{"user_id": 1, "title": "hello"}, map[string]any{"user_id": 2, "title": "world"}); err != nil {
		t.Fatal(err)
	}

	// Reads.
	if n, err := users().Count(ctx); err != nil || n != 4 {
		t.Fatalf("Count = %d %v", n, err)
	}
	if v, err := users().Max(ctx, "votes"); err != nil || toInt64(v) != 5 {
		t.Fatalf("Max = %v %v", v, err)
	}
	if v, err := users().Sum(ctx, "votes"); err != nil || toInt64(v) != 8 {
		t.Fatalf("Sum = %v (%T) %v", v, v, err)
	}
	names, err := users().OrderBy("email").Pluck(ctx, "name")
	if err != nil || !reflect.DeepEqual(names, []any{"Ann", "Bob", "Cy", "Di"}) {
		t.Fatalf("Pluck = %v %v", names, err)
	}
	r, ok, err := users().Where("email", "b@x").First(ctx)
	if err != nil || !ok || r.Value("name") != "Bob" {
		t.Fatalf("First = %v %v %v", r, ok, err)
	}
	if _, err := users().Where("email", "zzz").FirstOrFail(ctx); !errors.Is(err, ErrRecordNotFound) {
		t.Fatalf("FirstOrFail = %v", err)
	}
	if ok, err := users().Where("votes", ">", 4).Exists(ctx); err != nil || !ok {
		t.Fatalf("Exists = %v %v", ok, err)
	}
	got, err := users().WhereIn("email", []string{"a@x", "c@x"}).OrderByDesc("email").Pluck(ctx, "email")
	if err != nil || !reflect.DeepEqual(got, []any{"c@x", "a@x"}) {
		t.Fatalf("WhereIn = %v %v", got, err)
	}
	got, err = users().WhereLike("name", "a%").Pluck(ctx, "name")
	if err != nil || !reflect.DeepEqual(got, []any{"Ann"}) {
		t.Fatalf("WhereLike (ilike) = %v %v", got, err)
	}
	got, err = users().Where("options->lang", "en").Pluck(ctx, "email")
	if err != nil || !reflect.DeepEqual(got, []any{"a@x"}) {
		t.Fatalf("JSON where = %v %v", got, err)
	}
	got, err = users().WhereJSONContains("options->tags", []string{"b"}).Pluck(ctx, "email")
	if err != nil || !reflect.DeepEqual(got, []any{"a@x"}) {
		t.Fatalf("WhereJSONContains = %v %v", got, err)
	}
	got, err = users().WhereJSONContainsKey("options->lang").Pluck(ctx, "email")
	if err != nil || !reflect.DeepEqual(got, []any{"a@x"}) {
		t.Fatalf("WhereJSONContainsKey (?? operator) = %v %v", got, err)
	}
	got, err = users().Select("golara_q_users.email").Join("golara_q_posts", "golara_q_posts.user_id", "=", "golara_q_users.id").
		Where("golara_q_posts.title", "world").Pluck(ctx, "email")
	if err != nil || !reflect.DeepEqual(got, []any{"b@x"}) {
		t.Fatalf("Join = %v %v", got, err)
	}
	got, err = users().WhereExists(func(q *Builder) {
		q.SelectRaw("1").From("golara_q_posts").WhereColumn("golara_q_posts.user_id", "golara_q_users.id")
	}).OrderBy("id").Pluck(ctx, "email")
	if err != nil || !reflect.DeepEqual(got, []any{"a@x", "b@x"}) {
		t.Fatalf("WhereExists = %v %v", got, err)
	}
	u := users().Select("email").Where("votes", ">", 4)
	u.Union(users().Select("email").Where("votes", 0))
	got, err = u.OrderBy("email").Pluck(ctx, "email")
	if err != nil || !reflect.DeepEqual(got, []any{"b@x", "c@x", "d@x"}) {
		t.Fatalf("Union = %v %v", got, err)
	}
	if n, err := u.Count(ctx); err != nil || n != 3 {
		t.Fatalf("union Count = %d %v", n, err)
	}
	got, err = users().OrderByDesc("votes").GroupLimit(1, "name").OrderBy("name").Pluck(ctx, "email")
	if err != nil || len(got) != 4 {
		t.Fatalf("GroupLimit = %v %v", got, err)
	}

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
	for r, err := range users().LazyByID(ctx, 2, "", "") {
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

	// Updates.
	if n, err := users().Where("email", "a@x").Update(ctx, map[string]any{"options->lang": "fr"}); err != nil || n != 1 {
		t.Fatalf("JSON Update = %d %v", n, err)
	}
	if v, err := users().Where("email", "a@x").Value(ctx, "options->lang"); err != nil || v != "fr" {
		t.Fatalf("JSON value = %v %v", v, err)
	}
	if n, err := users().Where("email", "b@x").Increment(ctx, "votes", 2); err != nil || n != 1 {
		t.Fatalf("Increment = %d %v", n, err)
	}
	if n, err := users().Join("golara_q_posts", "golara_q_posts.user_id", "=", "golara_q_users.id").
		Where("golara_q_posts.title", "hello").Update(ctx, map[string]any{"name": "Annie"}); err != nil || n != 1 {
		t.Fatalf("Update with join (ctid) = %d %v", n, err)
	}
	if n, err := users().Join("golara_q_posts", "golara_q_posts.user_id", "=", "golara_q_users.id").
		Where("golara_q_posts.title", "world").UpdateFrom(ctx, map[string]any{"name": "Bobby"}); err != nil || n != 1 {
		t.Fatalf("UpdateFrom = %d %v", n, err)
	}
	if _, err := users().Upsert(ctx, []map[string]any{{"email": "c@x", "name": "Cyrus", "votes": 1}, {"email": "e@x", "name": "Eve", "votes": 1}}, []string{"email"}, []any{"name"}); err != nil {
		t.Fatal(err)
	}
	names, err = users().OrderBy("email").Pluck(ctx, "name")
	if err != nil || !reflect.DeepEqual(names, []any{"Annie", "Bobby", "Cyrus", "Di", "Eve"}) {
		t.Fatalf("after updates = %v %v", names, err)
	}
	if ok, err := users().UpdateOrInsert(ctx, map[string]any{"email": "f@x"}, map[string]any{"name": "Fay"}); err != nil || !ok {
		t.Fatalf("UpdateOrInsert = %v %v", ok, err)
	}

	// Raw SQL rendering round-trips through the server.
	raw, err := users().Where("email", "o'k").ToRawSQL()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Select(ctx, raw); err != nil {
		t.Fatalf("raw SQL %s: %v", raw, err)
	}

	// Locks inside a transaction.
	if err := c.Transaction(ctx, func(ctx context.Context) error {
		_, err := users().Where("email", "a@x").LockForUpdate().Get(ctx)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	// Deletes and truncate.
	if n, err := posts().Join("golara_q_users", "golara_q_users.id", "=", "golara_q_posts.user_id").Where("golara_q_users.email", "a@x").Delete(ctx); err != nil || n != 1 {
		t.Fatalf("Delete with join = %d %v", n, err)
	}
	if n, err := users().OrderBy("id").Limit(1).Where("email", "f@x").Delete(ctx); err != nil || n != 1 {
		t.Fatalf("Delete with limit = %d %v", n, err)
	}
	if err := posts().Truncate(ctx); err != nil {
		t.Fatal(err)
	}
	if n, _ := posts().Count(ctx); n != 0 {
		t.Fatalf("posts after truncate = %d", n)
	}
}
