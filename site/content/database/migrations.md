# Migrations

Migrations are version control for the database schema: each one is a small change (create a table, add a column) with the code to apply it and to reverse it. The `migrations` table records which have run, so every environment can be brought to the same schema with one command.

Migrations are Go code compiled into the binary. Each registers itself from an `init` function, with a name that follows Laravel's file naming, so the order and the `migrations` table stay compatible. A database migrated by an application of Laravel keeps its history.

## Creating migrations

```sh
golara make:migration create_posts_table
golara make:migration add_published_at_to_posts_table
golara make:migration backfill_slugs --table=posts
```

`make:migration` writes `database/migrations/<date>_<name>.go`. The date prefix (`2026_12_09_153000_`) orders the migrations. It is the time in the application's timezone (`APP_TIMEZONE`, UTC by default), never the machine's own, so migrations made on your computer and inside `golara dock` keep the order you made them in. The table is guessed from the name: `create_posts_table` writes a file that creates `posts`, and a name ending in `_to_posts_table`, `_from_posts_table` or `_in_posts_table` one that alters it. Any other name gives empty `up` and `down` steps.

| Flag | Meaning |
|---|---|
| `--create=posts` | write a migration that creates the table |
| `--table=posts` | write a migration that alters the table |
| `--path=` | the directory to write to, relative to the project root |
| `--realpath` | `--path` is an absolute path |

The files are written from stubs. A `migration.stub`, `migration.create.stub` or `migration.update.stub` in the project's `stubs` directory replaces the built-in one.

## Migration structure

A migration is a name and two functions. The first applies the change, the second reverses it. Both receive the schema builder of the connection the migration runs on:

```go
func init() {
	migrate.Register("2026_12_09_000000_create_posts_table",
		func(ctx context.Context, s *schema.Builder) error {
			return s.Create(ctx, "posts", func(t *schema.Blueprint) {
				t.ID()
				t.ForeignID("user_id").Constrained().CascadeOnDelete()
				t.String("title")
				t.Text("body")
				t.Timestamps()
			})
		},
		func(ctx context.Context, s *schema.Builder) error {
			return s.DropIfExists(ctx, "posts")
		})
}
```

The application imports its migrations package for these side effects (`import _ "example.com/blog/database/migrations"`). `Register` panics on an empty or duplicate name, so a mistake stops the binary at startup instead of at migrate time. A `nil` step does nothing.

Options after the two functions change how one migration runs:

```go
func init() {
	migrate.Register("2026_12_10_000000_create_report_runs_table",
		func(ctx context.Context, s *schema.Builder) error {
			return s.Create(ctx, "report_runs", func(t *schema.Blueprint) {
				t.ID()
				t.Timestamp("finished_at").Nullable()
			})
		},
		func(ctx context.Context, s *schema.Builder) error {
			return s.DropIfExists(ctx, "report_runs")
		},
		migrate.Connection("reporting"),
		migrate.WithinTransaction(false),
		migrate.ShouldRun(func(ctx context.Context, s *schema.Builder) bool {
			ok, err := s.HasTable(ctx, "reports")
			return err == nil && ok
		}),
	)
}
```

| Option | Meaning |
|---|---|
| `migrate.Connection(name)` | run on that database connection instead of the default one |
| `migrate.WithinTransaction(false)` | do not wrap the step in a transaction (see [Per-driver notes](#per-driver-notes)) |
| `migrate.ShouldRun(fn)` | skip the migration, without recording it, while `fn` returns false |
| `migrate.Path(p)` | override the file the migration is recorded as coming from, for `--path` |

### SQL migrations

When a change is easier to write in SQL, register the statements, or load a directory of `<name>.up.sql` and `<name>.down.sql` files from an embedded file system. The `.down.sql` file is optional.

```go
func init() {
	migrate.RegisterSQL("2026_12_11_000000_add_posts_search_index",
		`create index posts_title_body_idx on posts (title, body)`,
		`drop index posts_title_body_idx`,
	)
}
```

```go ignore
//go:embed sql/*.sql
var sqlFiles embed.FS

func init() {
	if err := migrate.FS(sqlFiles, "sql"); err != nil {
		panic(err)
	}
}
```

## Running migrations

```sh
go run ./cmd/app migrate
go run ./cmd/app migrate:status
go run ./cmd/app migrate:rollback
go run ./cmd/app migrate:fresh --seed
```

`migrate` runs every migration that has not run yet, in name order, and records them as one batch. On first use it creates the `migrations` table, and offers to create a missing SQLite file or server database.

| Command | What it does |
|---|---|
| `migrate` | runs the pending migrations |
| `migrate:status` | lists every migration with its batch, or `Pending` |
| `migrate:rollback` | reverses the last batch |
| `migrate:reset` | reverses every migration that ran |
| `migrate:refresh` | `migrate:reset`, then `migrate` |
| `migrate:fresh` | drops every table, then `migrate` |
| `migrate:install` | creates the `migrations` table only |
| `db:wipe` | drops every table; `--drop-views` and `--drop-types` (Postgres) also drop those |

Flags of `migrate`:

| Flag | Meaning |
|---|---|
| `--database=` | the connection to migrate |
| `--force` | run in production without asking |
| `--path=` | run only the migrations of a file or directory (repeatable) |
| `--pretend` | print the SQL each migration would run instead of running it |
| `--step` | record each migration in a batch of its own, so that they can be rolled back one at a time |
| `--seed`, `--seeder=` | run `db:seed` afterwards, with that seeder (see [Seeding](seeding.md#seeding-after-migrating)) |
| `--schema-path=`, `--schema-only` | load that schema dump first; load the dump and stop (see [Squashing migrations](#squashing-migrations)) |
| `--graceful` | print an error as a warning and exit with 0 |
| `--isolated` | do nothing when another `migrate` is already running |

The other commands share `--database`, `--force`, `--path` and `--realpath`, and add:

| Command | Flag | Meaning |
|---|---|---|
| `migrate:rollback` | `--step=N` | reverse the last N migrations instead of the last batch |
| | `--batch=N` | reverse the migrations of batch N |
| | `--pretend` | print the SQL only |
| `migrate:reset` | `--pretend` | print the SQL only |
| `migrate:refresh` | `--step=N` | reverse and re-run only the last N migrations |
| | `--seed`, `--seeder=` | seed afterwards |
| `migrate:fresh` | `--drop-views`, `--drop-types` | also drop views and (Postgres) types |
| | `--seed`, `--seeder=`, `--step`, `--schema-path=`, `--schema-only` | as for `migrate` |
| `migrate:status` | `--pending` | list only pending migrations; `--pending=1` also exits with that code when there are any |

Migrations are compiled in, so `--path` does not read files at run time. Every migration remembers the file that registered it, and a path selects the migrations registered from that file, or from files directly inside that directory. A relative path matches the end of the file path, so `--path=database/migrations/reports` works wherever the binary was built.

`migrate:fresh` is faster than `migrate:refresh` and does not need working `down` steps, but it drops tables that no migration created. Both destroy data: they are for development.

`database.migrations.table` names the repository table (`migrations`). `app.Migrator()` returns the migrator behind the commands, for code that must migrate without the console:

```go
if _, err := app.Migrator().Run(ctx, migrate.RunOptions{}); err != nil {
	return err
}
```

## Tables

The schema builder passed to a migration creates, alters and drops tables. Its methods take the context first.

| Method | What it does |
|---|---|
| `s.Create(ctx, table, fn)` | creates a table from the columns and indexes `fn` adds |
| `s.Table(ctx, table, fn)` | alters an existing table |
| `s.Rename(ctx, from, to)` | renames a table |
| `s.Drop(ctx, table)`, `s.DropIfExists(ctx, table)` | drops a table |
| `s.DropColumns(ctx, table, columns...)` | drops columns |
| `s.HasTable`, `s.HasColumn`, `s.HasColumns`, `s.HasIndex`, `s.HasForeignKey`, `s.HasView` | report whether something exists |
| `s.WhenTableHasColumn`, `s.WhenTableDoesntHaveColumn`, `s.WhenTableHasIndex`, `s.WhenTableDoesntHaveIndex` | alter a table only in that case |
| `s.GetTables`, `s.GetColumns`, `s.GetIndexes`, `s.GetForeignKeys`, `s.GetColumnType` and the `...Listing` forms | inspect the schema |
| `s.WithoutForeignKeyConstraints(ctx, fn)` | runs `fn` with foreign key checks off; also `DisableForeignKeyConstraints` and `EnableForeignKeyConstraints` |

Inside `Create`, `t.Temporary()` makes the table temporary and `t.Comment(text)` sets its comment. `t.Engine(name)`, `t.InnoDB()`, `t.Charset(name)` and `t.Collation(name)` set MySQL table options.

Outside a migration, `schema.For(conn)` returns the builder of a connection:

```go
func ensureAuditTable(ctx context.Context, app *foundation.App) error {
	conn, err := app.DB().Connection()
	if err != nil {
		return err
	}
	s := schema.For(conn)
	if ok, err := s.HasTable(ctx, "audits"); err != nil || ok {
		return err
	}
	return s.Create(ctx, "audits", func(t *schema.Blueprint) {
		t.ID()
		t.Morphs("auditable")
		t.JSON("changes")
		t.Timestamp("created_at").UseCurrent()
	})
}
```

## Columns

The blueprint has Laravel's column types and modifiers: `ID`, `String`, `Text`, `Integer`, `BigInteger`, `Boolean`, `Decimal`, `Date`, `DateTime`, `Timestamp`, `Timestamps`, `SoftDeletes`, `JSON`, `UUID`, `ForeignID`, `Enum`, and modifiers such as `Nullable()`, `Default(v)`, `Unique()`, `Index()`. Each column method adds a column that is `NOT NULL` unless stated, and returns a definition that the modifiers are chained on.

```go
func createProducts(ctx context.Context, s *schema.Builder) error {
	return s.Create(ctx, "products", func(t *schema.Blueprint) {
		t.ID()
		t.String("sku", 32).Unique()
		t.String("name")
		t.Text("description").Nullable()
		t.Decimal("price", 10, 2).Default(0)
		t.Enum("status", []string{"draft", "active", "retired"}).Default("draft").Index()
		t.JSON("attributes").Nullable()
		t.Boolean("featured").Default(false)
		t.Timestamp("published_at").Nullable()
		t.Timestamps()
		t.SoftDeletes()
	})
}
```

### Column types

| Method | Column |
|---|---|
| `ID(name...)` | auto-incrementing big integer primary key (`id`) |
| `Increments(name)`, `IntegerIncrements`, `TinyIncrements`, `SmallIncrements`, `MediumIncrements`, `BigIncrements` | auto-incrementing unsigned key of that size |
| `Integer(name)`, `TinyInteger`, `SmallInteger`, `MediumInteger`, `BigInteger` | integer of that size |
| `UnsignedInteger(name)`, `UnsignedTinyInteger`, `UnsignedSmallInteger`, `UnsignedMediumInteger`, `UnsignedBigInteger` | unsigned integer of that size |
| `Float(name, precision...)` | float (precision 53) |
| `Double(name)` | double |
| `Decimal(name, total, places)` | decimal; `decimal(8, 2)` without the numbers |
| `Boolean(name)` | boolean |
| `String(name, length...)` | varchar (255) |
| `Char(name, length...)` | char (255) |
| `TinyText(name)`, `Text`, `MediumText`, `LongText` | text of that size |
| `Enum(name, allowed)` | one of the allowed strings |
| `Set(name, allowed)` | a set of the allowed strings (MySQL) |
| `JSON(name)`, `JSONB(name)` | JSON document |
| `Binary(name, length, fixed)` | binary data; both arguments are optional |
| `Date(name)`, `Year(name)` | date; year |
| `DateTime(name, precision...)`, `DateTimeTz` | date and time, without and with time zone |
| `Time(name, precision...)`, `TimeTz` | time of day |
| `Timestamp(name, precision...)`, `TimestampTz` | timestamp |
| `Timestamps(precision...)`, `TimestampsTz`, `Datetimes` | nullable `created_at` and `updated_at`. `NullableTimestamps` and `NullableTimestampsTz` are the same. |
| `SoftDeletes(name, precision)`, `SoftDeletesTz`, `SoftDeletesDatetime` | nullable `deleted_at`; both arguments are optional |
| `UUID(name...)` | UUID (`uuid`) |
| `ULID(name, length)` | `char(26)` (`ulid`); both arguments are optional |
| `ForeignID(name)` | unsigned big integer meant to reference another table |
| `ForeignUUID(name)`, `ForeignULID(name, length...)` | the same with a UUID or ULID |
| `ForeignIDFor(model, name...)`, `ForeignUUIDFor`, `ForeignULIDFor` | the column that references a model's table, named after it (`user_id`) |
| `Morphs(name)`, `NullableMorphs` | `<name>_type` and `<name>_id` of a polymorphic relation, with an index |
| `NumericMorphs(name)`, `UUIDMorphs`, `ULIDMorphs` and their `Nullable...` forms | the same with that kind of id |
| `RememberToken()` | nullable `remember_token` `varchar(100)` |
| `IPAddress(name...)`, `MACAddress(name...)` | address (`ip_address`, `mac_address`) |
| `Geometry(name, subtype, srid)`, `Geography` | spatial value; SRID 0 and 4326 by default |
| `Vector(name, dimensions...)` | vector (MySQL, Postgres) |
| `Tsvector(name)` | text search vector (Postgres) |
| `Computed(name, expression)` | computed column (SQL Server) |
| `RawColumn(name, definition)` | a column with the type written in SQL |
| `AddColumn(type, name)` | a column of a type by its name, for types a dialect adds |

`schema.SetDefaultStringLength(n)` changes the default length of `String` and `Char`, and `schema.SetDefaultTimePrecision(p)` the precision of the time columns. `schema.MorphUsingUUIDs()` and `schema.MorphUsingULIDs()` change the id type that `Morphs` uses.

### Column modifiers

| Modifier | Meaning |
|---|---|
| `Nullable()` | allow `NULL`; `Nullable(false)` forbids it again when changing a column |
| `Default(v)` | the default: a string, number, bool, or `database.Raw(sql)` for an expression |
| `UseCurrent()` | default to the current date or time |
| `UseCurrentOnUpdate()` | set to the current time on update (MySQL) |
| `Unsigned()` | make an integer unsigned (MySQL) |
| `AutoIncrement()` | auto-increment an integer; `From(n)` (or `StartingValue(n)`) sets the first value on MySQL, MariaDB and PostgreSQL; SQLite ignores it and starts at 1, as Laravel does, so tests on SQLite should not depend on the numbers |
| `Comment(text)` | the column comment |
| `Charset(name)`, `Collation(name)` | character set (MySQL) and collation |
| `After(column)`, `First()` | the column's position (MySQL). `t.After(column, fn)` places every column `fn` adds. |
| `VirtualAs(expr)`, `StoredAs(expr)` | a generated column, computed on read or stored |
| `VirtualAsJSON(path)`, `StoredAsJSON(path)` | a generated column extracting a JSON path (MySQL) |
| `GeneratedAs(expr...)`, `Always()` | an identity column (Postgres) |
| `Invisible()` | hide the column from `select *` (MySQL) |
| `Persisted()` | persist a computed column (SQL Server) |
| `Primary()`, `Unique()`, `Index()`, `Fulltext()`, `SpatialIndex()`, `VectorIndex()` | add that index on the column; each takes an optional index name |
| `Constrained()`, `References(column)` | add a foreign key (see [Foreign keys](#foreign-keys)) |
| `Change()` | modify the existing column instead of adding one |
| `Using(expr)` | the cast used when changing a type (Postgres) |
| `Instant()`, `Lock(mode)` | the algorithm and lock mode of the operation (MySQL) |

## Changing, renaming and dropping columns

`s.Table` alters a table. A column method adds a column. With `Change()` it redefines an existing one: write the whole definition you want the column to have, not only the part that differs.

```go
func alterProducts(ctx context.Context, s *schema.Builder) error {
	return s.Table(ctx, "products", func(t *schema.Blueprint) {
		// Add.
		t.String("barcode", 64).Nullable().After("sku")
		// Change the type and keep the column nullable.
		t.LongText("description").Nullable().Change()
		// Rename.
		t.RenameColumn("name", "title")
		// Drop.
		t.DropColumn("featured", "attributes")
		t.DropSoftDeletes()
	})
}
```

`DropTimestamps`, `DropSoftDeletes`, `DropRememberToken` and `DropMorphs(name)` drop the columns their counterparts add. `DropConstrainedForeignID(column)` drops a column together with its foreign key. `t.Rename(to)` renames the table and `t.Drop()` drops it.

## Indexes

Add an index with a modifier on the column, or with a blueprint method when it covers several columns or needs a name:

```go
func indexOrders(ctx context.Context, s *schema.Builder) error {
	return s.Table(ctx, "orders", func(t *schema.Blueprint) {
		t.Index([]string{"account_id", "created_at"})
		t.Unique("number", "orders_number_unique")
		t.FullText([]string{"notes"}).Language("english")
		t.RawIndex("lower(email)", "orders_email_lower_index")
		t.RenameIndex("orders_ref_index", "orders_reference_index")
		t.DropIndex([]string{"status"}) // by columns, or by name: t.DropIndex("orders_status_index")
	})
}
```

| Method | Index |
|---|---|
| `Primary(columns)` | primary key |
| `Unique(columns)` | unique index |
| `Index(columns)` | plain index |
| `FullText(columns)` | full text index |
| `SpatialIndex(columns)` | spatial index |
| `VectorIndex(column)` | vector index |
| `RawIndex(expression, name)` | index on an expression |
| `DropPrimary`, `DropUnique`, `DropIndex`, `DropFullText`, `DropSpatialIndex`, `DropVectorIndex` | drop one, by name or by its columns (`[]string`) |
| `RenameIndex(from, to)` | rename one |

`columns` is a column name or a `[]string`. The optional arguments after it are the index name and the algorithm. Without a name the index is called `<table>_<columns>_<type>`, for example `orders_account_id_created_at_index`. The returned definition takes `Algorithm(name)`, `Language(name)` for full text, and the Postgres options `Online()` (create concurrently), `NullsNotDistinct()`, `Deferrable()` and `InitiallyImmediate()`.

## Foreign keys

`ForeignID` adds the column, and `Constrained()` the constraint. The referenced table and column are taken from the column name: `user_id` references `id` on `users`. Pass them when the name does not say: `Constrained("accounts", "id")`.

```go
func createComments(ctx context.Context, s *schema.Builder) error {
	return s.Create(ctx, "comments", func(t *schema.Blueprint) {
		t.ID()
		t.ForeignID("post_id").Constrained().CascadeOnDelete()
		t.ForeignID("author_id").Nullable().Constrained("users").NullOnDelete()
		t.UnsignedBigInteger("thread_id")
		t.Text("body")
		t.Timestamps()

		// The long form, for an existing column or a custom name.
		t.Foreign("thread_id").References("id").On("threads").RestrictOnDelete()
	})
}
```

The actions are `CascadeOnDelete`, `RestrictOnDelete`, `NullOnDelete`, `NoActionOnDelete`, the same four `...OnUpdate`, and `OnDelete(action)` and `OnUpdate(action)` for anything else. Put column modifiers such as `Nullable()` before `Constrained()`: it returns the foreign key, not the column. `t.DropForeign([]string{"post_id"})` drops a constraint by its columns, or by name with a string.

## Per-driver notes

The schema builder supports PostgreSQL (`pgsql`), MySQL, MariaDB and SQLite; `contrib/sqlserver` adds SQL Server. A type or operation that a database lacks returns a `*schema.UnsupportedError` when the migration runs.

- **Transactions.** On PostgreSQL and SQL Server each step runs in a transaction, so a failing migration leaves nothing behind. MySQL, MariaDB and SQLite steps run without one: a migration that fails halfway stays half applied, so keep each migration to one change there. MySQL and MariaDB commit before every schema statement, so a transaction would not help. SQLite could roll a schema change back, but it ignores `pragma foreign_keys` inside a transaction, and the table rebuild described below depends on switching the foreign keys off: inside a transaction, dropping the old table would run the `ON DELETE` actions of the tables that reference it, and a cascade would delete their rows. Laravel does the same.
- **PostgreSQL.** An index created with `Online()` cannot be built inside a transaction: register that migration with `migrate.WithinTransaction(false)`. `s.EnsureExtensionExists(ctx, name)` and `s.EnsureVectorExtensionExists(ctx)` create extensions. `Deferrable()`, `InitiallyImmediate()` and `NotValid()` on a foreign key are Postgres options.
- **MySQL and MariaDB.** `After`, `First`, `Unsigned`, `UseCurrentOnUpdate`, `Invisible`, `Set`, `Instant()`, `Inplace()` and `Lock(mode)` apply here only.
- **SQLite.** Changing a column, and adding or dropping a primary key or foreign key, rebuilds the table. SQLite has no spatial indexes, cannot rename a primary key index, and drops a foreign key by its columns only, not by name. `Enum` becomes a `varchar` with a check constraint, and JSON columns are stored as `text`.

## Squashing migrations

After a long time an application carries hundreds of migrations. `schema:dump` writes the current schema to one SQL file, which `migrate` loads into an empty database before it runs the migrations that are not in the dump:

```sh
go run ./cmd/app schema:dump
go run ./cmd/app schema:dump --prune
```

| Flag | Meaning |
|---|---|
| `--database=` | the connection to dump |
| `--path=` | the file to write; `database/schema/<connection>-schema.sql` by default |
| `--prune` | delete the migration files of `database/migrations` afterwards |
| `--without-migration-data` | leave the rows of the `migrations` table out of the dump |

The dump is loaded only when the database has run no migration at all. It includes the rows of the `migrations` table, so the squashed migrations count as run. Commit the file. After `--prune`, also remove the import of the migrations package if the directory is gone.

Dumping and loading use the database's own tools, which must be installed where the command runs: `pg_dump` and `psql` (or `pg_restore` for a non-SQL dump), `mysqldump` and `mysql`. `pg_dump` refuses a server of a newer major version than itself, so the client must be at least as new as the server; the image of [`golara dock`](../getting-started/dock.md) has the client of its `pgsql` service. SQLite uses the `sqlite3` shell when it is installed and reads the schema through the connection otherwise. SQL Server has no dump support. `foundation.ProhibitSchemaDump()` disables the command.

## Running in production

- **`--force`.** In the production environment `migrate` and the destructive commands ask for confirmation, and the answer defaults to no. A deploy script runs `migrate --force`.
- **One runner at a time.** When several servers deploy at once, run `migrate --isolated --force`: the first takes a lock and the others print that the command is already running and exit with 0 (`--isolated=3` to exit with another code). The lock is in the default [cache](../deeper/cache.md) store when that store is shared between processes, and in a file under `storage/framework/locks` otherwise, so with more than one server use a shared cache store.
- **Forbid the destructive commands.** `foundation.ProhibitDestructiveCommands()`, called at boot in production, makes `db:wipe`, `migrate:fresh`, `migrate:refresh`, `migrate:reset` and `migrate:rollback` refuse to run.
- **Check first.** `migrate --pretend` prints the SQL, and `migrate:status --pending=1` fails a pipeline step while migrations are pending.
- **Migrate before the new code serves.** The binary contains its migrations, so the usual order is: build, `migrate --force`, then start the new processes. Write each change so that the previous version of the application still works against the new schema: add a nullable column first, and drop an old one in a later release.

```go
func boot(app *foundation.App) error {
	if app.IsProduction() {
		foundation.ProhibitDestructiveCommands()
	}
	return nil
}
```

## Testing

A test application migrates its database for you. `gtest.RefreshDatabase()` runs `migrate:fresh` once per test process and wraps each test in a transaction that is rolled back:

```go
func TestProductsTable(t *testing.T) {
	app := gtest.NewApp(t, bootstrapApp, gtest.RefreshDatabase())

	conn, err := app.DB().Connection()
	if err != nil {
		t.Fatal(err)
	}
	ok, err := schema.For(conn).HasColumns(app.Context(), "products", "sku", "price")
	if err != nil || !ok {
		t.Fatalf("products is missing columns: %v", err)
	}
	app.AssertDatabaseEmpty("products")
}
```

`gtest.DatabaseMigrations()` runs `migrate:fresh` before each test and `migrate:rollback` after it, which also exercises the `down` steps. `gtest.MigrateArgs("--path=database/migrations/testing")` adds arguments to the `migrate:fresh` call. To test the commands themselves, run them with `app.Command("migrate:status").AssertSuccessful()`. See [Testing](../testing/getting-started.md) for the database options.

<!-- go:prelude
func bootstrapApp() *foundation.Builder { return foundation.Configure() }
-->

## Related

- [Query builder](queries.md) and [Seeding](seeding.md).
- [Strata models](../strata/models.md): `golara gen models` reads the schema the migrations create.
- [Console commands](../deeper/console.md) and [Deployment](../getting-started/deployment.md).
- [Queues](../deeper/queues.md#database) for the jobs tables.

Package reference: [pkg.go.dev/github.com/samehelhawary/golara-framework/database/migrate](https://pkg.go.dev/github.com/samehelhawary/golara-framework/database/migrate) and [database/schema](https://pkg.go.dev/github.com/samehelhawary/golara-framework/database/schema)
