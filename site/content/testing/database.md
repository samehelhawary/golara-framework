# Database tests

A test that touches the database needs two things: tables that match the migrations, and data that does not leak into the next test. The database options of the test application provide both, and the application has assertions that query the database.

```go
func TestPublishPost(t *testing.T) {
	app := gtest.NewApp(t, bootstrap.App, gtest.RefreshDatabase())
	post, err := factories.PostFactory.CreateOne(app.Context(), map[string]any{"title": "Hello"})
	if err != nil {
		t.Fatal(err)
	}

	app.Post("/posts/1/publish", nil).AssertRedirect()

	gtest.AssertModelExists(app, post)
	app.AssertDatabaseHas("posts", map[string]any{"title": "Hello", "published": true})
}
```

<!-- go:prelude
var bootstrap struct{ App func() *foundation.Builder }

type User struct {
	strata.IDModel
	Name  string
	Email string
}

type Post struct {
	strata.IDModel
	Title     string
	Published bool
	DeletedAt *time.Time
}

var factories = struct {
	UserFactory *factory.Factory[*User]
	PostFactory *factory.Factory[*Post]
}{}
-->

## Choosing a strategy

Each strategy is an option of `gtest.NewApp`. Use one per test application.

| Option | Schema | Isolation between tests | Writes |
|---|---|---|---|
| `gtest.RefreshDatabase()` | `migrate:fresh` once per test process; for every test with an in-memory SQLite database | A transaction around the test, rolled back when it ends | Not committed |
| `gtest.DatabaseTransactions()` | Not touched: the database must be migrated already | A transaction around the test, rolled back when it ends | Not committed |
| `gtest.DatabaseMigrations()` | `migrate:fresh` before each test, `migrate:rollback` after it | A new schema for each test | Committed |
| `gtest.DatabaseTruncation()` | `migrate:fresh` once per test process; for every test with an in-memory SQLite database | Every table is emptied before each test | Committed |
| `gtest.DatabasePerTest()` | `migrate:fresh` on a database created for the test | A database of its own, dropped when the test ends | Committed |

`RefreshDatabase` is the default choice: it is the fastest, and the test never sees another test's rows. The other strategies exist for the cases it does not cover.

- Use `DatabaseTransactions` when something else migrates the database, such as a step of the build before `go test`.
- Use `DatabaseMigrations` to exercise the migrations themselves, `down` steps included. It is the slowest.
- Use `DatabaseTruncation` or `DatabasePerTest` when the code under test must see committed rows: it opens its own connection, or runs in a goroutine or another process that does not carry the test's context.
- Use `DatabasePerTest` for such tests when they also run in parallel.

### The test transaction

Under `RefreshDatabase` and `DatabaseTransactions`, the test application opens a transaction when it boots and rolls it back when the test ends. Requests the test sends, console commands it runs and `app.Context()` all run inside it, so the test and the application see the same uncommitted rows:

```go
app := gtest.NewApp(t, bootstrap.App, gtest.RefreshDatabase())

app.Post("/posts", map[string]any{"title": "Hello"}).AssertRedirect()

posts, err := strata.Query[*Post](app.Context()).Where("title", "Hello").Get(app.Context())
if err != nil || len(posts) != 1 {
	t.Fatalf("got %d posts: %v", len(posts), err)
}
```

The application's own transactions become savepoints inside the test transaction, and their after-commit callbacks run when those savepoints are released, since the test transaction itself is never committed.

Always pass `app.Context()` (or the context of the request) to the queries a test makes. A query made with `context.Background()` runs outside the transaction: it does not see the test's rows, and what it writes is not rolled back.

### Truncation

`DatabaseTruncation` empties every table before each test except the migrations table and the ones named with `gtest.ExceptTables(...)`. Rows are committed, and the last test's rows stay in the database after the run.

```go
app := gtest.NewApp(t, bootstrap.App,
	gtest.DatabaseTruncation(gtest.ExceptTables("countries", "currencies")),
)
app.AssertDatabaseEmpty("posts")
```

It is meant for a database that outlives one test application: a server, or a SQLite file. With an in-memory SQLite database each application has a database of its own, so it is migrated for every test and there is nothing to truncate; `RefreshDatabase` does the same there.

### A database per test

`DatabasePerTest` points the connection at a new database before the application boots, and migrates it. For SQLite that is a new file in a temporary directory. For PostgreSQL, MySQL, MariaDB and SQL Server it creates a database named after the configured one with a `_test_<random>` suffix, and drops it when the test ends; the configured user needs the right to create and drop databases.

```go
func TestImport(t *testing.T) {
	t.Parallel()
	app := gtest.NewApp(t, bootstrap.App, gtest.DatabasePerTest())

	app.Command("orders:import testdata/orders.csv").AssertSuccessful()
	app.AssertDatabaseCount("orders", 3)
}
```

### Options of the strategies

Each strategy takes the same options.

| Option | Effect |
|---|---|
| `gtest.Seed(seeder...)` | Run `DatabaseSeeder`, or the named seeder, after migrating; with `DatabaseTransactions`, inside the test transaction |
| `gtest.Connections(names...)` | Prepare these connections instead of the default one |
| `gtest.MigrateArgs(args...)` | Add arguments to the `migrate:fresh` call, such as `--path=database/migrations/testing` or `--drop-views`. No effect on `DatabaseTransactions`, which does not migrate |
| `gtest.ExceptTables(tables...)` | Tables `DatabaseTruncation` leaves alone. No effect on the other strategies |

## Seeding

`gtest.Seed()` seeds as part of migrating. With `RefreshDatabase` on a server that happens once per test process, outside the test transaction, so the seeded rows are there for every test and are not rolled back. With `DatabaseTruncation` the seeder runs again after each truncation. `DatabaseTransactions` does not migrate, so `gtest.DatabaseTransactions(gtest.Seed())` runs the seeder for every test inside the test transaction, and the seeded rows are rolled back with the test.

`app.Seed(seeders...)` runs `DatabaseSeeder`, or the named seeders, during a test and inside its transaction:

```go
app := gtest.NewApp(t, bootstrap.App, gtest.RefreshDatabase(gtest.Seed("RoleSeeder")))
app.AssertDatabaseHas("roles", map[string]any{"name": "admin"})

app.Seed("UserSeeder")
app.AssertDatabaseCount("users", 50)
```

See [Seeding](../database/seeding.md#testing) for writing seeders.

## Factories

[Factories](../strata/factories.md) are the usual way to arrange the rows of one test. Pass `app.Context()`, so the rows are written inside the test's transaction:

```go
app := gtest.NewApp(t, bootstrap.App, gtest.RefreshDatabase())

user, err := factories.UserFactory.CreateOne(app.Context(), map[string]any{"name": "Ann"})
if err != nil {
	t.Fatal(err)
}
if _, err := factories.PostFactory.Count(3).Create(app.Context()); err != nil {
	t.Fatal(err)
}

app.ActingAs(authprovider.Wrap(user)).Get("/posts").AssertOk().AssertSee("Ann")
app.AssertDatabaseCount("posts", 3)
```

Tests that create the same model many times usually wrap the factory call in a helper that fails the test on an error, as the authentication starter does:

```go
func createUser(t *testing.T, app *gtest.App, states ...any) *User {
	t.Helper()
	u, err := factories.UserFactory.CreateOne(app.Context(), states...)
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	return u
}
```

`factory.SeedT(t)` seeds the fake data and logs the seed when the test fails, so the run can be repeated with the same data. The seed is package-wide, so it does not give reproducible data to tests that run in parallel.

## Database assertions

The assertions are methods of the test application. They return the application, so they chain. Each takes an optional connection name as its last argument and queries the default connection without one. They query inside the test transaction, so they see the rows the test and its requests wrote.

| Assertion | Passes when |
|---|---|
| `AssertDatabaseHas(table, data, connection...)` | A row of the table matches every column of `data`; a `nil` value matches `NULL` |
| `AssertDatabaseMissing(table, data, connection...)` | No row matches |
| `AssertDatabaseCount(table, count, connection...)` | The table has `count` rows |
| `AssertDatabaseEmpty(table, connection...)` | The table has no rows |
| `AssertSoftDeletedIn(table, data, deletedAt, connection...)` | A row matches `data` and its `deletedAt` column is not `NULL`; an empty `deletedAt` means `deleted_at` |
| `AssertNotSoftDeletedIn(table, data, deletedAt, connection...)` | A row matches `data` and its `deletedAt` column is `NULL` |
| `ExpectsDatabaseQueryCount(count, connection...)` | The connection runs exactly `count` queries from that call until the test ends |

```go
app := gtest.NewApp(t, bootstrap.App, gtest.RefreshDatabase())

app.Delete("/posts/1", nil).AssertRedirect("/posts")

app.AssertDatabaseHas("posts", map[string]any{"id": 2, "deleted_at": nil}).
	AssertDatabaseMissing("comments", map[string]any{"post_id": 1}).
	AssertSoftDeletedIn("posts", map[string]any{"id": 1}, "")
```

When `AssertDatabaseHas` or `AssertDatabaseMissing` fails, the message shows up to ten rows of the table, which usually makes the difference obvious.

`ExpectsDatabaseQueryCount` is checked when the test ends. Call it after the arrangement and before the code under test, to catch a query inside a loop:

```go
app := gtest.NewApp(t, bootstrap.App, gtest.RefreshDatabase())
if _, err := factories.PostFactory.Count(20).Create(app.Context()); err != nil {
	t.Fatal(err)
}

app.ExpectsDatabaseQueryCount(2) // the posts, and their authors in one query
app.Get("/posts").AssertOk()
```

## Model assertions

The model assertions are functions, because they need the model's type. They look the row up by the model's primary key, in the model's table and on the model's connection.

| Assertion | Passes when |
|---|---|
| `gtest.AssertModelExists(app, model)` | The model's row exists |
| `gtest.AssertModelMissing(app, model)` | The model's row does not exist |
| `gtest.AssertSoftDeleted(app, model)` | The row exists and is soft deleted |
| `gtest.AssertNotSoftDeleted(app, model)` | The row exists and is not soft deleted |

The two soft delete assertions fail for a model that does not use soft deletes.

```go
app := gtest.NewApp(t, bootstrap.App, gtest.RefreshDatabase())
post, err := factories.PostFactory.CreateOne(app.Context())
if err != nil {
	t.Fatal(err)
}

app.Delete("/posts/1", nil).AssertRedirect("/posts")
gtest.AssertSoftDeleted(app, post)

app.Delete("/posts/1/force", nil).AssertRedirect("/posts")
gtest.AssertModelMissing(app, post)
```

To check the columns of a model after a request, load it again with the test's context and compare its fields:

```go
app := gtest.NewApp(t, bootstrap.App, gtest.RefreshDatabase())

app.Patch("/posts/1", map[string]any{"title": "Changed"}).AssertRedirect()

post, ok, err := strata.Find[*Post](app.Context(), 1)
if err != nil || !ok {
	t.Fatalf("find post 1: %v (found: %v)", err, ok)
}
if post.Title != "Changed" {
	t.Errorf("title = %q", post.Title)
}
```

## Multiple connections

A strategy prepares the default connection only. Name the connections to prepare with `gtest.Connections(...)`; with `RefreshDatabase` each gets its own migration run and its own test transaction, rolled back in reverse order.

```go
app := gtest.NewApp(t, bootstrap.App,
	gtest.RefreshDatabase(gtest.Connections("mysql", "reporting")),
)

app.Post("/orders", map[string]any{"sku": "A1"}).AssertRedirect()

app.AssertDatabaseHas("orders", map[string]any{"sku": "A1"})
app.AssertDatabaseCount("order_facts", 1, "reporting")
```

When you name connections, name every one the test writes to, the default one included. A connection left out is neither migrated nor wrapped in a transaction, so writes to it are committed. The database assertions take the connection as their last argument; the model assertions use the connection the model declares.

## SQLite in memory or a real server

<!-- starter-layout -->
A new application's `.env.testing` uses an in-memory SQLite database (`DB_CONNECTION=sqlite`, `DB_DATABASE=:memory:`).

| | In-memory SQLite | A server (PostgreSQL, MySQL, MariaDB, SQL Server) |
|---|---|---|
| Setup | None | A running server and a test database |
| Scope of a database | One test application: every `NewApp` gets its own, empty database | Shared by every test of the run |
| `RefreshDatabase` | Migrates for every test | Migrates once per test process |
| Parallel tests | Safe: each application uses its own database; Strata, seeders and the `exists` and `unique` rules find it through the test's context | Each test has its own transaction, but they share the tables and may wait on each other's locks |
| Fidelity | SQLite's types, constraints and SQL dialect | The production database's |

In-memory SQLite is the fast default, and it suits tests whose queries go through Strata and the query builder. Run the suite against the production database as well when the application uses raw SQL, database-specific column types or locking. The environment decides, so the tests do not change:

```bash
DB_CONNECTION=pgsql DB_DATABASE=app_test go test -p 1 ./...
```

`-p 1` matters with a server. `go test` runs the tests of each package in a separate process, several at a time, and "once per test process" means each of those processes runs `migrate:fresh` on the shared database. Run the packages one at a time, or give each test its own database with `DatabasePerTest`.

Never point the tests at a database whose data you need: `migrate:fresh` drops every table.

## Related

- [Getting started](getting-started.md): the test application and its other options.
- [HTTP tests](http.md) and [Console tests](console.md): the code that writes the rows.
- [Factories](../strata/factories.md) and [Seeding](../database/seeding.md): arranging data.
- [Migrations](../database/migrations.md#testing): testing the migrations.
- [Queries](../database/queries.md): connections and transactions.
- [Time](time.md): freezing the timestamps a test writes.

Package reference: [testing](https://pkg.go.dev/github.com/samehelhawary/golara-framework/testing).
