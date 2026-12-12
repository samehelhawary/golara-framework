package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	"github.com/samehelhawary/golara-framework/bus"
	"github.com/samehelhawary/golara-framework/queue"
	"github.com/samehelhawary/golara-framework/support/str"
)

// QueuedJobName is the queue job name of queued notifications (the
// source framework's class name).
const QueuedJobName = `Illuminate\Notifications\SendQueuedNotifications`

func init() { queue.Register[SendQueuedNotifications](QueuedJobName) }

// ErrNotQueueable is returned when queuing a notification, or to a
// notifiable, whose type is not registered (see Register and
// RegisterNotifiable).
var ErrNotQueueable = errors.New("notify: the type is not registered for queueing (see notify.Register and notify.RegisterNotifiable)")

type registered struct {
	name   string
	encode func(v any) ([]byte, error)
	decode func(ctx context.Context, data []byte) (any, error)
	is     func(v any) bool
}

type registry struct {
	sync.RWMutex
	byName map[string]*registered
	list   []*registered
}

func (r *registry) add(t *registered, kind string) {
	r.Lock()
	defer r.Unlock()
	if _, dup := r.byName[t.name]; dup {
		panic("notify: " + kind + " " + t.name + " registered twice")
	}
	r.byName[t.name] = t
	r.list = append(r.list, t)
}

func (r *registry) of(v any) (*registered, bool) {
	r.RLock()
	defer r.RUnlock()
	for _, t := range r.list {
		if t.is(v) {
			return t, true
		}
	}
	return nil, false
}

func (r *registry) named(name string) (*registered, bool) {
	r.RLock()
	defer r.RUnlock()
	t, ok := r.byName[name]
	return t, ok
}

var (
	notificationTypes = &registry{byName: map[string]*registered{}}
	notifiableTypes   = &registry{byName: map[string]*registered{}}
)

// Register registers the notification type N under name so queued
// notifications of that type can be decoded by the worker; N is encoded
// with encoding/json, so the fields it sends from must be exported. Call
// it in an init function; registering a name twice panics.
func Register[N Notification](name string) {
	notificationTypes.add(&registered{
		name:   name,
		encode: func(v any) ([]byte, error) { return json.Marshal(v) },
		decode: func(_ context.Context, data []byte) (any, error) {
			var n N
			if err := json.Unmarshal(data, &n); err != nil {
				return nil, err
			}
			return n, nil
		},
		is: func(v any) bool { _, ok := v.(N); return ok },
	}, "notification")
}

// RegisterNotifiable registers the model type T (a model pointer, such
// as *User) as a notifiable of queued notifications: a T notifiable is
// stored as its model identifier (queue.Model, the source framework's
// SerializesModels) and loaded again by the worker, which needs
// queue.UseModels. The name is the type's queue class name.
func RegisterNotifiable[T any]() {
	notifiableTypes.add(&registered{
		name: typeName(*new(T)),
		encode: func(v any) ([]byte, error) {
			return json.Marshal(queue.Model(v.(T)))
		},
		decode: func(ctx context.Context, data []byte) (any, error) {
			var ref queue.ModelRef[T]
			if err := json.Unmarshal(data, &ref); err != nil {
				return nil, err
			}
			return ref.Get(ctx)
		},
		is: func(v any) bool { _, ok := v.(T); return ok },
	}, "notifiable")
}

// anonymousName is the type name stored for on-demand notifiables.
const anonymousName = `Illuminate\Notifications\AnonymousNotifiable`

// SendQueuedNotifications is the queue job that sends one queued
// notification to one notifiable on its channels (the source framework's
// SendQueuedNotifications). Its queue options are the notification's
// (queue.Configurable).
type SendQueuedNotifications struct {
	Notifiable   any
	Notification Notification
	Channels     []string
	// ID is the notification id every channel of the notifiable shares.
	ID     string
	Locale string
}

type typedValue struct {
	Type string          `json:"type"`
	Data json.RawMessage `json:"data"`
}

type queuedPayload struct {
	Notifiable   typedValue `json:"notifiables"`
	Notification typedValue `json:"notification"`
	Channels     []string   `json:"channels"`
	ID           string     `json:"id"`
	Locale       string     `json:"locale,omitempty"`
}

func encodeNotifiable(v any) (typedValue, error) {
	if a, ok := v.(*AnonymousNotifiable); ok {
		data, err := json.Marshal(a.routes)
		return typedValue{Type: anonymousName, Data: data}, err
	}
	t, ok := notifiableTypes.of(v)
	if !ok {
		return typedValue{}, fmt.Errorf("%w: notifiable %s", ErrNotQueueable, typeName(v))
	}
	data, err := t.encode(v)
	return typedValue{Type: t.name, Data: data}, err
}

func encodeNotification(n Notification) (typedValue, error) {
	t, ok := notificationTypes.of(n)
	if !ok {
		return typedValue{}, fmt.Errorf("%w: notification %s", ErrNotQueueable, typeName(n))
	}
	data, err := t.encode(n)
	return typedValue{Type: t.name, Data: data}, err
}

// MarshalJSON encodes the job with its registered types.
func (j SendQueuedNotifications) MarshalJSON() ([]byte, error) {
	to, err := encodeNotifiable(j.Notifiable)
	if err != nil {
		return nil, err
	}
	n, err := encodeNotification(j.Notification)
	if err != nil {
		return nil, err
	}
	return json.Marshal(queuedPayload{Notifiable: to, Notification: n, Channels: j.Channels, ID: j.ID, Locale: j.Locale})
}

// pendingJob holds a decoded job's notifiable payload: Handle loads it,
// where the ctx needed to load model notifiables is available.
type pendingJob struct{ payload queuedPayload }

// UnmarshalJSON keeps the payload; Handle decodes the notification and
// loads the notifiable.
func (j *SendQueuedNotifications) UnmarshalJSON(b []byte) error {
	var p queuedPayload
	if err := json.Unmarshal(b, &p); err != nil {
		return err
	}
	if _, ok := notificationTypes.named(p.Notification.Type); !ok {
		return fmt.Errorf("%w: notification %s", ErrNotQueueable, p.Notification.Type)
	}
	nt, _ := notificationTypes.named(p.Notification.Type)
	n, err := nt.decode(context.Background(), p.Notification.Data)
	if err != nil {
		return fmt.Errorf("notify: decode %s: %w", p.Notification.Type, err)
	}
	*j = SendQueuedNotifications{Notification: n.(Notification), Channels: p.Channels, ID: p.ID, Locale: p.Locale, Notifiable: &pendingJob{payload: p}}
	return nil
}

// resolveNotifiable loads the notifiable of a decoded job.
func (j SendQueuedNotifications) resolveNotifiable(ctx context.Context) (any, error) {
	pj, ok := j.Notifiable.(*pendingJob)
	if !ok {
		return j.Notifiable, nil
	}
	p := pj.payload.Notifiable
	if p.Type == anonymousName {
		a := &AnonymousNotifiable{routes: map[string]any{}}
		if err := json.Unmarshal(p.Data, &a.routes); err != nil {
			return nil, err
		}
		return a, nil
	}
	t, ok := notifiableTypes.named(p.Type)
	if !ok {
		return nil, fmt.Errorf("%w: notifiable %s", ErrNotQueueable, p.Type)
	}
	return t.decode(ctx, p.Data)
}

// ErrNoManager is returned when a queued notification runs without a
// default manager (see SetDefault).
var ErrNoManager = errors.New("notify: no notification manager (see notify.SetDefault)")

// Handle sends the notification (the source framework's
// SendQueuedNotifications::handle, which calls sendNow).
func (j SendQueuedNotifications) Handle(ctx context.Context) error {
	m := Default()
	if m == nil {
		return ErrNoManager
	}
	to, err := j.resolveNotifiable(ctx)
	if err != nil {
		return err
	}
	return m.Locale(j.Locale).sendNow(ctx, to, j.Notification, j.Channels, j.ID)
}

// Options are the notification's queue options.
func (j SendQueuedNotifications) Options() queue.Options {
	if c, ok := j.Notification.(queue.Configurable); ok {
		return c.Options()
	}
	return queue.Options{}
}

// DisplayName is the notification's type name (the source framework's
// displayName).
func (j SendQueuedNotifications) DisplayName() string {
	if t, ok := notificationTypes.of(j.Notification); ok {
		return t.name
	}
	return typeName(j.Notification)
}

// Failed calls the notification's Failed method, when it has one.
func (j SendQueuedNotifications) Failed(ctx context.Context, err error) {
	if f, ok := j.Notification.(queue.FailedHandler); ok {
		f.Failed(ctx, err)
	}
}

// queue dispatches one job per notifiable and channel (queueNotification).
func (m *Manager) queue(ctx context.Context, notifiable any, n Notification, locale string) error {
	d := m.bus
	if d == nil {
		d = bus.From(ctx)
	}
	if d == nil {
		return bus.ErrNoDispatcher
	}
	var errs []error
	for _, to := range notifiables(notifiable) {
		id := str.UUIDFor(ctx).String()
		for _, ch := range n.Via(ctx, to) {
			l := locale
			if lz, ok := n.(Localized); ok && lz.Locale() != "" {
				l = lz.Locale()
			}
			job := SendQueuedNotifications{Notifiable: to, Notification: n, Channels: []string{ch}, ID: id, Locale: l}
			if err := d.Dispatch(ctx, job, jobOptions(ctx, n, to, ch)...); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

// jobOptions are the per-channel connection, queue and delay, and the
// after-commit setting.
func jobOptions(ctx context.Context, n Notification, to any, channel string) []bus.Option {
	var opts []bus.Option
	if v, ok := n.(ViaConnections); ok {
		if c := v.ViaConnections()[channel]; c != "" {
			opts = append(opts, bus.OnConnection(c))
		}
	}
	if v, ok := n.(ViaQueues); ok {
		if q := v.ViaQueues()[channel]; q != "" {
			opts = append(opts, bus.OnQueue(q))
		}
	}
	if v, ok := n.(Delayer); ok {
		if dl := v.WithDelay(ctx, to, channel); dl > 0 {
			opts = append(opts, bus.Delay(dl))
		}
	}
	if _, ok := n.(queue.ShouldQueueAfterCommit); ok {
		if c, ok := n.(queue.Configurable); !ok || c.Options().AfterCommit == nil {
			opts = append(opts, bus.AfterCommit())
		}
	}
	return opts
}
