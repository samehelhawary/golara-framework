# Context

Go code passes a `context.Context` through every call that does I/O. Golara uses it for cancellation and deadlines, and also to carry data about the current request or job. In a handler, the `*http.Ctx` itself is the context.

## Contextual data

The `ctxdata` package is Laravel's `Context` facade: data that describes the current unit of work (a request ID, a tenant, a trace ID) and that is:

- added to every log entry written with the context;
- carried into the queued jobs dispatched with the context, and restored when the job runs.

```go
func trace(ctx context.Context) context.Context {
	ctx = ctxdata.Add(ctx, "trace_id", "4f1c")
	ctx = ctxdata.AddHidden(ctx, "user_email", "ann@example.com") // never logged
	ctx = ctxdata.AddMany(ctx, map[string]any{"tenant": "acme", "region": "eu"})

	log.Info(ctx, "user signed in") // logs trace_id, tenant and region
	return ctx
}
```

The data is immutable: `Add` returns a new context and leaves the parent unchanged, so goroutines never share mutable state. In middleware, store the new context on the request so that the handler sees it:

```go
func AddTenant(next http.Handler) http.Handler {
	return func(c *http.Ctx) error {
		c.R = c.R.WithContext(ctxdata.Add(c.R.Context(), "tenant", c.Host()))
		return next(c)
	}
}
```

### Reading data

```go
func readData(ctx context.Context) {
	tenant, ok := ctxdata.Value[string](ctx, "tenant") // typed
	raw, found := ctxdata.Get(ctx, "trace_id")
	all := ctxdata.All(ctx)
	email, _ := ctxdata.GetHidden(ctx, "user_email")
	_, _, _, _, _, _ = tenant, ok, raw, found, all, email
}
```

`Value[T]` returns false when the key is missing or holds another type. Whole numbers are the exception: they convert between Go's integer types when they fit. A queued job restores the numbers of its dispatcher's context as `int`, so a value added as an `int64`, such as a tenant id, still reads with `Value[int64]` in the job.

`Push` appends to a list (a "stack"), `Increment` and `Decrement` change counters, and `Remember` computes a value once.

## Cancellation

When the client disconnects, the request's context is cancelled, and so are the database queries, HTTP calls and cache reads that received it. Work that must outlive the request needs a context that is not cancelled with it:

```go
func handler(c *http.Ctx) error {
	ctx := context.WithoutCancel(c) // keeps the values, drops the cancellation
	go func() {
		log.Info(ctx, "still running after the response")
	}()
	return c.NoContent(202)
}
```

Never keep the `*http.Ctx` itself after the handler returns: it is reused for later requests. For work after the response, use `c.AfterResponse` or a [queued job](queues.md). See [Concurrency](concurrency.md#background-work) for background work. `app.Defer(ctx, fn)` runs a function in the background on the application's bounded worker pool, with a context that keeps the values of `ctx` but is never cancelled; errors and panics are reported.

## The application from a context

`foundation.FromContext(ctx)` returns the application, for code that only has a context (console commands, jobs).

API reference: [`ctxdata`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/ctxdata).
