// Package queue provides the queue manager, the drivers, the worker and
// the job envelope, the source framework's Queue component.
//
// A job is a struct with JSON fields and a Handle(ctx) error method,
// registered under a stable name (the source's class name). It takes its
// dependencies from the container scope in ctx, which the worker opens
// for each job:
//
//	type SendWelcomeEmail struct{ UserID int64 `json:"user_id"` }
//
//	func (j SendWelcomeEmail) Handle(ctx context.Context) error { ... }
//	func (SendWelcomeEmail) Options() queue.Options {
//		return queue.Options{Tries: 3, Backoff: []time.Duration{10 * time.Second}, Timeout: 30 * time.Second}
//	}
//
//	func init() { queue.Register[SendWelcomeEmail]("App.Jobs.SendWelcomeEmail") }
//
// Jobs are dispatched with the bus package. The payload keeps the source
// framework's envelope (uuid, displayName, maxTries, backoff, timeout,
// retryUntil, data.commandName, createdAt, delay…) with the command as
// JSON, so tools reading the outer fields work with both; a payload
// pushed by the source framework decodes too, and RegisterPHP maps its
// PHP-serialized command to a Go job.
//
// Drivers: sync (runs the job at once and returns its error), null,
// background (a goroutine), deferred (after the response, with
// concurrency.Defer) and memory (an in-process queue, a Go addition for
// tests and development). The database, redis and failover drivers,
// unique and encrypted jobs, job middleware such as WithoutOverlapping,
// failed-job storage and the restart and pause signals arrive in later
// slices of the port.
//
// The Worker runs Concurrency jobs at once. Each attempt gets a ctx with
// the job's timeout; a job that ignores its ctx past the timeout and a
// grace period is failed and left running, because Go cannot stop a
// goroutine (the source framework kills the worker process).
package queue
