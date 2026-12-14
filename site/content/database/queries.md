# Database: query builder

Golara's query builder is the port of the source framework's: a fluent builder that compiles to SQL for PostgreSQL, MySQL, MariaDB and SQLite (SQL Server is a `contrib` module), with every value bound as a parameter. [Strata models](../strata/models.md) use it underneath; this page is about using it directly.

## Connections

`DB_CONNECTION` in `.env` picks the default connection, configured by `DB_URL` or `DB_HOST`, `DB_PORT`, `DB_DATABASE`, `DB_USERNAME` and `DB_PASSWORD`. A new application uses SQLite (`database/database.sqlite`).

`app.DB().Connection()` returns the default connection and `Connection("pgsql")` a named one. To add a connection at run time, `app.DB().AddConnection(cfg)` registers a `database.ConnectionConfig`, and `ConnectUsing(name, raw)` registers one from a raw map and returns the connection. Both fail when a connection of that name is already open; `ReplaceConnection(cfg)` and `ConnectUsing(name, raw, database.Replace())` replace it.

A builder starts from a connection and a table:

```go
func activeUsers(ctx context.Context, app *foundation.App) ([]database.Record, error) {
	conn, err := app.DB().Connection()
	if err != nil {
		return nil, err
	}
	return query.Table(conn, "users").
		Select("id", "name", "email").
		Where("active", true).
		OrderBy("name").
		Get(ctx)
}
```

Rows come back as `database.Record`s: `r.Value("name")` returns a column, `r.Get("name")` also reports whether it was selected, and `r.Map()` returns a `map[string]any`. Text columns are strings; other values keep the driver's type (`int64`, `float64`, `bool`, `time.Time`, `nil`).

### Raw SQL

The connection runs SQL directly, with `?` placeholders (rewritten to `$1, $2...` for PostgreSQL):

```go
func raw(ctx context.Context, conn *database.Connection) error {
	users, err := conn.Select(ctx, "select * from users where active = ?", true)
	if err != nil {
		return err
	}
	if err := conn.Insert(ctx, "insert into users (name, email) values (?, ?)", "Dayle", "dayle@example.com"); err != nil {
		return err
	}
	affected, err := conn.Update(ctx, "update users set votes = 100 where name = ?", "John")
	if err != nil {
		return err
	}
	_, _ = users, affected
	return conn.Statement(ctx, "drop table if exists old_users")
}
```

### Times

A `time.Time` keeps its instant through a column without a time zone (PostgreSQL's `timestamp`, MySQL's and MariaDB's `datetime`), whatever zone it is in: the connection writes it in UTC and reads it back as a UTC time. The `timezone` of a connection's configuration sets the server session's zone, which `now()` and PostgreSQL's `timestamptz` columns use; it does not change how a bound time is written. A `date` column takes the day of the time's own zone. SQLite stores times as text, in the zone the time is in.

### Quoted names on SQLite

SQLite, by default, reads a double-quoted name that is not a column as a string: `where "emial" = ?` compares the text `emial` instead of failing, so a misspelled column matches no rows, or every row when the value happens to equal the name, which an update or delete would then change. Golara turns that off: a misspelled column is a `no such column` error, as on the other databases. Raw SQL must quote strings with single quotes (`strftime('%Y', created_at)`). A connection whose raw SQL relies on the old reading sets `double_quoted_strings` to `true`:

```go ignore
"sqlite": map[string]any{"driver": "sqlite", "database": "database/database.sqlite", "double_quoted_strings": true},
```

### Connection pool

Each connection keeps a pool of database sessions, shared by every request and job of the process. A query takes a session from the pool and gives it back when it is done, so the sessions are opened once and reused.

By default a pool opens up to 25 sessions (`database.DefaultMaxOpen`) and keeps all of them open between queries. When 25 queries are already running, the next one waits for a session to come back rather than opening another, so one process never holds more than 25 connections to the server. Set the sizes in `.env`:

```sh
DB_MAX_OPEN=50   # sessions open at most; -1 is unlimited
DB_MAX_IDLE=50   # sessions kept open between queries (up to DB_MAX_OPEN); -1 keeps none
```

or per connection, with the keys `max_open`, `max_idle`, `conn_max_lifetime` and `conn_max_idle_time` (the last two in seconds or as a duration such as `"5m"`):

```go ignore
"pgsql": map[string]any{"driver": "pgsql", "host": "db", "max_open": 50, "conn_max_lifetime": "30m"},
```

- Keep `max_open` for all processes together under the server's connection limit (100 by default on PostgreSQL, 151 on MySQL): web servers, queue workers and scheduled commands each have their own pools.
- Keep `max_idle` close to `max_open`. A pool that keeps fewer opens and closes a session for most queries once more of them run at once: each costs a connection handshake, and at thousands a second the process runs out of local ports and queries fail with "cannot assign requested address".
- Raise `max_open` for queries that wait on the server (long reports, locks), which hold a session longer; a busy pool shows up as queries waiting rather than failing.
- `conn_max_lifetime` closes sessions after a time, for a load balancer or a proxy in front of the database that drops long-lived connections. MySQL closes a session idle for `wait_timeout`; the pool then opens a new one on the next query.

## Retrieving results

```go
func retrieving(ctx context.Context, conn *database.Connection) error {
	users := query.Table(conn, "users")

	first, found, err := users.Clone().Where("name", "John").First(ctx)
	if err != nil {
		return err
	}
	byID, ok, err := users.Clone().Find(ctx, 3)
	if err != nil {
		return err
	}
	email, err := users.Clone().Where("name", "John").Value(ctx, "email")
	if err != nil {
		return err
	}
	titles, err := query.Table(conn, "posts").Pluck(ctx, "title")
	if err != nil {
		return err
	}
	_, _, _, _, _, _ = first, found, byID, ok, email, titles
	return nil
}
```

A builder holds its clauses, so use `Clone()` to start several queries from one. `FirstOrFail` and `Sole` return an error when there is no row (and, for `Sole`, when there is more than one).

### Typed results

`query.ScanWith` converts each record with a function. `query.Scan` and `query.ScanOne` use a `ScanRecord(database.Record) error` method that you write on the type. To load Strata models, use `strata.Query` instead.

```go
type UserRow struct {
	ID   int64
	Name string
}

func typed(ctx context.Context, conn *database.Connection) ([]UserRow, error) {
	return query.ScanWith(ctx, query.Table(conn, "users").Select("id", "name"),
		func(r database.Record) (UserRow, error) {
			id, _ := r.Value("id").(int64)
			name, _ := r.Value("name").(string)
			return UserRow{ID: id, Name: name}, nil
		})
}
```

### Large results

`Chunk` hands rows to a callback a page at a time; return an error to stop (`query.ErrStop` stops without failing). `Lazy` returns an iterator that loads one chunk at a time:

```go
func large(ctx context.Context, conn *database.Connection) error {
	_, err := query.Table(conn, "users").OrderBy("id").Chunk(ctx, 100, func(rows []database.Record, page int) error {
		for _, r := range rows {
			_ = r.Value("email")
		}
		return nil
	})
	if err != nil {
		return err
	}
	for row, err := range query.Table(conn, "users").OrderBy("id").Lazy(ctx) {
		if err != nil {
			return err
		}
		_ = row
	}
	return nil
}
```

`ChunkByID` and `LazyByID` page by primary key, which is safe when the callback updates the rows.

### Aggregates

```go
func aggregates(ctx context.Context, conn *database.Connection) error {
	count, err := query.Table(conn, "users").Count(ctx)
	if err != nil {
		return err
	}
	maxPrice, err := query.Table(conn, "orders").Max(ctx, "price")
	if err != nil {
		return err
	}
	exists, err := query.Table(conn, "orders").Where("finalized", 1).Exists(ctx)
	_, _, _ = count, maxPrice, exists
	return err
}
```

`Min`, `Avg` and `Sum` work the same way.

## Select, joins and where clauses

```go
func clauses(ctx context.Context, conn *database.Connection) ([]database.Record, error) {
	return query.Table(conn, "users").
		Select("users.id", "users.name", "contacts.phone").
		Join("contacts", "users.id", "=", "contacts.user_id").
		LeftJoin("posts", "users.id", "=", "posts.user_id").
		Where("votes", ">", 100).
		OrWhere("name", "John").
		WhereIn("role", []string{"admin", "editor"}).
		WhereNotNull("email_verified_at").
		WhereBetween("age", []any{18, 65}).
		WhereLike("email", "%@example.com").
		WhereDate("created_at", "2026-12-31").
		Distinct().
		Get(ctx)
}
```

`Where(column, value)` compares with `=`; `Where(column, operator, value)` uses another operator. Every `Where…` has an `OrWhere…` form, and most have a `WhereNot…` form.

### Grouping conditions

`WhereNested` wraps conditions in parentheses, the source framework's `where(function ($query) {...})`:

```go
func grouped(ctx context.Context, conn *database.Connection) ([]database.Record, error) {
	// select * from users where name = ? and (votes > ? or title = ?)
	return query.Table(conn, "users").
		Where("name", "John").
		WhereNested(func(q *query.Builder) {
			q.Where("votes", ">", 100).OrWhere("title", "Admin")
		}).
		Get(ctx)
}
```

### Subqueries and raw expressions

A builder can be used as a value, and `Raw` inserts SQL as written (never put user input in it):

```go
func subqueries(ctx context.Context, conn *database.Connection) ([]database.Record, error) {
	latest := query.Table(conn, "posts").Select("user_id").Where("published", true)
	b := query.Table(conn, "users")
	return b.
		WhereIn("id", latest).
		Select("name", b.Raw("count(*) over () as total")).
		WhereRaw("price > IF(state = 'TX', ?, 100)", 200).
		Get(ctx)
}
```

### Ordering, grouping and limits

```go
func ordering(ctx context.Context, conn *database.Connection) ([]database.Record, error) {
	return query.Table(conn, "orders").
		Select("customer_id").
		SelectRaw("sum(price) as total").
		GroupBy("customer_id").
		Having("total", ">", 100).
		OrderByDesc("total").
		Offset(10).
		Limit(5).
		Get(ctx)
}
```

`Latest()` and `Oldest()` order by `created_at`; `InRandomOrder()` shuffles; `Reorder()` removes the orders.

### Conditional clauses

`When` adds clauses only when a condition is true:

```go
func filtered(ctx context.Context, conn *database.Connection, role string) ([]database.Record, error) {
	return query.Table(conn, "users").
		When(role != "", func(q *query.Builder) {
			q.Where("role", role)
		}).
		Get(ctx)
}
```

## Insert, update and delete

```go
func writes(ctx context.Context, conn *database.Connection) error {
	users := query.Table(conn, "users")

	if err := users.Clone().Insert(ctx,
		map[string]any{"email": "kayla@example.com", "votes": 0},
		map[string]any{"email": "piper@example.com", "votes": 0},
	); err != nil {
		return err
	}
	id, err := users.Clone().InsertGetID(ctx, map[string]any{"email": "john@example.com", "votes": 0})
	if err != nil {
		return err
	}

	if _, err := users.Clone().Where("id", id).Update(ctx, map[string]any{"votes": 1}); err != nil {
		return err
	}
	if _, err := users.Clone().Where("id", id).Increment(ctx, "votes", 5); err != nil {
		return err
	}
	if _, err := query.Table(conn, "flights").Upsert(ctx,
		[]map[string]any{{"departure": "Oakland", "destination": "San Diego", "price": 99}},
		[]string{"departure", "destination"},
		[]any{"price"},
	); err != nil {
		return err
	}

	_, err = users.Clone().Where("votes", ">", 100).Delete(ctx)
	return err
}
```

`InsertOrIgnore`, `UpdateOrInsert`, `Decrement` and `Truncate` are also available.

## Transactions

`Transaction` commits when the function returns nil and rolls back when it returns an error or panics. The transaction travels in the context: queries run with the `ctx` it passes are inside it.

```go
func transfer(ctx context.Context, conn *database.Connection) error {
	return conn.Transaction(ctx, func(ctx context.Context) error {
		if _, err := query.Table(conn, "accounts").Where("id", 1).Decrement(ctx, "balance", 100); err != nil {
			return err
		}
		_, err := query.Table(conn, "accounts").Where("id", 2).Increment(ctx, "balance", 100)
		return err
	}, 3) // retry up to 3 times on deadlocks
}
```

`database.AfterCommit(ctx, fn)` runs `fn` once the surrounding transaction commits (at once outside one). For manual control, `Begin` returns a context carrying the transaction, then `Commit` or `Rollback` it.

## Locking

`SharedLock()` and `LockForUpdate()` add the database's row locks inside a transaction.

## Debugging

`ToSQL()` returns the SQL and bindings, `ToRawSQL()` the SQL with the bindings inlined. `conn.EnableQueryLog()` records queries, read back with `conn.QueryLog()`; `conn.Listen(fn)` is called for every query.

A failed query returns a `*database.QueryError` whose message names the connection and shows the SQL with the bindings inlined, as in the source framework: `no such table: nope (Connection: sqlite, Database: database/database.sqlite, SQL: select * from nope where id = 5)`. That message usually ends up in the logs, and a binding can be a secret: a session id, a token. Set `DB_REDACT_BINDINGS=true` (the connection option `redact_bindings`) to show the placeholders instead; the error's `Bindings` field still holds the values for code that needs them.

## Pagination

See [Pagination](pagination.md).

API reference: [`database`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/database), [`database/query`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/database/query).
