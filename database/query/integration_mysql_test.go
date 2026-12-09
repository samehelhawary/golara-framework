package query

import (
	"context"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/database"
)

// The MySQL and MariaDB integration tests run against the docker compose
// services:
//
//	docker compose up -d mysql mariadb
//	GOLARA_DB_INTEGRATION=1 go test ./database/query/
//
// GOLARA_DB_MYSQL_URL and GOLARA_DB_MARIADB_URL override the default URLs.
func myIntegrationConn(t *testing.T, driver string, options map[string]any) *database.Connection {
	t.Helper()
	if os.Getenv("GOLARA_DB_INTEGRATION") == "" {
		t.Skip("set GOLARA_DB_INTEGRATION=1 to run against docker compose")
	}
	u := os.Getenv("GOLARA_DB_" + strings.ToUpper(driver) + "_URL")
	if u == "" {
		u = map[string]string{"mysql": "mysql://root@127.0.0.1:3306/golara", "mariadb": "mariadb://root@127.0.0.1:3307/golara"}[driver]
	}
	raw := map[string]any{"url": u, "timezone": "+00:00", "charset": "utf8mb4", "collation": "utf8mb4_unicode_ci", "strict": true}
	for k, v := range options {
		raw[k] = v
	}
	cfg, err := database.ParseConnectionConfig(driver, raw)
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

func mySetup(t *testing.T, c *database.Connection) {
	t.Helper()
	ctx := context.Background()
	stmts := []string{
		"drop table if exists golara_my_posts",
		"drop table if exists golara_my_users",
		"create table golara_my_users (id bigint unsigned auto_increment primary key, email varchar(100) not null unique, name varchar(100), " +
			"votes int not null default 0, options json null, bio text null, fulltext key golara_my_users_bio (bio)) engine=InnoDB",
		"create table golara_my_posts (id bigint unsigned auto_increment primary key, user_id bigint unsigned not null, title varchar(100) not null) engine=InnoDB",
	}
	for _, s := range stmts {
		if err := c.Statement(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		_ = c.Statement(ctx, "drop table if exists golara_my_posts")
		_ = c.Statement(ctx, "drop table if exists golara_my_users")
	})
}

// myStrings converts driver values (often []byte on MySQL) to strings.
func myStrings(vs []any) []string {
	out := make([]string, len(vs))
	for i, v := range vs {
		out[i] = anyString(v)
	}
	return out
}

func TestMySQLIntegration(t *testing.T) {
	for _, driver := range []string{"mysql", "mariadb"} {
		t.Run(driver, func(t *testing.T) { myIntegration(t, driver) })
	}
}

func myIntegration(t *testing.T, driver string) {
	options := map[string]any{}
	if driver == "mysql" {
		options["use_upsert_alias"] = true // MySQL 8.0.19+; MariaDB has no row alias
	}
	c := myIntegrationConn(t, driver, options)
	mySetup(t, c)
	ctx := context.Background()
	users := func() *Builder { return Table(c, "golara_my_users") }
	posts := func() *Builder { return Table(c, "golara_my_posts") }
	pluck := func(b *Builder, col string) []string {
		t.Helper()
		vs, err := b.Pluck(ctx, col)
		if err != nil {
			t.Fatalf("Pluck: %v", err)
		}
		return myStrings(vs)
	}
	want := func(got []string, w ...string) {
		t.Helper()
		if len(w) == 0 {
			w = []string{}
		}
		if !reflect.DeepEqual(got, w) {
			t.Fatalf("got %q, want %q", got, w)
		}
	}

	// Inserts, ids and insert ignore.
	id, err := users().InsertGetID(ctx, map[string]any{"email": "a@x", "name": "Ann", "votes": 3,
		"options": `{"lang":"en","tags":["a","b"],"admin":true,"gone":null}`, "bio": "Go databases and query builders"})
	if err != nil || id != 1 {
		t.Fatalf("InsertGetID = %d %v", id, err)
	}
	if err := users().Insert(ctx, map[string]any{"email": "b@x", "name": "Bob", "votes": 5, "options": `{"lang":"fr","admin":false}`, "bio": "cooking"}); err != nil {
		t.Fatal(err)
	}
	if err := users().Insert(ctx, map[string]any{"email": "c@x", "name": "Cy", "votes": 0}); err != nil {
		t.Fatal(err)
	}
	if n, err := users().InsertOrIgnore(ctx, map[string]any{"email": "a@x", "name": "dup"}); err != nil || n != 0 {
		t.Fatalf("InsertOrIgnore = %d %v", n, err)
	}
	if driver == "mariadb" {
		ret, err := users().InsertOrIgnoreReturning(ctx, []map[string]any{{"email": "d@x", "name": "Di"}, {"email": "a@x", "name": "dup"}}, []any{"id", "email"}, nil)
		if err != nil || len(ret) != 1 || anyString(ret[0].Value("email")) != "d@x" {
			t.Fatalf("InsertOrIgnoreReturning = %v %v", ret, err)
		}
	} else if err := users().Insert(ctx, map[string]any{"email": "d@x", "name": "Di"}); err != nil {
		t.Fatal(err)
	}
	if err := posts().Insert(ctx, map[string]any{"user_id": 1, "title": "hello"}, map[string]any{"user_id": 2, "title": "world"}); err != nil {
		t.Fatal(err)
	}

	// Reads, JSON and full text.
	if n, err := users().Count(ctx); err != nil || n != 4 {
		t.Fatalf("Count = %d %v", n, err)
	}
	want(pluck(users().Where("options->lang", "en"), "email"), "a@x")
	want(pluck(users().Where("options->admin", true), "email"), "a@x")
	want(pluck(users().Where("options->admin", false), "email"), "b@x")
	want(pluck(users().WhereJSONContains("options->tags", []string{"b"}), "email"), "a@x")
	want(pluck(users().WhereJSONContainsKey("options->tags"), "email"), "a@x")
	want(pluck(users().WhereJSONLength("options->tags", 2), "email"), "a@x")
	want(pluck(users().WhereNull("options->gone").WhereNotNull("options"), "email"), "a@x", "b@x")
	want(pluck(users().WhereNotNull("options->lang").OrderBy("options->lang"), "email"), "a@x", "b@x")
	want(pluck(users().WhereJSONOverlaps("options->tags", []string{"z", "a"}), "email"), "a@x")
	want(pluck(users().WhereFullText("bio", "databases"), "email"), "a@x")
	want(pluck(users().WhereFullText("bio", "+cooking", FullTextOptions{Mode: "boolean"}), "email"), "b@x")
	want(pluck(users().WhereLike("name", "ann"), "email"), "a@x")
	want(pluck(users().WhereLike("name", "ann", true), "email"))
	want(pluck(users().WhereBinary("name", "Ann"), "email"), "a@x")
	want(pluck(users().WhereNullSafeEquals("bio", nil).OrderBy("email"), "email"), "c@x", "d@x")
	want(pluck(users().Where("name", "sounds like", "Bobb"), "email"), "b@x")
	want(pluck(users().UseIndex("primary").Where("id", 1), "email"), "a@x")
	want(pluck(users().InRandomOrder("7").Where("id", 1), "email"), "a@x")
	want(pluck(users().Select("golara_my_users.email").StraightJoin("golara_my_posts", "golara_my_posts.user_id", "=", "golara_my_users.id").
		Where("golara_my_posts.title", "world"), "email"), "b@x")
	want(pluck(users().Timeout(5).Where("votes", ">", 4), "email"), "b@x")
	titles := pluck(posts().GroupLimit(1, "user_id").OrderBy("id"), "title") // one row per user; ties in laravel_row are unordered
	slices.Sort(titles)
	want(titles, "hello", "world")
	if driver == "mysql" {
		want(pluck(users().Select("golara_my_users.email").JoinLateral(func(q *Builder) {
			q.From("golara_my_posts").WhereColumn("golara_my_posts.user_id", "golara_my_users.id").Limit(1)
		}, "p").Where("p.title", "hello"), "email"), "a@x")
	}

	// Updates: JSON columns, order and limit, joins.
	if _, err := users().Where("email", "a@x").UpdatePairs(ctx, Pair{"options->lang", "de"}, Pair{"options->admin", false},
		Pair{"options->tags", []string{"x"}}, Pair{"options->n", 7}); err != nil {
		t.Fatal(err)
	}
	r, ok, err := users().Where("email", "a@x").First(ctx, "options->lang as lang", "options->admin as admin", "options->n as n")
	if err != nil || !ok || anyString(r.Value("lang")) != "de" || !slices.Contains([]string{"false", "0"}, anyString(r.Value("admin"))) || // MariaDB's FALSE is the integer 0
		anyString(r.Value("n")) != "7" {
		t.Fatalf("JSON update = %v %v %v", r, ok, err)
	}
	want(pluck(users().WhereJSONContains("options->tags", "x"), "email"), "a@x")
	if n, err := users().OrderBy("id").Limit(2).Update(ctx, map[string]any{"votes": 9}); err != nil || n != 2 {
		t.Fatalf("Update with limit = %d %v", n, err)
	}
	if n, err := users().Join("golara_my_posts", "golara_my_posts.user_id", "=", "golara_my_users.id").
		Where("golara_my_posts.title", "world").Update(ctx, map[string]any{"golara_my_users.name": "Robert"}); err != nil || n != 1 {
		t.Fatalf("Update with join = %d %v", n, err)
	}
	want(pluck(users().Where("name", "Robert"), "email"), "b@x")

	// Upsert (alias on MySQL, values() on MariaDB).
	if _, err := users().Upsert(ctx, []map[string]any{{"email": "a@x", "name": "Anna", "votes": 1}, {"email": "e@x", "name": "Eve", "votes": 1}},
		[]string{"email"}, []any{"name"}); err != nil {
		t.Fatal(err)
	}
	want(pluck(users().WhereIn("email", []string{"a@x", "e@x"}).OrderBy("email"), "name"), "Anna", "Eve")

	// Locks in a transaction.
	err = c.Transaction(ctx, func(ctx context.Context) error {
		if _, err := users().Where("email", "a@x").LockForUpdate().Get(ctx); err != nil {
			return err
		}
		_, err := users().Where("email", "b@x").SharedLock().Get(ctx)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	// Deletes: order and limit, joins.
	if n, err := users().Where("votes", ">=", 0).OrderByDesc("id").Limit(1).Delete(ctx); err != nil || n != 1 {
		t.Fatalf("Delete with limit = %d %v", n, err)
	}
	if n, err := users().Join("golara_my_posts", "golara_my_posts.user_id", "=", "golara_my_users.id").
		Where("golara_my_posts.title", "hello").Delete(ctx); err != nil || n != 1 {
		t.Fatalf("Delete with join = %d %v", n, err)
	}
	want(pluck(users().OrderBy("email"), "email"), "b@x", "c@x", "d@x")

	// Raw SQL and truncate.
	raw, err := users().Where("name", "O'Neil").ToRawSQL()
	if err != nil || !strings.Contains(raw, `'O\'Neil'`) {
		t.Fatalf("ToRawSQL = %s %v", raw, err)
	}
	if _, err := c.Select(ctx, raw); err != nil {
		t.Fatalf("raw SQL does not run: %v", err)
	}
	if err := posts().Truncate(ctx); err != nil {
		t.Fatal(err)
	}
	if n, err := posts().Count(ctx); err != nil || n != 0 {
		t.Fatalf("after truncate = %d %v", n, err)
	}
}

// *database.Connection reports its server version, so the MySQL grammar
// picks the window-function group limit on MySQL 8 and MariaDB.
var _ ServerVersioner = (*database.Connection)(nil)

func TestIntegrationMySQLGroupLimitForm(t *testing.T) {
	for _, driver := range []string{"mysql", "mariadb"} {
		c := myIntegrationConn(t, driver, nil)
		b := Table(c, "users")
		if legacy := (MySQLGrammar{}).UseLegacyGroupLimit(b); legacy {
			t.Errorf("%s (%s) uses the legacy group limit", driver, c.ServerVersion())
		}
	}
}
