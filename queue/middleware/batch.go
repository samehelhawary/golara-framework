package middleware

import (
	"context"

	"github.com/samehelhawary/golara-framework/bus"
	"github.com/samehelhawary/golara-framework/queue"
)

// SkipIfBatchCancelled is the source framework's SkipIfBatchCancelled: a
// job of a cancelled batch is deleted without running.
type SkipIfBatchCancelled struct{}

// Handle runs the job unless its batch was cancelled.
func (SkipIfBatchCancelled) Handle(ctx context.Context, _ *queue.Job, next func(ctx context.Context) error) error {
	b, err := bus.BatchFrom(ctx)
	if err != nil {
		return err
	}
	if b != nil && b.Cancelled() {
		return nil
	}
	return next(ctx)
}
