# Use a second database connection

Use this when part of the data lives in another database: page views kept apart from the application's tables, a reporting replica, a legacy database you read from. You add a named connection next to the default one, then point queries, models and migrations at it by name. [Query builder](../database/queries.md#connections) lists the connection methods; this page puts them together for one extra database.

## Configure the connection

The framework builds the built-in connections (`sqlite`, `mysql`, `mariadb`, `pgsql`) from `.env`. Add yours in `config/config.go`, reading its settings from variables of its own:

```go group=reporting
func Configure(r *config.Repository) error {
	return r.Set("database.connections.reporting", map[string]any{
		"driver":   "sqlite",
		"database": env.String("REPORTING_DB_DATABASE", "database/reporting.sqlite"),
	})
}
```

A server database takes the same keys as the built-in connections: `driver`, then `url`, or `host`, `port`, `database`, `username` and `password`. The connection opens on first use, so a wrong setting fails at the first query, not at boot.

## Query it

`app.DB().Connection("reporting")` returns the connection, and the query builder starts from it as from the default one:

```go group=reporting
func TopPaths(ctx context.Context, app *foundation.App) ([]database.Record, error) {
	conn, err := app.DB().Connection("reporting")
	if err != nil {
		return nil, err
	}
	return query.Table(conn, "page_views").
		Select("path").
		SelectRaw("count(*) as views").
		GroupBy("path").
		OrderByDesc("views").
		Limit(10).
		Get(ctx)
}
```

## Point a model at it

Name the connection in the model directive, then run `golara gen models app/models`. Every query and save of the model uses it, with no change to the calling code:

```go gen=models group=reporting
// PageView lives in the reporting database.
//
//golara:model connection=reporting
type PageView struct {
	strata.IDModel
	Path string `db:"path" fillable:""`
}

func recordView(c *http.Ctx) error {
	if _, err := strata.Query[*PageView](c).Create(c, map[string]any{"path": c.Query("path")}); err != nil {
		return err
	}
	return c.NoContent(204)
}
```

## Migrate it

A migration runs on the default connection unless it names another with `migrate.Connection`:

```go group=reporting
func init() {
	migrate.Register("2026_12_13_000002_create_page_views_table",
		func(ctx context.Context, s *schema.Builder) error {
			return s.Create(ctx, "page_views", func(t *schema.Blueprint) {
				t.ID()
				t.String("path")
				t.Timestamps()
			})
		},
		func(ctx context.Context, s *schema.Builder) error {
			return s.DropIfExists(ctx, "page_views")
		},
		migrate.Connection("reporting"),
	)
}
```

`go run ./cmd/app migrate` runs it with the others. It is recorded in the `migrations` table of the default connection, so `migrate:status` and `migrate:rollback` see it as usual. For SQLite, create the empty `database/reporting.sqlite` file first: `migrate` offers to create the default connection's file only, and otherwise stops with "Database file at path [database/reporting.sqlite] does not exist".

`migrate:fresh` drops the tables of the default connection only. The reporting tables stay, so the next `create table` fails with "table already exists". Empty the second database first: `go run ./cmd/app db:wipe --database=reporting`, then `migrate:fresh`.

## Transactions

A transaction belongs to one connection. Start it on the reporting connection (`page_view_archive` is another table there); the queries that receive its `ctx` and run on that connection, models included, are inside it:

```go group=reporting
func Archive(ctx context.Context, app *foundation.App) error {
	conn, err := app.DB().Connection("reporting")
	if err != nil {
		return err
	}
	return conn.Transaction(ctx, func(ctx context.Context) error {
		if err := conn.Statement(ctx, "insert into page_view_archive (path) select path from page_views"); err != nil {
			return err
		}
		_, err := strata.Query[*PageView](ctx).Where(PageViewColPath, "!=", "").Delete(ctx)
		return err
	})
}
```

A query on the default connection with the same `ctx` is not part of this transaction: an error rolls back the reporting changes and leaves the default database's writes in place. There is no transaction across two databases.

## Testing it

Point the connection at an in-memory database in `.env.testing`:

```sh
REPORTING_DB_DATABASE=:memory:
```

`gtest.RefreshDatabase()` runs every migration, including the reporting ones on their connection, and each test application has its own in-memory databases. The database assertions take the connection name as their last argument:

```go group=reporting
func TestTopPaths(t *testing.T) {
	app := gtest.NewApp(t, bootstrap.App, gtest.RefreshDatabase())
	ctx := app.Context()

	for _, path := range []string{"/a", "/b", "/a"} {
		if err := strata.Save(ctx, &PageView{Path: path}); err != nil {
			t.Fatal(err)
		}
	}
	app.AssertDatabaseCount("page_views", 3, "reporting")

	rows, err := TopPaths(ctx, app.App)
	if err != nil {
		t.Fatal(err)
	}
	if got := rows[0].Value("path"); got != "/a" {
		t.Fatalf("top path = %v, want /a", got)
	}
}
```

## Related

- [Query builder](../database/queries.md): connections, `AddConnection` and `ConnectUsing` for connections made at run time.
- [Migrations](../database/migrations.md): `migrate.Connection` and the `--database` flag.
- [Configuration](../getting-started/configuration.md): `env` and `WithConfig` hooks.
- [Database tests](../testing/database.md): `RefreshDatabase` and the database assertions.

<!-- go:prelude
var bootstrap struct{ App func() *foundation.Builder }
-->
