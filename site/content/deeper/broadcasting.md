# Broadcasting

Broadcasting sends server-side events to the browser over WebSockets (or server-sent events with Mercure), so a page can update when something happens: an order ships, a message arrives. Golara implements the source framework's broadcasting protocol, so the Laravel Echo JavaScript client works unchanged.

## Configuration

`BROADCAST_CONNECTION` selects the driver:

| Driver | Sends to |
|---|---|
| `reverb`, `pusher` | A Pusher-protocol server (Reverb, Pusher Channels, Soketi) |
| `ably` | Ably |
| `mercure` | A [Mercure](#mercure) hub, read with the browser's `EventSource` |
| `redis` | Redis pub/sub, for Socket.IO-style servers |
| `log` | The log, for development |
| `null` | Nowhere |

`redis`, `log` and `null` are built in. The Pusher-protocol, Ably and Mercure drivers live in separate modules, so applications that do not use them do not compile them; register the one you use at boot:

```go ignore
import "github.com/samehelhawary/golara-framework/contrib/pusher"

b.Booting(func(app *foundation.App) error {
	pusher.Register(app.Broadcast()) // adds the "pusher" and "reverb" drivers
	return nil
})
```

The `REVERB_*` and `PUSHER_*` variables configure them, as in the source framework.

To run your own Pusher-protocol server instead of a hosted service, use the [WebSocket server](websockets.md) of the `contrib/wsserver` module.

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

## Mercure

[Mercure](https://mercure.rocks) is a protocol for pushing updates to browsers over server-sent events: the application POSTs updates to a hub, and browsers read them with the standard `EventSource` API, so no client library is needed. The `mercure` driver, in the `contrib/mercure` module, publishes broadcasts to a hub and turns channel authorization into Mercure subscriber tokens.

### Setting up

Register the driver and leave its cookie out of cookie encryption, since the hub reads it:

```go ignore
import "github.com/samehelhawary/golara-framework/contrib/mercure"

foundation.Configure(foundation.UseBasePath(".")).
	WithMiddleware(func(m *foundation.Middleware) {
		m.EncryptCookies(mercure.DefaultCookieName) // the hub must read it as is
	}).
	WithBroadcasting(func(m *broadcast.Manager) { /* channel callbacks */ }).
	Booting(func(app *foundation.App) error {
		mercure.Register(app.Broadcast()) // adds the "mercure" driver
		return nil
	})
```

The default configuration has a `mercure` connection read from the environment:

```ini
BROADCAST_CONNECTION=mercure
MERCURE_URL=https://example.com/.well-known/mercure
MERCURE_JWT_SECRET=the-hub-publisher-key
MERCURE_TOPIC_PREFIX=https://example.com/
```

Optional: `MERCURE_PUBLIC_URL` (the hub as browsers reach it, when it differs), `MERCURE_SUBSCRIBER_JWT_SECRET` (the subscriber key, when it differs from the publisher key) and `MERCURE_JWT` (a ready-made publisher token instead of `MERCURE_JWT_SECRET`).

`MERCURE_JWT_SECRET` and `MERCURE_SUBSCRIBER_JWT_SECRET` are the hub's publisher and subscriber keys (the hub's `MERCURE_PUBLISHER_JWT_KEY` and `MERCURE_SUBSCRIBER_JWT_KEY`); tokens are signed with HS256.

All the connection settings:

| Key | Meaning |
|---|---|
| `url` | The hub the application publishes to (required) |
| `public_url` | The hub as browsers reach it (`url` by default) |
| `jwt` | A ready-made publisher token, sent as `Authorization: Bearer` |
| `jwt_secret` | The key the publisher token is signed with, when there is no `jwt` |
| `publisher_claims` | The publisher token's claims (`{"mercure": {"publish": ["*"]}}` by default) |
| `subscriber_jwt_secret` | The key of subscriber tokens (`jwt_secret` by default) |
| `subscriber_ttl` | How long a subscriber token lasts, seconds or `"1h"` (1 hour) |
| `topic_prefix` | Put before a channel name to make its topic |
| `retry` | The reconnection delay sent with updates, milliseconds |
| `timeout` | The publish request timeout, seconds (10) |
| `cookie` | `name` (`mercureAuthorization`), `path` (the public hub URL's path), `domain`, `secure` (when the public hub URL is https), `same_site` (`strict`), `disabled` |

`mercure.Register(m, mercure.WithHTTPClient(client))` sends the publish requests with your own HTTP client.

### What is published

A channel's topic is the topic prefix followed by the channel name: with the prefix `https://example.com/`, `broadcast.Private("orders.1")` is the topic `https://example.com/private-orders.1`. A broadcast is one update for its public channels and one private update (`private=on`) for its private and presence channels, so the hub delivers the latter only to authorized subscribers. The update's type is the event name, and its data is the same JSON the `redis` driver publishes:

```json
{"event": "order.shipped", "data": {"order_id": 1, "status": "shipped"}, "socket": null}
```

A hub cannot leave out the user who caused the event: `socket` carries the socket ID given to `broadcast.ToOthers`, for the client to compare with its own. Encrypted private channels are private updates without end-to-end encryption.

A hub answer other than 2xx is a `*broadcast.Error` wrapping a `*mercure.HubError` with the status and the start of the body.

### Subscribing from the browser

Public topics need no authorization:

```js
const hub = new URL('https://example.com/.well-known/mercure');
hub.searchParams.append('topic', 'https://example.com/news');

const events = new EventSource(hub);
events.addEventListener('order.shipped', (e) => {
	const message = JSON.parse(e.data);
	console.log(message.data.status);
});
```

Listen with `addEventListener` and the event name: updates have a type, so `onmessage` does not receive them.

### Private and presence channels

Channels are authorized with the same callbacks as with the other drivers (see [Authorizing channels](#authorizing-channels)). When a callback grants the channel, `/broadcasting/auth` answers with a subscriber token whose `mercure.subscribe` claim holds the channel's topic, and sets it as the `mercureAuthorization` cookie. The token keeps the topics of the request's earlier token for the same user (up to 32), so a page can authorize several channels one after the other. Presence channels put `{"user_id", "user_info"}` in the token's `mercure.payload` claim, which the hub shows in its subscription events.

Authorize first, then open the `EventSource` with `withCredentials`, so the browser sends the cookie to the hub:

```js
const res = await fetch('/broadcasting/auth', {
	method: 'POST',
	headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
	body: new URLSearchParams({ channel_name: 'private-orders.1' }),
});
const auth = await res.json(); // {token, hub, topics, granted, expires_at}

const url = new URL(auth.hub);
auth.topics.forEach((topic) => url.searchParams.append('topic', topic));

const events = new EventSource(url, { withCredentials: true });
events.addEventListener('order.shipped', (e) => console.log(JSON.parse(e.data).data));
```

The cookie reaches the hub when the hub is on the application's site (the same host, or a subdomain with `cookie.domain` set to the parent domain); configure the hub's CORS origins to allow the application. When it cannot, set `cookie.disabled` and pass `auth.token` to the hub yourself, for example in its `authorization` query parameter. Subscriber tokens expire after `subscriber_ttl`: authorize again before then.

A handler that has checked access itself can issue the token directly, and `Discover` adds the `Link` header Mercure clients use to find the hub:

```go ignore
func showOrder(c *http.Ctx) error {
	b, err := app.Broadcast().Connection("mercure")
	if err != nil {
		return err
	}
	hub := b.(*mercure.Broadcaster)
	if _, err := hub.Authorize(c, mercure.AuthorizeOptions{Subject: "42"}, "private-orders.1"); err != nil {
		return err
	}
	hub.Discover(c)
	return c.View(200, "orders.show", nil)
}
```

### Testing the hub connection

In application tests, use `broadcast.Recorder` (see [Testing](#testing)). To test against a fake hub, start an `httptest.Server` that records the form it receives and point the connection's `url` at it; `mercure.VerifyToken(key, token, &claims)` checks and decodes the publisher and subscriber tokens.

## Testing

`broadcast.Recorder` records broadcasts instead of sending them; with `events.Fake`, assert that the event was dispatched.

The [chat room tutorial](../tutorials/chat.md) tests broadcasting end to end, against the [WebSocket server](websockets.md) running inside the test. The [live updates tutorial](../tutorials/live-updates.md) builds a page that updates over server-sent events, with an event that is also broadcast and an authorized private channel.

API reference: [`broadcast`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/broadcast).
