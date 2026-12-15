package workflow

import (
	"context"
	"time"

	"github.com/samehelhawary/golara-framework/events"
)

// The events a manager dispatches when it has a dispatcher (WithEvents;
// the application's). Listeners run in the advance: keep them quick.

// RunStarted is dispatched when a run is saved by Start or StartOnce.
type RunStarted struct {
	RunID, Name string
}

// StepTrySucceeded is dispatched when a step's try succeeds.
type StepTrySucceeded struct {
	RunID, Name, Step string
	Try               int
	Duration          time.Duration
}

// StepTryFailed is dispatched when a step's try fails; Final when the
// step will not be tried again.
type StepTryFailed struct {
	RunID, Name, Step string
	Try               int
	Err               error
	Final             bool
}

// RunSuspended is dispatched when an advance ends with the run sleeping,
// waiting, or due again (Status running).
type RunSuspended struct {
	RunID, Name, Status string
	WakeAt              time.Time // zero: due now, or waiting with no timeout
}

// RunCompleted is dispatched when Handle returns nil.
type RunCompleted struct {
	RunID, Name string
}

// RunFailed is dispatched when a run fails.
type RunFailed struct {
	RunID, Name string
	Err         error
}

// RunCancelled is dispatched when Cancel stops a run.
type RunCancelled struct {
	RunID, Name string
}

// WithEvents sets the dispatcher of the manager's events.
func WithEvents(d *events.Dispatcher) Option { return func(m *Manager) { m.events = d } }

func emit[E any](ctx context.Context, m *Manager, e E) {
	if m.events == nil {
		return
	}
	if err := events.DispatchTo(ctx, m.events, e); err != nil {
		m.reportErr(ctx, err)
	}
}
