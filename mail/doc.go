// Package mail sends email (the source framework's Illuminate\Mail).
//
// A mailable is a type with Envelope and Content methods, or a *Mail
// built with methods:
//
//	type OrderShipped struct{ Order Order }
//
//	func (o OrderShipped) Envelope() mail.Envelope {
//		return mail.Envelope{Subject: "Order Shipped"}
//	}
//
//	func (o OrderShipped) Content() mail.Content {
//		return mail.Content{Markdown: mail.View("mail.orders.shipped", o)}
//	}
//
//	mail.To(user).Send(ctx, OrderShipped{Order: order})
//
// Mailers send through a transport (smtp, sendmail, log, array, failover,
// roundrobin; API transports in contrib modules) and are configured
// under mail.* (see Manager). MessageSending (cancellable with
// events.Respond) and MessageSent are dispatched around each send.
//
// Markdown mail uses the framework's <x-mail::…> components (package
// mail/views), which an application overrides with its own views named
// components.mail.html.<name> and components.mail.text.<name>; the HTML
// is given the theme's CSS inline (InlineCSS).
//
// A mailable implementing ShouldQueue is queued on the bus; its type must
// be registered with Register. NewFake records mail for assertions, and
// Assert checks a mailable's rendered content.
package mail
