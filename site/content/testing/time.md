# Time

The test application reads a fake clock. Code that asks for the time with `chrono.Now(ctx)` (Strata timestamps, the cache, sessions, the scheduler) sees the test's time.

```go ignore
func TestExpiry(t *testing.T) {
	app := gtest.NewApp(t, bootstrap.App)

	now := app.FreezeTime()
	app.TravelTo(now.Add(24 * time.Hour))
	app.Travel(time.Hour) // forward one more hour
	app.TravelBack()      // back to real time
}
```

`gtest.At(t)` starts the application at a fixed time. Outside the application, `chrono.NewFake(t)` and `chrono.WithClock(ctx, clock)` fake the clock for one context. Use `chrono.Now(ctx)` rather than `time.Now()` in code you want to test this way.
