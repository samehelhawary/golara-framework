# Tutorial: background work

This tutorial builds the order flow of a small shop and moves its slow parts off the request. Placing an order answers at once; a queued job charges the payment and retries when the gateway is down, a queued mail confirms the order, an event with a queued listener stores a notification that a page shows, and a scheduled command reports on the orders every morning. Along the way you switch the queue from running jobs inline to a real worker, watch a job fail and retry it, and test all of it.

It takes about an hour. You need Go 1.27 and the `golara` CLI ([Installation](../getting-started/installation.md)), and it helps to have done the [first tutorial](../tutorial.md). This page is replayed automatically from its own commands and listings on every change, so what it shows is what runs.

## 1. Create the application

<!-- tutorial-step -->
```sh
golara new shop --module=example.com/shop
cd shop
```

The application uses SQLite, and its first migrations already create the tables this tutorial needs for queueing: `jobs`, `job_batches` and `failed_jobs`.

A new application pushes jobs to the `database` connection, which needs a worker process. Start simpler. In `.env`, change the queue connection to `sync`, which runs every job at once, inside the code that dispatches it:

<!-- tutorial-patch .env
<<<<
QUEUE_CONNECTION=database
====
QUEUE_CONNECTION=sync
>>>>
-->
```env
QUEUE_CONNECTION=sync
```

Nothing else in this tutorial changes when you later switch back: the code dispatches jobs the same way for every connection. `.env` also has `MAIL_MAILER=log`, so mail is written to the log instead of being delivered.

<!-- tutorial-step -->
```sh
go run ./cmd/app migrate
go run ./cmd/app db:seed
```

`db:seed` runs `database/seeders/database_seeder.go`, which creates one user, "Test User" with the address `test@example.com`. That user, with id 1, is the customer in this tutorial. To keep the focus on background work the shop has no sign-in: an order names its customer by id.

## 2. Generate the files

<!-- tutorial-step -->
```sh
golara make:model Order -m
golara make:controller OrderController
golara make:job ProcessOrder
golara make:mail OrderReceived --markdown=mail.orders.received
golara make:event OrderProcessed
golara make:listener NotifyCustomer --event=OrderProcessed --queued
golara make:notification OrderReady --no-interaction
golara make:command OrdersSummary --command=orders:summary
go run ./cmd/app make:notifications-table
```

Each command writes one file under `app/` (`make:model -m` and `make:mail --markdown` write two). `--no-interaction` stops `make:notification` from asking whether to create a mail template. The last command is run by the application binary (`golara make:notifications-table` does the same): it writes the migration of the `notifications` table, where step 6 stores notifications.

The following steps fill these files in.

## 3. The order

Edit the new `create_orders_table` file in `database/migrations` (its name starts with today's date) so an order has a customer, a product, a quantity and a status:

<!-- tutorial-patch database/migrations/*_create_orders_table.go
<<<<
				t.ID()
				t.Timestamps()
====
				t.ID()
				t.ForeignID("user_id").Constrained().CascadeOnDelete()
				t.String("product")
				t.UnsignedInteger("quantity")
				t.String("status").Default("pending")
				t.Timestamps()
>>>>
-->
```go ignore
			return s.Create(ctx, "orders", func(t *schema.Blueprint) {
				t.ID()
				t.ForeignID("user_id").Constrained().CascadeOnDelete()
				t.String("product")
				t.UnsignedInteger("quantity")
				t.String("status").Default("pending")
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

// The states of an order.
const (
	OrderPending   = "pending"
	OrderProcessed = "processed"
	OrderFailed    = "failed"
)

// Order is a customer's order for one product.
//
//golara:model
type Order struct {
	strata.IDModel
	UserID   int64  `db:"user_id"`
	Product  string `db:"product" fillable:""`
	Quantity int    `db:"quantity" fillable:""`
	Status   string `db:"status"`
	User     *User  `rel:"belongsTo"`
}
```

The status is how the rest of the application sees what the background work did: an order starts `pending`, and the job moves it to `processed` or `failed`.

Generate the model code and run the two new migrations:

<!-- tutorial-step -->
```sh
golara gen models app/models
go run ./cmd/app migrate
```

## 4. The job

A job is a struct with a `Handle` method. Its exported fields are stored as JSON in the queue, so a job carries the order's id, not the order: the worker loads the current row when it runs. Replace `app/jobs/process_order.go`:

<!-- tutorial-file app/jobs/process_order.go -->
```go ignore
package jobs

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/samehelhawary/golara-framework/database/strata"
	golaraevents "github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/log"
	"github.com/samehelhawary/golara-framework/queue"

	"example.com/shop/app/events"
	"example.com/shop/app/models"
)

func init() { queue.Register[ProcessOrder]("jobs.ProcessOrder") }

// ProcessOrder charges an order and marks it processed. Its exported
// fields are stored in the job's payload.
type ProcessOrder struct {
	OrderID int64 `json:"order_id"`
}

// Handle executes the job.
func (j ProcessOrder) Handle(ctx context.Context) error {
	order, err := strata.FindOrFail[*models.Order](ctx, j.OrderID)
	if err != nil {
		return err
	}
	if err := charge(ctx, order); err != nil {
		return err
	}
	order.Status = models.OrderProcessed
	if err := strata.Save(ctx, order); err != nil {
		return err
	}
	return golaraevents.Dispatch(ctx, events.OrderProcessed{OrderID: order.ID})
}

// Options gives the job three attempts: the second starts 5 seconds
// after the first error, the third 15 seconds after the second.
func (ProcessOrder) Options() queue.Options {
	return queue.Options{
		Tries:   3,
		Backoff: []time.Duration{5 * time.Second, 15 * time.Second},
		Timeout: 30 * time.Second,
	}
}

// Failed runs once, when the last attempt has failed.
func (j ProcessOrder) Failed(ctx context.Context, err error) {
	log.Error(ctx, "order processing failed", "order", j.OrderID, "error", err)
	_, _ = strata.Query[*models.Order](ctx).
		Where("id", j.OrderID).
		Update(ctx, map[string]any{"status": models.OrderFailed})
}

// charge stands in for a call to a payment gateway. Set PAYMENTS_DOWN to
// make it fail.
func charge(ctx context.Context, order *models.Order) error {
	if os.Getenv("PAYMENTS_DOWN") != "" {
		return errors.New("payment gateway unavailable")
	}
	log.Info(ctx, "payment charged", "order", order.ID)
	return nil
}
```

- `queue.Register` names the type, so that a worker can decode the payload into it. `make:job` wrote that line.
- `Options` is the retry policy. Without it a job gets one attempt. `Backoff` spaces the attempts out, which gives a failing service time to recover. [Job options](../deeper/jobs.md#job-options) lists the other fields.
- `Failed` is the failure path. It runs once, after the last attempt, and here it marks the order so that somebody can act on it.
- `charge` is where a real application would call its payment provider. The `PAYMENTS_DOWN` switch exists so that step 11 can make the job fail on purpose.
- The job ends by dispatching an event. `OrderProcessed` is the application's own event type, from the next step; `golaraevents` is the framework's `events` package, imported under another name because the two packages are both called `events`.

## 5. The event and its queued listener

The job should not know everything that happens after an order is processed. It announces the fact with an event, and listeners react to it. Replace `app/events/order_processed.go`:

<!-- tutorial-file app/events/order_processed.go -->
```go ignore
// Package events holds the application's events.
package events

// OrderProcessed is dispatched when an order has been paid for and is
// ready to ship. Its fields are exported: a queued listener receives the
// event as JSON.
type OrderProcessed struct {
	OrderID int64 `json:"order_id"`
}
```

Replace `app/listeners/notify_customer.go`:

<!-- tutorial-file app/listeners/notify_customer.go -->
```go ignore
// Package listeners holds the application's event listeners.
package listeners

import (
	"context"

	"github.com/samehelhawary/golara-framework/database/strata"
	"github.com/samehelhawary/golara-framework/notify"

	"example.com/shop/app/events"
	"example.com/shop/app/models"
	"example.com/shop/app/notifications"
)

// NotifyCustomer listens to events.OrderProcessed events. Run "golara gen events" to register it.
type NotifyCustomer struct{}

// ShouldQueue makes the listener run on the queue.
func (NotifyCustomer) ShouldQueue() {}

// Handle stores an OrderReady notification for the customer.
func (NotifyCustomer) Handle(ctx context.Context, event events.OrderProcessed) error {
	order, err := strata.FindOrFail[*models.Order](ctx, event.OrderID)
	if err != nil {
		return err
	}
	user, err := strata.FindOrFail[*models.User](ctx, order.UserID)
	if err != nil {
		return err
	}
	return notify.Send(ctx, user, notifications.OrderReady{OrderID: order.ID, Product: order.Product})
}
```

`ShouldQueue` is what makes the listener queued: dispatching the event does not run `Handle`, it pushes a job that does. A slow or failing listener then cannot slow down or fail the code that dispatched the event. `make:listener --queued` wrote that method.

Listeners are found at build time. Run this from the application root:

<!-- tutorial-step -->
```sh
golara gen events
```

```text
NotifyCustomer listens for events.OrderProcessed
wrote app\listeners\zz_events.go (1 listeners)
```

The generated `app/listeners/zz_events.go` has a `RegisterListeners` function, which step 9 calls, and registers the queued listener by name for the worker. Run the command again whenever you add a listener. See [Events](../deeper/events.md#queued-listeners).

## 6. The notification

The listener sends an `OrderReady` notification. A notification names its channels in `Via`; this one uses only the database channel, which stores a row for the application to show. Replace `app/notifications/order_ready.go`:

<!-- tutorial-file app/notifications/order_ready.go -->
```go ignore
// Package notifications holds the application's notifications.
package notifications

import (
	"context"

	"github.com/samehelhawary/golara-framework/notify"
)

// OrderReady tells a customer that an order has been processed.
type OrderReady struct {
	OrderID int64  `json:"order_id"`
	Product string `json:"product"`
}

// Via returns the notification's delivery channels: the notifications
// table only.
func (OrderReady) Via(ctx context.Context, notifiable any) []string {
	return []string{notify.Database}
}

// ToArray is the data stored with the notification.
func (n OrderReady) ToArray(ctx context.Context, notifiable any) (map[string]any, error) {
	return map[string]any{
		"order_id": n.OrderID,
		"message":  "Your order of " + n.Product + " is ready to ship.",
	}, nil
}
```

The database channel has to know which rows belong to which user. In `app/models/user.go`, replace the `RouteNotificationFor` method so it also answers for that channel:

<!-- tutorial-patch app/models/user.go
<<<<
// RouteNotificationFor routes notifications: mail goes to the user's
// email address.
func (u *User) RouteNotificationFor(_ context.Context, channel string, _ notify.Notification) any {
	if channel == notify.Mail {
		return u.Email
	}
	return nil
}
====
// RouteNotificationFor routes notifications: mail goes to the user's
// email address, database notifications are stored under the user's key.
func (u *User) RouteNotificationFor(_ context.Context, channel string, _ notify.Notification) any {
	switch channel {
	case notify.Mail:
		return u.Email
	case notify.Database:
		return notify.ModelRoute(u)
	}
	return nil
}
>>>>
-->
```go ignore
// RouteNotificationFor routes notifications: mail goes to the user's
// email address, database notifications are stored under the user's key.
func (u *User) RouteNotificationFor(_ context.Context, channel string, _ notify.Notification) any {
	switch channel {
	case notify.Mail:
		return u.Email
	case notify.Database:
		return notify.ModelRoute(u)
	}
	return nil
}
```

`notify.ModelRoute(u)` is the model's type and key, which the channel stores in the row's `notifiable_type` and `notifiable_id` columns. See [Database notifications](../deeper/notifications.md#database-notifications).

## 7. The mail

The customer also gets a confirmation by email. Sending mail means talking to a mail server, so it is queued. Replace `app/mail/order_received.go`:

<!-- tutorial-file app/mail/order_received.go -->
```go ignore
// Package mail holds the application's mailables.
package mail

import (
	"github.com/samehelhawary/golara-framework/mail"
)

func init() { mail.Register[OrderReceived]("mail.order-received") }

// OrderReceived confirms to a customer that an order was received.
type OrderReceived struct {
	OrderID  int64  `json:"order_id"`
	Customer string `json:"customer"`
	Product  string `json:"product"`
	Quantity int    `json:"quantity"`
}

// Envelope returns the message envelope.
func (OrderReceived) Envelope() mail.Envelope {
	return mail.Envelope{Subject: "We received your order"}
}

// Content returns the message content definition.
func (m OrderReceived) Content() mail.Content {
	return mail.Content{Markdown: mail.View("mail.orders.received", map[string]any{
		"orderID":  m.OrderID,
		"customer": m.Customer,
		"product":  m.Product,
		"quantity": m.Quantity,
	})}
}
```

`mail.Register` is the line to remember: only a registered mailable can be queued, because the worker needs a name to decode it by. `make:mail` writes one that names the mailable after its type (`mail.OrderReceived`); any name works, as long as it does not change while mail is queued. The fields are exported for the same reason as a job's.

The body is a [Markdown mail](../deeper/mail.md#markdown-mail): Markdown inside the framework's mail components, rendered to an HTML and a plain-text part. Replace `resources/views/mail/orders/received.katana.html`:

<!-- tutorial-file resources/views/mail/orders/received.katana.html -->
```html
@props(orderID int64, customer string, product string, quantity int)
<x-mail::message>
# Thank you, {{ customer }}

We received order #{{ orderID }}: {{ quantity }} x {{ product }}.

We will let you know when it is ready to ship.

<x-mail::button url="{{ url("/") }}">
Visit the shop
</x-mail::button>

Thanks
</x-mail::message>
```

The `@props` line declares the data the view takes; the map in `Content` fills it.

## 8. The handler

Now the request side. Create `app/http/requests/order_request.go`, a [form request](../basics/validation.md#form-requests):

<!-- tutorial-file app/http/requests/order_request.go -->
```go ignore
// Package requests holds the application's form requests.
package requests

import "github.com/samehelhawary/golara-framework/validation"

// OrderRequest validates a new order.
type OrderRequest struct {
	UserID   int64  `json:"user_id"`
	Product  string `json:"product"`
	Quantity int    `json:"quantity"`
}

// Rules are the validation rules.
func (r *OrderRequest) Rules() validation.Rules {
	return validation.Rules{
		"user_id":  "required|integer|exists:users,id",
		"product":  "required|string|max:255",
		"quantity": "required|integer|min:1",
	}
}
```

Replace `app/http/controllers/order_controller.go`:

<!-- tutorial-file app/http/controllers/order_controller.go -->
```go ignore
package controllers

import (
	"github.com/samehelhawary/golara-framework/bus"
	"github.com/samehelhawary/golara-framework/database/strata"
	"github.com/samehelhawary/golara-framework/database/strata/routebind"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/mail"
	"github.com/samehelhawary/golara-framework/notify"
	"github.com/samehelhawary/golara-framework/validation"

	"example.com/shop/app/http/requests"
	"example.com/shop/app/jobs"
	shopmail "example.com/shop/app/mail"
	"example.com/shop/app/models"
	"example.com/shop/resources/views"
)

// OrderController places orders and shows a customer's notifications.
type OrderController struct{ Controller }

// Store saves an order and hands the slow work to the queue.
func (OrderController) Store(c *http.Ctx) error {
	req, err := validation.Validated[requests.OrderRequest](c)
	if err != nil {
		return err
	}
	user, err := strata.FindOrFail[*models.User](c, req.UserID)
	if err != nil {
		return err
	}
	order := &models.Order{
		UserID:   user.ID,
		Product:  req.Product,
		Quantity: req.Quantity,
		Status:   models.OrderPending,
	}
	if err := strata.Save(c, order); err != nil {
		return err
	}

	confirmation := shopmail.OrderReceived{
		OrderID:  order.ID,
		Customer: user.Name,
		Product:  order.Product,
		Quantity: order.Quantity,
	}
	if err := mail.To(mail.Addr(user.Email, user.Name)).Queue(c, confirmation); err != nil {
		return err
	}
	if err := bus.Dispatch(c, jobs.ProcessOrder{OrderID: order.ID}); err != nil {
		return err
	}
	return c.JSON(202, map[string]any{"id": order.ID, "status": order.Status})
}

// Notifications lists a customer's notifications, newest first, and
// marks them read.
func (OrderController) Notifications(c *http.Ctx) error {
	user, _ := routebind.Get[*models.User](c, "user")
	list, err := notify.NotificationsOf(c, notify.ModelRoute(user)).Limit(20).Get(c)
	if err != nil {
		return err
	}
	err = http.RenderView(c, 200, views.NotificationsIndex, views.NotificationsIndexData{
		Customer:      user.Name,
		Notifications: list,
	})
	if err != nil {
		return err
	}
	return notify.MarkAllAsRead(c, list)
}
```

`Store` does only what the customer has to wait for: it validates and saves the order. The rest is handed over in two lines:

- `mail.To(...).Queue(c, confirmation)` pushes a job that sends the mail.
- `bus.Dispatch(c, jobs.ProcessOrder{...})` pushes the job of step 4.

The answer is 202 Accepted with the order still `pending`: the work has been accepted, not done.

`Notifications` reads the rows the database channel stored, as models, and marks them read after rendering, so each one is shown as new once. Create its view, `resources/views/notifications/index.katana.html`:

<!-- tutorial-file resources/views/notifications/index.katana.html -->
```html
@use("github.com/samehelhawary/golara-framework/notify")
@props(customer string, notifications []*notify.DatabaseNotification)
<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<title>Notifications for {{ customer }}</title>
</head>
<body>
<h1>Notifications for {{ customer }}</h1>
<ul>
@forelse(notifications as n)
    <li>
        {{ n.Data.V["message"] }}
        @if(n.Unread())
            <strong>new</strong>
        @endif
    </li>
@empty
    <li>No notifications yet.</li>
@endforelse
</ul>
</body>
</html>
```

Compile the views:

<!-- tutorial-step -->
```sh
golara gen views resources/views
```

## 9. Routes and wiring

Orders are placed through the API, which has no sessions or CSRF tokens, so `curl` can use it. In `routes/api.go`, import `example.com/shop/app/http/controllers` and add the route at the end of `API`:

<!-- tutorial-patch routes/api.go
<<<<
	"github.com/samehelhawary/golara-framework/routing"
)
====
	"github.com/samehelhawary/golara-framework/routing"

	"example.com/shop/app/http/controllers"
)
>>>>
<<<<
	}).As("api.ping")
}
====
	}).As("api.ping")
	r.Post("/orders", controllers.OrderController{}.Store).As("api.orders.store")
}
>>>>
-->
```go ignore
	r.Post("/orders", controllers.OrderController{}.Store).As("api.orders.store")
```

In `routes/web.go`, import the same package and add the notifications page at the end of `Web`:

<!-- tutorial-patch routes/web.go
<<<<
	"example.com/shop/resources/views"
====
	"example.com/shop/app/http/controllers"
	"example.com/shop/resources/views"
>>>>
<<<<
	}).As("home")
}
====
	}).As("home")
	r.Get("/customers/{user}/notifications", controllers.OrderController{}.Notifications).
		As("customers.notifications")
}
>>>>
-->
```go ignore
	r.Get("/customers/{user}/notifications", controllers.OrderController{}.Notifications).
		As("customers.notifications")
```

In `app/providers/app_service_provider.go`, import `example.com/shop/app/listeners` and the framework's `database/strata/routebind` package, and replace `Boot`. It registers the listeners found in step 5 and binds the `{user}` route parameter to the user model:

<!-- tutorial-patch app/providers/app_service_provider.go
<<<<
	"github.com/samehelhawary/golara-framework/foundation"

	"example.com/shop/app/models"
====
	"github.com/samehelhawary/golara-framework/database/strata/routebind"
	"github.com/samehelhawary/golara-framework/foundation"

	"example.com/shop/app/listeners"
	"example.com/shop/app/models"
>>>>
<<<<
// Boot bootstraps services.
func (AppServiceProvider) Boot(ctx context.Context, app *foundation.App) error {
	return nil
}
====
// Boot bootstraps services.
func (AppServiceProvider) Boot(ctx context.Context, app *foundation.App) error {
	listeners.RegisterListeners(app.Events())
	routebind.Model[*models.User](app.Router(), "user")
	return nil
}
>>>>
-->
```go ignore
// Boot bootstraps services.
func (AppServiceProvider) Boot(ctx context.Context, app *foundation.App) error {
	listeners.RegisterListeners(app.Events())
	routebind.Model[*models.User](app.Router(), "user")
	return nil
}
```

<!-- tutorial-step -->
```sh
go build ./...
go vet ./...
```

## 10. Place an order

Start the application:

<!-- tutorial-step -->
```sh
go run ./cmd/app
```

In a second terminal, place an order for the seeded customer:

<!-- tutorial-step -->
```sh
curl -X POST http://localhost:8000/api/orders \
  -H "Content-Type: application/json" \
  -d '{"user_id":1,"product":"Teapot","quantity":2}'
```

```text
{"id":1,"status":"pending"}
```

With the `sync` connection everything ran before that answer was sent. The server's terminal shows the log: the whole confirmation mail on one long `level=DEBUG` line (the `log` mailer at work), then the job:

```text
time=2026-12-13T11:33:12.385+02:00 level=INFO msg="payment charged" order=1
```

Open http://localhost:8000/customers/1/notifications: the page lists "Your order of Teapot is ready to ship." with a **new** marker, which is gone when you reload.

So the chain works: the request queued the mail and the job, the job dispatched the event, the event queued the listener, and the listener stored the notification. But all of it ran inside the request, and the customer waited for it. Stop the server with Ctrl+C.

## 11. A real queue

In `.env`, switch back to the connection the application was created with:

<!-- tutorial-patch .env
<<<<
QUEUE_CONNECTION=sync
====
QUEUE_CONNECTION=database
>>>>
-->
```env
QUEUE_CONNECTION=database
```

The `database` connection stores each job as a row of the `jobs` table. The migration `0001_01_01_000002_create_jobs_table` created it in step 1; an application without that table gets one from `go run ./cmd/app make:queue-table`. Failed jobs go to the `failed_jobs` table, because `.env` has `QUEUE_FAILED_DRIVER=database-uuids`.

Start the server again and place a second order:

<!-- tutorial-step -->
```sh
go run ./cmd/app
```

<!-- tutorial-step -->
```sh
curl -X POST http://localhost:8000/api/orders \
  -H "Content-Type: application/json" \
  -d '{"user_id":1,"product":"Kettle","quantity":1}'
```

This time the server logs nothing and the notifications page does not change. Two jobs are waiting:

<!-- tutorial-step -->
```sh
go run ./cmd/app queue:monitor default
```

```text
  Queue name ................................................... Size / Status
  [database] default .................................................. [2] OK
  Pending jobs ............................................................. 2
  Delayed jobs ............................................................. 0
  Reserved jobs ............................................................ 0
  Oldest pending job ............................................ 1 second ago
```

A worker runs them. `--stop-when-empty` makes it exit when the queue is empty, which suits a first look:

<!-- tutorial-step -->
```sh
go run ./cmd/app queue:work --stop-when-empty
```

```text
   INFO  Processing jobs from the [default] queue.

  2026-12-13 09:33:37 mail.order-received ............................ RUNNING
time=2026-12-13T11:33:37.692+02:00 level=DEBUG msg="Date: Sun, 13 Dec 2026 11:33:37 +0200\r\nMIME-Version: 1.0\r\n…
  2026-12-13 09:33:37 mail.order-received ........................ 6.42ms DONE
  2026-12-13 09:33:37 jobs.ProcessOrder .............................. RUNNING
time=2026-12-13T11:33:37.701+02:00 level=INFO msg="payment charged" order=2
  2026-12-13 09:33:37 jobs.ProcessOrder .......................... 9.53ms DONE
  2026-12-13 09:33:37 listeners.NotifyCustomer ....................... RUNNING
  2026-12-13 09:33:37 listeners.NotifyCustomer ................... 8.12ms DONE
```

(The mail line is shortened here; it holds the whole message.) The worker ran three jobs, though the request pushed two: the third is the queued listener, pushed by the event that `ProcessOrder` dispatched. The notifications page now shows the kettle.

### Watching a job fail

Now take the payment gateway down. Place a third order, then start a worker with `PAYMENTS_DOWN` set, this time without `--stop-when-empty`: a job that waits for its next attempt is not in the queue yet, so that flag would end the worker between attempts.

<!-- tutorial-step
curl -X POST http://localhost:8000/api/orders \
  -H "Content-Type: application/json" \
  -d '{"user_id":1,"product":"Mug","quantity":4}'
PAYMENTS_DOWN=1 go run ./cmd/app queue:work --max-jobs=4
-->
```sh
curl -X POST http://localhost:8000/api/orders \
  -H "Content-Type: application/json" \
  -d '{"user_id":1,"product":"Mug","quantity":4}'
PAYMENTS_DOWN=1 go run ./cmd/app queue:work
```

```text
  2026-12-13 09:33:46 jobs.ProcessOrder .............................. RUNNING
  2026-12-13 09:33:46 jobs.ProcessOrder .......................... 5.55ms FAIL
time=2026-12-13T11:33:46.384+02:00 level=ERROR msg="payment gateway unavailable" error_type=*errors.errorString
  2026-12-13 09:33:52 jobs.ProcessOrder .............................. RUNNING
  2026-12-13 09:33:52 jobs.ProcessOrder .......................... 3.19ms FAIL
time=2026-12-13T11:33:52.394+02:00 level=ERROR msg="payment gateway unavailable" error_type=*errors.errorString
  2026-12-13 09:34:07 jobs.ProcessOrder .............................. RUNNING
time=2026-12-13T11:34:07.410+02:00 level=ERROR msg="order processing failed" order=3 error="payment gateway unavailable"
  2026-12-13 09:34:07 jobs.ProcessOrder .......................... 6.83ms FAIL
time=2026-12-13T11:34:07.414+02:00 level=ERROR msg="payment gateway unavailable" error_type=*errors.errorString
```

(The lines of the confirmation mail, which was sent as before, are left out.) This is the policy of `Options` at work: three attempts, the second about 5 seconds after the first, the third 15 seconds later. The worker looks for jobs every 3 seconds, so the gaps are a little longer than the backoff. After the third error the job's `Failed` method ran, which is the "order processing failed" line. Stop the worker with Ctrl+C.

The job is no longer in the queue. It is in the failed-job store:

<!-- tutorial-step -->
```sh
go run ./cmd/app queue:failed
```

`queue:failed` prints one line for each failed job: when it failed, its UUID, its connection and queue (`database@default`) and its name (`jobs.ProcessOrder`). The order itself now has the status `failed`: that is what the job's `Failed` method did.

### Retrying it

The gateway is back. `queue:retry` pushes a failed job onto its queue again; give it the UUID that `queue:failed` printed, or `all`:

<!-- tutorial-step
go run ./cmd/app queue:retry all
go run ./cmd/app queue:work --stop-when-empty
-->
```sh
go run ./cmd/app queue:retry 9fc7716f-4cb6-4a81-a13e-3bc1776f3e59
go run ./cmd/app queue:work --stop-when-empty
```

```text
   INFO  Pushing failed queue jobs back onto the queue.

  9fc7716f-4cb6-4a81-a13e-3bc1776f3e59 ........................... 4.74ms DONE


   INFO  Processing jobs from the [default] queue.

  2026-12-13 09:34:39 jobs.ProcessOrder .............................. RUNNING
time=2026-12-13T11:34:39.721+02:00 level=INFO msg="payment charged" order=3
  2026-12-13 09:34:39 jobs.ProcessOrder ......................... 14.21ms DONE
  2026-12-13 09:34:39 listeners.NotifyCustomer ....................... RUNNING
  2026-12-13 09:34:39 listeners.NotifyCustomer ................... 9.54ms DONE
```

The retried job starts with a fresh count of attempts. Order 3 is now `processed`, `queue:failed` answers "No failed jobs found.", and the customer has a third notification.

A failed job that should not run again is deleted with `queue:forget <uuid>`. [Failed jobs](../deeper/queues.md#failed-jobs) describes the store and the other commands, and [Retries, backoff and timeouts](../deeper/queues.md#retries-backoff-and-timeouts) the rules the worker follows.

Remember that the worker is compiled code. It runs the jobs of the binary it was started from, so restart it after you change a job.

## 12. A scheduled task

Some background work is not started by a request but by the clock. The shop wants a count of its orders every morning, and failed jobs should not pile up forever.

Replace `app/console/commands/orders_summary.go`:

<!-- tutorial-file app/console/commands/orders_summary.go -->
```go ignore
// Package commands holds the application's console commands.
package commands

import (
	"context"
	"strconv"

	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/database/strata"

	"example.com/shop/app/models"
)

// OrdersSummary prints how many orders are in each state.
type OrdersSummary struct{}

// Signature is the name and signature of the console command.
func (OrdersSummary) Signature() string { return "orders:summary" }

// Description is the console command description.
func (OrdersSummary) Description() string { return "Print the number of orders in each state" }

// Handle executes the console command.
func (OrdersSummary) Handle(ctx context.Context, io *console.IO) error {
	var rows [][]string
	for _, status := range []string{models.OrderPending, models.OrderProcessed, models.OrderFailed} {
		n, err := strata.Query[*models.Order](ctx).Where("status", status).Count(ctx)
		if err != nil {
			return err
		}
		rows = append(rows, []string{status, strconv.FormatInt(n, 10)})
	}
	io.Table([]string{"Status", "Orders"}, rows)
	return nil
}
```

In `routes/console.go`, import `example.com/shop/app/console/commands`, add the command to the list that `Commands` returns:

<!-- tutorial-patch routes/console.go
<<<<
	"github.com/samehelhawary/golara-framework/schedule"
)
====
	"github.com/samehelhawary/golara-framework/schedule"

	"example.com/shop/app/console/commands"
)
>>>>
<<<<
		}).Describe("Display an inspiring quote"),
	}
====
		}).Describe("Display an inspiring quote"),
		commands.OrdersSummary{},
	}
>>>>
-->
```go ignore
		}).Describe("Display an inspiring quote"),
		commands.OrdersSummary{},
	}
```

and define the schedule in the `Schedule` function of the same file:

<!-- tutorial-patch routes/console.go
<<<<
	// s.Command("inspire").Hourly()
====
	// The morning report, kept in a file.
	s.Command("orders:summary").DailyAt("08:00").
		AppendOutputTo("storage/logs/orders-summary.log")

	// Failed jobs older than three days are of no use.
	s.Command("queue:prune-failed", "--hours=72").Daily()
>>>>
-->
```go ignore
func Schedule(s *schedule.Schedule) {
	// The morning report, kept in a file.
	s.Command("orders:summary").DailyAt("08:00").
		AppendOutputTo("storage/logs/orders-summary.log")

	// Failed jobs older than three days are of no use.
	s.Command("queue:prune-failed", "--hours=72").Daily()
}
```

`s.Command` runs a console command of the application, your own or the framework's. `queue:prune-failed` deletes the failed jobs older than `--hours`.

Run the new command by hand first. It counts the three orders of the earlier steps, the retried one among them:

<!-- tutorial-step -->
```sh
go run ./cmd/app orders:summary
```

```text
+-----------+--------+
| Status    | Orders |
+-----------+--------+
| pending   | 0      |
| processed | 3      |
| failed    | 0      |
+-----------+--------+
```

The schedule has both tasks:

<!-- tutorial-step -->
```sh
go run ./cmd/app schedule:list
```

```text
  0 8 * * * orders:summary ..................... Next Due: 22 hours from now
  0 0 * * * queue:prune-failed --hours=72 ...... Next Due: 14 hours from now
```

`schedule:run` starts the tasks that are due in the current minute. Unless it is 08:00 or midnight, that is none:

<!-- tutorial-step -->
```sh
go run ./cmd/app schedule:run
```

```text
   INFO  No scheduled commands are ready to run.
```

To run a task now, whatever its schedule says, use `schedule:test`:

<!-- tutorial-step -->
```sh
go run ./cmd/app schedule:test --name=orders:summary
```

```text
  Running [orders:summary] ....................................... 1.67ms DONE
  ⇂ orders:summary
```

The table is now at the end of `storage/logs/orders-summary.log`, where `AppendOutputTo` sent it. [Scheduling](../deeper/scheduling.md) covers the frequencies, conditions and overlap locks.

## 13. Tests

The test environment (`.env.testing`) uses the `sync` queue connection, the `array` mailer and an in-memory database. On top of that, the fakes of the `testing` package replace one service each and record what it received, so a test can check one link of the chain without running the links behind it.

Create `tests/feature/order_test.go`:

<!-- tutorial-file tests/feature/order_test.go -->
```go ignore
package feature

import (
	"fmt"
	"testing"

	"github.com/samehelhawary/golara-framework/bus"
	"github.com/samehelhawary/golara-framework/database/strata"
	golaraevents "github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/mail"
	"github.com/samehelhawary/golara-framework/notify"
	"github.com/samehelhawary/golara-framework/queue"
	gtest "github.com/samehelhawary/golara-framework/testing"

	"example.com/shop/app/events"
	"example.com/shop/app/jobs"
	"example.com/shop/app/listeners"
	shopmail "example.com/shop/app/mail"
	"example.com/shop/app/models"
	"example.com/shop/app/notifications"
	"example.com/shop/bootstrap"
	"example.com/shop/database/factories"
)

func newOrderApp(t *testing.T) (*gtest.App, *models.User) {
	t.Helper()
	app := gtest.NewApp(t, bootstrap.App, gtest.RefreshDatabase())
	user, err := factories.UserFactory.CreateOne(app.Context())
	if err != nil {
		t.Fatal(err)
	}
	return app, user
}

func teapots(user *models.User) map[string]any {
	return map[string]any{"user_id": user.ID, "product": "Teapot", "quantity": 2}
}

// The handler dispatches the job and queues the mail; neither runs.
func TestPlacingAnOrderDispatchesTheWork(t *testing.T) {
	app, user := newOrderApp(t)
	dispatched := gtest.FakeBus(app)
	mails := gtest.FakeMail(app)

	app.PostJSON("/api/orders", teapots(user)).AssertStatus(202)

	app.AssertDatabaseHas("orders", map[string]any{"product": "Teapot", "status": models.OrderPending})
	bus.AssertDispatchedOnce[jobs.ProcessOrder](t, dispatched)
	mail.AssertQueued(t, mails, func(m shopmail.OrderReceived, queued *mail.Mail) bool {
		return m.Product == "Teapot" && queued.HasTo(user.Email)
	})
	mails.AssertNothingSent(t)
}

// The same request seen one level lower: what reached the queue.
func TestPlacingAnOrderPushesTwoJobs(t *testing.T) {
	app, user := newOrderApp(t)
	pushed := gtest.FakeQueue(app)

	app.PostJSON("/api/orders", teapots(user)).AssertStatus(202)

	queue.AssertPushed(t, pushed, func(j jobs.ProcessOrder) bool { return j.OrderID > 0 })
	pushed.AssertCount(t, 2) // the job and the queued mail
}

func newOrder(t *testing.T, app *gtest.App, user *models.User) *models.Order {
	t.Helper()
	order := &models.Order{UserID: user.ID, Product: "Teapot", Quantity: 2, Status: models.OrderPending}
	if err := strata.Save(app.Context(), order); err != nil {
		t.Fatal(err)
	}
	return order
}

// The job on its own: it marks the order and dispatches the event.
func TestProcessOrderDispatchesTheEvent(t *testing.T) {
	app, user := newOrderApp(t)
	fake := gtest.FakeEvents(app)
	order := newOrder(t, app, user)

	if err := (jobs.ProcessOrder{OrderID: order.ID}).Handle(app.Context()); err != nil {
		t.Fatal(err)
	}

	app.AssertDatabaseHas("orders", map[string]any{"id": order.ID, "status": models.OrderProcessed})
	golaraevents.AssertDispatched(t, fake, func(e events.OrderProcessed) bool { return e.OrderID == order.ID })
}

// The listener on its own: it notifies the order's customer.
func TestNotifyCustomerSendsTheNotification(t *testing.T) {
	app, user := newOrderApp(t)
	sent := gtest.FakeNotifications(app)
	order := newOrder(t, app, user)

	err := listeners.NotifyCustomer{}.Handle(app.Context(), events.OrderProcessed{OrderID: order.ID})
	if err != nil {
		t.Fatal(err)
	}

	// The listener loaded its own copy of the user: match it by key.
	records := notify.Sent[notifications.OrderReady](sent, nil)
	if len(records) != 1 {
		t.Fatalf("got %d notifications, want 1", len(records))
	}
	if u, ok := records[0].Notifiable.(*models.User); !ok || u.ID != user.ID {
		t.Fatalf("notified %v, want user %d", records[0].Notifiable, user.ID)
	}
}

// No fakes: on the sync connection of the test environment the mail, the
// job and the queued listener all run inside the request.
func TestAnOrderIsProcessedEndToEnd(t *testing.T) {
	app, user := newOrderApp(t)

	app.PostJSON("/api/orders", teapots(user)).AssertStatus(202)

	app.AssertDatabaseHas("orders", map[string]any{"user_id": user.ID, "status": models.OrderProcessed})
	app.AssertDatabaseCount("notifications", 1)
	app.Get(fmt.Sprintf("/customers/%d/notifications", user.ID)).
		AssertOk().
		AssertSee("Your order of Teapot is ready to ship.")
}

// A gateway that is down fails the job; Failed marks the order.
func TestAFailedPaymentMarksTheOrderFailed(t *testing.T) {
	t.Setenv("PAYMENTS_DOWN", "1")
	app, user := newOrderApp(t)
	order := newOrder(t, app, user)

	if err := bus.DispatchSync(app.Context(), jobs.ProcessOrder{OrderID: order.ID}); err == nil {
		t.Fatal("the job succeeded with the gateway down")
	}

	app.AssertDatabaseHas("orders", map[string]any{"id": order.ID, "status": models.OrderFailed})
	app.AssertDatabaseCount("notifications", 0)
}
```

<!-- tutorial-step -->
```sh
go test ./...
```

What each test shows:

- `gtest.FakeBus` records what the code dispatched; nothing reaches a queue. `gtest.FakeMail` records the mailable, as queued, with its recipients. The order stays `pending` because the job never ran.
- `gtest.FakeQueue` sits one level lower and records what was pushed onto a queue connection. It also sees the job that sends the mail, which is why the count is two.
- `gtest.FakeEvents` stops listeners, so the job can be tested alone by calling its `Handle` with `app.Context()`.
- `gtest.FakeNotifications` records the notification instead of storing it.
- The end-to-end test installs no fake. With the `sync` connection the mail, the job and the queued listener run for real inside the request, and the test asserts on the result: the order's status, the notification row and the page.
- The last test runs the job through `bus.DispatchSync` with the gateway down. On the `sync` connection the first error fails the job, without the waits between attempts, so `Failed` runs at once and the test checks what it did.

[Mocking](../testing/mocking.md) lists every assertion of the fakes.

## Running it in production

The application is now three processes built from one binary ([Deployment](../getting-started/deployment.md)):

```sh
go build -o bin/app ./cmd/app
./bin/app serve --host=0.0.0.0   # the web server
./bin/app queue:work             # the queue worker
./bin/app schedule:work          # the scheduler
```

- **The worker.** Run `queue:work` under a supervisor that restarts it: a systemd unit, a container with a restart policy. `--concurrency=8` runs eight jobs at once in one process. Restart the workers on every deploy, or they keep running the old jobs.
- **The scheduler.** `schedule:work` stays in the foreground and runs the due tasks every minute. The alternative is one cron entry that calls `./bin/app schedule:run` every minute.
- **Graceful stop.** On `SIGTERM`, or Ctrl+C, the worker stops taking jobs and lets the running ones finish; the web server and the scheduler do the same for requests and scheduled runs. A second signal ends the process at once. Give the supervisor a stop timeout longer than your longest job, here the 30 seconds of `ProcessOrder`'s `Timeout`.
- **Shared stores.** With more than one server, the queue, the cache and the failed-job store must be ones that every server reaches, such as `database` or `redis`.
- **Real mail.** Set `MAIL_MAILER=smtp` and the `MAIL_*` variables of your mail server ([Mail](../deeper/mail.md#configuration)).

[Running in production](../deeper/queues.md#running-in-production) in the queue guide goes further.

## Where next

- [Jobs](../deeper/jobs.md): chains, batches, job middleware and unique jobs.
- [Queues](../deeper/queues.md): the other connections, the worker's flags and its events.
- [Mail](../deeper/mail.md) and [Notifications](../deeper/notifications.md): attachments, the mail channel, queued notifications.
- [Events](../deeper/events.md) and [Scheduling](../deeper/scheduling.md).
- [Concurrency](../deeper/concurrency.md#background-work) for work that should leave the request but does not need a queue.
- [Mocking](../testing/mocking.md) for the fakes.
- [A durable workflow](workflows.md): a process of several steps that waits for a decision, on the same workers.

<!-- names:ignore mail.OrderReceived -->
