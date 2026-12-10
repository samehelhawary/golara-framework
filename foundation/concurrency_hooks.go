package foundation

import (
	"context"

	"github.com/samehelhawary/golara-framework/concurrency"
)

// concurrency.Defer runs its tasks through the application's Defer: after
// the response or command when ctx collects deferred work, on the bounded
// worker pool, with errors and panics reported.
func init() {
	concurrency.UseDeferrer(func(ctx context.Context, task func(ctx context.Context) error) bool {
		a := FromContext(ctx)
		if a == nil {
			a = Default()
		}
		if a == nil {
			return false
		}
		a.Defer(ctx, task)
		return true
	})
}
