# Mail

The `mail` package sends email. A message is described by a *mailable*: a Go type that says who the message is from and to, what its subject is and which view renders its body. Mailers send mailables through a transport (SMTP, sendmail, a provider's HTTP API, the log), and a mailable can be sent during the request or pushed onto the [queue](queues.md).

## Writing a mailable

A mailable is any type with an `Envelope` and a `Content` method. The envelope holds the subject and addresses, the content names the view and its data:

```go group=mail
// OrderShipped tells a customer that an order left the warehouse.
type OrderShipped struct {
	OrderID  int64  `json:"order_id"`
	Customer string `json:"customer"`
}

func (m OrderShipped) Envelope() mail.Envelope {
	return mail.Envelope{Subject: "Your order has shipped"}
}

func (m OrderShipped) Content() mail.Content {
	return mail.Content{
		View: mail.View("mail.orders.shipped", map[string]any{
			"orderID":  m.OrderID,
			"customer": m.Customer,
		}),
	}
}
```

`mail.View(name, data)` refers to a registered Katana view (see [Views](../basics/views.md)); the data is a struct of the view's data type, a map of its props, or nothing.

## Sending

`mail.To` starts a message to one or more recipients and `Send` delivers it:

```go group=mail
func ship(c *http.Ctx) error {
	_, err := mail.To("customer@example.com").
		Cc("sales@example.com").
		Send(c, OrderShipped{OrderID: 42, Customer: "Dana"})
	if err != nil {
		return err
	}
	return c.NoContent(204)
}
```

`Send` returns a `*mail.SentMessage` (the message as sent, its Message-ID and envelope). `Cc` and `Bcc` add copy recipients, and `Locale("fr")` renders the mail in another locale.

A recipient is an address string (`"dana@example.com"` or `"Dana <dana@example.com>"`), a `mail.Address`, a slice of either, or any value with a `MailAddress() mail.Address` method. The `User` model of a new application has that method; give it to any other model you send mail to, and pass the model itself:

```go group=mail
type User struct {
	ID    int64
	Name  string
	Email string
}

func (u *User) MailAddress() mail.Address { return mail.Addr(u.Email, u.Name) }

func notifyCustomer(ctx context.Context, u *User) error {
	_, err := mail.To(u).Send(ctx, OrderShipped{OrderID: 42, Customer: u.Name})
	return err
}
```

A recipient that also has a `PreferredLocale() string` method receives the mail in that locale.

`mail.Send(ctx, mailable)` sends a mailable that addresses itself in its envelope, and `mail.Raw` sends plain text without a mailable:

```go
_, err := mail.Raw(ctx, "The nightly backup finished.", func(m *mail.Message) {
	m.To = append(m.To, mail.Addr("ops@example.com"))
	m.Subject = "Backup"
})
if err != nil {
	return err
}
```

## The envelope

`mail.Envelope` has the fields `From`, `To`, `Cc`, `Bcc`, `ReplyTo`, `Subject`, `Tags`, `Metadata` and `Using`:

```go group=mail
type InvoicePaid struct {
	InvoiceID int64 `json:"invoice_id"`
}

func (m InvoicePaid) Envelope() mail.Envelope {
	from := mail.Addr("billing@example.com", "Billing")
	return mail.Envelope{
		From:     &from,
		ReplyTo:  []mail.Address{mail.Addr("support@example.com")},
		Subject:  "Invoice paid",
		Tags:     []string{"billing"},
		Metadata: map[string]string{"invoice_id": strconv.FormatInt(m.InvoiceID, 10)},
		Using: []func(*mail.Message){
			func(msg *mail.Message) { msg.Priority = 1 },
		},
	}
}
```

- A mailable without `From` is sent from the global address, `mail.from` (`MAIL_FROM_ADDRESS` and `MAIL_FROM_NAME`). A message with no sender at all fails with `mail.ErrNoSender`.
- A mailable without a subject gets one from its type name: `OrderShipped` becomes "Order Shipped".
- Tags and metadata are sent the provider's own way by API transports, and as `X-Tag` and `X-Metadata-<key>` headers over SMTP.
- The `Using` callbacks receive the `*mail.Message` just before it is sent, to change anything the envelope has no field for.

## Content

`mail.Content` selects the body:

| Field | Body |
|---|---|
| `View` | an HTML view |
| `Text` | a plain-text view, alone or beside `View` |
| `Markdown` | a Markdown view, rendered to both HTML and text |
| `HTMLString` | a literal HTML string |
| `With` | extra view data, merged into map data |

`mail.Func(fn, data)` is a `Template` built from a generated view function instead of a view name.

### Markdown mail

A Markdown mailable writes its body in Markdown and wraps it in the framework's mail components, which give it a responsive HTML layout and a plain-text version:

```go group=mail
func (m InvoicePaid) Content() mail.Content {
	return mail.Content{
		Markdown: mail.View("mail.invoices.paid", map[string]any{"invoiceID": m.InvoiceID}),
	}
}
```

```html
<x-mail::message>
# Invoice paid

Thank you. Your invoice has been paid.

<x-mail::button url="https://example.com/invoices">
View invoice
</x-mail::button>

Thanks
</x-mail::message>
```

The theme's CSS is inlined into the HTML. `MAIL_MARKDOWN_THEME` (`mail.markdown.theme`) names the default theme; register your own CSS with `app.Mail().Markdown().AddTheme(name, css)`, and give one mailable a theme with a `Theme() string` method.

To replace a component, define a view of your own under `components.mail.html.<name>` (and `components.mail.text.<name>` for the text part): a view named `components.mail.html.button` overrides `<x-mail::button>`. `mail.markdown.paths` lists the view-name prefixes that are searched.

### Inline images

Inside a mail view, `mail.Embed(w.Context(), path)` embeds a file in the message and returns its `cid:` URL for an `<img src>`; `mail.EmbedData` does the same for bytes.

## Attachments and headers

A mailable with an `Attachments` method attaches files, and one with a `Headers` method sets the Message-ID, references and extra text headers:

```go group=mail
func (m InvoicePaid) Attachments() []mail.Attachment {
	return []mail.Attachment{
		mail.AttachmentFromPath("storage/app/terms.pdf"),
		mail.AttachmentFromStorageDisk("s3", "invoices/42.pdf").As("invoice.pdf").WithMime("application/pdf"),
		mail.AttachmentFromBytes([]byte("id,total\n42,99.00\n"), "invoice.csv"),
	}
}

func (m InvoicePaid) Headers() mail.Headers {
	return mail.Headers{
		References: []string{"invoices@example.com"},
		Text:       map[string]string{"X-Invoice": strconv.FormatInt(m.InvoiceID, 10)},
	}
}
```

`mail.AttachmentFromStorage(path)` reads the default [disk](filesystem.md), and `mail.AttachmentFromData(fn, name)` calls `fn` for the bytes only when the message is built.

## Building a mail with methods

For a one-off message, `mail.New()` returns a `*mail.Mail` that is built with chained methods instead of a type:

```go
m := mail.New().
	Subject("Welcome").
	Markdown(mail.View("mail.welcome")).
	With("name", "Dana").
	AttachPath("storage/app/guide.pdf", "guide.pdf").
	Priority(1)
_, err := mail.To("dana@example.com").Send(ctx, m)
if err != nil {
	return err
}
```

A mail built this way cannot be queued, because the worker has no type to decode it into.

## Queueing mail

Sending mail is slow, so most applications queue it. `Queue` pushes a job that sends the mailable from a [queue worker](queues.md), and `Later` does the same after a delay:

```go group=mail
func init() { mail.Register[OrderShipped]("mail.order-shipped") }

func queueShipped(ctx context.Context, u *User) error {
	shipped := OrderShipped{OrderID: 42, Customer: u.Name}
	if err := mail.To(u).Queue(ctx, shipped, bus.OnQueue("emails")); err != nil {
		return err
	}
	return mail.To(u).Later(ctx, 10*time.Minute, shipped)
}
```

`mail.Register` names the type so that the worker can decode it; `golara make:mail OrderShipped` writes the line, with the name `mail.OrderShipped`. Keep a name once mail has been queued under it. The mailable is stored as JSON, so the fields it renders from must be exported. Queueing an unregistered type returns `mail.ErrNotQueueable`. The package functions `mail.Queue(ctx, mailable)` and `mail.Later(ctx, delay, mailable)` queue a mailable that addresses itself.

A mailable with a `ShouldQueue()` method is always queued, even by `Send` (which then returns a nil `*mail.SentMessage`); `SendNow` sends it at once anyway:

```go group=mail
func init() { mail.Register[WeeklyDigest]("mail.weekly-digest") }

type WeeklyDigest struct {
	Week int `json:"week"`
}

func (WeeklyDigest) ShouldQueue() {}

func (WeeklyDigest) Envelope() mail.Envelope { return mail.Envelope{Subject: "Your week"} }

func (d WeeklyDigest) Content() mail.Content {
	return mail.Content{Markdown: mail.View("mail.digest", map[string]any{"week": d.Week})}
}

// Options is optional: the queue settings of the job that sends the mail.
func (WeeklyDigest) Options() queue.Options {
	return queue.Options{Queue: "emails", Tries: 3}
}
```

The trailing arguments of `Queue` and `Later` are [dispatch options](jobs.md#dispatch-options) such as `bus.OnQueue` and `bus.OnConnection`. A mailable with a `Failed(ctx, err)` method is told when its job fails for good.

## Configuration

The `mail` section configures the mailers. A mailer is a name with a transport and that transport's options; `MAIL_MAILER` selects the default one, which is `log` until you change it:

```env
MAIL_MAILER=smtp
MAIL_HOST=smtp.example.com
MAIL_PORT=587
MAIL_USERNAME=app
MAIL_PASSWORD=secret
MAIL_FROM_ADDRESS=hello@example.com
MAIL_FROM_NAME="Example"
```

| Transport | Sends through | Options |
|---|---|---|
| `smtp` | an SMTP server | `host`, `port`, `username`, `password`, `scheme` (`smtp` or `smtps`), `url`, `timeout`, `local_domain`, `require_tls`, `auto_tls`, `verify_peer` |
| `sendmail` | the local sendmail binary | `path` (`MAIL_SENDMAIL_PATH`, default `/usr/sbin/sendmail -bs -i`) |
| `log` | the log, without delivering | `channel` (`MAIL_LOG_CHANNEL`, else `mail.log_channel`, else the default channel) |
| `array` | memory, for tests | none |
| `failover` | the first of `mailers` that works | `mailers`, `retry_after` (seconds) |
| `roundrobin` | each of `mailers` in turn | `mailers`, `retry_after` (seconds) |

The default configuration defines a mailer for each: `smtp`, `sendmail`, `log`, `array`, `failover` (`smtp`, then `log`) and `roundrobin`. The other SMTP variables are `MAIL_SCHEME`, `MAIL_URL` (a whole `smtp://user:pass@host:port` URL) and `MAIL_EHLO_DOMAIN`. Add or change mailers in a [configuration hook](../getting-started/configuration.md):

```go
func configureMail(b *foundation.Builder) *foundation.Builder {
	return b.WithConfig(func(r *config.Repository) error {
		return r.SetMany(map[string]any{
			"mail.mailers.backup": map[string]any{
				"transport": "smtp", "host": "backup.example.com", "port": 587,
			},
			"mail.mailers.failover": map[string]any{
				"transport": "failover", "mailers": []any{"smtp", "backup"}, "retry_after": 60,
			},
			"mail.reply_to": map[string]any{"address": "support@example.com", "name": "Support"},
		})
	})
}
```

`mail.from`, `mail.reply_to`, `mail.to` and `mail.return_path` are global addresses; a mailer may set its own under the same keys. `mail.to` sends every message to that address only, which is useful on a staging server.

### Choosing a mailer

`app.Mail()` returns the manager. `Mailer(name)` returns one mailer, which has the same `To`, `Send`, `Queue` and `Raw` methods as the package:

```go
mailer, err := app.Mail().Mailer("backup")
if err != nil {
	return err
}
_, err = mailer.To("dana@example.com").Send(ctx, mail.New().Subject("Hello").HTML("<p>Hello</p>"))
if err != nil {
	return err
}
```

`mail.MailerNamed(name)` does the same with the default manager. A mailable with a `MailerName() string` method is always sent by that mailer.

### Provider transports

The HTTP API transports are separate modules, so that applications which do not use them do not download them. `contrib/mailproviders` has `mailgun`, `postmark`, `resend` and `cloudflare`; `contrib/aws/ses` has `ses` and `ses-v2`. Register them at boot, then name the transport in a mailer:

```go ignore
import "github.com/samehelhawary/golara-framework/contrib/mailproviders"

b.Booting(func(app *foundation.App) error {
	mailproviders.Register(app.Mail())
	return nil
})
```

Credentials that are not in the mailer's own configuration are read from `services.<provider>`: `services.mailgun.secret` and `.domain`, `services.postmark.token`, `services.resend.key`, `services.cloudflare.account_id` and `.token`. The default configuration already has `postmark`, `resend` and `ses` mailers, which work once the transport is registered.

A transport of your own is a type with a `Send(ctx, *mail.Message) (*mail.SentMessage, error)` method, registered with `app.Mail().Extend(name, factory)`.

## Events

Two events are dispatched around each message: `mail.MessageSending` before it is sent and `mail.MessageSent` after. A `MessageSending` listener registered with `events.Respond` that returns `false` cancels the send; `Send` then returns `nil, nil`.

```go group=mail
func registerMailListeners(d *events.Dispatcher) {
	events.Respond(d, func(ctx context.Context, e mail.MessageSending) (bool, error) {
		blocked := slices.ContainsFunc(e.Message.To, func(a mail.Address) bool {
			return strings.HasSuffix(a.Address, "@blocked.example")
		})
		return !blocked, nil
	})
	events.Listen(d, func(ctx context.Context, e mail.MessageSent) error {
		log.Info(ctx, "mail sent", "id", e.Sent.MessageID, "mailer", e.Mailer)
		return nil
	})
}
```

## Generating mailables

```sh
golara make:mail OrderShipped
golara make:mail OrderShipped --markdown=mail.orders.shipped
golara make:mail OrderShipped --view=mail.orders.shipped
```

The command writes the mailable to `app/mail`. `--markdown` and `--view` also create the template under `resources/views`; given without a value they name it `mail.<kebab-name>` (`mail.order-shipped`). Without either option the command asks whether to create a view.

## Testing

`gtest.FakeMail(app)` makes the application's mailers record mail instead of sending it, and returns the fake to assert on. `mail.AssertSent[T]` and `mail.AssertQueued[T]` check that a mailable of type `T` was sent or queued; an optional predicate receives the mailable and its prepared `*mail.Mail`, which knows the recipients:

```go group=mail
func TestShipOrder(t *testing.T) {
	app := gtest.NewApp(t, bootstrapApp)
	mails := gtest.FakeMail(app)

	app.Post("/orders/42/ship", nil).AssertNoContent()

	mail.AssertSent(t, mails, func(m OrderShipped, sent *mail.Mail) bool {
		return m.OrderID == 42 && sent.HasTo("customer@example.com")
	})
	mail.AssertSentTimes[OrderShipped](t, mails, 1)
	mail.AssertNotQueued[WeeklyDigest](t, mails)
	mails.AssertNothingQueued(t)

	for _, m := range mail.Sent[OrderShipped](mails) {
		t.Log(m.Customer)
	}
}
```

The other assertions are `mail.AssertNotSent`, `AssertQueuedTimes` and `AssertNotOutgoing` (neither sent nor queued), and the fake's own `AssertNothingSent`, `AssertNothingOutgoing`, `AssertSentCount`, `AssertQueuedCount` and `AssertOutgoingCount`. `mail.Sent[T]` and `mail.Queued[T]` return the recorded mailables, and `mails.All()` every record with its mailer and queue options.

Outside the test application, `mail.Fake(t, nil)` fakes the package's default manager (and creates one when there is none) until the test ends. Such tests must not run in parallel.

To test what a mailable renders, without sending it, use `mail.Assert`:

```go group=mail
func TestInvoicePaidMail(t *testing.T) {
	gtest.NewApp(t, bootstrapApp)

	mail.Assert(t, InvoicePaid{InvoiceID: 42}).
		HasSubject("Invoice paid").
		HasFrom("billing@example.com").
		HasTag("billing").
		SeeInHTML("Your invoice has been paid.").
		SeeInText("View invoice").
		HasAttachedData([]byte("id,total\n42,99.00\n"), "invoice.csv")
}
```

<!-- go:prelude
func bootstrapApp() *foundation.Builder { return foundation.Configure() }
-->

## Related

- [Notifications](notifications.md) send short messages over mail and other channels without a mailable.
- [Jobs](jobs.md) and [Queues](queues.md) explain the jobs that queued mail becomes.
- [Views](../basics/views.md) covers the Katana templates that mail renders.
- [Mocking](../testing/mocking.md) lists the other fakes.

Package reference: [pkg.go.dev/github.com/samehelhawary/golara-framework/mail](https://pkg.go.dev/github.com/samehelhawary/golara-framework/mail)

<!-- names:ignore mail.OrderShipped -->
