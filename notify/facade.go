package notify

import (
	"context"
	"sync/atomic"
)

// AnonymousNotifiable is an on-demand notifiable: routes given by
// Route instead of a model (the source framework's AnonymousNotifiable,
// Notification::route). The database channel does not take on-demand
// notifications.
type AnonymousNotifiable struct {
	routes map[string]any
	err    error
	m      *Manager
}

// Route returns an on-demand notifiable routed to route on channel, with
// the default manager.
//
//	notify.Route(notify.Mail, "taylor@example.com").Route("vonage", "5555555555").Notify(ctx, InvoicePaid{inv})
func Route(channel string, route any) *AnonymousNotifiable {
	return (&AnonymousNotifiable{routes: map[string]any{}}).Route(channel, route)
}

// Route returns an on-demand notifiable with the manager m.
func (m *Manager) Route(channel string, route any) *AnonymousNotifiable {
	return (&AnonymousNotifiable{routes: map[string]any{}, m: m}).Route(channel, route)
}

// Route adds a route; a database route is ErrOnDemandDatabase, returned
// when the notification is sent.
func (a *AnonymousNotifiable) Route(channel string, route any) *AnonymousNotifiable {
	if channel == Database {
		a.err = ErrOnDemandDatabase
		return a
	}
	a.routes[channel] = route
	return a
}

// Routes returns the routes by channel.
func (a *AnonymousNotifiable) Routes() map[string]any { return a.routes }

// RouteNotificationFor returns the route of channel.
func (a *AnonymousNotifiable) RouteNotificationFor(_ context.Context, channel string, _ Notification) any {
	return a.routes[channel]
}

func (a *AnonymousNotifiable) manager() (*Manager, error) {
	if a.err != nil {
		return nil, a.err
	}
	if a.m != nil {
		return a.m, nil
	}
	return defaultManager()
}

// Notify sends n to the routes, queued when n is ShouldQueue.
func (a *AnonymousNotifiable) Notify(ctx context.Context, n Notification) error {
	m, err := a.manager()
	if err != nil {
		return err
	}
	return m.Send(ctx, a, n)
}

// NotifyNow sends n to the routes at once.
func (a *AnonymousNotifiable) NotifyNow(ctx context.Context, n Notification, channels ...string) error {
	m, err := a.manager()
	if err != nil {
		return err
	}
	return m.SendNow(ctx, a, n, channels...)
}

var def atomic.Pointer[Manager]

// SetDefault makes m the default manager of the package functions and of queued
// notifications. The application installs its manager at boot; it is a
// package setting, not for parallel tests.
func SetDefault(m *Manager) { def.Store(m) }

// Use is SetDefault.
//
// Deprecated: use SetDefault, as in log/slog. Use will be removed in 1.0.
func Use(m *Manager) { SetDefault(m) }

// Default returns the default manager, nil before SetDefault.
func Default() *Manager { return def.Load() }

func defaultManager() (*Manager, error) {
	if m := def.Load(); m != nil {
		return m, nil
	}
	return nil, ErrNoManager
}

// Send sends n to notifiable with the default manager (the source
// framework's Notification::send and $user->notify()).
func Send(ctx context.Context, notifiable any, n Notification) error {
	m, err := defaultManager()
	if err != nil {
		return err
	}
	return m.Send(ctx, notifiable, n)
}

// SendNow sends n to notifiable at once with the default manager (the
// source framework's Notification::sendNow and $user->notifyNow()).
func SendNow(ctx context.Context, notifiable any, n Notification, channels ...string) error {
	m, err := defaultManager()
	if err != nil {
		return err
	}
	return m.SendNow(ctx, notifiable, n, channels...)
}

// Locale returns a sender of the default manager that sends in locale.
func Locale(locale string) *Sender { return &Sender{m: def.Load(), locale: locale} }
