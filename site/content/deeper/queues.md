# Queues

Queues run slow work (sending mail, processing uploads, calling APIs) in a background worker, so requests stay fast.

## Configuration

`QUEUE_CONNECTION` selects the driver: `sync` (runs jobs at once, in the dispatching process), `database` (a `jobs` table: `go run ./cmd/app make:queue-table`, then migrate), `redis`, or `sqs` and `beanstalkd` from the contrib modules.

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

`queue.Register` names the job so that the worker can decode it: there is no class name to instantiate by reflection. See [Jobs](jobs.md) for dispatch options, chains, batches and job middleware.

## Dispatching

```go group=q
func upload(c *http.Ctx) error {
	if err := bus.Dispatch(c, ProcessPodcast{PodcastID: 42}); err != nil {
		return err
	}
	return c.NoContent(202)
}
```

`bus.DispatchSync` runs the job now. The [context data](context.md) of `ctx` travels with the job.

## Running the worker

```sh
go run ./cmd/app queue:work
go run ./cmd/app queue:work --queue=high,default --tries=3
go run ./cmd/app queue:failed
go run ./cmd/app queue:retry all
```

The worker stops gracefully on `SIGTERM`, after the current job. A job that returns an error is retried until it has used its tries, then recorded in the failed jobs table.

## Testing

`gtest.FakeQueue(app)` records pushed jobs; assert with `queue.AssertPushed[ProcessPodcast](t, fake)`. See [Mocking](../testing/mocking.md).
