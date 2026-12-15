# Jobs

A job is a unit of work with a `Handle` method: resize an upload, call an API, send a report. The `bus` package dispatches jobs. It pushes them onto a queue for a worker, runs them at once, or runs them after the response has been sent, and it combines jobs into chains (one after the other) and batches (a group with shared progress and callbacks).

This page is about writing and dispatching jobs. [Queues](queues.md) covers the connections and the `queue:work` worker that runs them. For a process of several steps that waits in between, for minutes or for a person's answer, use a [workflow](workflows.md).

## Defining and dispatching a job

A job is a struct with a `Handle(ctx) error` method. Its exported fields are stored as JSON in the queue payload, and `queue.Register` gives the type a name so that the worker can decode it:

```go group=jobs
func init() { queue.Register[ResizeImage]("jobs.resize-image") }

// ResizeImage makes a thumbnail of an uploaded image.
type ResizeImage struct {
	Path  string `json:"path"`
	Width int    `json:"width"`
}

func (j ResizeImage) Handle(ctx context.Context) error {
	log.Info(ctx, "resizing", "path", j.Path, "width", j.Width)
	return nil
}
```

`bus.Dispatch` pushes it onto the queue:

```go group=jobs
func upload(c *http.Ctx) error {
	if err := bus.Dispatch(c, ResizeImage{Path: "uploads/1.jpg", Width: 320}); err != nil {
		return err
	}
	return c.NoContent(202)
}
```

Every job is a queue job; there is no marker that makes a job queued. With the `sync` connection, `Dispatch` runs the job in place and returns its error. `Handle` takes only a context, so a job reaches its dependencies through the framework's package functions (`mail.To`, `log.Info` and so on) or the [container](container.md) scope in the context.

## Job options

A job with an `Options() queue.Options` method sets its own queue and retry behavior, and one with a `Failed` method is told when it has failed for good:

```go group=jobs
func (ResizeImage) Options() queue.Options {
	return queue.Options{
		Queue:   "images",
		Tries:   3,
		Backoff: []time.Duration{10 * time.Second, time.Minute},
		Timeout: 2 * time.Minute,
	}
}

func (j ResizeImage) Failed(ctx context.Context, err error) {
	log.Error(ctx, "resize failed", "path", j.Path, "error", err)
}
```

| Field | Meaning |
|---|---|
| `Connection`, `Queue` | where the job is pushed |
| `Delay` | how long it waits before it becomes available |
| `Tries` | the maximum number of attempts; `queue.Unlimited` for no limit |
| `RetryUntil` | retry until this time, instead of counting tries |
| `Backoff` | the delay before each retry; the last value repeats |
| `Timeout`, `FailOnTimeout` | the limit of one attempt (the job's context is cancelled), and whether a timeout fails the job instead of retrying it |
| `MaxExceptions` | fail after this many unhandled errors across attempts |
| `DeleteWhenMissingModels` | delete the job quietly when a model it refers to is gone |
| `AfterCommit` | whether to push only after the database transaction commits |

Zero values mean "not set": the dispatch options, the queue routes or the worker's flags decide.

A running job finds its queue record with `queue.Current(ctx)`: `Attempts()` counts the attempts so far, `Release(ctx, delay)` puts the job back for later, and `Fail(ctx, err)` fails it without further retries.

## Dispatching

### Dispatch options

The trailing arguments of `bus.Dispatch` change one dispatch. They win over the job's own `Options`:

```go group=jobs
func dispatchVariants(ctx context.Context) error {
	job := ResizeImage{Path: "uploads/1.jpg", Width: 320}

	// On another queue and connection, ten minutes from now.
	err := bus.Dispatch(ctx, job, bus.OnConnection("redis"), bus.OnQueue("slow"), bus.Delay(10*time.Minute))
	if err != nil {
		return err
	}
	// Only once the database transaction in ctx has committed.
	if err := bus.Dispatch(ctx, job, bus.AfterCommit()); err != nil {
		return err
	}
	// Only when a condition holds.
	return bus.DispatchIf(ctx, job.Width > 0, job)
}
```

`bus.WithoutDelay()` cancels the delay of the job's options, `bus.BeforeCommit()` pushes at once even inside a transaction, and `bus.DispatchUnless` is the opposite of `DispatchIf`. A job with a `ShouldQueueAfterCommit()` method always waits for the commit; when the transaction rolls back, the job is dropped.

### Running a job now

| Function | What it does |
|---|---|
| `bus.DispatchSync(ctx, job)` | runs the job at once on the `sync` connection: it is encoded, decoded and failed like a queued job, and its error is returned |
| `bus.DispatchNow(ctx, job)` | calls `Handle` directly: no payload, no events, no retries |
| `bus.DispatchAfterResponse(ctx, job)` | runs the job on the `sync` connection after the response has been sent (or the command has finished) |

```go group=jobs
func avatar(c *http.Ctx) error {
	// The user does not wait for this, and no worker is needed.
	if err := bus.DispatchAfterResponse(c, ResizeImage{Path: "avatars/1.jpg", Width: 64}); err != nil {
		return err
	}
	return c.NoContent(204)
}
```

The error of a job that runs after the response cannot be returned to the caller, so it is reported to the application's [error handler](../basics/errors.md). Use this for short work only: the job runs in the web process and is lost if the process stops.

`app.Bus()` returns the dispatcher behind the package functions. Its `PipeThrough(pipes...)` wraps every `DispatchNow` in functions of the form `func(ctx, job, next) error`, and `Bulk(ctx, jobs)` dispatches a slice of jobs.

### Jobs without a type

For a small job that is not worth a type, register a function by name and dispatch a call to it. Go cannot serialize a closure, so the name stands in for it and the arguments travel as JSON:

```go group=jobs
func init() {
	queue.Func("cache.warm", func(ctx context.Context, args json.RawMessage) error {
		var key string
		if err := json.Unmarshal(args, &key); err != nil {
			return err
		}
		log.Info(ctx, "warming", "key", key)
		return nil
	})
}

func warm(ctx context.Context) error {
	job, err := queue.Call("cache.warm", "homepage")
	if err != nil {
		return err
	}
	return bus.Dispatch(ctx, job)
}
```

## Job middleware

Job middleware wraps a job's `Handle` in the worker, to keep rate limiting, locking and similar concerns out of the job. A job lists its middleware in a `Middleware` method. The `queue/middleware` package has the common ones:

```go group=jobs
import "github.com/samehelhawary/golara-framework/queue/middleware"

func init() { queue.Register[RebuildSearchIndex]("jobs.rebuild-search-index") }

type RebuildSearchIndex struct {
	Index string `json:"index"`
}

func (j RebuildSearchIndex) Handle(ctx context.Context) error { return nil }

func (j RebuildSearchIndex) Middleware() []queue.Middleware {
	return []queue.Middleware{
		// Never two rebuilds of the same index at once.
		middleware.WithoutOverlapping(j.Index).ReleaseAfter(30 * time.Second),
		// After 3 errors in 5 minutes, wait for the window to end.
		middleware.ThrottlesExceptions(3, 5*time.Minute),
		LogDuration{},
	}
}

// LogDuration is a middleware of your own.
type LogDuration struct{}

func (LogDuration) Handle(ctx context.Context, job *queue.Job, next func(ctx context.Context) error) error {
	start := time.Now()
	err := next(ctx)
	log.Info(ctx, "job ran", "job", job.Name(), "took", time.Since(start))
	return err
}
```

The others are `middleware.RateLimited(name)` (with a limiter registered by `middleware.For`), `SkipWhen` and `SkipUnless`, `ReleaseWhen` and `ReleaseUnless`, `FailOnErrors`, and `SkipIfBatchCancelled` for [batches](#batches). `queue.MiddlewareFunc` turns a function into a middleware.

A job with a `ShouldBeUnique()` method is queued at most once at a time: while one holds the lock, dispatching another with the same `UniqueID() string` is skipped without an error. An optional `UniqueFor() time.Duration` bounds how long the lock is held.

## Chains

A chain runs jobs in order: each job is pushed when the one before it has succeeded. If a job fails for good, the rest of the chain does not run.

```go group=jobs
func init() {
	queue.Register[OptimizeImage]("jobs.optimize-image")
	queue.Register[PublishImage]("jobs.publish-image")

	bus.RegisterCallback("images.failed", func(ctx context.Context, _ *bus.Batch, err error) error {
		log.Error(ctx, "image pipeline failed", "error", err)
		return nil
	})
}

type OptimizeImage struct {
	Path string `json:"path"`
}

func (OptimizeImage) Handle(ctx context.Context) error { return nil }

type PublishImage struct {
	Path string `json:"path"`
}

func (PublishImage) Handle(ctx context.Context) error { return nil }

func process(ctx context.Context, path string) error {
	return bus.Chain(
		ResizeImage{Path: path, Width: 1200},
		OptimizeImage{Path: path},
		PublishImage{Path: path},
	).
		OnQueue("images").
		Catch(bus.Callback("images.failed")).
		Dispatch(ctx)
}
```

- `OnConnection` and `OnQueue` apply to every job of the chain that does not name its own; `Delay` delays the first job.
- `Catch` adds a callback that runs when a job of the chain fails for good.
- `Prepend` and `Append` add jobs before dispatching, and `DispatchIf` and `DispatchUnless` dispatch conditionally.

### Callbacks

Laravel passes closures to `catch`, `then` and similar methods and serializes them. Go cannot, and the callback may run in another process than the one that dispatched the chain. So a callback is given by name: `bus.RegisterCallback(name, fn)` registers the function in an `init`, in every process that runs the jobs, and `bus.Callback(name)` refers to it. The function receives the batch (`nil` for a chain) and the error (`nil` when there is none).

A callback can also be any registered job: it is run in place, not queued, and finds its batch and error with `bus.BatchFrom(ctx)` and `bus.CallbackError(ctx)`.

## Batches

A batch is a group of jobs that run independently, tracked together: the batch knows how many of its jobs are pending and failed, and runs callbacks as they finish.

```go group=jobs
func init() {
	queue.Register[ImportRow]("jobs.import-row")

	bus.RegisterCallback("import.done", func(ctx context.Context, b *bus.Batch, _ error) error {
		log.Info(ctx, "import finished", "batch", b.ID, "failed", b.FailedJobs)
		return nil
	})
}

type ImportRow struct {
	Line int `json:"line"`
}

func (j ImportRow) Handle(ctx context.Context) error {
	batch, err := bus.BatchFrom(ctx)
	if err != nil {
		return err
	}
	if batch != nil && batch.Cancelled() {
		return nil // the batch was cancelled: skip the work
	}
	log.Info(ctx, "importing", "line", j.Line)
	return nil
}

func importFile(ctx context.Context, lines int) (string, error) {
	jobs := make([]queue.Handler, 0, lines)
	for i := 1; i <= lines; i++ {
		jobs = append(jobs, ImportRow{Line: i})
	}
	batch, err := bus.NewBatch(jobs...).
		Name("Import customers").
		OnQueue("imports").
		AllowFailures().
		Finally(bus.Callback("import.done")).
		Dispatch(ctx)
	if err != nil {
		return "", err
	}
	return batch.ID, nil
}
```

Inside a job, `bus.BatchFrom(ctx)` returns the batch the job belongs to, or `nil` when it was dispatched on its own. Instead of checking `Cancelled()` by hand, a job can list `middleware.SkipIfBatchCancelled{}` in its [middleware](#job-middleware).

### Batch callbacks

| Method | The callback runs |
|---|---|
| `Before` | when the batch is stored, before its jobs are pushed |
| `Progress` | after each job |
| `Then` | when every job has succeeded |
| `Catch` | on the first failed job |
| `Finally` | when every job has run, failed or not |
| `AllowFailures(callbacks...)` | on each failed job, when failures are allowed |

By default the first failed job cancels the batch. `AllowFailures()` lets the other jobs go on. `AddChain(jobs...)` adds a chain as one item of the batch, and a `*PendingBatch` can itself be a step of `bus.Chain`: the chain continues when the batch is done. `WithOption(key, value)` stores a value of your own with the batch, read back with `batch.Options.Value(key, &v)`.

### Inspecting a batch

`Dispatch` returns the stored `*bus.Batch`. Keep its `ID` to look the batch up later, for example from a progress endpoint:

```go group=jobs
func importStatus(c *http.Ctx) error {
	batch, err := bus.From(c).FindBatch(c, c.Param("id"))
	if err != nil {
		return err
	}
	if batch == nil {
		return c.NoContent(404)
	}
	return c.JSON(200, map[string]any{
		"name":     batch.Name,
		"total":    batch.TotalJobs,
		"pending":  batch.PendingJobs,
		"failed":   batch.FailedJobs,
		"progress": batch.Progress(), // 0 to 100
		"finished": batch.Finished(),
	})
}
```

A batch also has `ProcessedJobs()`, `HasFailures()`, `Cancelled()`, `Cancel(ctx, cause)`, `Fresh(ctx)` to read it again, `Delete(ctx)`, and `Add(ctx, jobs...)` to add jobs to a running batch, which a job of the batch may do itself. Encoded as JSON, a batch has the same fields as in Laravel. The dispatcher's `Batches(ctx, limit, before)` lists stored batches, newest first.

### Storing batches

`queue.batching` selects the batch repository:

| Key | Default | Meaning |
|---|---|---|
| `queue.batching.driver` | `memory` (`QUEUE_BATCHING_DRIVER`) | `memory` or `database` |
| `queue.batching.database` | the default database connection | the connection of the `database` driver |
| `queue.batching.table` | `job_batches` | its table |

The `memory` driver keeps batches in the process. It is only correct when the jobs run in the process that dispatched them, as with the `sync` connection. With a separate worker, use the `database` driver and create its table:

```sh
go run ./cmd/app make:queue-batches-table
go run ./cmd/app migrate
```

```env
QUEUE_BATCHING_DRIVER=database
```

Finished batches stay in the table until they are pruned. Schedule `queue:prune-batches` (see [Scheduling](scheduling.md)):

```sh
go run ./cmd/app queue:prune-batches --hours=48 --unfinished=72 --cancelled=72
go run ./cmd/app queue:retry-batch 9d2f6a3e-5b1c-4c0e-8a53-0f1f2f0c7a11
```

`queue:retry-batch` pushes the failed jobs of a batch again. Other stores register a driver with `bus.ExtendBatches(name, factory)` before the application is created; `contrib/aws` does this for DynamoDB.

### Batch events

`bus.BatchDispatched`, `BatchStarted` (the first job finished), `BatchFinished` and `BatchCanceled` are dispatched as [events](events.md), each with the `Batch`.

## Generating jobs

```sh
golara make:job ResizeImage
golara make:job ImportRow --batched
golara make:job SendReport --sync
golara make:job-middleware LogDuration
```

`make:job` writes a queued job with its `queue.Register` call to `app/jobs`. `--batched` adds the `bus.BatchFrom` check to `Handle`, and `--sync` writes a job without a registration, meant for `bus.DispatchSync`. `make:job-middleware` writes a middleware to `app/jobs/middleware`.

## Testing

`gtest.FakeBus(app)` makes the application's dispatcher record jobs, chains and batches instead of running or queueing them:

```go group=jobs
func TestUploadDispatchesResize(t *testing.T) {
	app := gtest.NewApp(t, bootstrapApp)
	fake := gtest.FakeBus(app)

	app.Post("/upload", nil).AssertStatus(202)
	if err := process(app.Context(), "uploads/1.jpg"); err != nil {
		t.Fatal(err)
	}
	if _, err := importFile(app.Context(), 2); err != nil {
		t.Fatal(err)
	}

	bus.AssertDispatched(t, fake, func(j ResizeImage) bool { return j.Width == 320 })
	bus.AssertNotDispatched[RebuildSearchIndex](t, fake)

	// A chain: jobs are compared by type and fields; JobOf matches a type.
	fake.AssertChained(t,
		ResizeImage{Path: "uploads/1.jpg", Width: 1200},
		bus.JobOf[OptimizeImage](),
		bus.JobOf[PublishImage](),
	)

	// A batch.
	fake.AssertBatched(t, func(b *bus.PendingBatchFake) bool {
		return b.Name() == "Import customers" && len(b.Jobs()) == 2 && b.Options().AllowFailures
	})
	fake.AssertBatchCount(t, 1)
}
```

- By type: `bus.AssertDispatched`, `AssertDispatchedTimes`, `AssertDispatchedOnce`, `AssertNotDispatched`, `AssertDispatchedWithoutChain`, and the `...Sync` and `...AfterResponse` forms for `DispatchSync` and `DispatchAfterResponse`. `bus.Dispatched[J](fake)` returns the recorded jobs.
- On the fake: `AssertNothingDispatched`, `AssertNothingBatched`, `AssertNothingPlaced` (neither), `AssertChained`, `AssertBatched`, `AssertBatchCount`.
- `bus.JobWhere(func(j J) bool)` matches a chained job by a test, and `bus.ChainedBatchWhere` a batch inside a chain.

To fake only some jobs and let the others run, pass options: `gtest.FakeBus(app, bus.FakeOnly(queue.Type[ResizeImage]()))`, or `bus.FakeExcept(...)` for the opposite. `bus.SerializeAndRestore()` records each job after a round trip through the payload codec, so a job that cannot be queued (an unregistered type, an unexported field) fails its dispatch in the test.

The fake keeps its batches in an in-memory repository, so code that calls `FindBatch` still works; `fake.DispatchFakeBatch(ctx, name)` stores an empty batch for code that only reads one.

`gtest.FakeBus` stops jobs before they reach the queue. To assert on what was pushed to a queue connection instead, use `gtest.FakeQueue` (see [Queues](queues.md#testing)). Outside the test application, `bus.Fake(t, nil)` fakes the package's default dispatcher until the test ends; such tests must not run in parallel.

<!-- go:prelude
func bootstrapApp() *foundation.Builder { return foundation.Configure() }
-->

## Related

- [Queues](queues.md): connections and the worker.
- [Events](events.md#queued-listeners): queued listeners are jobs too.
- [Mail](mail.md#queueing-mail) and [Notifications](notifications.md#queued-notifications) queue through the bus.
- [Scheduling](scheduling.md) and [Mocking](../testing/mocking.md).
- [Workflows](workflows.md): durable processes of several steps, on the same workers.

Package reference: [pkg.go.dev/github.com/samehelhawary/golara-framework/bus](https://pkg.go.dev/github.com/samehelhawary/golara-framework/bus)

API reference: [`queue/middleware`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/queue/middleware).
