package notify

import (
	"context"
	"errors"
	"fmt"
	"maps"

	"github.com/samehelhawary/golara-framework/broadcast"
	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/queue"
)

// BroadcastNotification is a notification sent on the broadcast channel
// (the source framework's toBroadcast); without it ToArray gives the
// data.
type BroadcastNotification interface {
	ToBroadcast(ctx context.Context, notifiable any) (*BroadcastMessage, error)
}

// BroadcastMessage is the data of a broadcast notification and the queue
// it is broadcast from (the source framework's BroadcastMessage).
type BroadcastMessage struct {
	Data       map[string]any
	Connection string
	Queue      string
}

// NewBroadcast returns a broadcast message with data.
func NewBroadcast(data map[string]any) *BroadcastMessage { return &BroadcastMessage{Data: data} }

// OnConnection sets the queue connection of the broadcast.
func (m *BroadcastMessage) OnConnection(c string) *BroadcastMessage { m.Connection = c; return m }

// OnQueue sets the queue of the broadcast.
func (m *BroadcastMessage) OnQueue(q string) *BroadcastMessage { m.Queue = q; return m }

// The optional methods of a notification that shape its broadcast (the
// source framework's methods of the same names on the notification).
type (
	// BroadcastChanneler gives the channels (broadcastOn).
	BroadcastChanneler interface{ BroadcastOn() []broadcast.Channel }
	// BroadcastTyper gives the "type" of the payload (broadcastType);
	// TypeName by default.
	BroadcastTyper interface{ BroadcastType() string }
	// BroadcastNamer gives the event name (broadcastAs);
	// BroadcastNotificationCreatedName by default.
	BroadcastNamer interface{ BroadcastAs() string }
	// BroadcastPayloader gives the whole payload (broadcastWith).
	BroadcastPayloader interface{ BroadcastWith() map[string]any }
)

// BroadcastReceiver is a notifiable that names its broadcast channels
// (the source framework's receivesBroadcastNotificationsOn); each name
// becomes a private channel.
type BroadcastReceiver interface {
	ReceivesBroadcastNotificationsOn(n Notification) []string
}

// BroadcastNotificationCreatedName is the event name of broadcast
// notifications (the source framework's class name, its broadcastAs).
const BroadcastNotificationCreatedName = `Illuminate\Notifications\Events\BroadcastNotificationCreated`

// BroadcastNotificationCreated is the event the broadcast channel
// dispatches (the source framework's BroadcastNotificationCreated); it
// is broadcast through the events dispatcher's broadcast hook.
type BroadcastNotificationCreated struct {
	Notifiable   any
	Notification Notification
	Data         map[string]any
	// ID is the notification's id.
	ID string

	ctx        context.Context
	connection string
	queue      string
}

// BroadcastOn is the notification's channels, else the anonymous
// notifiable's broadcast route, else the notifiable's private channels.
func (e BroadcastNotificationCreated) BroadcastOn() []broadcast.Channel {
	if a, ok := e.Notifiable.(*AnonymousNotifiable); ok {
		if chs := channelsOf(a.routes[Broadcast]); len(chs) > 0 {
			return chs
		}
	}
	if c, ok := e.Notification.(BroadcastChanneler); ok {
		if chs := c.BroadcastOn(); len(chs) > 0 {
			return chs
		}
	}
	if r, ok := e.Notifiable.(BroadcastReceiver); ok {
		names := r.ReceivesBroadcastNotificationsOn(e.Notification)
		out := make([]broadcast.Channel, len(names))
		for i, n := range names {
			out[i] = broadcast.Private(n)
		}
		return out
	}
	if r, ok := e.Notifiable.(Router); ok {
		ctx := e.ctx
		if ctx == nil {
			ctx = context.Background()
		}
		if chs := channelsOf(r.RouteNotificationFor(ctx, Broadcast, e.Notification)); len(chs) > 0 {
			return chs
		}
	}
	if m, ok := e.Notifiable.(broadcast.HasBroadcastChannel); ok {
		return []broadcast.Channel{broadcast.PrivateOf(m)}
	}
	return nil
}

// channelsOf converts a broadcast route: channel names become private
// channels.
func channelsOf(route any) []broadcast.Channel {
	switch r := route.(type) {
	case broadcast.Channel:
		return []broadcast.Channel{r}
	case []broadcast.Channel:
		return r
	case string:
		return []broadcast.Channel{broadcast.Private(r)}
	case []string:
		out := make([]broadcast.Channel, len(r))
		for i, n := range r {
			out[i] = broadcast.Private(n)
		}
		return out
	case []any:
		var out []broadcast.Channel
		for _, v := range r {
			out = append(out, channelsOf(v)...)
		}
		return out
	}
	return nil
}

// BroadcastWith is the data plus the notification's id and type.
func (e BroadcastNotificationCreated) BroadcastWith() map[string]any {
	if p, ok := e.Notification.(BroadcastPayloader); ok {
		return p.BroadcastWith()
	}
	out := maps.Clone(e.Data)
	if out == nil {
		out = map[string]any{}
	}
	out["id"] = e.ID
	out["type"] = e.BroadcastType()
	return out
}

// BroadcastType is the "type" of the payload.
func (e BroadcastNotificationCreated) BroadcastType() string {
	if t, ok := e.Notification.(BroadcastTyper); ok {
		return t.BroadcastType()
	}
	return typeName(e.Notification)
}

// BroadcastAs is the event name.
func (e BroadcastNotificationCreated) BroadcastAs() string {
	if n, ok := e.Notification.(BroadcastNamer); ok {
		return n.BroadcastAs()
	}
	return BroadcastNotificationCreatedName
}

// Options are the broadcast job's connection and queue (the message's
// onConnection and onQueue).
func (e BroadcastNotificationCreated) Options() queue.Options {
	return queue.Options{Connection: e.connection, Queue: e.queue}
}

// errNoBroadcaster is returned by the broadcast channel with neither an
// events dispatcher nor a broadcast manager.
var errNoBroadcaster = errors.New("notify: no events dispatcher or broadcast manager for the broadcast channel")

// BroadcastChannel broadcasts notifications (the source framework's
// BroadcastChannel).
type BroadcastChannel struct{ manager *Manager }

// Send dispatches BroadcastNotificationCreated on the manager's events
// dispatcher, whose broadcast hook (broadcast.Install) broadcasts it, as
// the source framework's channel does; a manager without its own events
// dispatcher queues it on the broadcast manager directly.
func (c *BroadcastChannel) Send(ctx context.Context, d Delivery) (any, error) {
	ev := BroadcastNotificationCreated{Notifiable: d.Notifiable, Notification: d.Notification, ID: d.ID, ctx: ctx}
	switch n := d.Notification.(type) {
	case BroadcastNotification:
		msg, err := n.ToBroadcast(ctx, d.Notifiable)
		if err != nil {
			return nil, err
		}
		if msg != nil {
			ev.Data, ev.connection, ev.queue = msg.Data, msg.Connection, msg.Queue
		}
	case ArrayNotification:
		data, err := n.ToArray(ctx, d.Notifiable)
		if err != nil {
			return nil, err
		}
		ev.Data = data
	default:
		return nil, fmt.Errorf("%w: %s is missing ToBroadcast / ToArray", ErrMissingMethod, typeName(d.Notification))
	}
	var m *Manager
	if c != nil {
		m = c.manager
	}
	if m != nil && m.events != nil {
		return ev, events.DispatchTo(ctx, m.events, ev)
	}
	var bm *broadcast.Manager
	if m != nil {
		bm = m.broadcastManager(ctx)
	} else {
		bm = broadcast.From(ctx)
	}
	if bm == nil {
		return nil, errNoBroadcaster
	}
	return ev, bm.Queue(ctx, ev)
}
