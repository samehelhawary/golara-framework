// Package notify sends notifications (the source framework's
// Notifications component): a Notification names its channels with Via,
// and each channel takes what it sends from an optional method — ToMail
// for the mail channel (a MailMessage rendered with the notifications
// email Markdown view, or a mailable), ToDatabase or ToArray for the
// database channel (the notifications table and the DatabaseNotification
// model with its read state), ToBroadcast or ToArray for the broadcast
// channel (BroadcastNotificationCreated).
//
//	type InvoicePaid struct{ Invoice *models.Invoice }
//
//	func (n InvoicePaid) Via(ctx context.Context, to any) []string {
//		return []string{notify.Mail, notify.Database}
//	}
//
//	func (n InvoicePaid) ToMail(ctx context.Context, to any) (notify.MailContent, error) {
//		return notify.NewMail().Line("One of your invoices has been paid!").Action("View Invoice", url), nil
//	}
//
//	err := notify.Send(ctx, user, InvoicePaid{inv})
//	err = notify.Route(notify.Mail, "taylor@example.com").Notify(ctx, InvoicePaid{inv})
//
// Notifiables route each channel through RouteNotificationFor (Router).
// A ShouldQueue notification is queued as one SendQueuedNotifications
// job per notifiable and channel; its type is registered with Register
// and model notifiables with RegisterNotifiable. Channels are added with
// Manager.Extend; Fake and NewFake record notifications in tests.
//
//go:generate go run ../cmd/golara gen models .
package notify
