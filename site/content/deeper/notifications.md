# Notifications

A notification is a short message about something that happened: an invoice was paid, a password was reset. The `notify` package sends one notification over several channels at once: as an email, as a row in the database that the application shows in its own interface, as a broadcast to the browser, or over a channel you add. For a message that is only ever an email with its own template, a [mailable](mail.md) is the simpler tool.

## Writing a notification

A notification is a type with a `Via` method, which names the channels for one recipient (a *notifiable*). Each channel then reads what it sends from another method: `ToMail` for the mail channel, `ToArray` for the database and broadcast channels.

```go group=notify
// InvoicePaid tells a user that an invoice was paid.
type InvoicePaid struct {
	InvoiceID int64  `json:"invoice_id"`
	Amount    string `json:"amount"`
}

func (n InvoicePaid) Via(ctx context.Context, notifiable any) []string {
	return []string{notify.Mail, notify.Database}
}

func (n InvoicePaid) ToMail(ctx context.Context, notifiable any) (notify.MailContent, error) {
	return notify.NewMail().
		WithSubject("Invoice paid").
		Line("One of your invoices has been paid.").
		Action("View invoice", "https://example.com/invoices/"+strconv.FormatInt(n.InvoiceID, 10)).
		Line("Thank you for your business."), nil
}

func (n InvoicePaid) ToArray(ctx context.Context, notifiable any) (map[string]any, error) {
	return map[string]any{"invoice_id": n.InvoiceID, "amount": n.Amount}, nil
}
```

`Via` receives the notifiable, so it can choose channels per user, for example from the user's preferences.

## Notifiables

Any value can be notified. A notifiable tells each channel where to deliver with a `RouteNotificationFor` method; returning `nil` means it has no route on that channel:

```go group=notify
type User struct {
	ID    int64
	Name  string
	Email string
}

func (u *User) RouteNotificationFor(ctx context.Context, channel string, n notify.Notification) any {
	switch channel {
	case notify.Mail:
		return mail.Addr(u.Email, u.Name)
	case notify.Database:
		return notify.DatabaseRoute{Type: "user", ID: u.ID}
	case notify.Broadcast:
		return "users." + strconv.FormatInt(u.ID, 10)
	}
	return nil
}
```

`User` is a plain struct here to keep the example short. In an application it is usually a Strata model, and `notify.ModelRoute(u)` builds its database route from the model's morph alias and key.

| Channel | Route |
|---|---|
| `notify.Mail` | an address string, a `mail.Address`, a slice of them, or a map of address to name. Without a route, a notifiable with a `MailAddress() mail.Address` method is mailed there. |
| `notify.Database` | a `notify.DatabaseRoute`: the type and key stored with the row, and optionally a database connection |
| `notify.Broadcast` | a channel name (which becomes a private channel) or `broadcast.Channel` values |

## Sending

```go group=notify
func payInvoice(ctx context.Context, u *User) error {
	return notify.Send(ctx, u, InvoicePaid{InvoiceID: 42, Amount: "99.00"})
}
```

- `notify.Send(ctx, notifiable, n)` sends on every channel of `Via`. The errors of the channels are joined, so one failing channel does not stop the others.
- `notify.SendAll(ctx, users, n)` sends to each element of a slice.
- `notify.SendNow(ctx, notifiable, n, channels...)` sends at once even when the notification is [queued](#queued-notifications), on the given channels or else those of `Via`.
- `notify.Locale("fr").Send(ctx, u, n)` sends in a locale. Otherwise a notification's own `Locale() string` method decides, then the notifiable's `PreferredLocale() string`.

### On-demand notifications

To notify someone who is not stored as a user, give the routes directly:

```go group=notify
func notifyAccountant(ctx context.Context) error {
	return notify.Route(notify.Mail, "accounts@example.com").
		Route(notify.Broadcast, "accounting").
		Notify(ctx, InvoicePaid{InvoiceID: 42, Amount: "99.00"})
}
```

The database channel does not take on-demand notifications: routing one to `notify.Database` makes `Notify` return `notify.ErrOnDemandDatabase`, and the database channel in `Via` is skipped for an on-demand notifiable.

## Mail notifications

`notify.NewMail()` returns a `*notify.MailMessage`: a greeting, lines of text, one action button and a salutation, rendered with the framework's notification email (a [Markdown mail](mail.md#markdown-mail)). Lines added before `Action` appear above the button, lines added after it below.

```go group=notify
type PaymentFailed struct {
	InvoiceID int64 `json:"invoice_id"`
}

func (n PaymentFailed) Via(ctx context.Context, notifiable any) []string {
	return []string{notify.Mail}
}

func (n PaymentFailed) ToMail(ctx context.Context, notifiable any) (notify.MailContent, error) {
	return notify.NewMail().
		Error().
		WithSubject("Payment failed").
		WithGreeting("Hello,").
		Line("We could not charge your card.").
		LineIf(n.InvoiceID > 0, "The invoice stays open until it is paid.").
		Action("Update card", "https://example.com/billing").
		WithSalutation("The billing team").
		From("billing@example.com", "Billing").
		Tag("billing"), nil
}
```

- `Success()` and `Error()` set the level, which colors the button; the default is info.
- Without `WithSubject`, the subject is the type name in title case: `PaymentFailed` becomes "Payment Failed".
- The envelope methods are `From`, `ReplyTo`, `Cc`, `Bcc`, `Attach`, `AttachData`, `Tag`, `Metadata`, `Priority` and `Mailer(name)`, which picks the [mailer](mail.md#choosing-a-mailer).
- `Template("mail.invoice.paid")` renders a Markdown view of your own instead of the built-in one, `View` and `Text` render plain views, and `With(key, value)` adds view data. The view also receives the message's `greeting`, `introLines`, `outroLines`, `actionText`, `actionUrl`, `salutation` and `level`.
- A view named `vendor.notifications.email` replaces the built-in notification email for every notification.

To send a full mailable instead, return it wrapped in `notify.MailableContent{Mailable: m}`. The mailable addresses itself; the notifiable's mail route is not used.

## Database notifications

The database channel stores each notification as a row of the `notifications` table, to list in the application. Create the table first:

```sh
go run ./cmd/app make:notifications-table
go run ./cmd/app migrate
```

The row holds a UUID, the notification's type, the notifiable's type and key, the data as JSON and a `read_at` time. The data comes from `ToDatabase(ctx, notifiable) (map[string]any, error)` when the notification has that method, and from `ToArray` otherwise. The stored type is the Go type name (`notifications.InvoicePaid`); a `DatabaseType(notifiable any) string` method replaces it with a stable name of your choice.

Rows are read as `*notify.DatabaseNotification` models through Strata queries on the notifiable's database route:

```go group=notify
func unread(ctx context.Context, u *User) ([]map[string]any, error) {
	route := notify.DatabaseRoute{Type: "user", ID: u.ID}

	list, err := notify.UnreadNotificationsOf(ctx, route).Limit(20).Get(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(list))
	for _, n := range list {
		out = append(out, map[string]any{"id": n.ID, "type": n.Type, "data": n.Data.V})
	}
	// One update for the whole list.
	return out, notify.MarkAllAsRead(ctx, list)
}
```

`notify.NotificationsOf` queries every notification of the route, newest first; `UnreadNotificationsOf` and `ReadNotificationsOf` narrow it. They return a Strata query, so `Count`, `Paginate` and further `Where` calls work as on any model (see [Models](../strata/models.md)). One notification has `MarkAsRead(ctx)`, `MarkAsUnread(ctx)`, `Read()` and `Unread()`; `notify.MarkAllAsUnread` reverses `MarkAllAsRead`.

## Broadcast notifications

The broadcast channel sends the notification to the browser through [broadcasting](broadcasting.md). The payload is the data of `ToBroadcast`, or of `ToArray` when the notification has no such method, plus the notification's `id` and `type`:

```go group=notify
func (n PaymentFailed) ToBroadcast(ctx context.Context, notifiable any) (*notify.BroadcastMessage, error) {
	return notify.NewBroadcast(map[string]any{"invoice_id": n.InvoiceID}).OnQueue("broadcasts"), nil
}

func (n PaymentFailed) BroadcastType() string { return "payment.failed" }
```

The channels are the first of these that gives any: the notification's own `BroadcastOn() []broadcast.Channel`, the names of the notifiable's `ReceivesBroadcastNotificationsOn(n) []string`, the notifiable's broadcast route, and the notifiable's own model channel (`broadcast.HasBroadcastChannel`). Names become private channels. An on-demand notifiable's broadcast route comes before all of them. `BroadcastType()` sets the payload's `type` (the Go type name by default) and `BroadcastAs()` the event name.

## Custom channels

A channel is a value with a `Send(ctx, notify.Delivery) (any, error)` method. Register it on the manager under a name, and return that name from `Via`. By convention the channel reads its message from a method of the notification, found through an interface:

```go group=notify
// SMSNotification is what the "sms" channel needs from a notification.
type SMSNotification interface {
	ToSMS(ctx context.Context, notifiable any) (string, error)
}

func registerSMS(app *foundation.App) {
	app.Notifications().Extend("sms", notify.ChannelFunc(func(ctx context.Context, d notify.Delivery) (any, error) {
		n, ok := d.Notification.(SMSNotification)
		if !ok {
			return nil, notify.ErrMissingMethod
		}
		text, err := n.ToSMS(ctx, d.Notifiable)
		if err != nil {
			return nil, err
		}
		number, _ := d.Route(ctx).(string) // RouteNotificationFor(ctx, "sms", n)
		log.Info(ctx, "sms", "to", number, "text", text)
		return nil, nil
	}))
}
```

The first return value is the channel's response, which is handed to the `NotificationSent` event and to the notification's `AfterSending` method. A `Via` channel that is not registered fails with `notify.ErrUnknownChannel`.

## Queued notifications

A notification with a `ShouldQueue()` method is not sent by `notify.Send`: it is pushed onto the [queue](queues.md), as one job per notifiable and channel, and sent by a worker.

```go group=notify
func init() {
	notify.Register[ReportReady]("notifications.report-ready")
	notify.RegisterNotifiable[*User]() // *User must be a Strata model
}

type ReportReady struct {
	ReportID int64 `json:"report_id"`
}

func (ReportReady) ShouldQueue() {}

func (n ReportReady) Via(ctx context.Context, notifiable any) []string {
	return []string{notify.Mail, notify.Database}
}

func (n ReportReady) ToMail(ctx context.Context, notifiable any) (notify.MailContent, error) {
	return notify.NewMail().Line("Your report is ready."), nil
}

func (n ReportReady) ToArray(ctx context.Context, notifiable any) (map[string]any, error) {
	return map[string]any{"report_id": n.ReportID}, nil
}

// ViaQueues is optional: a queue per channel.
func (ReportReady) ViaQueues() map[string]string {
	return map[string]string{notify.Mail: "emails"}
}

// WithDelay is optional: a delay per notifiable and channel.
func (ReportReady) WithDelay(ctx context.Context, notifiable any, channel string) time.Duration {
	if channel == notify.Mail {
		return time.Minute
	}
	return 0
}
```

The worker has to rebuild both the notification and the notifiable, so both are registered:

- `notify.Register[N](name)` names the notification type. It is stored as JSON, so the fields it sends from must be exported.
- `notify.RegisterNotifiable[*User]()` registers a Strata model type as a notifiable. The job stores the model's key and the worker loads the model again. On-demand notifiables need no registration.

Sending an unregistered notification, or to an unregistered notifiable, returns `notify.ErrNotQueueable`.

The other optional methods of a queued notification are `ViaConnections() map[string]string`, `Options() queue.Options` (tries, backoff, timeout; see [Jobs](jobs.md#job-options)) and `Failed(ctx, err)`, called when a job fails for good.

## Deciding at send time

Two optional methods run for every channel, queued or not, just before the send:

```go group=notify
// ShouldSend skips a channel; for a queued notification it runs in the worker.
func (n ReportReady) ShouldSend(ctx context.Context, notifiable any, channel string) bool {
	return n.ReportID != 0
}

// AfterSending receives each channel's response.
func (n ReportReady) AfterSending(ctx context.Context, notifiable any, channel string, response any) {
	log.Info(ctx, "report notification sent", "channel", channel)
}
```

## Events

The manager dispatches four [events](events.md), one per notifiable and channel: `notify.NotificationSending` before the send, then `NotificationSent` (with the channel's `Response`), `NotificationFailed` (with `Err`) or `NotificationSkipped`. A `NotificationSending` listener registered with `events.Respond` that returns `false` skips the channel:

```go group=notify
func registerNotificationListeners(d *events.Dispatcher) {
	events.Respond(d, func(ctx context.Context, e notify.NotificationSending) (bool, error) {
		u, ok := e.Notifiable.(*User)
		return !ok || u.Email != "", nil
	})
	events.Listen(d, func(ctx context.Context, e notify.NotificationFailed) error {
		log.Error(ctx, "notification failed", "channel", e.Channel, "error", e.Err)
		return nil
	})
}
```

## Generating notifications

```sh
golara make:notification InvoicePaid
golara make:notification InvoicePaid --markdown=mail.invoice.paid
```

The command writes the notification to `app/notifications` with `Via`, `ToMail` and `ToArray` methods. With `--markdown` it also creates the Markdown view under `resources/views`, and `ToMail` renders it with `Template`. Without the option the command asks whether to create one.

## Testing

`gtest.FakeNotifications(app)` makes the application record notifications instead of sending them. Nothing is mailed, stored or queued; the fake keeps each notification with its notifiable and the channels its `Via` returned.

```go group=notify
func TestInvoiceIsAnnounced(t *testing.T) {
	app := gtest.NewApp(t, bootstrapApp)
	sent := gtest.FakeNotifications(app)
	u := &User{ID: 1, Email: "dana@example.com"}

	if err := payInvoice(app.Context(), u); err != nil {
		t.Fatal(err)
	}
	if err := notifyAccountant(app.Context()); err != nil {
		t.Fatal(err)
	}

	notify.AssertSentTo(t, sent, u, func(n InvoicePaid, channels []string) bool {
		return n.InvoiceID == 42 && slices.Contains(channels, notify.Database)
	})
	notify.AssertSentToTimes[InvoicePaid](t, sent, u, 1)
	notify.AssertNotSentTo[PaymentFailed](t, sent, u)
	notify.AssertSentOnDemand(t, sent, func(n notify.Notification, to *notify.AnonymousNotifiable) bool {
		return to.Routes()[notify.Mail] == "accounts@example.com"
	})
	notify.AssertCount(t, sent, 2)
}
```

A model notifiable is matched by its type and key, so a copy of the row that the test or the code under test loaded again matches the one that was notified. Any other notifiable is compared with `==`: pass the same pointer the code notified. To match such a notifiable by one of its fields, pass `nil` to `notify.Sent[N](fake, nil, predicate)`, which matches every notifiable, and compare on the returned records:

```go group=notify
func sentToUser(sent *notify.NotificationFake, id int64) bool {
	for _, rec := range notify.Sent[InvoicePaid](sent, nil) {
		if u, ok := rec.Notifiable.(*User); ok && u.ID == id {
			return true
		}
	}
	return false
}
```

The remaining assertions are `notify.AssertSentTimes[N]`, `AssertSentOnDemandTimes`, `AssertNothingSent` and `AssertNothingSentTo`. Outside the test application, `notify.Fake(t, nil)` fakes the package's default manager until the test ends; such tests must not run in parallel.

<!-- go:prelude
func bootstrapApp() *foundation.Builder { return foundation.Configure() }
-->

## Related

- [Mail](mail.md) covers mailers, Markdown mail and the mail fake.
- [Broadcasting](broadcasting.md) covers channels and their authorization.
- [Jobs](jobs.md) and [Queues](queues.md) explain the jobs that queued notifications become.
- [Events](events.md) and [Mocking](../testing/mocking.md).

Package reference: [pkg.go.dev/github.com/samehelhawary/golara-framework/notify](https://pkg.go.dev/github.com/samehelhawary/golara-framework/notify)

<!-- names:ignore notifications.InvoicePaid -->
