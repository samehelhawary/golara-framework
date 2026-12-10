package foundation

import (
	"github.com/samehelhawary/golara-framework/database/strata"
	"github.com/samehelhawary/golara-framework/queue"
)

// Queued model references load their models through strata.
func init() { queue.UseModels(strata.QueueModels()) }

// registerQueuedListeners sends the dispatcher's ShouldQueue listeners to
// the queue and carries the context data (ctxdata) of dispatching code
// into jobs, as the source framework's event and context providers do.
func (a *App) registerQueuedListeners() {
	if a.events != nil {
		a.events.UseQueue(a.queue.QueueListener)
	}
	a.queue.CreatePayloadUsing(queue.ContextPayload)
}
