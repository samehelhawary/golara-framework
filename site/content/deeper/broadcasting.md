# Broadcasting

Broadcasting sends server-side events to the browser over WebSockets, so a page can update when something happens: an order ships, a message arrives. Golara implements the source framework's broadcasting protocol, so the Laravel Echo JavaScript client works unchanged.

## Configuration

`BROADCAST_CONNECTION` selects the driver:

| Driver | Sends to |
|---|---|
| `reverb`, `pusher` | A Pusher-protocol server (Reverb, Pusher Channels, Soketi) |
| `ably` | Ably |
| `redis` | Redis pub/sub, for Socket.IO-style servers |
| `log` | The log, for development |
| `null` | Nowhere |

`redis`, `log` and `null` are built in. The Pusher-protocol and Ably drivers live in separate modules, so applications that do not use them do not compile them; register the one you use at boot:

```go ignore
import "github.com/samehelhawary/golara-framework/contrib/pusher"

b.Booting(func(app *foundation.App) error {
	pusher.Register(app.Broadcast()) // adds the "pusher" and "reverb" drivers
	return nil
})
```

The `REVERB_*` and `PUSHER_*` variables configure them, as in the source framework.

## Broadcasting events

An event with a `BroadcastOn` method is broadcast when it is [dispatched](events.md):

```go group=bc
type OrderShipped struct {
	OrderID int64 `json:"order_id"`
	Status  string `json:"status"`
}

func (e OrderShipped) BroadcastOn() []broadcast.Channel {
	return []broadcast.Channel{broadcast.Private(fmt.Sprintf("orders.%d", e.OrderID))}
}

// BroadcastAs is optional: the event name the client listens for.
func (OrderShipped) BroadcastAs() string { return "order.shipped" }

func ship(c *http.Ctx) error {
	err := events.Dispatch(c, OrderShipped{OrderID: 1, Status: "shipped"})
	if err != nil {
		return err
	}
	return c.NoContent(204)
}
```

`golara make:event OrderShipped --broadcast` creates such an event; without `--broadcast` the generated event has no `BroadcastOn` method and is not broadcast.

The broadcast is queued as a job, so run a [queue worker](queues.md). The payload is the event's JSON encoding. Optional methods change the defaults:

- `BroadcastWith() map[string]any`: the payload;
- `BroadcastWhen() bool`: whether to broadcast at all;
- `ShouldBroadcastNow() bool`: send at once instead of queueing;
- `BroadcastQueue() string` and `BroadcastConnections() []string`.

To leave out the user who caused the event, dispatch with `broadcast.ToOthers(c)` as the context; Echo sends the socket ID in the `X-Socket-ID` header.

### Without an event type

```go
err := broadcast.OnPrivate("orders.1").As("status").With(map[string]any{"ok": true}).Send(ctx)
```

### Model events

A Strata model broadcasts its own `created`, `updated`, `deleted`, `trashed` and `restored` events when it has a `BroadcastOn` method (`strata.BroadcastsEvents`):

```go
type Post struct {
	strata.IDModel
	Title string
}

func (p *Post) BroadcastOn(event string) []string {
	if event == "deleted" {
		return nil // no channels: not broadcast
	}
	return []string{"private-" + strata.ModelChannel(p), "posts"}
}
```

Channel names are used as given, so a private channel needs its `private-` prefix; `strata.ModelChannel(p)` is the model's own channel, `Post.1`. The event is named `PostCreated`, `PostUpdated` and so on, and its payload is `{"model": ...}` with the model as its JSON. Optional methods change this: `BroadcastAs(event) string`, `BroadcastWith(event) map[string]any`, `BroadcastConnection() string`, `BroadcastQueue() string` and `BroadcastAfterCommit() bool`. A context from `strata.WithoutBroadcasting(ctx)` saves without broadcasting.

## Channels

- `broadcast.Public("news")`: anyone can listen.
- `broadcast.Private("orders.1")`: the user must be authorized.
- `broadcast.Presence("chat.1")`: authorized, and members see each other.

### Authorizing channels

Register the authorization callbacks with `WithBroadcasting`. It also adds the `/broadcasting/auth` route that Echo calls:

```go group=bc
type User struct {
	strata.IDModel
	Name string
}

func App() *foundation.Builder {
	return foundation.Configure(foundation.UseBasePath(".")).
		WithBroadcasting(func(m *broadcast.Manager) {
			m.Channel("orders.{order}", broadcast.For(func(ctx context.Context, u *User, p broadcast.Params) (any, error) {
				return u != nil && userOwnsOrder(u, p.String("order")), nil
			}))
			// Presence channels return the member data.
			m.Channel("chat.{room}", broadcast.For(func(ctx context.Context, u *User, p broadcast.Params) (any, error) {
				if u == nil {
					return false, nil
				}
				return map[string]any{"id": u.ID, "name": u.Name}, nil
			}))
		})
}

func userOwnsOrder(u *User, order string) bool { return order != "" }
```

The pattern is matched without the `private-` or `presence-` prefix. Return `false` (or `nil`) to deny. `golara make:channel OrderChannel` creates a type with a `Join` method for a channel.

## Client side

Install Echo and the Pusher client as for the source framework, and point it at your server:

```js
import Echo from 'laravel-echo';
import Pusher from 'pusher-js';
window.Pusher = Pusher;

window.Echo = new Echo({ broadcaster: 'reverb', key: import.meta.env.VITE_REVERB_APP_KEY, wsHost: 'localhost', wsPort: 8080, forceTLS: false });

Echo.private('orders.1').listen('.order.shipped', (e) => console.log(e.status));
```

## Testing

`broadcast.Recorder` records broadcasts instead of sending them; with `events.Fake`, assert that the event was dispatched.

The [live updates tutorial](../tutorials/live-updates.md) builds a page that updates over server-sent events, with an event that is also broadcast and an authorized private channel.

API reference: [`broadcast`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/broadcast).
