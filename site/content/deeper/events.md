# Events

Events decouple the code where something happens from the code that reacts to it. In Golara an event is any Go value, usually a struct, and listeners are registered for its type.

## Defining events and listeners

```go group=events
// OrderShipped is dispatched when an order leaves the warehouse.
type OrderShipped struct {
	OrderID int64
}

// SendShipmentNotification emails the customer.
type SendShipmentNotification struct{}

func (SendShipmentNotification) Handle(ctx context.Context, e OrderShipped) error {
	log.Info(ctx, "shipment mail", "order", e.OrderID)
	return nil
}
```

`golara make:event OrderShipped` and `golara make:listener SendShipmentNotification --event=OrderShipped` create these files. The event is an empty struct to which you add the fields. `make:event OrderShipped --broadcast` writes one with a `BroadcastOn` method instead, which makes the event [broadcast](broadcasting.md#broadcasting-events) when it is dispatched.

## Registering listeners

Register listeners on the application's dispatcher, typically in a provider's `Boot`:

```go group=events
type EventServiceProvider struct{}

func (EventServiceProvider) Register(ctx context.Context, app *foundation.App) error { return nil }

func (EventServiceProvider) Boot(ctx context.Context, app *foundation.App) error {
	d := app.Events()
	events.ListenHandler[OrderShipped](d, SendShipmentNotification{})
	events.Listen(d, func(ctx context.Context, e OrderShipped) error {
		log.Info(ctx, "order shipped", "id", e.OrderID)
		return nil
	})
	return nil
}
```

### Event discovery

Instead of registering by hand, run `golara gen events` from the application root (it reads `app/listeners`; pass another directory as an argument). It finds every exported type with a `Handle(ctx context.Context, e E) error` method and writes `zz_events.go` with a `RegisterListeners(d *events.Dispatcher)` function; call it from `Boot`. This is the source framework's event discovery, done at build time instead of on each boot.

## Dispatching events

```go group=events
func ship(c *http.Ctx) error {
	if err := events.Dispatch(c, OrderShipped{OrderID: 42}); err != nil {
		return err
	}
	return c.NoContent(204)
}
```

`events.Dispatch` uses the application's dispatcher. Listeners run in registration order. A listener's error stops the dispatch and is returned; `events.ErrStop` stops it without an error.

A listener registered for an interface type (`events.Listen[Shippable]`) runs for every event that implements it.

## Queued listeners

A listener with a `ShouldQueue()` method runs on the [queue](queues.md) instead of during the dispatch:

```go group=events
type UpdateInventory struct{}

func (UpdateInventory) ShouldQueue() {}

func (UpdateInventory) Handle(ctx context.Context, e OrderShipped) error {
	return nil
}
```

The queue worker must be able to build the listener and decode the event: `golara gen events` registers queued listeners by name. Queued events are encoded as JSON, so give events exported fields.

## Events and database transactions

An event with a `ShouldDispatchAfterCommit` method, or a listener with `ShouldHandleEventsAfterCommit`, waits until the database transaction in the context commits, and is dropped when it rolls back.

## Named events

The source framework's string events are kept for wildcard listeners:

```go
func listenToOrders(d *events.Dispatcher) {
	events.ListenName(d, "orders.*", func(ctx context.Context, name string, payload any) error {
		log.Info(ctx, "order event", "name", name)
		return nil
	})
}
```

A typed event is seen by named listeners under the name returned by its `EventName() string` method, or else its Go type name.

## Model events

Strata models fire events when they are created, updated, deleted and so on; see [Model events](../strata/events.md).

## Testing

`events.Fake` records dispatched events instead of running the listeners; see [Mocking](../testing/mocking.md#events).

API reference: [`events`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/events).
