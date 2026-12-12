package notify

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/samehelhawary/golara-framework/broadcast"
	"github.com/samehelhawary/golara-framework/bus"
	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/mail"
	"github.com/samehelhawary/golara-framework/support/str"
	"github.com/samehelhawary/golara-framework/translation"
)

// Manager sends notifications through its channels: the source
// framework's ChannelManager and NotificationSender. The mail, database
// and broadcast channels are built in; Extend adds others.
type Manager struct {
	mu       sync.RWMutex
	channels map[string]Channel
	creators map[string]func(m *Manager) (Channel, error)

	events    *events.Dispatcher
	bus       *bus.Dispatcher
	mail      func() *mail.Manager
	broadcast func() *broadcast.Manager
	locale    string

	fake atomic.Pointer[NotificationFake]
}

// Option configures a Manager.
type Option func(*Manager)

// WithEvents sets the dispatcher of the notification events and of the
// broadcast channel (events.From(ctx) when unset).
func WithEvents(d *events.Dispatcher) Option { return func(m *Manager) { m.events = d } }

// WithBus sets the bus queued notifications are dispatched on
// (bus.From(ctx) when unset).
func WithBus(d *bus.Dispatcher) Option { return func(m *Manager) { m.bus = d } }

// WithMail sets the mail manager of the mail channel (mail.Default()
// when unset).
func WithMail(fn func() *mail.Manager) Option { return func(m *Manager) { m.mail = fn } }

// WithBroadcast sets the broadcast manager of the broadcast channel when
// no events dispatcher broadcasts (broadcast.Default() when unset).
func WithBroadcast(fn func() *broadcast.Manager) Option {
	return func(m *Manager) { m.broadcast = fn }
}

// NewManager returns a manager with the built-in channels.
func NewManager(opts ...Option) *Manager {
	m := &Manager{channels: map[string]Channel{}, creators: map[string]func(*Manager) (Channel, error){
		Mail:      func(m *Manager) (Channel, error) { return &MailChannel{Mail: m.mailManager}, nil },
		Database:  func(*Manager) (Channel, error) { return DatabaseChannel{}, nil },
		Broadcast: func(m *Manager) (Channel, error) { return &BroadcastChannel{manager: m}, nil },
	}}
	for _, o := range opts {
		o(m)
	}
	return m
}

func (m *Manager) mailManager() *mail.Manager {
	if m.mail != nil {
		if mm := m.mail(); mm != nil {
			return mm
		}
	}
	return mail.Default()
}

func (m *Manager) broadcastManager(ctx context.Context) *broadcast.Manager {
	if m.broadcast != nil {
		if bm := m.broadcast(); bm != nil {
			return bm
		}
	}
	return broadcast.From(ctx)
}

func (m *Manager) dispatcher(ctx context.Context) *events.Dispatcher {
	if m.events != nil {
		return m.events
	}
	return events.From(ctx)
}

// Extend registers ch as the channel name (the source framework's
// ChannelManager::extend), replacing a built-in one.
func (m *Manager) Extend(name string, ch Channel) *Manager {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.channels[name] = ch
	return m
}

// Channel returns the channel name.
func (m *Manager) Channel(name string) (Channel, error) {
	m.mu.RLock()
	ch, ok := m.channels[name]
	create := m.creators[name]
	m.mu.RUnlock()
	if ok {
		return ch, nil
	}
	if create == nil {
		return nil, fmt.Errorf("%w [%s]", ErrUnknownChannel, name)
	}
	ch, err := create(m)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if cur, ok := m.channels[name]; ok {
		return cur, nil
	}
	m.channels[name] = ch
	return ch, nil
}

// Locale returns a sender that sends in locale, before the notifiable's
// preferred locale (the source framework's Notification::locale).
func (m *Manager) Locale(locale string) *Sender { return &Sender{m: m, locale: locale} }

// SetLocale sets the default locale of every send ("" is none).
func (m *Manager) SetLocale(locale string) { m.locale = locale }

// Send sends n to notifiable (the source framework's send): queued when
// n is ShouldQueue, at once otherwise. notifiable is one notifiable or a
// []any of them (see SendAll for typed slices).
func (m *Manager) Send(ctx context.Context, notifiable any, n Notification) error {
	return m.Locale(m.locale).Send(ctx, notifiable, n)
}

// SendNow sends n to notifiable at once, even when it is ShouldQueue,
// on channels or else its Via channels (the source framework's
// sendNow).
func (m *Manager) SendNow(ctx context.Context, notifiable any, n Notification, channels ...string) error {
	return m.Locale(m.locale).SendNow(ctx, notifiable, n, channels...)
}

// Sender sends notifications in one locale.
type Sender struct {
	m      *Manager
	locale string
}

// Send sends n to notifiable, queued when n is ShouldQueue.
func (s *Sender) Send(ctx context.Context, notifiable any, n Notification) error {
	if s.m == nil {
		return ErrNoManager
	}
	if f := s.m.fake.Load(); f != nil {
		return f.record(ctx, notifiable, n, nil, s.locale)
	}
	if _, ok := n.(ShouldQueue); ok {
		return s.m.queue(ctx, notifiable, n, s.locale)
	}
	return s.sendNow(ctx, notifiable, n, nil, "")
}

// SendNow sends n to notifiable at once.
func (s *Sender) SendNow(ctx context.Context, notifiable any, n Notification, channels ...string) error {
	if s.m == nil {
		return ErrNoManager
	}
	if f := s.m.fake.Load(); f != nil {
		return f.record(ctx, notifiable, n, channels, s.locale)
	}
	return s.sendNow(ctx, notifiable, n, channels, "")
}

// notifiables returns the notifiables of a send (formatNotifiables).
func notifiables(v any) []any {
	switch x := v.(type) {
	case []any:
		return x
	case nil:
		return nil
	}
	return []any{v}
}

func (s *Sender) sendNow(ctx context.Context, notifiable any, n Notification, channels []string, id string) error {
	var errs []error
	for _, to := range notifiables(notifiable) {
		via := channels
		if len(via) == 0 {
			via = n.Via(ctx, to)
		}
		if len(via) == 0 {
			continue
		}
		locale := preferredLocale(n, s.locale, to)
		lctx := ctx
		if locale != "" {
			lctx = translation.WithLocale(ctx, locale)
		}
		nid := id
		if nid == "" {
			nid = str.UUIDFor(ctx).String()
		}
		for _, ch := range via {
			if _, anon := to.(*AnonymousNotifiable); anon && ch == Database {
				continue
			}
			if err := s.m.sendToNotifiable(lctx, Delivery{ID: nid, Notifiable: to, Notification: n, Channel: ch, Locale: locale, Queued: isQueued(n)}); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

func isQueued(n Notification) bool { _, ok := n.(ShouldQueue); return ok }

// preferredLocale is the notification's locale, else the sender's, else
// the notifiable's preferred one.
func preferredLocale(n Notification, sender string, to any) string {
	if l, ok := n.(Localized); ok && l.Locale() != "" {
		return l.Locale()
	}
	if sender != "" {
		return sender
	}
	if p, ok := to.(LocalePreferrer); ok {
		return p.PreferredLocale()
	}
	if p, ok := to.(mail.LocalePreferrer); ok {
		return p.PreferredLocale()
	}
	return ""
}

func (m *Manager) sendToNotifiable(ctx context.Context, d Delivery) error {
	ev := m.dispatcher(ctx)
	send, err := m.shouldSend(ctx, ev, d)
	if err != nil {
		return err
	}
	if !send {
		if ev != nil {
			return events.DispatchTo(ctx, ev, NotificationSkipped{d.Notifiable, d.Notification, d.Channel, d.ID})
		}
		return nil
	}
	ch, err := m.Channel(d.Channel)
	var res any
	if err == nil {
		res, err = ch.Send(ctx, d)
	}
	if err != nil {
		if ev != nil {
			err = errors.Join(err, events.DispatchTo(ctx, ev, NotificationFailed{d.Notifiable, d.Notification, d.Channel, d.ID, err}))
		}
		return err
	}
	if a, ok := d.Notification.(AfterSender); ok {
		a.AfterSending(ctx, d.Notifiable, d.Channel, res)
	}
	if ev != nil {
		return events.DispatchTo(ctx, ev, NotificationSent{d.Notifiable, d.Notification, d.Channel, d.ID, res})
	}
	return nil
}

// shouldSend asks the notification and then the NotificationSending
// listeners (shouldSendNotification).
func (m *Manager) shouldSend(ctx context.Context, ev *events.Dispatcher, d Delivery) (bool, error) {
	if s, ok := d.Notification.(Sendable); ok && !s.ShouldSend(ctx, d.Notifiable, d.Channel) {
		return false, nil
	}
	if ev == nil {
		return true, nil
	}
	ok, found, err := events.Until[bool](ctx, ev, NotificationSending{d.Notifiable, d.Notification, d.Channel, d.ID})
	if err != nil {
		return false, err
	}
	return !found || ok, nil
}

// SendAll sends n to each of notifiables with the default manager.
func SendAll[T any](ctx context.Context, notifiables []T, n Notification) error {
	m, err := defaultManager()
	if err != nil {
		return err
	}
	all := make([]any, len(notifiables))
	for i, v := range notifiables {
		all[i] = v
	}
	return m.Send(ctx, all, n)
}
