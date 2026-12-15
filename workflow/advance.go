package workflow

import (
	"context"
	"time"

	"github.com/samehelhawary/golara-framework/queue"
)

// Advance is the queued job that advances a run.
type Advance struct {
	RunID string `json:"run_id"`
	// Wake is the wake time (unix ms) of a timer, 0 for an advance due
	// at once.
	Wake int64 `json:"wake,omitempty"`
}

// Handle advances the run with the manager of ctx, or the default one.
func (a *Advance) Handle(ctx context.Context) error {
	var wake time.Time
	if a.Wake != 0 {
		wake = time.UnixMilli(a.Wake)
	}
	return managerFrom(ctx).advance(ctx, a.RunID, wake)
}

// DisplayName names the job in the queue's output.
func (a *Advance) DisplayName() string { return "workflow run " + a.RunID }

// Options retries an advance that failed on a store error; its run is
// safe to advance again.
func (*Advance) Options() queue.Options {
	return queue.Options{Tries: 25, Backoff: []time.Duration{time.Second, 5 * time.Second, 30 * time.Second, time.Minute}}
}

// AdvanceJobName is the queue name of Advance.
const AdvanceJobName = "Golara.Workflow.Advance"

func init() { queue.Register[*Advance](AdvanceJobName) }
