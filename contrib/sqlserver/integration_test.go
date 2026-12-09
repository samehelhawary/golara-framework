package sqlserver

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
)

// ssIntegration opens a connection to the docker compose SQL Server:
//
//	docker compose --profile sqlserver up -d sqlserver
//	GOLARA_DB_INTEGRATION=1 go test ./...   (from contrib/sqlserver)
//
// GOLARA_DB_SQLSRV_PASSWORD overrides the sa password.
func ssIntegration(t *testing.T) *database.Connection {
	t.Helper()
	if os.Getenv("GOLARA_DB_INTEGRATION") == "" {
		t.Skip("set GOLARA_DB_INTEGRATION=1 to run against docker compose")
	}
	password := os.Getenv("GOLARA_DB_SQLSRV_PASSWORD")
	if password == "" {
		password = "Golara!Secret123"
	}
	cfg, err := database.ParseConnectionConfig("sqlsrv", map[string]any{
		"driver": DriverName, "host": "127.0.0.1", "port": 1433, "database": "master",
		"username": "sa", "password": password, "encrypt": "disable", "trust_server_certificate": "true",
		"isolation_level": "READ COMMITTED",
	})
	if err != nil {
		t.Fatal(err)
	}
	c, err := database.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Disconnect() })
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	for {
		_, err := c.Select(ctx, "select 1 as [one]")
		if err == nil {
			break
		}
		if ctx.Err() != nil {
			t.Fatalf("SQL Server did not become ready: %v", err)
		}
		time.Sleep(time.Second)
	}
	return c
}

func TestIntegration(t *testing.T) {
	c := ssIntegration(t)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(c.Statement(ctx, "drop table if exists [golara_users]"))
	must(c.Statement(ctx, "create table [golara_users] ([id] bigint identity primary key, [email] nvarchar(255) not null unique, [name] nvarchar(255) null, [votes] int not null default 0, [meta] nvarchar(max) null)"))
	t.Cleanup(func() { _ = c.Statement(context.Background(), "drop table if exists [golara_users]") })
	users := func() *query.Builder { return query.Table(c, "golara_users") }

	// insertGetId through scope_identity(), with placeholders rewritten to @pN.
	id, err := users().InsertGetID(ctx, map[string]any{"email": "a@x.io", "name": "Ann", "meta": `{"langs":["en","fr"],"admin":true}`})
	must(err)
	if id != 1 {
		t.Fatalf("first id = %d", id)
	}
	must(users().Insert(ctx, map[string]any{"email": "b@x.io", "name": "Bob", "votes": 3}, map[string]any{"email": "c@x.io", "name": "Cy", "votes": 5}))

	// Literal "?" in strings and brackets survive the rewrite.
	rows, err := c.Select(ctx, "select '?' as [q], [email] as [what?] from [golara_users] where [id] = ?", 1)
	must(err)
	if len(rows) != 1 || rows[0].Value("q") != "?" || rows[0].Value("what?") != "a@x.io" {
		t.Fatalf("rows = %+v", rows)
	}

	// Paging: top, and offset/fetch with and without an order.
	if n, err := users().Count(ctx); err != nil || n != 3 {
		t.Fatalf("count = %d %v", n, err)
	}
	got, err := users().OrderBy("id").Limit(2).Pluck(ctx, "email")
	must(err)
	if len(got) != 2 || got[0] != "a@x.io" {
		t.Fatalf("top = %v", got)
	}
	got, err = users().OrderBy("id").Offset(1).Limit(1).Pluck(ctx, "email")
	must(err)
	if len(got) != 1 || got[0] != "b@x.io" {
		t.Fatalf("offset/fetch = %v", got)
	}
	got, err = users().Offset(2).Pluck(ctx, "email")
	must(err)
	if len(got) != 1 {
		t.Fatalf("offset without order = %v", got)
	}

	// Exists, JSON, null-safe equals, union.
	if ok, err := users().Where("votes", ">", 4).Exists(ctx); err != nil || !ok {
		t.Fatalf("exists = %v %v", ok, err)
	}
	if ok, err := users().Where("votes", ">", 100).Exists(ctx); err != nil || ok {
		t.Fatalf("not exists = %v %v", ok, err)
	}
	if n, err := users().WhereJSONContains("meta->langs", "fr").Count(ctx); err != nil || n != 1 {
		t.Fatalf("json contains = %d %v", n, err)
	}
	if n, err := users().WhereJSONLength("meta->langs", 2).Count(ctx); err != nil || n != 1 {
		t.Fatalf("json length = %d %v", n, err)
	}
	if n, err := users().Where("meta->admin", true).Count(ctx); err != nil || n != 1 {
		t.Fatalf("json boolean = %d %v", n, err)
	}
	if n, err := users().WhereNullSafeEquals("name", "Bob").Count(ctx); err != nil || n != 1 {
		t.Fatalf("null safe = %d %v", n, err)
	}
	if n, err := users().Where("id", 1).Union(users().Where("id", 2)).Count(ctx); err != nil || n != 2 {
		t.Fatalf("union count = %d %v", n, err)
	}

	// Updates: top, ordered top subquery, increment.
	if n, err := users().OrderByDesc("votes").Limit(1).Update(ctx, map[string]any{"name": "Top"}); err != nil || n != 1 {
		t.Fatalf("ordered top update = %d %v", n, err)
	}
	if v, err := users().Where("email", "c@x.io").Value(ctx, "name"); err != nil || v != "Top" {
		t.Fatalf("updated = %v %v", v, err)
	}
	if _, err := users().Where("id", 1).Increment(ctx, "votes", 2); err != nil {
		t.Fatal(err)
	}

	// Upsert through merge.
	n, err := users().Upsert(ctx, []map[string]any{{"email": "a@x.io", "name": "Ann2", "votes": 9}, {"email": "d@x.io", "name": "Dee", "votes": 1}}, []string{"email"}, []any{"name"})
	must(err)
	if n != 2 {
		t.Fatalf("upsert affected = %d", n)
	}
	if v, _ := users().Where("email", "a@x.io").Value(ctx, "name"); v != "Ann2" {
		t.Fatalf("upsert update = %v", v)
	}

	// Unique violations are detected.
	err = users().Insert(ctx, map[string]any{"email": "a@x.io"})
	var uv *database.UniqueConstraintViolationError
	if !errors.As(err, &uv) {
		t.Fatalf("duplicate insert err = %v", err)
	}

	// Locks and savepoints inside transactions.
	must(c.Transaction(ctx, func(ctx context.Context) error {
		if _, _, err := users().Where("id", 1).LockForUpdate().First(ctx); err != nil {
			return err
		}
		inner := c.Transaction(ctx, func(ctx context.Context) error {
			if _, err := users().Where("id", 2).Delete(ctx); err != nil {
				return err
			}
			return errors.New("roll back the savepoint")
		})
		if inner == nil {
			return errors.New("inner transaction did not fail")
		}
		_, err := users().Where("id", 3).SharedLock().Get(ctx)
		return err
	}))
	if ok, _ := users().Where("id", 2).Exists(ctx); !ok {
		t.Fatal("the savepoint rollback lost row 2")
	}

	// Deletes: top and ordered top subquery.
	if n, err := users().OrderByDesc("id").Limit(1).Delete(ctx); err != nil || n != 1 {
		t.Fatalf("ordered delete = %d %v", n, err)
	}
	if ok, _ := users().Where("email", "d@x.io").Exists(ctx); ok {
		t.Fatal("ordered delete removed the wrong row")
	}
	if n, err := users().Limit(1).Delete(ctx); err != nil || n != 1 {
		t.Fatalf("top delete = %d %v", n, err)
	}
	must(users().Truncate(ctx))
	if n, _ := users().Count(ctx); n != 0 {
		t.Fatalf("after truncate = %d", n)
	}
}
