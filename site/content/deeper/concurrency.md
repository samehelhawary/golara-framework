# Concurrency

<!-- go:prelude
type User struct{ ID int64 }
type Order struct{ ID int64 }
type Stats struct{ Visits int }
func fetchUser(ctx context.Context) (User, error)      { return User{}, nil }
func fetchOrders(ctx context.Context) ([]Order, error) { return nil, nil }
func fetchStats(ctx context.Context) (Stats, error)    { return Stats{}, nil }
func loadOrder(ctx context.Context, id int64) (Order, error) { return Order{ID: id}, nil }
func countUsers(ctx context.Context) (int, error)  { return 0, nil }
func countOrders(ctx context.Context) (int, error) { return 0, nil }
func warmCache(ctx context.Context) error   { return nil }
func sendMetrics(ctx context.Context) error { return nil }
-->

The `concurrency` package runs independent pieces of work at the same time and collects their results, and hands work to the background so that a response does not wait for it. Use it when a handler makes several slow calls that do not depend on each other: three queries of 100 ms each take 100 ms together instead of 300.

The source framework starts PHP processes for this. Go runs the tasks on goroutines of the same process, so there are no drivers to configure and results are ordinary Go values that need no serialization.

## Running tasks concurrently

A task is a function that takes a context and returns a value and an error. `Run2` runs two tasks of different result types and returns both results:

```go
func dashboard(c *http.Ctx) error {
	user, orders, err := concurrency.Run2(c, fetchUser, fetchOrders)
	if err != nil {
		return err
	}
	return c.JSON(200, map[string]any{"user": user, "orders": orders})
}
```

Here `fetchUser` is a `func(ctx context.Context) (User, error)` and `fetchOrders` a `func(ctx context.Context) ([]Order, error)`. `Run3`, `Run4` and `Run5` take three, four and five tasks. The results keep their types: there is nothing to cast.

### Tasks of one type

`Run` takes any number of tasks with the same result type and returns the results in the order of the tasks. `RunMap` takes a map of tasks and returns the results under the same keys:

```go
func counts(ctx context.Context) (map[string]int, error) {
	totals, err := concurrency.Run(ctx, countUsers, countOrders)
	if err != nil {
		return nil, err
	}
	_ = totals[0] + totals[1] // users, then orders

	return concurrency.RunMap(ctx, map[string]concurrency.Task[int]{
		"users":  countUsers,
		"orders": countOrders,
	})
}
```

A closure is a task too, which is how a task gets arguments:

```go
func ordersOf(ctx context.Context, userID int64) (Order, Stats, error) {
	return concurrency.Run2(ctx,
		func(ctx context.Context) (Order, error) { return loadOrder(ctx, userID) },
		fetchStats)
}
```

## Limits

`Run`, `RunMap` and `Run2` to `Run5` start every task at once. For many tasks, or tasks that share a scarce resource such as database connections or a rate-limited API, use the bounded functions.

`Map` applies a function to every item of a slice, with at most `limit` calls at a time, and returns the results in the order of the items:

```go
func loadOrders(ctx context.Context, ids []int64) ([]Order, error) {
	return concurrency.Map(ctx, 8, ids, loadOrder) // at most 8 at a time
}
```

`All` runs tasks that return only an error, with the same limit:

```go
func warmUp(ctx context.Context) error {
	return concurrency.All(ctx, 2, warmCache, sendMetrics)
}
```

A limit of 0 or less means no limit.

Remember the database pool when choosing a limit: tasks that query the database each take a connection, and more tasks than the pool has connections only wait for each other.

## Errors, cancellation and panics

All these functions wait until every task they started has returned. Their error is the first one a task returned.

- When a task fails, the context passed to the other tasks is cancelled. Tasks that pass their context on (to queries, HTTP calls, cache reads) stop early; a task that ignores its context runs to its end. With a limit, tasks that have not started yet still start, with a cancelled context.
- On an error the results are discarded: `Run`, `RunMap` and `Map` return `nil`, so do not use partial results.
- A panic in a task does not crash the process. It becomes an `*errors.PanicError`, with the panic value and the stack, and is returned like any other error.

```go
func safe(ctx context.Context) error {
	_, err := concurrency.Run(ctx, func(ctx context.Context) (int, error) {
		panic("boom")
	})

	var p *errors.PanicError
	if errors.As(err, &p) {
		log.Error(ctx, "task panicked", "value", p.Value)
	}
	return err
}
```

When each task should succeed or fail on its own, return the failure as part of the value instead of as the error:

```go
type result struct {
	Order Order
	Err   error
}

func loadEach(ctx context.Context, ids []int64) ([]result, error) {
	return concurrency.Map(ctx, 8, ids, func(ctx context.Context, id int64) (result, error) {
		o, err := loadOrder(ctx, id)
		return result{Order: o, Err: err}, nil
	})
}
```

### The context of a task

Each task receives a context derived from the one you passed. The values in it (the application, request data, [context data](context.md)) reach the tasks, and so does its cancellation: when the client of a request disconnects, the tasks of that request are cancelled with it.

Tasks run at the same time, so they must not write to shared variables without a lock. Return values instead; that is what the results are for. An `*http.Ctx` may be passed as the context, because these functions return before the handler does, but tasks must not write the response.

## Background work

`Defer` hands tasks to the background and returns at once. Use it for work the caller does not need the result of: recording metrics, warming a cache, notifying another service.

```go
func checkout(c *http.Ctx) error {
	concurrency.Defer(c, sendMetrics, warmCache)
	return c.NoContent(204)
}
```

In an application the tasks wait for the unit of work to end, then run on the application's worker pool:

- In a request (the context is the `*http.Ctx` or was made from it) they run after the response has been sent.
- In a console command they run when the command returns; the queue worker and the schedule worker release them after each job or pass.
- When the response has a status of 400 or more, or the command or job failed, they are dropped. `app.Defer(ctx, fn, foundation.DeferAlways())` keeps one in that case.
- Anywhere else, and for a context made from `c.Context()`, they are queued at once.

Once they run:

- The task's context keeps the values of the request's or command's context, but is never cancelled, so the work is not cut short when the request ends. Values stored on the `*http.Ctx` with `Set` are not carried, because the `Ctx` is reused for other requests: copy what the task needs into variables first.
- An error a task returns, or a panic, is reported to the [error handler](../basics/errors.md). Nothing is returned to the caller.
- The pool runs a bounded number of tasks at a time, `GOMAXPROCS` by default; the rest wait. `WithDeferWorkers` on the application builder changes it.
- On shutdown the application waits for deferred work, up to the shutdown timeout (10 seconds by default, `WithShutdownTimeout`).

```go
func App() *foundation.Builder {
	return foundation.Configure(foundation.UseBasePath(".")).
		WithDeferWorkers(4).
		WithShutdownTimeout(30 * time.Second)
}
```

`app.Defer` takes two options: `foundation.DeferName("metrics")` names a task, so that a later one with the same name replaces it and `app.ForgetDeferred(ctx, "metrics")` removes it, and `foundation.DeferAlways()` runs it after a failure too. For code that must run after the response on the request's own goroutine, use `c.AfterResponse`.

Deferred work lives in the memory of one process: it is lost when the process is killed, and it is not retried. Work that must not be lost belongs in a [queued job](queues.md).

`app.Defer(ctx, fn)` is the same thing for a single function; `concurrency.Defer` calls it, when the context carries the application or a default application exists. Without an application (in a unit test of a package, for example) `Defer` starts each task on a new goroutine and drops errors and panics.

## Running in order

`concurrency.WithSync` returns a context in which the functions of this package run their tasks one after another, in order, on the calling goroutine. It is the counterpart of the source framework's `sync` driver, for tests that need a fixed order and for debugging:

```go
func TestCounts(t *testing.T) {
	ctx := concurrency.WithSync(context.Background())

	var order []string
	err := concurrency.All(ctx, 0,
		func(context.Context) error { order = append(order, "first"); return nil },
		func(context.Context) error { order = append(order, "second"); return nil },
	)
	if err != nil || !slices.Equal(order, []string{"first", "second"}) {
		t.Errorf("order = %v, err = %v", order, err)
	}
}
```

In this mode the first error stops the run: later tasks do not start.

`Defer` is the exception on both counts. Under `WithSync` its tasks run in order and a failing task does not stop the later ones. Without an application they run at once, on the calling goroutine. Inside an application `WithSync` does not make deferred work run inline: as with the source framework's `sync` driver, the tasks of one `Defer` call still wait for the end of the request or command, then run one after another as a single deferred callback, and their failures are reported together. A test therefore waits for the pool, as shown below, with or without `WithSync`.

## Testing

Code that uses `Run` or `Map` needs nothing special in tests; pass `WithSync` when the order matters. For deferred work, wait for the pool before asserting:

```go
func TestCheckoutRecordsMetrics(t *testing.T) {
	app := gtest.NewApp(t, nil)

	var sent atomic.Bool
	concurrency.Defer(foundation.WithApp(context.Background(), app.App), func(context.Context) error {
		sent.Store(true)
		return nil
	})

	if err := app.WaitDeferred(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !sent.Load() {
		t.Error("the metrics were not sent")
	}
}
```

## Related

- [Queues](queues.md): work that must survive a restart or be retried
- [Context](context.md): what a context carries, and work that outlives a request
- [Processes](processes.md): running other programs, also in pools
- [Errors](../basics/errors.md): where the failures of deferred work are reported

Package reference: [concurrency](https://pkg.go.dev/github.com/samehelhawary/golara-framework/concurrency)
