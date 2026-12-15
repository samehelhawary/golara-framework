// Package workflow runs durable workflows on the queue workers:
// multi-step processes that sleep for minutes or months, retry failed
// steps without holding a worker, and survive deploys and restarts.
//
// A workflow is a struct, its input, with a Handle method that makes
// durable calls through the run:
//
//	type Onboard struct {
//		UserID int64 `json:"user_id"`
//	}
//
//	func (w Onboard) Handle(run *workflow.Run) error {
//		user, err := workflow.Step(run, "load user", func(ctx context.Context) (*models.User, error) {
//			return strata.FindOrFail[*models.User](ctx, w.UserID)
//		})
//		if err != nil {
//			return err
//		}
//		if err := run.Sleep(72 * time.Hour); err != nil {
//			return err
//		}
//		return run.Do("tips mail", func(ctx context.Context) error { return sendTips(ctx, user) })
//	}
//
//	func init() { workflow.Register[Onboard]("onboard") }
//
// workflow.Start(ctx, Onboard{UserID: 42}) saves the run and queues its
// first advance, the Advance job. Each advance replays Handle from the
// top: a step recorded by an earlier advance returns its saved result
// without running again, and the first new one runs. A sleep, or a
// failed try waiting for its retry, ends the advance; a delayed job
// queues the next one. So Handle must be deterministic between durable
// calls: no time.Now (use run.Now), random numbers or I/O outside steps.
// A run whose history stops matching its code fails with
// ErrNondeterministic.
//
// Go runs steps in parallel and returns futures; Changed lets runs that
// started on older code replay after a deploy changes Handle.
//
// A run can also wait for the outside world: WaitFor suspends it until
// Resume (from a controller, a webhook handler or a job) delivers a
// payload for the wait's name, or until its timeout (Within) passes.
// NewToken makes a token for a caller who does not know the run, used
// with ResumeToken or as the URL of ResumeURL, which Routes serves.
//
// Cancel stops a run, Retry runs a failed one again, and a workflow
// with a Failed method (Failer) hears of its failures. Attributes tag
// runs for List. The manager dispatches events (RunStarted, RunFailed,
// ...) and ResumeStalled queues runs whose queued advance was lost.
//
// Runs and their histories live in a Store: Database, with the tables
// of CreateTables (make:workflow-tables writes their migration), or
// Memory, for tests. The queue connection must delay jobs (database,
// Redis, SQS), not run them at once as sync does.
package workflow
