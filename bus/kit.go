package bus

import (
	"context"

	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/internal/queuekit"
	"github.com/samehelhawary/golara-framework/queue"
)

// kit is the queue's plumbing for chains, batches and unique jobs.
var kit = queuekit.Load[*queue.Manager, queue.Handler, *queue.Payload, *queue.Job, *events.Dispatcher]()

// emit dispatches e through the queue manager's event dispatcher;
// listener errors are reported, not returned.
func emit[E any](ctx context.Context, m *queue.Manager, e E) {
	if err := events.DispatchTo(ctx, kit.Dispatcher(ctx, m), e); err != nil {
		m.Report(ctx, err)
	}
}
