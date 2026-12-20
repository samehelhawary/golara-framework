# Time

The test application reads a fake clock. Code that asks for the time with `chrono.Now(ctx)` (Strata timestamps, the cache, sessions, the scheduler) sees the test's time, in `app.timezone`: requests the test client makes and `app.Context()` carry the application's clock.

```go
func TestExpiry(t *testing.T) {
	app := gtest.NewApp(t, bootstrap.App)

	now := app.FreezeTime()
	app.TravelTo(now.Add(24 * time.Hour))
	app.Travel(time.Hour) // forward one more hour
	app.TravelBack()      // back to real time
}
```

<!-- go:prelude
var bootstrap struct{ App func() *foundation.Builder }

type Trial struct{ EndsAt time.Time }

func (t Trial) Expired(ctx context.Context) bool { return !t.EndsAt.After(chrono.Now(ctx)) }
-->

`gtest.At(t)` starts the application at a fixed time. Outside the application, `chrono.NewFake(at)` makes a clock fixed at a `time.Time` and `chrono.WithClock(ctx, clock)` puts it in one context; see [Helpers](../deeper/helpers.md#fake-clocks). Use `chrono.Now(ctx)` rather than `time.Now()` in code you want to test this way.

## The application's clock

Every test application has its own clock, so moving it does not affect another test, parallel or not. It starts at the current time and ticks with real time, which means a test that never touches it behaves as if the clock were the system's. The helpers on the application freeze and move it:

| Helper | Effect |
|---|---|
| `app.FreezeTime()` | Stops the clock at its current reading, and returns it |
| `app.FreezeSecond()` | Stops the clock at the start of the current second, and returns it |
| `app.Travel(d)` | Moves the clock by `d`, forward or (with a negative duration) back, and returns the new time |
| `app.TravelTo(t)` | Moves the clock to `t` |
| `app.TravelTo(t, fn)` | Moves the clock to `t` only while `fn` runs, then puts it back where it was |
| `app.TravelBack()` | Returns the clock to the real current time, ticking |
| `app.Clock()` | The `*chrono.Fake` itself |

Moving the clock does not stop it. After `Travel` or `TravelTo` the clock keeps ticking from the new time unless it was frozen before; freeze it when a test compares exact times.

```go
app := gtest.NewApp(t, bootstrap.App)

start := app.FreezeTime()
app.PostJSON("/api/trials", nil).
	AssertCreated().
	AssertJSONPath("ends_at", start.Add(14*24*time.Hour).UTC().Format(time.RFC3339))

app.Travel(15 * 24 * time.Hour)
app.GetJSON("/api/trials/1").AssertJSONPath("expired", true)
```

The form of `TravelTo` with a function is for one step of a test that happens at another time:

```go
app := gtest.NewApp(t, bootstrap.App)
app.FreezeTime()

app.TravelTo(time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC), func() {
	app.Get("/").AssertSee("Merry Christmas")
})
app.Get("/").AssertDontSee("Merry Christmas")
```

`FreezeSecond` helps with values that are stored to the second, such as a database timestamp, which would otherwise differ from a frozen time that has a fraction of a second.

## Starting at a given time

The `gtest.At(t)` option sets the clock before the application boots, so providers and anything else that reads the time during boot already see it. The clock still ticks; call `app.FreezeTime()` to stop it.

```go
app := gtest.NewApp(t, bootstrap.App,
	gtest.At(time.Date(2026, 1, 31, 23, 59, 0, 0, time.UTC)),
)
app.FreezeTime()

app.Get("/reports/today").AssertSee("31 January 2026")
app.Travel(2 * time.Minute)
app.Get("/reports/today").AssertSee("1 February 2026")
```

## What follows the clock

The clock reaches code through the context. Requests the test sends, console commands it runs and `app.Context()` all carry it, and the framework reads the time from the context everywhere: Strata timestamps, cache and session expiry, the scheduler, signed URLs. A test that moves the clock moves all of them.

Your own code follows the clock when it asks for the time the same way:

```go
func (t Trial) Remaining(ctx context.Context) time.Duration {
	return t.EndsAt.Sub(chrono.Now(ctx)) // not time.Now()
}
```

A handler passes its `*http.Ctx`, which is a `context.Context`. Outside a request, pass the context you were given. In a test, pass `app.Context()`:

```go
app := gtest.NewApp(t, bootstrap.App)
now := app.FreezeTime()

trial := Trial{EndsAt: now.Add(time.Hour)}
if trial.Expired(app.Context()) {
	t.Error("the trial expired too early")
}
app.Travel(2 * time.Hour)
if !trial.Expired(app.Context()) {
	t.Error("the trial did not expire")
}
```

Three things do not follow the clock:

- Code that calls `time.Now()`, `time.Since` or `time.Until` directly.
- Code that uses a context of its own, such as a goroutine started with `context.Background()`. It reads the process default clock, which is the system clock.
- The database server. `NOW()` or `CURRENT_TIMESTAMP` in SQL, and column defaults, are evaluated by the server with its own time.

## Sleeping

Moving the clock does not shorten a pause. Code that waits should call `support.Sleep(ctx, d)` instead of `time.Sleep(d)`; `gtest.FakeSleep(app)` then records the pauses instead of waiting. `SyncClock` ties the two together: each recorded sleep moves the clock forward by its duration, so a loop that sleeps until a deadline ends.

```go
app := gtest.NewApp(t, bootstrap.App)
start := app.FreezeTime()
sleeps := gtest.FakeSleep(app).SyncClock(app.Clock())

if err := support.Sleep(app.Context(), 30*time.Second); err != nil {
	t.Fatal(err)
}

sleeps.AssertSlept(t, 30*time.Second, 1)
if got := chrono.Now(app.Context()); !got.Equal(start.Add(30 * time.Second)) {
	t.Errorf("the clock is at %v", got)
}
```

[Mocking](mocking.md#sleep) lists the assertions of the sleep fake.

## Fake clocks without the application

A test that does not boot an application builds the clock itself. `chrono.NewFake(t)` returns a clock frozen at `t`, and `chrono.WithClock(ctx, clock)` puts it in a context:

```go
clock := chrono.NewFake(time.Date(2026, 1, 31, 15, 4, 5, 0, time.UTC))
ctx := chrono.WithClock(context.Background(), clock)

trial := Trial{EndsAt: clock.Now().Add(time.Hour)}
clock.Travel(90 * time.Minute)
if !trial.Expired(ctx) {
	t.Error("the trial did not expire")
}
```

| Method | Effect |
|---|---|
| `clock.Now()` | The clock's current reading |
| `clock.Set(t)`, `clock.TravelTo(t)` | Move the clock to `t` |
| `clock.Travel(d)` | Move the clock by `d`, and return the new time |
| `clock.Freeze()` | Stop the clock at its current reading, and return it |
| `clock.Resume()` | Let the clock tick with real time from its current reading |

A clock from `chrono.NewFake` starts frozen; the test application's clock is the same type, resumed. A fake clock is safe for concurrent use.

When the code under test does not receive your context, `chrono.SetDefault(t, clock)` replaces the process default clock until the test ends. It is process-wide, so tests that call it must not run in parallel with tests that read the default clock.

## Fixed identifiers

Generated identifiers make exact assertions hard in the same way the time does. `app.FreezeUUIDs()` makes the UUIDs generated with a context from the test application (model keys, queued job IDs, notification IDs) one fixed value, which it returns; `app.FreezeULIDs()` does the same for ULIDs. Both affect one application only, so the test can still run in parallel.

```go
app := gtest.NewApp(t, bootstrap.App)
id := app.FreezeUUIDs()

app.PostJSON("/api/uploads", nil).AssertJSONPath("id", id.String())
```

## Related

- [Helpers](../deeper/helpers.md#fake-clocks): the `chrono` clock and its calendar helpers.
- [Mocking](mocking.md#sleep): the sleep fake.
- [Getting started](getting-started.md): the test application and its options.
- [Database](database.md): timestamps written inside a test.

Package reference: [testing](https://pkg.go.dev/github.com/samehelhawary/golara-framework/testing), [support/chrono](https://pkg.go.dev/github.com/samehelhawary/golara-framework/support/chrono).
