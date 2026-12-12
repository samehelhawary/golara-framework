// Package events provides the typed event dispatcher, the port of the
// source framework's Events\Dispatcher.
//
// Events are plain Go values. Listeners are registered per event type and
// dispatch costs one map lookup and a loop over the listeners:
//
//	d := events.New()
//	events.Listen(d, func(ctx context.Context, e OrderShipped) error { … })
//	err := events.DispatchTo(ctx, d, OrderShipped{ID: 1})
//
// Code that has no dispatcher at hand uses the package functions, which
// dispatch through the dispatcher in ctx (WithDispatcher) or the default
// one (SetDefault, set by the application at boot):
//
//	err := events.Dispatch(ctx, OrderShipped{ID: 1})
//
// What the source framework's string-based API offers is kept for named
// events: ListenName registers a listener for a name or a wildcard pattern
// ("orders.*"), and DispatchName fires one. A typed event is seen by named
// and wildcard listeners under the name its EventName method returns, or
// else its Go type name ("orders.Shipped").
//
// Differences from the source framework:
//
//   - A listener returns an error. A non-nil error stops the dispatch and
//     is returned to the caller; ErrStop stops it without an error (the
//     source framework's "return false").
//   - Responses: listeners registered with Respond return a value. Until
//     returns the first non-nil response, the source framework's until()
//     and dispatch($event, $payload, true). Dispatch does not collect the
//     responses of every listener.
//   - Listeners for an interface type (Listen[Shippable]) run for every
//     event that implements it, after the event's own listeners.
//   - Defer keeps its state in ctx, so deferral in one goroutine does not
//     affect dispatches in another.
//   - Panics in listeners are not recovered.
//
// Events that implement ShouldDispatchAfterCommit, and listeners that
// implement ShouldHandleEventsAfterCommit, wait for the database
// transaction in ctx to commit; the application installs the transaction
// hook (UseAfterCommit). Listeners that implement ShouldQueue are handed to
// the queue installed with UseQueue, and run synchronously without one.
//
// Fake replaces the listeners of a dispatcher in tests and records what
// was dispatched, for the Assert functions.
package events
