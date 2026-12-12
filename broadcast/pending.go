package broadcast

import (
	"context"
	"slices"
	"sync/atomic"

	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/http"
)

var def atomic.Pointer[Manager]

// SetDefault makes m the default manager of the package functions; the
// application sets it at boot. It is process-wide: not for parallel
// tests.
func SetDefault(m *Manager) { def.Store(m) }

// Use is SetDefault.
//
// Deprecated: use SetDefault, as in log/slog. Use will be removed in 1.0.
func Use(m *Manager) { SetDefault(m) }

// Default returns the default manager, or nil.
func Default() *Manager { return def.Load() }

type managerKey struct{}

// WithManager returns ctx carrying m for the package functions and for
// broadcast jobs.
func WithManager(ctx context.Context, m *Manager) context.Context {
	return context.WithValue(ctx, managerKey{}, m)
}

// From returns the manager in ctx, else the default one.
func From(ctx context.Context) *Manager {
	if ctx != nil {
		if m, ok := ctx.Value(managerKey{}).(*Manager); ok && m != nil {
			return m
		}
	}
	return Default()
}

// SocketHeader is the request header carrying the client's socket ID.
const SocketHeader = "X-Socket-ID"

// Socket returns the socket ID of a request (the X-Socket-ID header), the
// source framework's Broadcast::socket.
func Socket(c *http.Ctx) string {
	if c == nil {
		return ""
	}
	return c.Header(SocketHeader)
}

// pending holds the dispatch-time options of the next broadcast event
// dispatched with a ctx: the source framework's PendingBroadcast calls
// (toOthers, via). The first broadcast event takes them.
type pending struct {
	socket      string
	connections []string
	taken       atomic.Bool
}

type pendingKey struct{}

func withPending(ctx context.Context, p *pending) context.Context {
	return context.WithValue(ctx, pendingKey{}, p)
}

// takePending returns the options in ctx, once.
func takePending(ctx context.Context) (p struct {
	socket      string
	connections []string
}) {
	if ctx == nil {
		return p
	}
	if pp, ok := ctx.Value(pendingKey{}).(*pending); ok && pp.taken.CompareAndSwap(false, true) {
		p.socket, p.connections = pp.socket, pp.connections
	}
	return p
}

// ToOthers returns ctx with which the next broadcast event dispatched is
// not sent to the current user's socket, the source framework's
// broadcast($event)->toOthers(). The socket is the X-Socket-ID header when
// ctx is the request's *http.Ctx, else the one set with WithSocket.
//
//	events.Dispatch(broadcast.ToOthers(c), OrderShipped{Order: o})
func ToOthers(ctx context.Context) context.Context {
	return withPending(ctx, &pending{socket: socketFrom(ctx)})
}

type socketKey struct{}

// WithSocket returns ctx carrying a socket ID for ToOthers, for contexts
// that are not the request's *http.Ctx.
func WithSocket(ctx context.Context, socket string) context.Context {
	return context.WithValue(ctx, socketKey{}, socket)
}

func socketFrom(ctx context.Context) string {
	if s, ok := ctx.Value(socketKey{}).(string); ok {
		return s
	}
	if c, ok := ctx.(*http.Ctx); ok {
		return Socket(c)
	}
	return ""
}

// PendingBroadcast dispatches an event with broadcast options, the source
// framework's PendingBroadcast (the broadcast() helper). Go has no
// destructor: call Send.
type PendingBroadcast struct {
	ctx         context.Context
	event       any
	connections []string
	toOthers    bool
}

// Event starts the broadcast of an event (the source framework's
// broadcast($event) and Broadcast::event).
func Event(ctx context.Context, event ShouldBroadcast) *PendingBroadcast {
	return &PendingBroadcast{ctx: ctx, event: event}
}

// Via broadcasts on these connections instead of the event's.
func (p *PendingBroadcast) Via(connections ...string) *PendingBroadcast {
	p.connections = slices.Clone(connections)
	return p
}

// ToOthers excludes the current user's socket.
func (p *PendingBroadcast) ToOthers() *PendingBroadcast {
	p.toOthers = true
	return p
}

// Send dispatches the event through the events dispatcher in ctx, which
// broadcasts it (and runs its listeners).
func (p *PendingBroadcast) Send() error {
	pp := &pending{connections: p.connections}
	if p.toOthers {
		pp.socket = socketFrom(p.ctx)
	}
	return events.From(p.ctx).Dispatch(withPending(p.ctx, pp), p.event)
}

// AnonymousEvent is a broadcast without an event type, the source
// framework's AnonymousEvent (Broadcast::on(...)->as(...)->with(...)->send()).
type AnonymousEvent struct {
	Channels []Channel      `json:"channels"`
	Name     string         `json:"name,omitempty"`
	Data     map[string]any `json:"data,omitempty"`
	// Connection is the connection set with Via.
	Connection string `json:"connection,omitempty"`
	Now        bool   `json:"now,omitempty"`
	others     bool
}

// On starts an anonymous broadcast on channels.
func On(channels ...Channel) *AnonymousEvent {
	return &AnonymousEvent{Channels: slices.Clone(channels)}
}

// OnPrivate starts an anonymous broadcast on a private channel.
func OnPrivate(name string) *AnonymousEvent { return On(Private(name)) }

// OnPresence starts an anonymous broadcast on a presence channel.
func OnPresence(name string) *AnonymousEvent { return On(Presence(name)) }

// Via sends on a connection other than the default.
func (e *AnonymousEvent) Via(connection string) *AnonymousEvent {
	e.Connection = connection
	return e
}

// As names the event ("AnonymousEvent" by default).
func (e *AnonymousEvent) As(name string) *AnonymousEvent {
	e.Name = name
	return e
}

// With sets the payload.
func (e *AnonymousEvent) With(payload map[string]any) *AnonymousEvent {
	e.Data = payload
	return e
}

// ToOthers excludes the current user's socket.
func (e *AnonymousEvent) ToOthers() *AnonymousEvent {
	e.others = true
	return e
}

// Send dispatches the broadcast through the events dispatcher in ctx: it
// is queued like any broadcast event.
func (e *AnonymousEvent) Send(ctx context.Context) error {
	p := Event(ctx, e)
	if e.Connection != "" {
		p.Via(e.Connection)
	}
	if e.others {
		p.ToOthers()
	}
	return p.Send()
}

// SendNow broadcasts at once instead of queueing.
func (e *AnonymousEvent) SendNow(ctx context.Context) error {
	e.Now = true
	return e.Send(ctx)
}

// BroadcastOn returns the channels.
func (e *AnonymousEvent) BroadcastOn() []Channel { return e.Channels }

// BroadcastAs returns the name, "AnonymousEvent" by default.
func (e *AnonymousEvent) BroadcastAs() string {
	if e.Name == "" {
		return "AnonymousEvent"
	}
	return e.Name
}

// BroadcastWith returns the payload (empty, not nil, by default).
func (e *AnonymousEvent) BroadcastWith() map[string]any {
	if e.Data == nil {
		return map[string]any{}
	}
	return e.Data
}

// ShouldBroadcastNow reports whether SendNow was used.
func (e *AnonymousEvent) ShouldBroadcastNow() bool { return e.Now }

// On starts an anonymous broadcast (the manager form of On).
func (m *Manager) On(channels ...Channel) *AnonymousEvent { return On(channels...) }

// Private starts an anonymous broadcast on a private channel.
func (m *Manager) Private(name string) *AnonymousEvent { return OnPrivate(name) }

// Presence starts an anonymous broadcast on a presence channel.
func (m *Manager) Presence(name string) *AnonymousEvent { return OnPresence(name) }

// Event starts the broadcast of an event (the manager form of Event).
func (m *Manager) Event(ctx context.Context, event ShouldBroadcast) *PendingBroadcast {
	return Event(ctx, event)
}
