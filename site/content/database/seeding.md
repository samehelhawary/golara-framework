# Seeding

A seeder fills the database with rows: the test accounts of a development database, or reference data such as countries and roles. Seeders are Go types registered by name and run with the `db:seed` command, after the [migrations](migrations.md) have created the tables. They live in the `database/seed` package.

<!-- go:prelude
type User struct {
	strata.IDModel
	Name  string
	Email string
}

type Post struct {
	strata.IDModel
	Title string
}

var factories = struct {
	UserFactory *factory.Factory[*User]
	PostFactory *factory.Factory[*Post]
}{}

var bootstrap struct{ App func() *foundation.Builder }
-->

## Writing a seeder

A seeder is any value with a `Run(ctx context.Context) error` method. It registers itself by name in an `init` function, so importing the package is enough to make it known:

```go group=seeders
func init() { seed.Register("DatabaseSeeder", DatabaseSeeder{}) }

// DatabaseSeeder seeds the application's database.
type DatabaseSeeder struct{}

func (DatabaseSeeder) Run(ctx context.Context) error {
	_, err := factories.UserFactory.CreateOne(ctx, map[string]any{
		"name":  "Test User",
		"email": "test@example.com",
	})
	return err
}
```

<!-- starter-layout -->
A new application has this seeder in `database/seeders/database_seeder.go`, and `bootstrap/app.go` imports the package for its registrations:

```go ignore
import _ "example.com/app/database/seeders"
```

`DatabaseSeeder` is the name `db:seed` runs when you give it none. An error returned from `Run` stops the seeding and fails the command.

## Using factories

[Factories](../strata/factories.md) are the convenient way to make many rows. The context a seeder receives carries the database connection the command chose, so pass it on:

```go group=seeders
func init() { seed.Register("UserSeeder", UserSeeder{}) }

type UserSeeder struct{}

func (UserSeeder) Run(ctx context.Context) error {
	if _, err := factories.UserFactory.Count(50).Create(ctx); err != nil {
		return err
	}
	_, err := factories.PostFactory.Count(200).Create(ctx)
	return err
}
```

Creating models one by one fires their [events](../strata/events.md). For large amounts of data, `Insert` writes all the models in one statement and skips the events, and `CreateQuietly` saves them one by one without events:

```go group=seeders
func seedArchive(ctx context.Context) error {
	if err := factories.PostFactory.Count(1000).Insert(ctx); err != nil {
		return err
	}
	_, err := factories.UserFactory.Count(10).CreateQuietly(ctx)
	return err
}
```

To mute the events of everything a seeder does, give it an empty `WithoutModelEvents()` method (the `seed.WithoutModelEvents` interface): the runner passes its `Run` a context made with `strata.WithoutEvents`, which the seeders it calls inherit.

## Using the query builder

A seeder is not tied to models. `seed.DB(ctx)` returns the database manager the command set up, for the [query builder](queries.md):

```go group=seeders
func init() { seed.Register("RoleSeeder", RoleSeeder{}) }

type RoleSeeder struct{}

func (RoleSeeder) Run(ctx context.Context) error {
	conn, err := seed.DB(ctx).Connection()
	if err != nil {
		return err
	}
	return query.Table(conn, "roles").Insert(ctx,
		map[string]any{"name": "admin"},
		map[string]any{"name": "editor"},
	)
}
```

`seed.Container(ctx)` returns the application's [container](../deeper/container.md), where the source framework injects services into the seeder's `run` method. It is nil when the seeder is not run by `db:seed`.

## Calling other seeders

Keep each seeder small and let `DatabaseSeeder` set the order. `seed.Call` runs other seeders, each named by its registered name or given as a value:

```go group=seeders
type AppSeeder struct{}

func (AppSeeder) Run(ctx context.Context) error {
	return seed.Call(ctx, "RoleSeeder", "UserSeeder", seed.Func(func(ctx context.Context) error {
		_, err := factories.PostFactory.Count(3).Create(ctx)
		return err
	}))
}
```

- Each argument is a name, a `[]string` of names, or a `seed.Seeder`. `seed.Func` adapts a function.
- `seed.Call` prints a `RUNNING` and a `DONE` line with the duration for each seeder. `seed.CallSilent` prints nothing.
- `seed.CallOnce` skips the seeders that already ran in this run, for a seeder that several others depend on.
- A name that is not registered returns an error that matches `seed.ErrNotFound`; `errors.As` with a `*seed.NotFoundError` gives the name.

Names are matched with or without the source framework's `Database\Seeders\` prefix, so a name copied from a ported application still finds the seeder.

A seeder called by value is shown in the output under its Go type name. Give it a `SeederName() string` method, or wrap it with `seed.As("Name", seeder)`, to choose the name; `CallOnce` uses the same name to tell seeders apart.

## Running seeders

Seeders are part of the application, so the application binary runs them:

```sh
go run ./cmd/app db:seed
go run ./cmd/app db:seed UserSeeder
go run ./cmd/app db:seed --class=UserSeeder --database=reporting
```

| Option | Effect |
|---|---|
| `class` argument, or `--class=` | The seeder to run; the default is `DatabaseSeeder` |
| `--database=` | The connection to seed; the default is the default connection |
| `--force` | Run in production without asking |

In the production environment `db:seed` asks for confirmation first, and without a terminal to ask on it does not run. Pass `--force` in a deployment script. To rule seeding out entirely, call `foundation.ProhibitSeeding()` from a provider: the command then prints a warning and exits with status 1.

```go
type AppServiceProvider struct{}

func (AppServiceProvider) Register(ctx context.Context, app *foundation.App) error { return nil }

func (AppServiceProvider) Boot(ctx context.Context, app *foundation.App) error {
	if app.IsProduction() {
		foundation.ProhibitSeeding()
	}
	return nil
}
```

### Seeding after migrating

The migration commands can seed when they finish:

```sh
go run ./cmd/app migrate --seed
go run ./cmd/app migrate:fresh --seed
go run ./cmd/app migrate:fresh --seeder=UserSeeder
go run ./cmd/app migrate:refresh --seed
```

`--seed` runs `DatabaseSeeder` and `--seeder=` names another one. With `migrate:fresh` and `migrate:refresh`, `--seeder=` alone is enough to seed. With `migrate` it only chooses the seeder: add `--seed` as well. `migrate --pretend` never seeds.

`migrate:fresh --seed` drops every table, migrates and seeds, which rebuilds a development database from nothing.

## Generating seeders

```sh
golara make:seeder UserSeeder
```

writes `database/seeders/user_seeder.go` with a `UserSeeder` type, an empty `Run` method and the `init` function that registers it. All seeders stay in that one package, since they are found by name. `golara make:model Post -s` creates a model and a `PostSeeder` together.

## Testing

`gtest.Seed()` is an option of the database options of a test application: it runs `DatabaseSeeder`, or the seeder you name, after migrating. `app.Seed(...)` runs seeders during a test, inside the test's transaction.

```go group=seeders
func TestSeededUsers(t *testing.T) {
	app := gtest.NewApp(t, bootstrap.App, gtest.RefreshDatabase(gtest.Seed()))
	app.AssertDatabaseHas("users", map[string]any{"email": "test@example.com"})

	app.Seed("UserSeeder")
	app.AssertDatabaseCount("users", 51)
}
```

A seeder can also be run directly, without the command: `seed.Call(app.Context(), UserSeeder{})`. Outside `db:seed` there is no runner in the context, so `seed.Call` runs silently and `seed.DB` returns the default database manager.

## Related

- [Factories](../strata/factories.md): the fake models seeders create.
- [Migrations](migrations.md): creating the tables first.
- [Testing](../testing/getting-started.md): the database options of a test application.

Package reference: [database/seed](https://pkg.go.dev/github.com/samehelhawary/golara-framework/database/seed).
