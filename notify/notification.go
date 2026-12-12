package notify

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// The built-in channel names.
const (
	Mail      = "mail"
	Database  = "database"
	Broadcast = "broadcast"
)

// Notification is a notification type: the source framework's
// Notification class with its via() method. Via returns the names of the
// channels the notification is delivered on to notifiable (Mail,
// Database, Broadcast or a channel added with Manager.Extend).
//
//	type InvoicePaid struct{ Invoice *models.Invoice }
//
//	func (n InvoicePaid) Via(ctx context.Context, to any) []string {
//		return []string{notify.Mail, notify.Database}
//	}
//
// What a channel sends comes from optional methods, found through
// interfaces (MailNotification, DatabasePayload, ArrayNotification,
// BroadcastNotification), and the optional interfaces ShouldQueue,
// Sendable, Localized, AfterSender, ViaQueues, ViaConnections, Delayer
// and queue.Configurable add the rest.
type Notification interface {
	Via(ctx context.Context, notifiable any) []string
}

// ShouldQueue marks a notification that is queued when sent (the source
// framework's ShouldQueue contract): one SendQueuedNotifications job per
// notifiable and channel. Its type must be registered with Register, and
// model notifiables with RegisterNotifiable, so the worker can decode
// them.
type ShouldQueue interface{ ShouldQueue() }

// Sendable decides per notifiable and channel whether the notification
// is sent (the source framework's shouldSend); false skips it and
// dispatches NotificationSkipped.
type Sendable interface {
	ShouldSend(ctx context.Context, notifiable any, channel string) bool
}

// Localized gives the locale the notification is sent in (the source
// framework's $locale property), before the sender's and the
// notifiable's preferred locale.
type Localized interface{ Locale() string }

// LocalePreferrer is a notifiable with a preferred locale (the source
// framework's HasLocalePreference).
type LocalePreferrer interface{ PreferredLocale() string }

// AfterSender is called after each channel sent the notification, with
// the channel's response (the source framework's afterSending).
type AfterSender interface {
	AfterSending(ctx context.Context, notifiable any, channel string, response any)
}

// ViaQueues names the queue of each channel of a queued notification
// (the source framework's viaQueues).
type ViaQueues interface{ ViaQueues() map[string]string }

// ViaConnections names the queue connection of each channel of a queued
// notification (the source framework's viaConnections).
type ViaConnections interface{ ViaConnections() map[string]string }

// Delayer delays the queued delivery on channel to notifiable (the
// source framework's withDelay); zero is no delay.
type Delayer interface {
	WithDelay(ctx context.Context, notifiable any, channel string) time.Duration
}

// Router is a notifiable that routes notifications (the source
// framework's routeNotificationFor): the mail route is a recipient
// (an address string, a mail.Address, a slice of them or a map of
// address to name), the database route a DatabaseRoute, the broadcast
// route a channel name or broadcast.Channel values. nil means the
// notifiable has no route on that channel.
type Router interface {
	RouteNotificationFor(ctx context.Context, channel string, n Notification) any
}

// Delivery is one notification sent to one notifiable on one channel:
// what a channel receives.
type Delivery struct {
	// ID is the notification's id: a UUID shared by every channel of one
	// notifiable (the source framework's $notification->id).
	ID           string
	Notifiable   any
	Notification Notification
	Channel      string
	// Locale is the locale the notification is sent in ("" is the
	// application's); ctx carries it too (translation.WithLocale).
	Locale string
	// Queued reports whether the notification type is ShouldQueue.
	Queued bool
}

// Route returns the notifiable's route on the delivery's channel, nil
// when it has none.
func (d Delivery) Route(ctx context.Context) any {
	return RouteFor(ctx, d.Notifiable, d.Channel, d.Notification)
}

// RouteFor returns notifiable's route on channel for n (the source
// framework's routeNotificationFor): the Router's, else nil.
func RouteFor(ctx context.Context, notifiable any, channel string, n Notification) any {
	if r, ok := notifiable.(Router); ok {
		return r.RouteNotificationFor(ctx, channel, n)
	}
	return nil
}

// Channel delivers notifications: the source framework's channel
// classes with their send method. The response is handed to
// NotificationSent and AfterSender.
type Channel interface {
	Send(ctx context.Context, d Delivery) (any, error)
}

// ChannelFunc is a function used as a Channel.
type ChannelFunc func(ctx context.Context, d Delivery) (any, error)

// Send calls f.
func (f ChannelFunc) Send(ctx context.Context, d Delivery) (any, error) { return f(ctx, d) }

// ErrUnknownChannel is returned for a channel name with no channel.
var ErrUnknownChannel = errors.New("notify: unsupported notification channel")

// ErrMissingMethod is returned when a channel needs a method the
// notification lacks, such as ToMail for the mail channel (the source
// framework's "Notification is missing toDatabase / toArray method.").
var ErrMissingMethod = errors.New("notify: the notification is missing a method for the channel")

// ErrOnDemandDatabase is returned when an on-demand notification is
// routed to the database channel (the source framework's
// InvalidArgumentException).
var ErrOnDemandDatabase = errors.New("The database channel does not support on-demand notifications.") //nolint:revive,staticcheck // the source framework's message

// typeName returns the name of n's type ("notifications.InvoicePaid"),
// the Go counterpart of the source framework's class name: the default
// database type, broadcast type and mail subject come from it.
func typeName(v any) string {
	return strings.TrimPrefix(fmt.Sprintf("%T", v), "*")
}

// baseName is the type name without its package (class_basename).
func baseName(v any) string {
	name := typeName(v)
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		name = name[i+1:]
	}
	return name
}
