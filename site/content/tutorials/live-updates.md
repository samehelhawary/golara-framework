# Tutorial: live updates

This tutorial builds an order tracker: a customer opens the page of their order, and the status on the page changes by itself when the shop moves the order along, without a reload. The shop's systems change an order through an API route; the change is dispatched as an event; a listener hands it to every browser that has the order's page open, over server-sent events. The same event is also broadcast, so that in production a Pusher-compatible service can carry it to clients that use one. Only the customer who placed an order may follow it, and tests cover the event, the stream and the authorization.

You need Go 1.27 and the `golara` CLI ([Installation](../getting-started/installation.md)). No external service or account is needed. This page is replayed automatically from its own commands and listings on every change, so what it shows is what runs. The `curl` commands are written for a POSIX shell; on Windows use Git Bash.

## Server-sent events or broadcasting

Golara has two ways to push a change to a browser, and this tutorial uses both:

- **Server-sent events.** `c.EventStream` keeps the response open and writes events to it as they happen ([Responses](../basics/responses.md#server-sent-events)). The browser reads them with `EventSource`, which is built in. The server holds one open request for each page that listens, so it must keep track of who listens to what: that is the hub of step 6.
- **[Broadcasting](../deeper/broadcasting.md).** An event with a `BroadcastOn` method is sent to a broadcasting service, which holds the browsers' WebSocket connections. Its drivers send to a Pusher-protocol service (through the `contrib/pusher` module), which can be a hosted one or Golara's own [WebSocket server](../deeper/websockets.md), to Ably or to Redis, and the `log` and `null` drivers send nowhere. Golara also authorizes the subscriptions to private channels.

Server-sent events work on your machine with nothing else running, so they carry the updates in this tutorial. The event is a broadcast event as well, so switching to a broadcasting service later is a matter of configuration and of the client code.

## 1. Create the application

<!-- tutorial-step -->
```sh
golara new tracker --auth=plain --module=example.com/tracker
cd tracker
golara make:model Order -mf --policy
golara make:event OrderStatusChanged --broadcast
golara make:controller OrderController
golara make:middleware RequireShopKey
```

`--auth=plain` creates an application with registration and sign-in, which the order pages need: a customer signs in to follow their order. The `make:` commands create the files that the next steps fill in: the model with its migration, factory and policy, the event, the controller and a middleware.

## 2. The order

An order belongs to a customer, names what was bought and has a status. Edit the `create_orders_table` file in `database/migrations` (its name starts with today's date):

<!-- tutorial-patch database/migrations/*_create_orders_table.go
<<<<
				t.ID()
				t.Timestamps()
====
				t.ID()
				t.ForeignID("user_id").Constrained().CascadeOnDelete()
				t.String("item")
				t.String("status").Default("placed")
				t.Timestamps()
>>>>
-->
```go ignore
			return s.Create(ctx, "orders", func(t *schema.Blueprint) {
				t.ID()
				t.ForeignID("user_id").Constrained().CascadeOnDelete()
				t.String("item")
				t.String("status").Default("placed")
				t.Timestamps()
			})
```

Replace `app/models/order.go`:

<!-- tutorial-file app/models/order.go -->
```go ignore
package models

import (
	"github.com/samehelhawary/golara-framework/database/strata"
)

// The statuses of an order, in the order they happen.
const (
	OrderPlaced    = "placed"
	OrderPreparing = "preparing"
	OrderShipped   = "shipped"
	OrderDelivered = "delivered"
)

// Order is something a customer bought, on its way to them.
//
// Its factory is OrderFactory in database/factories.
//
//golara:model
type Order struct {
	strata.IDModel
	UserID int64  `db:"user_id"`
	Item   string `db:"item"`
	Status string `db:"status"`
	User   *User  `rel:"belongsTo"`
}
```

Replace `database/factories/order_factory.go`. The seeder and the tests make orders with it:

<!-- tutorial-file database/factories/order_factory.go -->
```go ignore
package factories

import (
	"github.com/samehelhawary/golara-framework/database/strata/factory"

	models "example.com/tracker/app/models"
)

// OrderFactory makes placed orders. Each call creates a user to own its
// orders unless For names another owner.
var OrderFactory = factory.New(func(f *factory.F) *models.Order {
	return &models.Order{
		Item:   f.Word(),
		Status: models.OrderPlaced,
	}
}).For(factory.Parent(models.OrderRel.User, UserFactory)).
	Define("delivered", func(m *models.Order) {
		m.Status = models.OrderDelivered
	})
```

Generate the model code and run the migrations:

<!-- tutorial-step -->
```sh
golara gen models app/models
go run ./cmd/app migrate
```

## 3. The event

`OrderStatusChanged` says that an order has a new status. Replace `app/events/order_status_changed.go`:

<!-- tutorial-file app/events/order_status_changed.go -->
```go ignore
package events

import (
	"fmt"

	"github.com/samehelhawary/golara-framework/broadcast"
)

// OrderStatusChanged is dispatched when an order moves to a new status.
type OrderStatusChanged struct {
	OrderID int64  `json:"order_id"`
	Status  string `json:"status"`
}

// BroadcastOn makes the event broadcast, on the order's private channel.
func (e OrderStatusChanged) BroadcastOn() []broadcast.Channel {
	return []broadcast.Channel{broadcast.Private(fmt.Sprintf("orders.%d", e.OrderID))}
}

// BroadcastAs is the name a broadcasting client listens for.
func (OrderStatusChanged) BroadcastAs() string { return "order.status" }

// ShouldBroadcastNow sends the broadcast during the dispatch instead of
// queueing it.
func (OrderStatusChanged) ShouldBroadcastNow() bool { return true }
```

The event carries the order's ID and its new status, and nothing else: it is what the browser receives, as JSON, so it holds only what the page may show.

The three methods are for broadcasting. `BroadcastOn` is what makes the event broadcast when it is dispatched, here on the private channel `private-orders.1` for order 1. `BroadcastAs` names the event for clients of the broadcasting service. `ShouldBroadcastNow` sends the broadcast during the dispatch: without it the broadcast is a queued job, and nothing would appear until a [queue worker](../deeper/queues.md) runs. In production, with a real broadcasting service, remove it, so that a slow service never delays the request.

## 4. Who may follow an order

A customer may follow their own orders and nobody else's. That is one rule of the order [policy](../security/authorization.md#policies). Replace `app/policies/order_policy.go`:

<!-- tutorial-file app/policies/order_policy.go -->
```go ignore
package policies

import (
	"context"

	models "example.com/tracker/app/models"
)

// OrderPolicy authorizes actions on models.Order. Run
// "golara gen policies" after changing its methods.
type OrderPolicy struct{}

// View lets the customer who placed the order follow it.
func (OrderPolicy) View(ctx context.Context, user *models.User, order *models.Order) bool {
	return user.ID == order.UserID
}
```

<!-- tutorial-step -->
```sh
golara gen policies app/policies
```

The order page, its event stream (step 7) and the broadcasting channel (step 10) all ask this policy, so the rule lives in one place.

## 5. The shop's key

Customers do not change orders; the shop's systems do, through an API route. Those systems are not users who sign in, so the route checks a key that the shop's systems send as a bearer token. Add the key to the end of `.env`:

<!-- tutorial-patch .env
<<<<
====
SHOP_API_KEY=shop-secret
>>>>
-->
```sh
SHOP_API_KEY=shop-secret
```

and to the end of `.env.testing`, which the tests read instead of `.env`:

<!-- tutorial-patch .env.testing
<<<<
====
SHOP_API_KEY=shop-secret
>>>>
-->
```sh
SHOP_API_KEY=shop-secret
```

In `config/config.go`, make it a configuration value:

<!-- tutorial-patch config/config.go
<<<<
	"github.com/samehelhawary/golara-framework/config"
)
====
	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/config/env"
)
>>>>
<<<<
func Configure(r *config.Repository) error {
====
func Configure(r *config.Repository) error {
	// The key the shop's systems send to change an order's status.
	if err := r.Set("services.shop.key", env.String("SHOP_API_KEY", "")); err != nil {
		return err
	}

>>>>
-->
```go ignore
func Configure(r *config.Repository) error {
	// The key the shop's systems send to change an order's status.
	if err := r.Set("services.shop.key", env.String("SHOP_API_KEY", "")); err != nil {
		return err
	}
```

Replace `app/http/middleware/require_shop_key.go`:

<!-- tutorial-file app/http/middleware/require_shop_key.go -->
```go ignore
package middleware

import (
	"crypto/subtle"

	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/foundation"
	"github.com/samehelhawary/golara-framework/http"
)

// RequireShopKey lets a request through only when it carries the shop's
// key as a bearer token: the shop's systems, not its customers, change
// orders.
func RequireShopKey(next http.Handler) http.Handler {
	return func(c *http.Ctx) error {
		key, _ := foundation.FromContext(c).Config().String("services.shop.key")
		if key == "" || subtle.ConstantTimeCompare([]byte(c.BearerToken()), []byte(key)) != 1 {
			return errors.Abort(401)
		}
		return next(c)
	}
}
```

`subtle.ConstantTimeCompare` takes as long for a wrong key as for a right one, so the time of the answer tells nothing about the key. An empty key refuses everything, so a server where `SHOP_API_KEY` is not set does not accept requests without a token.

## 6. The hub

The hub is the part that server-sent events need and broadcasting does not: it knows which open requests are watching which order, and hands each change to them. Create `app/realtime/hub.go`:

<!-- tutorial-file app/realtime/hub.go -->
```go ignore
// Package realtime sends order changes to the browsers that watch them.
package realtime

import (
	"context"
	"sync"

	"example.com/tracker/app/events"
)

// Hub keeps the subscribers of each order and hands them the order's
// status changes. It is safe for concurrent use: every request runs on
// its own goroutine.
type Hub struct {
	mu   sync.Mutex
	subs map[int64]map[chan events.OrderStatusChanged]struct{}
}

// NewHub returns a hub without subscribers.
func NewHub() *Hub {
	return &Hub{subs: map[int64]map[chan events.OrderStatusChanged]struct{}{}}
}

// Subscribe registers a subscriber for an order. It returns the channel
// the changes arrive on and the function that removes the subscriber,
// which the caller must call when it stops reading.
func (h *Hub) Subscribe(orderID int64) (<-chan events.OrderStatusChanged, func()) {
	ch := make(chan events.OrderStatusChanged, 8)
	h.mu.Lock()
	if h.subs[orderID] == nil {
		h.subs[orderID] = map[chan events.OrderStatusChanged]struct{}{}
	}
	h.subs[orderID][ch] = struct{}{}
	h.mu.Unlock()

	var once sync.Once
	return ch, func() {
		once.Do(func() {
			h.mu.Lock()
			delete(h.subs[orderID], ch)
			if len(h.subs[orderID]) == 0 {
				delete(h.subs, orderID)
			}
			h.mu.Unlock()
		})
	}
}

// Subscribers returns the number of subscribers of an order.
func (h *Hub) Subscribers(orderID int64) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs[orderID])
}

// Handle is the listener of OrderStatusChanged: it hands the change to
// every subscriber of the order. It never waits for a subscriber, so a
// slow browser cannot hold up the request that changed the order: a
// subscriber whose buffer is full is removed and its channel closed,
// which ends its stream.
func (h *Hub) Handle(ctx context.Context, e events.OrderStatusChanged) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs[e.OrderID] {
		select {
		case ch <- e:
		default:
			delete(h.subs[e.OrderID], ch)
			close(ch)
		}
	}
	return nil
}
```

- Each subscriber is a buffered Go channel. The map of subscribers is shared by every request, each on its own goroutine, so a mutex guards every read and write of it.
- `Subscribe` returns the function that removes the subscriber. The stream calls it when it ends, however it ends; `sync.Once` makes a second call harmless.
- `Handle` has the signature of an [event listener](../deeper/events.md#defining-events-and-listeners), so the hub is registered as the listener of `OrderStatusChanged` in step 9. Listeners run inside the request that dispatches the event, so `Handle` must not block: the `select` with a `default` sends only when the subscriber's buffer has room. A subscriber eight changes behind is dropped. Its stream then ends, and the browser reconnects and starts again from the order's current status.
- `Subscribers` is for the tests, which need to know when a stream is listening.

The hub lives in the memory of one server process. A change handled by one process reaches only the browsers connected to that same process, which is enough for one server; [several servers](#in-production) need a broadcasting service between them.

## 7. The controller

Replace `app/http/controllers/order_controller.go`:

<!-- tutorial-file app/http/controllers/order_controller.go -->
```go ignore
package controllers

import (
	"github.com/samehelhawary/golara-framework/auth/gate"
	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/database/strata"
	"github.com/samehelhawary/golara-framework/database/strata/routebind"
	golaraevents "github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/foundation"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/validation"

	"example.com/tracker/app/events"
	"example.com/tracker/app/models"
	"example.com/tracker/app/realtime"
	"example.com/tracker/resources/views"
)

// OrderController shows an order to its customer and changes its status.
type OrderController struct{ Controller }

// Show is the page that follows an order.
func (OrderController) Show(c *http.Ctx) error {
	order, _ := routebind.Get[*models.Order](c, "order")
	if err := gate.Authorize(c, "view", order); err != nil {
		return err
	}
	return http.RenderView(c, 200, views.OrdersShow, views.OrdersShowData{Order: order})
}

// Events streams the order's status as server-sent events: the current
// status first, then each change, until the order is delivered or the
// browser goes away.
func (OrderController) Events(c *http.Ctx) error {
	order, _ := routebind.Get[*models.Order](c, "order")
	if err := gate.Authorize(c, "view", order); err != nil {
		return err
	}
	hub, err := container.Make[*realtime.Hub](foundation.FromContext(c).Container())
	if err != nil {
		return err
	}
	// Subscribe first, then read the status: a change made between the
	// two is then both in the row and on the channel, never in neither.
	updates, unsubscribe := hub.Subscribe(order.ID)
	defer unsubscribe()
	if err := strata.Refresh(c, order); err != nil {
		if c.Err() != nil {
			return nil // the browser went away before the first event
		}
		return err
	}

	return c.EventStream(func(send func(http.Event) error) error {
		current := events.OrderStatusChanged{OrderID: order.ID, Status: order.Status}
		for {
			if err := send(http.Event{Event: "status", Data: current}); err != nil {
				return nil // the browser has gone
			}
			if current.Status == models.OrderDelivered {
				return nil
			}
			select {
			case next, ok := <-updates:
				if !ok {
					return nil // the hub dropped this subscriber
				}
				current = next
			case <-c.Done():
				return nil
			}
		}
	})
}

// UpdateStatus moves an order to a new status and tells whoever is
// watching it.
func (OrderController) UpdateStatus(c *http.Ctx) error {
	order, _ := routebind.Get[*models.Order](c, "order")
	input, err := validation.ValidateRequest(c, validation.Rules{
		"status": "required|in:placed,preparing,shipped,delivered",
	})
	if err != nil {
		return err
	}
	order.Status = input["status"].(string)
	if err := strata.Save(c, order); err != nil {
		return err
	}
	if err := golaraevents.Dispatch(c, events.OrderStatusChanged{OrderID: order.ID, Status: order.Status}); err != nil {
		return err
	}
	return c.JSON(200, map[string]any{"id": order.ID, "status": order.Status})
}
```

`golaraevents` is the framework's `events` package, imported under another name because the application's own package of events has the same name.

`Show` and `Events` both start with the policy of step 4: `gate.Authorize` answers 403 to anyone but the customer, before anything is sent.

`Events` is the stream:

- It subscribes to the hub before it reads the order's status again with `strata.Refresh`. In the other order, a change saved between the read and the subscription would be missed, and the page would show a stale status until the next change.
- `defer unsubscribe()` removes the subscriber when the handler returns, whatever the reason: the order was delivered, the hub dropped it, or the browser went away.
- `c.EventStream` sends the `text/event-stream` headers and calls the function with `send`. Each `send` writes one event and flushes it to the browser at once. The event is named `status` and its data is the `OrderStatusChanged` value, encoded as JSON.
- The loop waits for two things: a change from the hub, or `c.Done()`, which is closed when the browser closes the connection. `send` also returns an error once the browser has gone.
- An order that is delivered will not change again, so the stream ends after sending that status. A stream that ends is also what makes it testable (step 13).

`UpdateStatus` validates the new status, saves it and dispatches the event. The dispatch does two things, in this order: the broadcast manager broadcasts the event, because it has a `BroadcastOn` method; then the listeners run, the hub among them.

## 8. The routes

In `routes/web.go`, register the order page and its stream before `Auth(r)`:

<!-- tutorial-patch routes/web.go
<<<<
	Auth(r)
====
	r.Group(func(r *routing.Router) {
		r.Get("/orders/{order}", controllers.OrderController{}.Show).As("orders.show")
		r.Get("/orders/{order}/events", controllers.OrderController{}.Events).As("orders.events")
	}, routing.Middleware("auth"))

	Auth(r)
>>>>
-->
```go ignore
	r.Group(func(r *routing.Router) {
		r.Get("/orders/{order}", controllers.OrderController{}.Show).As("orders.show")
		r.Get("/orders/{order}/events", controllers.OrderController{}.Events).As("orders.events")
	}, routing.Middleware("auth"))
```

The stream is an ordinary web route: `EventSource` sends the page's cookies, so the session tells the route who is listening, as it does for the page.

In `routes/api.go`, add the route for the shop and the imports it needs:

<!-- tutorial-patch routes/api.go
<<<<
	"github.com/samehelhawary/golara-framework/routing"
)
====
	"github.com/samehelhawary/golara-framework/routing"

	"example.com/tracker/app/http/controllers"
	"example.com/tracker/app/http/middleware"
)
>>>>
<<<<
	}).As("api.ping")
====
	}).As("api.ping")

	r.Patch("/orders/{order}/status", controllers.OrderController{}.UpdateStatus).
		Middleware(middleware.RequireShopKey).As("api.orders.status")
>>>>
-->
```go ignore
	r.Patch("/orders/{order}/status", controllers.OrderController{}.UpdateStatus).
		Middleware(middleware.RequireShopKey).As("api.orders.status")
```

## 9. Wiring

Replace `app/providers/app_service_provider.go`:

<!-- tutorial-file app/providers/app_service_provider.go -->
```go ignore
// Package providers holds the application's service providers.
package providers

import (
	"context"

	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/database/strata/routebind"
	golaraevents "github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/foundation"

	"example.com/tracker/app/events"
	"example.com/tracker/app/models"
	"example.com/tracker/app/policies"
	"example.com/tracker/app/realtime"
)

// AppServiceProvider registers and boots the application's services.
type AppServiceProvider struct{}

// Register registers services.
func (AppServiceProvider) Register(ctx context.Context, app *foundation.App) error {
	// The "users" provider of config/auth signs in models.User.
	foundation.AuthModel[*models.User](app, "User")
	// One hub for the whole process: every request sees the same
	// subscribers.
	container.Instance(app.Container(), realtime.NewHub())
	return nil
}

// Boot bootstraps services.
func (AppServiceProvider) Boot(ctx context.Context, app *foundation.App) error {
	policies.RegisterPolicies(app.Gate())
	routebind.Model[*models.Order](app.Router(), "order")

	hub, err := container.Make[*realtime.Hub](app.Container())
	if err != nil {
		return err
	}
	golaraevents.ListenHandler[events.OrderStatusChanged](app.Events(), hub)
	return nil
}
```

- `container.Instance` puts the one hub in the [container](../deeper/container.md), where the controller and the tests find it with `container.Make`.
- `routebind.Model` binds the `{order}` route parameter to the `Order` model, so an order that does not exist is a 404 before the controller runs.
- `ListenHandler` registers the hub's `Handle` method as the listener of `OrderStatusChanged`.

## 10. The broadcasting channel

The event is broadcast on the private channel `private-orders.{id}`. A broadcasting client must be authorized before it may listen on a private channel: it asks the `/broadcasting/auth` route, and the application answers according to a callback registered for the channel. In `bootstrap/app.go`, add `WithBroadcasting` before `WithMiddleware`, and its imports:

<!-- tutorial-patch bootstrap/app.go
<<<<
import (
	"os"
	"path/filepath"

	"github.com/samehelhawary/golara-framework/foundation"
====
import (
	"context"
	"os"
	"path/filepath"

	"github.com/samehelhawary/golara-framework/auth/gate"
	"github.com/samehelhawary/golara-framework/broadcast"
	"github.com/samehelhawary/golara-framework/foundation"
>>>>
<<<<
	"example.com/tracker/config"
====
	"example.com/tracker/app/models"
	"example.com/tracker/config"
>>>>
<<<<
		WithMiddleware(func(m *foundation.Middleware) {
====
		WithBroadcasting(func(m *broadcast.Manager) {
			// A customer may listen to their own orders. {order} is bound
			// to the Order model like the route parameter of the same name.
			m.Channel("orders.{order}", func(ctx context.Context, user any, p broadcast.Params) (any, error) {
				order, ok := broadcast.Param[*models.Order](p, "order")
				return ok && gate.Allows(ctx, "view", order), nil
			})
		}).
		WithMiddleware(func(m *foundation.Middleware) {
>>>>
-->
```go ignore
import (
	"context"
	...
	"github.com/samehelhawary/golara-framework/auth/gate"
	"github.com/samehelhawary/golara-framework/broadcast"
	"github.com/samehelhawary/golara-framework/foundation"
	...
	"example.com/tracker/app/models"
	"example.com/tracker/config"
	...
)
...
		WithBroadcasting(func(m *broadcast.Manager) {
			// A customer may listen to their own orders. {order} is bound
			// to the Order model like the route parameter of the same name.
			m.Channel("orders.{order}", func(ctx context.Context, user any, p broadcast.Params) (any, error) {
				order, ok := broadcast.Param[*models.Order](p, "order")
				return ok && gate.Allows(ctx, "view", order), nil
			})
		}).
```

`WithBroadcasting` registers `GET` and `POST /broadcasting/auth` with the `web` middleware, so the session identifies the user, and the callbacks. The pattern is matched without the `private-` prefix. Channel parameters are bound through the router's bindings, so `broadcast.Param` returns the `Order` that step 9 bound to `{order}`. `gate.Allows` asks the policy of step 4 for the request's user.

The `log` driver that `.env` selects (`BROADCAST_CONNECTION=log`) does not authorize channels at all: it answers every request with an empty 200. The callback runs with the drivers that do, a Pusher-protocol service or Redis, and with the recorder the tests use in step 13.

## 11. The page

Create `resources/views/orders/show.katana.html`:

<!-- tutorial-file resources/views/orders/show.katana.html -->
```html
@use("example.com/tracker/app/models")
@props(order *models.Order)
@extends("layouts.app", {title: "Your order"})
@section("content")
<section class="panel">
<p>Order {{ order.ID }}: {{ order.Item }}</p>
<p>Status: <strong id="status">{{ order.Status }}</strong></p>
<p class="muted" id="connection">Connecting...</p>
</section>
<script>
const source = new EventSource("{{ route("orders.events", order.ID) }}");
source.addEventListener("open", () => {
  document.getElementById("connection").textContent = "Live";
});
source.addEventListener("status", (e) => {
  const order = JSON.parse(e.data);
  document.getElementById("status").textContent = order.status;
  if (order.status === "delivered") {
    source.close();
    document.getElementById("connection").textContent = "Delivered";
  }
});
source.addEventListener("error", () => {
  document.getElementById("connection").textContent = "Reconnecting...";
});
</script>
@endsection
```

The page shows the status it was rendered with, then `EventSource` opens the stream. `addEventListener("status", ...)` receives the events named `status`, and each one replaces the text on the page.

When a stream ends or the connection drops, `EventSource` opens it again by itself after a few seconds. That is what you want after a network failure or a server restart, and it is why the hub can drop a slow subscriber: the new stream begins with the current status. It is not what you want once the order is delivered, so the script closes the source then. The `error` handler shows that the page is reconnecting.

Compile the views and check the whole application:

<!-- tutorial-step -->
```sh
golara gen views
go build ./...
go vet ./...
```

## 12. Try it

In `database/seeders/database_seeder.go`, give the test user an order, and give another customer one:

<!-- tutorial-patch database/seeders/database_seeder.go
<<<<
	"github.com/samehelhawary/golara-framework/database/seed"

	"example.com/tracker/database/factories"
====
	"github.com/samehelhawary/golara-framework/database/seed"
	"github.com/samehelhawary/golara-framework/database/strata/factory"

	"example.com/tracker/app/models"
	"example.com/tracker/database/factories"
>>>>
<<<<
	_, err := factories.UserFactory.CreateOne(ctx, map[string]any{
		"name":  "Test User",
		"email": "test@example.com",
	})
	return err
}
====
	user, err := factories.UserFactory.CreateOne(ctx, map[string]any{
		"name":  "Test User",
		"email": "test@example.com",
	})
	if err != nil {
		return err
	}
	// Order 1 is Test User's; order 2 belongs to another customer.
	if _, err := factories.OrderFactory.For(factory.Parent(models.OrderRel.User, user)).
		CreateOne(ctx, map[string]any{"item": "Espresso machine"}); err != nil {
		return err
	}
	_, err = factories.OrderFactory.CreateOne(ctx, map[string]any{"item": "Teapot"})
	return err
}
>>>>
-->
```go ignore
func (DatabaseSeeder) Run(ctx context.Context) error {
	user, err := factories.UserFactory.CreateOne(ctx, map[string]any{
		"name":  "Test User",
		"email": "test@example.com",
	})
	if err != nil {
		return err
	}
	// Order 1 is Test User's; order 2 belongs to another customer.
	if _, err := factories.OrderFactory.For(factory.Parent(models.OrderRel.User, user)).
		CreateOne(ctx, map[string]any{"item": "Espresso machine"}); err != nil {
		return err
	}
	_, err = factories.OrderFactory.CreateOne(ctx, map[string]any{"item": "Teapot"})
	return err
}
```

Seed the database and start the server:

<!-- tutorial-step -->
```sh
go run ./cmd/app db:seed
go run ./cmd/app
```

Open http://localhost:8000/login, sign in as `test@example.com` with the password `password`, and open http://localhost:8000/orders/1. The page shows "Status: placed" and, below it, "Live". http://localhost:8000/orders/2 is another customer's order and answers 403.

Keep the page open, and in a terminal act as the shop:

<!-- tutorial-step -->
```sh
curl -X PATCH http://localhost:8000/api/orders/1/status \
  -H 'Authorization: Bearer shop-secret' \
  -H 'Accept: application/json' \
  -H 'Content-Type: application/json' \
  -d '{"status":"preparing"}'
```

```json
{"id":1,"status":"preparing"}
```

The status on the page changes to "preparing" without a reload. Send `shipped`, then `delivered`, the same way; after `delivered` the page says "Delivered" and stops listening.

A request without the key, or with a status that does not exist, changes nothing:

```sh
curl -X PATCH http://localhost:8000/api/orders/1/status \
  -H 'Accept: application/json' \
  -H 'Content-Type: application/json' \
  -d '{"status":"shipped"}'
```

```json
{"exception":"*errors.HTTPError","message":"Unauthorized","trace":[]}
```

```sh
curl -X PATCH http://localhost:8000/api/orders/1/status \
  -H 'Authorization: Bearer shop-secret' \
  -H 'Accept: application/json' \
  -H 'Content-Type: application/json' \
  -d '{"status":"lost"}'
```

```json
{"message":"The selected status is invalid.","errors":{"status":["The selected status is invalid."]}}
```

The first answer is 401; the `exception` and `trace` keys are there because `.env` sets `APP_DEBUG=true`, and with `APP_DEBUG=false` the body is only `{"message":"Unauthorized"}`. The second is 422. Send `Accept: application/json` from the shop's systems. Without it, a validation error is answered as it is for a form, with a redirect back that carries the errors in the session, and API routes have no session: the answer is a 500.

### What the browser receives

The stream is plain text, so curl can show it. It needs the session cookie of a signed-in browser: copy the value of the `tracker_session` cookie from your browser's developer tools. Set order 1 back to `placed` with the shop's route, then in one terminal open the stream (`-N` prints each event as it arrives):

```sh
curl -N -H 'Cookie: tracker_session=eyJpdiI6...' http://localhost:8000/orders/1/events
```

and in a second terminal send `preparing`, `shipped` and `delivered`. The first terminal shows the current status at once, then one event for each change, and the stream ends after `delivered`:

```text
event: status
data: {"order_id":1,"status":"placed"}

event: status
data: {"order_id":1,"status":"preparing"}

event: status
data: {"order_id":1,"status":"shipped"}

event: status
data: {"order_id":1,"status":"delivered"}

```

Each event is an `event:` line with its name, a `data:` line with the JSON, and an empty line.

### The broadcast

The server's output shows the other path the event takes. The `log` driver writes each broadcast to the log instead of sending it to a service:

```text
time=2026-12-13T15:13:36.744+02:00 level=INFO msg="Broadcasting [order.status] on channels [private-orders.1] with payload:\n{\n    \"order_id\": 1,\n    \"socket\": null,\n    \"status\": \"preparing\"\n}"
```

This is what a Pusher-protocol service would receive: the event name from `BroadcastAs`, the channel from `BroadcastOn`, and the event as the payload. `socket` names a client to leave out (see [Broadcasting](../deeper/broadcasting.md#broadcasting-events)); here there is none.

Stop the server with Ctrl+C.

## 13. Tests

Create `tests/feature/orders_test.go`:

<!-- tutorial-file tests/feature/orders_test.go -->
```go ignore
package feature

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/broadcast"
	"github.com/samehelhawary/golara-framework/database/strata/factory"
	golaraevents "github.com/samehelhawary/golara-framework/events"
	gtest "github.com/samehelhawary/golara-framework/testing"

	"example.com/tracker/app/events"
	"example.com/tracker/app/models"
	"example.com/tracker/app/realtime"
	"example.com/tracker/bootstrap"
	"example.com/tracker/database/factories"
)

// newTrackerApp boots the application on an empty database and creates
// a customer with one order in the given states ("delivered").
func newTrackerApp(t *testing.T, states ...any) (*gtest.App, *models.User, *models.Order) {
	t.Helper()
	app := gtest.NewApp(t, bootstrap.App, gtest.RefreshDatabase())
	user, err := factories.UserFactory.CreateOne(app.Context())
	if err != nil {
		t.Fatal(err)
	}
	order, err := factories.OrderFactory.For(factory.Parent(models.OrderRel.User, user)).
		CreateOne(app.Context(), states...)
	if err != nil {
		t.Fatal(err)
	}
	return app, user, order
}

// waitForSubscriber waits until the order's stream has subscribed to the
// hub, so that what the test does next reaches it.
func waitForSubscriber(t *testing.T, hub *realtime.Hub, orderID int64) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for hub.Subscribers(orderID) == 0 {
		if time.Now().After(deadline) {
			t.Error("the stream never subscribed")
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func status(id int64, s string) string {
	return fmt.Sprintf("event: status\ndata: {\"order_id\":%d,\"status\":%q}\n\n", id, s)
}

func TestOnlyTheCustomerFollowsTheOrder(t *testing.T) {
	app, owner, order := newTrackerApp(t)
	other, err := factories.UserFactory.CreateOne(app.Context())
	if err != nil {
		t.Fatal(err)
	}
	page := fmt.Sprintf("/orders/%d", order.ID)

	app.Get(page).AssertRedirect("/login")
	app.Get(page + "/events").AssertRedirect("/login")

	app.ActingAs(other)
	app.Get(page).AssertForbidden()
	app.Get(page + "/events").AssertForbidden()

	app.ActingAs(owner)
	app.Get(page).AssertOk().AssertSee(order.Item).AssertSee(page + "/events")
}

func TestTheShopChangesTheStatus(t *testing.T) {
	app, _, order := newTrackerApp(t)
	fake := gtest.FakeEvents(app)
	uri := fmt.Sprintf("/api/orders/%d/status", order.ID)

	app.PatchJSON(uri, map[string]any{"status": "shipped"}).AssertUnauthorized()
	app.WithToken("wrong").PatchJSON(uri, map[string]any{"status": "shipped"}).AssertUnauthorized()
	golaraevents.AssertNotDispatched[events.OrderStatusChanged](t, fake)

	app.WithToken("shop-secret")
	app.PatchJSON(uri, map[string]any{"status": "lost"}).AssertUnprocessable()
	app.PatchJSON(uri, map[string]any{"status": "shipped"}).
		AssertOk().
		AssertJSONPath("status", "shipped")

	app.AssertDatabaseHas("orders", map[string]any{"id": order.ID, "status": "shipped"})
	golaraevents.AssertDispatchedOnce[events.OrderStatusChanged](t, fake)
	golaraevents.AssertDispatched(t, fake, func(e events.OrderStatusChanged) bool {
		return e.OrderID == order.ID && e.Status == "shipped"
	})
}

func TestTheStreamOfADeliveredOrderEnds(t *testing.T) {
	app, owner, order := newTrackerApp(t, "delivered")

	app.ActingAs(owner).Get(fmt.Sprintf("/orders/%d/events", order.ID)).
		AssertOk().
		AssertHeader("Content-Type", "text/event-stream").
		AssertStreamedContent(status(order.ID, "delivered"))
}

func TestTheStreamSendsEachChange(t *testing.T) {
	app, owner, order := newTrackerApp(t)
	hub := gtest.Make[*realtime.Hub](app)

	// While the request below is streaming, change the order twice the
	// way the API does: through the events dispatcher.
	go func() {
		waitForSubscriber(t, hub, order.ID)
		for _, s := range []string{"shipped", "delivered"} {
			e := events.OrderStatusChanged{OrderID: order.ID, Status: s}
			if err := golaraevents.Dispatch(app.Context(), e); err != nil {
				t.Error(err)
			}
		}
	}()

	app.ActingAs(owner).Get(fmt.Sprintf("/orders/%d/events", order.ID)).
		AssertOk().
		AssertStreamedContent(status(order.ID, "placed") + status(order.ID, "shipped") + status(order.ID, "delivered"))

	if n := hub.Subscribers(order.ID); n != 0 {
		t.Errorf("%d subscribers left after the stream ended", n)
	}
}

func TestADisconnectedBrowserIsUnsubscribed(t *testing.T) {
	app, owner, order := newTrackerApp(t)
	hub := gtest.Make[*realtime.Hub](app)

	// The request's context is cancelled once the stream has subscribed:
	// that is what the server sees when a browser tab is closed.
	var cancel context.CancelFunc
	app.WithContext(func(ctx context.Context) context.Context {
		ctx, cancel = context.WithCancel(ctx)
		return ctx
	})
	go func() {
		waitForSubscriber(t, hub, order.ID)
		cancel()
	}()

	// The cancel may land before or after the first event is sent, so
	// the body is not checked: either way the subscriber must be gone.
	app.ActingAs(owner).Get(fmt.Sprintf("/orders/%d/events", order.ID)).AssertOk()

	if n := hub.Subscribers(order.ID); n != 0 {
		t.Errorf("%d subscribers left after the browser went away", n)
	}
}

func TestTheChangeIsBroadcastOnThePrivateChannel(t *testing.T) {
	app, owner, order := newTrackerApp(t)
	other, err := factories.UserFactory.CreateOne(app.Context())
	if err != nil {
		t.Fatal(err)
	}
	// Record broadcasts instead of dropping them (.env.testing sets the
	// "null" connection).
	recorder := broadcast.NewRecorder()
	manager := gtest.Make[*broadcast.Manager](app)
	manager.Set("recorder", recorder)
	manager.SetDefaultDriver("recorder")

	app.WithToken("shop-secret").
		PatchJSON(fmt.Sprintf("/api/orders/%d/status", order.ID), map[string]any{"status": "preparing"}).
		AssertOk()

	messages := recorder.Messages()
	if len(messages) != 1 {
		t.Fatalf("got %d broadcasts, want 1", len(messages))
	}
	channel := fmt.Sprintf("private-orders.%d", order.ID)
	if m := messages[0]; m.Event != "order.status" || m.Channels[0] != channel || m.Payload["status"] != "preparing" {
		t.Errorf("unexpected broadcast %+v", m)
	}

	// Who may listen on the channel: the customer, and nobody else.
	auth := map[string]any{"channel_name": channel, "socket_id": "1234.5678"}
	app.ActingAs(owner).Post("/broadcasting/auth", auth).AssertOk()
	app.ActingAs(other).Post("/broadcasting/auth", auth).AssertForbidden()
}
```

<!-- tutorial-step -->
```sh
go test ./...
```

- `TestOnlyTheCustomerFollowsTheOrder` covers the policy on both routes: a visitor is sent to the login page, another customer gets 403, and the customer gets the page, which links to its stream.
- `TestTheShopChangesTheStatus` replaces the dispatcher with `gtest.FakeEvents`, which records events instead of running listeners. It checks that a request without the right key changes nothing and dispatches nothing, and that a valid one saves the status and dispatches one `OrderStatusChanged` with it.
- The stream tests read whole responses, so each needs a stream that ends. The test client handles a request on the test's goroutine and returns when the handler does. A delivered order's stream ends after its first event. For the other two, a goroutine waits until the stream has subscribed to the hub, then either dispatches two changes through the real dispatcher, the last of which ends the stream, or cancels the request's context, as a closed browser tab does. Both then check that the hub has no subscriber left.
- `TestTheChangeIsBroadcastOnThePrivateChannel` installs `broadcast.Recorder` as the broadcasting connection. The recorder keeps what it is asked to broadcast, and it authorizes channels the way a Pusher-protocol service would ask the application to, so the same test checks the channel callback of step 10 through `/broadcasting/auth`: the customer is let in and another customer is refused.

## In production

The hub works for one server process. With several processes behind a load balancer, the request that changes an order and the stream that should receive the change may be on different processes, and the change does not reach it. There are two ways out:

- Carry the event between processes yourself, for example over [Redis pub/sub](../database/redis.md#pubsub), and keep server-sent events to the browser: each process subscribes and feeds its own hub.
- Let a broadcasting service carry it. The event already broadcasts on `private-orders.{id}` and the channel is already authorized. Register the Pusher-protocol driver from the `contrib/pusher` module and set `BROADCAST_CONNECTION` ([Broadcasting](../deeper/broadcasting.md#configuration)), remove `ShouldBroadcastNow` from the event and run a queue worker, and replace the page's `EventSource` with the Echo client listening for `.order.status` on the private channel `orders.{id}` ([Client side](../deeper/broadcasting.md#client-side)).

A stream is a request that stays open. A proxy in front of the application may buffer the response or close a connection that has been idle for a while; `EventStream` sends `X-Accel-Buffering: no`, which stops nginx from buffering, and the browser reconnects when a connection is closed.

## Where next

- [Responses](../basics/responses.md#server-sent-events): `EventStream` and the other streaming responses.
- [Events](../deeper/events.md): listeners, queued listeners and events dispatched after a transaction commits.
- [Broadcasting](../deeper/broadcasting.md): drivers, channels, presence channels and model broadcasting.
- [Authorization](../security/authorization.md): policies and the gate.
- [Mocking](../testing/mocking.md#events): the events fake and the other fakes.
- The [chat room tutorial](chat.md) uses Golara's own WebSocket server: a presence channel, broadcast messages and client events between browsers.
- The [background work tutorial](background-work.md) moves slow work out of the request with jobs, queued mail and listeners.

<!-- names:ignore events.OrderStatusChanged golaraevents.Dispatch golaraevents.ListenHandler -->
