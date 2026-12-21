# Testing

Golara tests are ordinary Go tests, run with `go test ./...`. The `testing` package (imported as `gtest`) boots the application in the testing environment and adds Laravel's HTTP, database and fake helpers.

```go
import gtest "github.com/samehelhawary/golara-framework/testing"

func TestHomePage(t *testing.T) {
	app := gtest.NewApp(t, bootstrap.App)

	app.Get("/").AssertOk().AssertSee("Welcome")
}
```

The package is named `testing`, like the standard library's, so import it with an alias. This documentation uses `gtest`.

<!-- go:prelude
var bootstrap struct{ App func() *foundation.Builder }

type Clock interface{ Today() string }

type fixedClock struct{}

func (fixedClock) Today() string { return "2026-01-31" }
-->

## Where tests live

<!-- starter-layout -->
A new application keeps feature tests in `tests/feature` and unit tests in `tests/unit`. `golara make:test UserTest` creates one (`--unit` for a unit test).

| Directory | Package | What it holds |
|---|---|---|
| `tests/feature` | `feature` | Tests that boot the application with `gtest.NewApp` and send it requests or run its commands |
| `tests/unit` | `unit` | Plain Go tests that do not boot the application |

`make:test UserTest` writes `tests/feature/user_test.go` with a `TestUser` function; a name with a directory, such as `auth/LoginTest`, goes into a sub-directory, which is its own Go package. These directories are a convention, not a requirement: a `_test.go` file next to the code it tests works the same way, and can call `gtest.NewApp` too.

Helpers shared by the tests of one package are ordinary functions in a `_test.go` file. The authentication starter does this to boot the application on a fresh database:

```go
func newApp(t *testing.T) *gtest.App {
	t.Helper()
	return gtest.NewApp(t, bootstrap.App, gtest.RefreshDatabase())
}
```

## The test application

`gtest.NewApp(t, build, options...)` boots the application that `build` configures and shuts it down when the test ends. `build` is the function that returns the application's builder: `bootstrap.App` in a generated application. With a `nil` build, `NewApp` boots a bare application whose base path is a temporary directory, which is enough to test a package that needs only a container, a configuration and a clock.

The returned `*gtest.App` embeds the booted `*foundation.App`, so everything the application offers (`Config()`, `DB()`, `Router()`, `Container()`) is available on it, next to the test helpers:

| Helper | Purpose |
|---|---|
| `app.Get`, `app.PostJSON`, ... | Send a request in-process; see [HTTP tests](http.md) |
| `app.Command(line)`, `app.RunCommand(line)` | Run a console command; see [Console tests](console.md) |
| `app.AssertDatabaseHas(...)`, `app.Seed(...)` | Database assertions and seeding; see [Database](database.md) |
| `app.FreezeTime()`, `app.Travel(d)`, `app.TravelTo(t)` | Move the application's clock; see [Time](time.md) |
| `gtest.FakeMail(app)`, `gtest.FakeEvents(app)`, ... | Replace a service with a fake; see [Mocking](mocking.md) |
| `app.Context()` | A context for calling application code directly |
| `gtest.Make[T](app)` | Resolve a service from the container, failing the test when it cannot |
| `app.T()` | The test the application reports to |

`app.Context()` returns a context that carries the application, its clock, the test's database transaction and the fakes that travel in the context. Pass it whenever a test calls application code itself instead of going through a request:

```go
app := gtest.NewApp(t, bootstrap.App)

clock := gtest.Make[Clock](app)
now := chrono.Now(app.Context())
```

## Options

Options run on the builder before the application is created.

| Option | Effect |
|---|---|
| `gtest.Config(key, value)` | Set a configuration value before the providers boot |
| `gtest.Environment(name)` | Boot in another environment than `testing` |
| `gtest.Swap(value)` | Bind `value` in the container in place of the application's own binding for that type |
| `gtest.Bindings(func(c *container.Container))` | Run a function on the container, for bindings `Swap` does not cover |
| `gtest.Builder(func(b *foundation.Builder))` | Reach the application builder, for anything else |
| `gtest.At(time)` | Start the application's clock at a given time; see [Time](time.md) |
| `gtest.Then(func(a *gtest.App))` | Run a function on the booted application before `NewApp` returns |
| `gtest.RefreshDatabase()`, `gtest.DatabaseTransactions()`, `gtest.DatabaseMigrations()`, `gtest.DatabaseTruncation()`, `gtest.DatabasePerTest()` | Prepare the database; see [Database](database.md) |

`Swap` and `Bindings` run after the providers register and before they boot, so a provider that resolves the type while booting already sees the replacement. The type argument of `Swap` is the type the container resolves; name it when the value is bound under an interface:

```go
app := gtest.NewApp(t, bootstrap.App,
	gtest.Config("app.name", "Test"),
	gtest.Config("mail.default", "array"),
	gtest.Swap[Clock](fixedClock{}),
	gtest.At(time.Date(2026, 1, 31, 12, 0, 0, 0, time.UTC)),
)
```

`Then` is the place for setup that several tests share and that needs the booted application:

```go
func withAdminHeader() gtest.Option {
	return gtest.Then(func(a *gtest.App) { a.WithHeader("X-Role", "admin") })
}
```

## Running tests

Use the Go tool. There is no separate test command.

```bash
go test ./...                              # every test
go test ./tests/feature/...                # the feature tests
go test ./tests/feature -run TestHomePage  # one test
go test ./tests/feature -run TestHomePage -v
go test -race -cover ./...
```

A failed assertion reports the failure with `t.Errorf` and carries on, so a chain such as `AssertOk().AssertJSONPath(...)` reports every step that failed. A helper that cannot continue (a request body that cannot be encoded, an application that fails to boot, a migration that fails) stops the test with `t.Fatalf`. Status assertions add the reason to their message: the error the request ended with, or the validation errors in the session.

## The testing environment

`NewApp` boots the application in the `testing` environment, whatever `APP_ENV` says. In that environment:

- `.env.testing` is loaded instead of `.env` when the file exists. Variables set in the process environment still win over the file.
- `app.RunningUnitTests()` reports `true`, and the CSRF middleware skips its check.
- The application reads a fake clock, which ticks with real time until the test freezes or moves it.

<!-- starter-layout -->
A new application has a `.env.testing` that keeps tests away from real services: an in-memory SQLite database (`DB_CONNECTION=sqlite`, `DB_DATABASE=:memory:`), the `array` cache store and mailer, the `sync` queue, the `cookie` session driver, and `BCRYPT_ROUNDS=4` so hashing passwords is fast. Its `APP_KEY` is a key of its own, not the private key in `.env`, because `.env.testing` is committed with the application. Change a value for one test with `gtest.Config`, or for one run with a process environment variable:

```bash
DB_CONNECTION=pgsql DB_DATABASE=app_test go test ./...
```

`gtest.Environment("staging")` boots the application in another environment. CSRF checks are then enforced, and `.env.staging` is read when it exists.

## Parallel tests

Each `NewApp` call boots its own application, with its own container, configuration, fake clock, fakes and client state (headers, cookies, the acting user). Tests that call `t.Parallel()` therefore do not share any of these:

```go
func TestProfile(t *testing.T) {
	t.Parallel()
	app := gtest.NewApp(t, bootstrap.App)

	app.Get("/profile").AssertRedirect("/login")
}
```

Requests, `app.Context()` and console commands carry their application, so code that asks for the application or one of its services through the context finds the right one. That includes the package functions that use a service of the application: `events.Dispatch`, `bus.Dispatch` and the broadcast functions reach the application of their context. What is shared is the process:

| Process-wide state | Consequence |
|---|---|
| The default application (`foundation.Default()`) and the default managers behind package functions called without an application context | The latest test application replaces them until its test ends. Code that uses `context.Background()` instead of the request's context reads whichever application booted last. Strata models and seeders use the database of the application in their context |
| Strata's settings: the encrypter of `Encrypted` casts and the time zone | Process-wide: the application that booted last sets them. Tests in parallel that need different keys or time zones must run one at a time |
| The package-level fakes: `events.Fake(t, nil)`, `mail.Fake(t, nil)`, `client.Fake(t, ...)`, `process.Fake(t, ...)`, `support.FakeSleep(t)`, `chrono.SetDefault(t, clock)` | Not for parallel tests; use the `gtest.Fake*` functions, which act on one application |
| `str.FreezeUUIDs` | Process-wide; `app.FreezeUUIDs()` and `app.FreezeULIDs()` freeze them for one application only |
| A database on a server | Shared by every test in the process; see [Database](database.md) |
| The directory of a fake disk | Not shared by `gtest.FakeStorage`, which gives each call a temporary directory of its own. `filesystem.Fake(t, m, name)` also gives each call its own temporary directory, but it replaces the disk on the manager `m`, so parallel tests that share a manager must not fake the same disk. `Manager.Fake` keeps a disk under the storage path (`storage/framework/testing/disks/<name>`) and empties it first, so parallel tests must not use it for the same disk |

One `*gtest.App` is not safe for concurrent use: send its requests from one goroutine.

## Related

- [HTTP tests](http.md): requests and response assertions.
- [Database](database.md): preparing the database, factories and database assertions.
- [Console tests](console.md): running commands.
- [Mocking](mocking.md): the fakes.
- [Time](time.md): the clock.
- [Seeding](../database/seeding.md#testing) and [Factories](../strata/factories.md).
- [Configuration](../getting-started/configuration.md): environment files.

Package reference: [testing](https://pkg.go.dev/github.com/samehelhawary/golara-framework/testing).
