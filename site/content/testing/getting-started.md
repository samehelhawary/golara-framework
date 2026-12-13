# Testing

Golara tests are ordinary Go tests, run with `go test ./...`. The `testing` package (imported as `gtest`) boots the application in the testing environment and adds the source framework's HTTP, database and fake helpers.

```go ignore
import gtest "github.com/samehelhawary/golara-framework/testing"

func TestHomePage(t *testing.T) {
	app := gtest.NewApp(t, bootstrap.App)

	app.Get("/").AssertOk().AssertSee("Welcome")
}
```

`gtest.NewApp(t, build, options...)` boots the application that `build` configures and shuts it down when the test ends. Options:

- `gtest.RefreshDatabase()`: migrate once, and run each test in a rolled-back transaction (also `DatabaseMigrations`, `DatabaseTransactions`, `DatabaseTruncation`, with `gtest.Seed(...)`, see [Seeding](../database/seeding.md#testing));
- `gtest.Config(key, value)`, `gtest.Environment(name)`;
- `gtest.Swap(value)`: replace a container service;
- `gtest.At(time)`: start with a frozen clock.

<!-- starter-layout -->
A new application keeps feature tests in `tests/feature` and unit tests in `tests/unit`. `golara make:test UserTest` creates one (`--unit` for a unit test).

See [HTTP tests](http.md), [Console tests](console.md), [Mocking](mocking.md) and [Time](time.md).
