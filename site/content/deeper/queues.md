# Queues

Queues run slow work (sending mail, processing uploads, calling APIs) in a background worker, so requests stay fast. A request pushes a job onto a queue connection; a worker process pops it and runs it, retries it when it returns an error, and records it as failed when it has used its attempts.

This page covers the `queue` package: the connections, the worker and its commands, retries, failed jobs and job middleware. [Jobs](jobs.md) covers writing and dispatching jobs, chains and batches with the `bus` package.

## Configuration

`queue.default` names the connection jobs are pushed to. It is read from `QUEUE_CONNECTION`. The framework default is `sync`; an application made with `golara new` sets `QUEUE_CONNECTION=database` in its `.env`.

These connections are configured out of the box, under `queue.connections`:

| Connection | Driver | What it does |
|---|---|---|
| `sync` | `sync` | runs the job at once, in the dispatching goroutine, and returns its error. No worker is needed, and the job runs once: `Tries` and `Backoff` are not applied. |
| `database` | `database` | stores jobs in a table of the application's database |
| `redis` | `redis` | stores jobs in Redis lists and sorted sets |
| `deferred` | `deferred` | runs the job after the response has been sent, in the web process (a test waits for it with `app.WaitDeferred`) |
| `background` | `background` | runs the job at once on its own goroutine; errors are reported, not returned |
| `failover` | `failover` | pushes to the first of several connections that accepts the job |
| `null` | `null` | drops every job. It always exists, without configuration. |

A `memory` driver also exists: an in-process queue for tests and development, lost when the process ends. It has no connection by default; add one with `"driver": "memory"`.

Only `database`, `redis` and the contrib drivers keep jobs outside the process, so only they need a worker.

Every connection accepts two common keys: `queue`, the queue used when a dispatch names none (`default`), and `after_commit` (see [After-commit dispatch](#after-commit-dispatch)).

### Database

| Key | Environment variable | Default | Meaning |
|---|---|---|---|
| `connection` | `DB_QUEUE_CONNECTION` | the default database connection | the database connection |
| `table` | `DB_QUEUE_TABLE` | `jobs` | the jobs table |
| `queue` | `DB_QUEUE` | `default` | the default queue |
| `retry_after` | `DB_QUEUE_RETRY_AFTER` | `90` | seconds after which a reserved job is handed out again |

The defaults in these tables are those of the built-in configuration. A connection you define yourself without `retry_after` gets 60 seconds, on the `database`, `redis` and `beanstalkd` drivers alike; set the key rather than rely on either number.

The driver needs its table. An application made with `golara new` already has the migration; otherwise create it:

```sh
go run ./cmd/app make:queue-table
go run ./cmd/app migrate
```

`make:queue-table` (alias `queue:table`) writes a migration for the table named by `queue.connections.database.table`, and fails when one already exists.

### Redis

| Key | Environment variable | Default | Meaning |
|---|---|---|---|
| `connection` | `REDIS_QUEUE_CONNECTION` | `default` | the [Redis](../database/redis.md) connection |
| `queue` | `REDIS_QUEUE` | `default` | the default queue |
| `retry_after` | `REDIS_QUEUE_RETRY_AFTER` | `90` | seconds after which a reserved job is handed out again; `nil` never hands it out again |
| `block_for` | | `nil` | seconds a pop waits for a job; `nil` does not wait, `0` waits until the worker stops |
| `migration_batch_size` | | `-1` | how many due jobs one pop moves onto the queue; `-1` for all |

### Failover, background and contrib drivers

- `failover` takes `connections`, a list of connection names (`database`, then `deferred` by default). A push tries them in order; the worker pops from the first. A `queue.FailedOver` event is dispatched when a connection fails.
- `background` takes `limit`, the number of jobs running at once (64).
- `contrib/beanstalkd` adds the `beanstalkd` driver with `beanstalkd.Register(app.Queue())`. Its keys are `host`, `port` (11300), `queue`, `retry_after` (60), `block_for`, `timeout` and `max_idle`.
- `contrib/aws/sqs` adds the `sqs` driver with `sqs.Register(app.Queue())`. Its keys are `key`, `secret`, `token`, `region`, `endpoint`, `queue`, `prefix`, `suffix` and `overflow`.

The contrib drivers are separate Go modules, so an application that does not use them does not download their clients. A driver of your own implements `queue.Driver` (`Push`, `Pop`, `Size`) and is registered with `app.Queue().Extend(name, factory)`.

Payloads keep Laravel's envelope, so tools that read the outer fields work with both, and workers of both frameworks can share a queue.

## Creating jobs

`golara make:job ProcessPodcast` creates a job: a struct whose exported fields are stored in the payload, with a `Handle` method:

```go group=q
func init() { queue.Register[ProcessPodcast]("process-podcast") }

type ProcessPodcast struct {
	PodcastID int64 `json:"podcast_id"`
}

func (j ProcessPodcast) Handle(ctx context.Context) error {
	log.Info(ctx, "processing", "podcast", j.PodcastID)
	return nil
}

// Options is optional: retries, backoff, timeout, queue.
func (ProcessPodcast) Options() queue.Options {
	return queue.Options{Tries: 3, Backoff: []time.Duration{10 * time.Second}, Timeout: time.Minute}
}
```

`queue.Register` names the job so that the worker can decode it: there is no class name to instantiate by reflection. See [Jobs](jobs.md) for the job options, chains, batches, unique jobs and jobs without a type. A job with a `ShouldBeEncrypted()` method has its fields encrypted with the application key before they reach the queue backend.

## Dispatching

```go group=q
func upload(c *http.Ctx) error {
	if err := bus.Dispatch(c, ProcessPodcast{PodcastID: 42}); err != nil {
		return err
	}
	return c.NoContent(202)
}
```

`bus.DispatchSync` runs the job now. The [context data](context.md) of `ctx` travels with the job. [Jobs](jobs.md#dispatching) lists the dispatch options.

To send a job type to a queue and connection without touching the job, add a route at boot. It applies when neither the dispatch nor the job's options name a queue:

```go group=q
func routeJobs(app *foundation.App) {
	queue.Route[ProcessPodcast](app.Queue().Routes(), "podcasts", "redis")
}
```

## Running the worker

`queue:work` pops jobs from a connection and runs them until it is stopped:

```sh
go run ./cmd/app queue:work
go run ./cmd/app queue:work redis --queue=high,default --tries=3
go run ./cmd/app queue:work --concurrency=8 --max-time=3600
```

The optional argument is the connection; without it the worker uses the default one. The worker is compiled code, so it runs the jobs of the binary it was started from: restart it after a deploy.

| Flag | Default | Meaning |
|---|---|---|
| `--queue=` | the connection's `queue` | the queues to work, comma-separated. Earlier queues have priority: `high,default` takes from `default` only when `high` is empty. |
| `--concurrency=` | `1` | the number of jobs run at once, each on its own goroutine |
| `--tries=` | `1` | attempts for a job that sets none; `0` for no limit |
| `--backoff=` | `0` | seconds before a failed job is retried, for a job that sets none |
| `--timeout=` | `60` | seconds one attempt may run, for a job that sets none; `0` for no limit |
| `--sleep=` | `3` | seconds to wait when no job is available |
| `--rest=` | `0` | seconds to rest after each job |
| `--once` | | run one job, then exit |
| `--stop-when-empty` | | exit when no job is available |
| `--stop-when-empty-for=` | `0` | exit after the queues stayed empty that many seconds |
| `--max-jobs=` | `0` | exit after that many jobs |
| `--max-time=` | `0` | exit after running that many seconds |
| `--memory=` | `0` | exit when the Go heap passes that many megabytes |
| `--force` | | run jobs while the application is in maintenance mode |
| `--name=` | `default` | the worker's name |
| `--json` | | write one JSON object per job event instead of the formatted lines |

`--stop-when-empty` exits on the first pop that finds no job *available*. A job pushed with a delay, or one released after a failed attempt and waiting for its backoff, is not available yet: it stays queued and the worker exits without it. A run that must retry failures before it ends needs `--backoff=0` (and jobs without a `Backoff`), or a second run after the delay. A paused queue counts as empty too.

The flags that take seconds accept fractions (`--sleep=0.5`). A worker that exits because of `--max-jobs`, `--max-time` or `--memory` finishes the job in hand first; the process supervisor then starts a new one.

`queue:listen` is an alias of `queue:work`. Laravel's listener starts a new process per job to pick up code changes; a compiled worker cannot. In development, let `golara serve` rebuild and restart the worker when you change a file:

```sh
golara serve ./cmd/app --watch -- queue:work
```

It gives the jobs that are running five seconds to finish before it starts the new worker. [`golara dock`](../getting-started/dock.md#a-queue-worker-and-the-scheduler) shows the same in a container.

Each job runs in a [container](container.md) scope of its own, and work a job defers with `concurrency.Defer` runs once that attempt is over. While the application is in maintenance mode the worker sleeps instead of popping, unless `--force` is given.

### Other commands

| Command | What it does |
|---|---|
| `queue:restart` | tells every worker to exit after its current job |
| `queue:pause redis:emails` | makes workers skip a queue (`connection:queue`, or a queue of the default connection); `--all` pauses everything |
| `queue:resume redis:emails` | lifts a pause; `--all` lifts `queue:pause --all`. Alias `queue:continue`. |
| `queue:monitor redis:default,emails --max=100` | prints the size of each queue and dispatches `queue.QueueBusy` for those holding at least `--max` jobs (1000); `--json` |
| `queue:clear [connection] --queue=a,b` | deletes every job of the queues; asks for confirmation in production unless `--force` |
| `make:queue-table`, `make:queue-failed-table`, `make:queue-batches-table` | write the migrations of the jobs, failed jobs and batches tables |

`queue:restart`, `queue:pause` and `queue:resume` write a flag to the application's default [cache](cache.md) store, which the workers read between jobs. They only reach other processes when that store is shared: with `CACHE_STORE=array`, the framework default, they have no effect on a running worker. The three commands print a warning when the default store uses the `array` or `null` driver; they still exit with 0, because a worker started in the same process (in a test, for example) does see the flag. `queue:clear` works on the `database`, `redis`, `failover` and `sqs` drivers.

`app.Queue()` returns the manager behind the commands: `Pause`, `PauseFor` (a pause that ends by itself), `Resume`, `PauseAll`, `ResumeAll`, `IsPaused` and `Restart`.

## Retries, backoff and timeouts

An attempt that returns an error (or panics) is retried until the job has used its attempts:

- **Attempts.** The job's `Options().Tries` decides, else the worker's `--tries`. `RetryUntil` replaces the count with a deadline. Note that `--tries` defaults to 1: without either setting, the first error fails the job.
- **Backoff.** The job is released back onto the queue and becomes available after the delay for that attempt: `Backoff[0]` after the first error, `Backoff[1]` after the second, the last value from then on. A job without `Backoff` uses `--backoff`.
- **Timeout.** Each attempt gets a context that is cancelled after the job's `Timeout`, else `--timeout`. A job that then returns an error is retried like any failed attempt, or failed at once with `FailOnTimeout`. Go cannot stop a goroutine, so a job that ignores its context for 5 more seconds is failed and left running. Pass `ctx` to everything that can block.
- **The `sync` connection.** None of this applies there: the job runs once in the caller's goroutine, a failed attempt fails the job (its `Failed` method runs and `queue.JobFailed` is dispatched; nothing is written to the failed-job store: as in Laravel, only the worker stores failed jobs) and the error goes back to the code that dispatched it. Retries need a connection with a worker.
- **Stopping early.** An error with a `StopRetries() bool` method that returns true (`queue.RetryStopper`) fails the job at once. So does `MaxExceptions`, described in [Jobs](jobs.md#job-options).

Inside `Handle`, `queue.Current(ctx)` is the job's queue record. It reports `Attempts()`, and lets the job decide for itself:

```go group=q
func init() { queue.Register[SyncFeed]("sync-feed") }

type SyncFeed struct {
	URL string `json:"url"`
}

func (j SyncFeed) Handle(ctx context.Context) error {
	job := queue.Current(ctx)
	switch {
	case strings.HasPrefix(j.URL, "ftp:"):
		// Retrying will not help.
		return job.Fail(ctx, errors.New("unsupported feed scheme"))
	case job.Attempts() == 1:
		// Not an error: try again in a minute.
		return job.Release(ctx, time.Minute)
	}
	return nil
}

// Failed runs once, when the job has failed for good.
func (j SyncFeed) Failed(ctx context.Context, err error) {
	log.Error(ctx, "feed sync failed", "url", j.URL, "error", err)
}
```

`retry_after` is the safety net for a worker that died mid-job: the `database` and `redis` drivers hand a reserved job out again once it has been reserved that long. Keep it longer than your longest timeout, or a job that is still running is started a second time. A job that comes back this way after its last attempt is failed with a `*queue.MaxAttemptsExceededError`.

## Failed jobs

A job that fails for good is removed from the queue. Its `Failed` method runs, `queue.JobFailed` is dispatched, and the payload and error are stored by the failed-job store that `queue.failed` selects:

| Key | Default | Meaning |
|---|---|---|
| `queue.failed.driver` | `file` (`QUEUE_FAILED_DRIVER`) | `file`, `database-uuids`, `database` or `null` |
| `queue.failed.database` | `DB_CONNECTION` | the connection of the database drivers |
| `queue.failed.table` | `failed_jobs` | their table |
| `queue.failed.path` | `storage/framework/cache/failed-jobs.json` | the file of the `file` driver |
| `queue.failed.limit` | `100` | how many jobs the `file` driver keeps |

- `file` needs no table and keeps only the latest jobs. It suits one server.
- `database-uuids` and `database` store rows in the table that `make:queue-failed-table` (alias `queue:failed-table`) creates. `database-uuids` identifies a job by its UUID, `database` by its row id. An application made with `golara new` uses `database-uuids`.
- `null` stores nothing.
- `contrib/aws/dynamodb` adds a `dynamodb` driver with `dynamodb.RegisterFailedJobs()`. A store of your own is registered with `queue.ExtendFailed(name, factory)` before the application is created.

```sh
go run ./cmd/app queue:failed
go run ./cmd/app queue:retry 5f3c8a52-7d0b-4a3e-9d57-2f0c1b6a9e10
go run ./cmd/app queue:retry all
go run ./cmd/app queue:forget 5f3c8a52-7d0b-4a3e-9d57-2f0c1b6a9e10
go run ./cmd/app queue:flush --hours=48
go run ./cmd/app queue:prune-failed --hours=72
```

| Command | What it does |
|---|---|
| `queue:failed` | lists the failed jobs; `--queue=` filters, `--json` |
| `queue:retry <id>...` | pushes failed jobs back onto their connection and queue and removes them from the store. `all` retries every job, `--queue=` those of one queue, and `--range=1-5` (repeatable) numeric ids. |
| `queue:forget <id>...` | deletes failed jobs; exits with 1 when an id is unknown |
| `queue:flush` | deletes all failed jobs; `--hours=` only those that failed at least that long ago, `--queue=` only those of a queue |
| `queue:prune-failed` | deletes the jobs that failed more than `--hours` ago (24) and prints how many |

`queue:retry` dispatches `queue.JobRetryRequested` for each job. To stop `queue:flush` and `queue:clear` from running in production, call `foundation.ProhibitDestructiveQueueCommands()` at boot. Schedule `queue:prune-failed` to keep the store small (see [Scheduling](scheduling.md)).

## Job middleware

Job middleware wraps `Handle` in the worker. A job lists it in a `Middleware` method; [Jobs](jobs.md#job-middleware) shows how, and how to write your own. The `queue/middleware` package has these:

| Middleware | What it does |
|---|---|
| `RateLimited(name)` | releases the job until the window ends when it is over a limit registered with `middleware.For(name, fn)`. `ReleaseAfter(d)` sets the delay; `DontRelease()` deletes the job instead. |
| `WithoutOverlapping(key)` | holds a lock while the job runs, so two jobs with the same key never run at once. A job that cannot get the lock is released (`ReleaseAfter(d)`) or deleted (`DontRelease()`). `ExpireAfter(d)` bounds the lock in case a worker dies holding it; `Shared()` shares the key between job types. |
| `ThrottlesExceptions(max, decay)` | after `max` errors within `decay`, releases the job until the window ends instead of running it. `Backoff(d)` delays the retry after each error, `By(key)` and `ByJob()` choose what is counted, `When(fn)` limits which errors count, and `DeleteWhen`, `DeleteOn`, `FailWhen`, `FailOn` and `Report` handle chosen errors. |
| `SkipWhen(cond)`, `SkipUnless(cond)`, `SkipWhenFunc(fn)` | delete the job without running it |
| `ReleaseWhen(cond, after)`, `ReleaseUnless(cond, after)` | put the job back for later without running it |
| `FailOnErrors(targets...)`, `FailOnException(fn)` | fail the job at once for matching errors, instead of retrying |
| `SkipIfBatchCancelled{}` | deletes a job whose [batch](jobs.md#batches) was cancelled |

A released job counts an attempt each time it is reserved again. Give a job that is rate limited or throttled enough `Tries`, or a `RetryUntil` deadline, or it fails before it gets to run.

```go group=q
import "github.com/samehelhawary/golara-framework/queue/middleware"

func init() {
	// At most 30 calls a minute for each account.
	middleware.For("crm", func(ctx context.Context, job queue.Handler) []ratelimit.Limit {
		if j, ok := job.(PushToCRM); ok {
			return []ratelimit.Limit{ratelimit.PerMinute(30).By(strconv.FormatInt(j.AccountID, 10))}
		}
		return nil
	})
	queue.Register[PushToCRM]("push-to-crm")
}

type PushToCRM struct {
	AccountID int64 `json:"account_id"`
}

func (PushToCRM) Handle(ctx context.Context) error { return nil }

func (PushToCRM) Options() queue.Options {
	return queue.Options{RetryUntil: time.Now().Add(time.Hour)}
}

func (j PushToCRM) Middleware() []queue.Middleware {
	return []queue.Middleware{
		middleware.RateLimited("crm"),
		middleware.ThrottlesExceptions(5, 10*time.Minute).Backoff(30 * time.Second),
	}
}
```

The locks and counters live in the application's default cache store, so every worker that shares the store shares them. `RateLimitedWithRedis(name)` and `ThrottlesExceptionsWithRedis(max, decay)` count in Redis instead; `Connection(name)` picks the Redis connection.

Code that must run around every job, whatever its type, goes in `app.Queue().WrapJobs(fn)`. `fn` receives the context, the connection name, the job, and a `run` function to call with the context the job should run in. The job's events, its handler, and its failure or release handling all see that context. [Tracing](tracing.md) runs each job in a span this way, and `CreatePayloadUsing` adds the span's parent to the payload when the job is dispatched.

## After-commit dispatch

A job dispatched inside a database transaction can be popped by a worker before the transaction commits. The worker then does not see the rows the job is about, or runs for a transaction that is later rolled back. An after-commit job is pushed only once the transaction in the context has committed, and dropped when it rolls back. Without a transaction it is pushed at once.

There are four ways to ask for it, from the most specific to the least:

1. `bus.AfterCommit()` or `bus.BeforeCommit()` on one dispatch.
2. `AfterCommit` in the job's `Options()`.
3. A `ShouldQueueAfterCommit()` method on the job.
4. `"after_commit": true` on the connection, for every job pushed to it.

```go group=q
func publish(ctx context.Context, conn *database.Connection, id int64) error {
	return conn.Transaction(ctx, func(ctx context.Context) error {
		if _, err := query.Table(conn, "podcasts").Where("id", id).Update(ctx, map[string]any{"published": true}); err != nil {
			return err
		}
		// Pushed when the transaction commits; never if it rolls back.
		return bus.Dispatch(ctx, ProcessPodcast{PodcastID: id}, bus.AfterCommit())
	})
}
```

The transaction travels in the context, so pass the `ctx` of the transaction function to `Dispatch`. An error from the delayed push cannot be returned to the caller; it is reported to the application's [error handler](../basics/errors.md).

## Events

The queue dispatches these [events](events.md) through the application's dispatcher. Listener errors are reported, not returned.

| Event | When |
|---|---|
| `JobQueueing`, `JobQueued` | before and after a job is pushed |
| `JobPopping`, `JobPopped` | before and after the worker pops a job |
| `JobProcessing` | before an attempt |
| `JobProcessed` | after an attempt without an error |
| `JobExceptionOccurred` | an attempt returned an error |
| `JobReleasedAfterError` | the worker released the job for a retry, with its `Backoff` |
| `JobReleased` | a job was released |
| `JobTimedOut` | an attempt ran past its timeout |
| `JobFailed` | a job failed for good |
| `JobAttempted` | after every attempt, with its `Err` and `Duration` |
| `WorkerStarting`, `WorkerIdle`, `WorkerStopping` | the worker started, found no job, or stopped (with its `Reason`) |
| `Looping` | before each pop; a listener registered with `events.Respond` that answers `false` makes the worker wait |
| `QueuePaused`, `QueueResumed`, `QueuesPaused`, `QueuesResumed` | a pause was set or lifted |
| `WorkerQueuePaused`, `WorkerQueueResumed` | a worker noticed it |
| `QueueBusy`, `JobRetryRequested` | from `queue:monitor` and `queue:retry` |
| `FailedOver`, `UniqueJobSkipped` | a failover connection failed; a unique job was not dispatched |

```go group=q
func watchQueue(app *foundation.App) {
	events.Listen(app.Events(), func(ctx context.Context, e queue.JobFailed) error {
		log.Error(ctx, "job failed", "job", e.Job.ResolveName(), "queue", e.Job.Queue(), "error", e.Err)
		return nil
	})
	events.Listen(app.Events(), func(ctx context.Context, e queue.QueueBusy) error {
		log.Warning(ctx, "queue is busy", "queue", e.Queue, "size", e.Size)
		return nil
	})
}
```

## Graceful shutdown

The worker stops gracefully when its context is cancelled: it stops popping, lets the jobs that are running finish, dispatches `WorkerStopping` and returns. A running job's context is not cancelled by the stop, only by its own timeout.

`queue:work` cancels that context on the first `SIGTERM` or Ctrl+C, so a deploy or a supervisor restart does not cut a job off. A second signal ends the process at once. `queue:restart` asks every worker to stop the same way after its current jobs.

Make the supervisor wait longer than your longest job before it kills the process.

## Running in production

- **Supervise the worker.** `queue:work` exits on `queue:restart`, on `--max-jobs`, `--max-time` and `--memory`, and when the database connection is lost. Run it under something that starts it again: a systemd unit with `Restart=always`, a supervisor program, or a container with a restart policy.
- **One process, many goroutines.** `--concurrency=N` runs N jobs at once in one process. Start more processes or containers only to use more machines, or to give queues separate workers: `queue:work --queue=emails` beside `queue:work --queue=default`.
- **Deploys.** Build the new binary, then run `queue:restart` (with a shared cache store) or have the supervisor restart the workers. A worker never picks up new code by itself.
- **Timeouts.** Keep the job timeout below `retry_after`, and the supervisor's stop timeout above the job timeout.
- **Shared stores.** With more than one server, use a queue connection, cache store and failed-job store that all servers reach: `database` or `redis`, not `sync`, `array` or `file`.
- **Watch the queue.** Schedule `queue:monitor` and listen for `queue.QueueBusy`; schedule `queue:prune-failed` and, with batches, `queue:prune-batches`.
- **Logs.** `--json` writes one object per job event (`status`, `job`, `queue`, `attempts`, `duration` and, for errors, `exception` and `message`) for a log collector. `-v` adds the job id, connection and queue to the formatted lines.

## Testing

`gtest.FakeQueue(app)` makes every connection record pushed jobs instead of queueing them:

```go group=q
func TestUploadQueuesThePodcast(t *testing.T) {
	app := gtest.NewApp(t, bootstrapApp)
	fake := gtest.FakeQueue(app)

	app.Post("/upload", nil).AssertStatus(202)

	queue.AssertPushed(t, fake, func(j ProcessPodcast) bool { return j.PodcastID == 42 })
	queue.AssertNotPushed[SyncFeed](t, fake)
	fake.AssertCount(t, 1)
}
```

- By type: `queue.AssertPushed`, `AssertPushedOn`, `AssertPushedTimes`, `AssertPushedOnce`, `AssertNotPushed`, and `AssertPushedWithChain` and `AssertPushedWithoutChain` for [chains](jobs.md#chains). Each takes an optional test of the job. `queue.Pushed[J](fake)` returns the recorded jobs and `queue.PushedRecords[J](fake)` the pushes, with their queue, connection and delay.
- On the fake: `AssertNothingPushed`, `AssertCount`, and `Size(queue)`, `Pending(queue)` and `Delayed(queue)` to inspect a queue.
- `queue.FakeOnly(queue.Type[ProcessPodcast]())` fakes only some jobs and lets the others through; `queue.FakeExcept(...)` is the opposite. `queue.SerializeAndRestore()` records each job after a round trip through the payload, so a job that cannot be queued fails in the test.

To test what a job does, call its `Handle` with `app.Context()`, or dispatch it on the `sync` connection (the default in tests) and assert on the result. To assert that code dispatched a job, chain or batch before it reached a connection, use `gtest.FakeBus` (see [Jobs](jobs.md#testing)). Outside the test application, `queue.Fake(t, manager)` fakes a manager of your own. See also [Mocking](../testing/mocking.md).

<!-- go:prelude
func bootstrapApp() *foundation.Builder { return foundation.Configure() }
-->

## Related

- [Jobs](jobs.md): defining and dispatching jobs, chains and batches.
- [Events](events.md#queued-listeners), [Mail](mail.md#queueing-mail) and [Notifications](notifications.md#queued-notifications) queue through the same connections.
- [Cache](cache.md) and [Redis](../database/redis.md): the stores behind locks, signals and the `redis` driver.
- [Migrations](../database/migrations.md) for the queue tables, and [Scheduling](scheduling.md) for the maintenance commands.
- [Deployment](../getting-started/deployment.md).

Package reference: [pkg.go.dev/github.com/samehelhawary/golara-framework/queue](https://pkg.go.dev/github.com/samehelhawary/golara-framework/queue) and [queue/middleware](https://pkg.go.dev/github.com/samehelhawary/golara-framework/queue/middleware)
