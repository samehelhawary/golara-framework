---
name: add-a-queued-job
description: Move slow work (mail, API calls, image processing) out of the request into a queued job. Use when a request does work the user need not wait for.
---

# Add a queued job

1. `golara make:job PublishPost` writes `app/jobs/publish_post.go`. It registers the job by name in `init`, and its exported fields are the payload:

   ```go
   type PublishPost struct {
   	PostID int64
   }

   func (j PublishPost) Handle(ctx context.Context) error {
   	post, ok, err := strata.Find[*models.Post](ctx, j.PostID)
   	if err != nil {
   		return err // the job is retried, then recorded as failed
   	}
   	if !ok {
   		return nil // the post was deleted meanwhile
   	}
   	// ...
   	return nil
   }
   ```

2. Dispatch it from a handler: `bus.Dispatch(c, jobs.PublishPost{PostID: post.ID})`, with the `bus` package (`github.com/samehelhawary/golara-framework/bus`).
3. Run a worker: `go run ./cmd/app queue:work`. Failed jobs: `queue:failed`, `queue:retry`.
4. Test it with the queue fake, or run it directly: `jobs.PublishPost{PostID: 1}.Handle(app.Context())`.

Keep payloads small: store ids, not models. A job must be safe to run twice.

Read more: `golara docs deeper/jobs`, `golara docs deeper/queues`, `golara docs testing/mocking`.
