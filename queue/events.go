package queue

import (
	"context"
	"time"

	"github.com/samehelhawary/golara-framework/events"
)

// The queue's events, dispatched through the manager's event dispatcher
// (the one in ctx, else the default).
type (
	// JobQueueing is dispatched before a job is pushed.
	JobQueueing struct {
		Connection, Queue string
		Job               Handler
		Payload           *Payload
		Delay             time.Duration
	}
	// JobQueued is dispatched after a job is pushed.
	JobQueued struct {
		Connection, Queue, ID string
		Job                   Handler
		Payload               *Payload
		Delay                 time.Duration
	}
	// JobPopping is dispatched before the worker pops a job.
	JobPopping struct{ Connection string }
	// JobPopped is dispatched after the worker popped a job.
	JobPopped struct {
		Connection string
		Job        *Job
	}
	// JobProcessing is dispatched before a job runs.
	JobProcessing struct {
		Connection string
		Job        *Job
	}
	// JobProcessed is dispatched after a job ran without an error.
	JobProcessed struct {
		Connection string
		Job        *Job
		Duration   time.Duration
	}
	// JobAttempted is dispatched after every attempt; Err is its error.
	JobAttempted struct {
		Connection string
		Job        *Job
		Err        error
		Duration   time.Duration
	}
	// JobExceptionOccurred is dispatched when a job returns an error.
	JobExceptionOccurred struct {
		Connection string
		Job        *Job
		Err        error
	}
	// JobFailed is dispatched when a job fails for good.
	JobFailed struct {
		Connection string
		Job        *Job
		Err        error
	}
	// JobReleased is dispatched when a job is released.
	JobReleased struct {
		Connection string
		Job        *Job
		Delay      time.Duration
	}
	// JobReleasedAfterError is dispatched when the worker releases a job
	// after an error (the source framework's JobReleasedAfterException).
	JobReleasedAfterError struct {
		Connection string
		Job        *Job
		Backoff    time.Duration
		Err        error
	}
	// JobTimedOut is dispatched when a job runs past its timeout.
	JobTimedOut struct {
		Connection string
		Job        *Job
	}
	// Looping is dispatched before each worker loop; a listener that
	// responds false (events.Respond) pauses the worker.
	Looping struct{ Connection, Queue string }
	// WorkerStarting is dispatched when a worker starts.
	WorkerStarting struct {
		Connection, Queue string
		Options           WorkerOptions
	}
	// WorkerIdle is dispatched when a worker found no job.
	WorkerIdle struct {
		Connection, Queue string
		Options           WorkerOptions
	}
	// WorkerStopping is dispatched when a worker stops.
	WorkerStopping struct {
		Connection, Queue string
		Options           WorkerOptions
		Reason            StopReason
	}
)

// JobReleasedAfterException is JobReleasedAfterError; listeners for
// either name receive the event.
//
// Deprecated: use JobReleasedAfterError. JobReleasedAfterException will be
// removed in 1.0.
type JobReleasedAfterException = JobReleasedAfterError

func (m *Manager) dispatcher(ctx context.Context) *events.Dispatcher {
	if m != nil && m.events != nil {
		return m.events
	}
	return events.From(ctx)
}

// emit dispatches e; listener errors are reported, not returned.
func emit[E any](ctx context.Context, m *Manager, e E) {
	if err := events.DispatchTo(ctx, m.dispatcher(ctx), e); err != nil {
		m.report(ctx, err)
	}
}
