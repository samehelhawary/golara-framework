// Package bus dispatches jobs, the source framework's Bus\Dispatcher and
// Dispatchable: Dispatch pushes a job onto its queue connection (an
// explicit OnConnection or OnQueue wins over the job's own Options, which
// win over the queue routes and defaults), DispatchSync runs it at once
// on the sync connection, DispatchNow calls its Handle through the pipes
// without the queue, and DispatchAfterResponse runs it after the
// response. Every job is a queue job: there is no ShouldQueue marker, and
// a job type must be registered with queue.Register.
//
//	bus.Dispatch(ctx, SendWelcomeEmail{UserID: u.ID}, bus.OnQueue("emails"), bus.Delay(time.Minute))
//
// Chain runs jobs one after another and NewBatch runs a group of jobs
// with shared progress and callbacks.
package bus
