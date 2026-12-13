# WebSocket server

The `contrib/wsserver` module is a WebSocket server that speaks the Pusher Channels protocol. Run it next to your application to carry [broadcast](broadcasting.md) events to browsers without a hosted service: the `pusher` broadcasting driver publishes to it over the Pusher HTTP API, and browsers connect with the standard Pusher JavaScript client (`pusher-js`) unchanged.

Use it when you want real-time updates on your own infrastructure: no account, no per-message pricing, events that do not leave your network. It supports public, private, presence and end-to-end encrypted channels, client events, and several processes behind a load balancer. For one-way updates to a page, [server-sent events](../basics/responses.md#server-sent-events) need no extra process at all.

## Quick start

Add the module and the Pusher-protocol driver:

```sh
go get github.com/samehelhawary/golara-framework/contrib/wsserver
go get github.com/samehelhawary/golara-framework/contrib/pusher
```

Register the `ws:start` command and the driver in the builder:

```go ignore
import (
	"github.com/samehelhawary/golara-framework/contrib/pusher"
	"github.com/samehelhawary/golara-framework/contrib/wsserver"
)

func App() *foundation.Builder {
	return foundation.Configure(foundation.UseBasePath(".")).
		WithCommands(wsserver.Command()).
		Booting(func(app *foundation.App) error {
			pusher.Register(app.Broadcast())
			return nil
		})
}
```

Point the `pusher` connection at the server in `.env`. The server reads the same credentials, so both sides agree:

```sh
BROADCAST_CONNECTION=pusher
PUSHER_APP_ID=1
PUSHER_APP_KEY=my-key
PUSHER_APP_SECRET=my-secret
PUSHER_HOST=127.0.0.1
PUSHER_PORT=8080
PUSHER_SCHEME=http
```

Start it:

```sh
go run ./cmd/app ws:start
```

It listens on `0.0.0.0:8080` until it receives Ctrl+C or SIGTERM. `--host` and `--port` change the address, and `--debug` logs every frame sent and received. `GET /up` answers 200 for health checks.

## Configuration

Without a `websockets` configuration section the server serves one application, configured by the environment:

| Variable | Meaning | Default |
|---|---|---|
| `WS_SERVER_HOST`, `WS_SERVER_PORT` | Where `ws:start` listens | `0.0.0.0`, `8080` |
| `WS_APP_ID`, `WS_APP_KEY`, `WS_APP_SECRET` | The application's credentials | Those of the broadcasting connection |
| `WS_ALLOWED_ORIGINS` | Comma-separated host patterns browsers may connect from, such as `example.com,*.example.com` | `*` |
| `WS_ENABLE_CLIENT_MESSAGES` | Allow `client-` events | `false` |
| `WS_MAX_CONNECTIONS` | Open connections at most; `0` is unlimited | `0` |
| `WS_MAX_MESSAGE_SIZE` | Largest client message and event data, in bytes | `10000` |
| `WS_PING_INTERVAL` | Seconds of silence before the server pings a client | `60` |
| `WS_ACTIVITY_TIMEOUT` | Seconds a client waits before pinging, and the server waits for a pong | `30` |
| `WS_SCALING_ENABLED`, `WS_SCALING_CHANNEL`, `WS_REDIS_CONNECTION` | [Scaling](#scaling-with-redis) | `false`, `golara-websockets`, `default` |

Without `WS_APP_KEY`, the credentials come from the default broadcasting connection, so the `PUSHER_APP_*` variables above are enough.

To serve several applications from one server, set a `websockets` section. Each application has its own credentials and limits; clients pick one by key, the HTTP API by ID:

```go
func Configure(b *foundation.Builder) *foundation.Builder {
	return b.WithConfig(func(r *config.Repository) error {
		return r.Set("websockets", map[string]any{
			"host": "0.0.0.0",
			"port": 8080,
			"apps": []any{
				map[string]any{
					"id": "1", "key": "shop-key", "secret": env.String("SHOP_WS_SECRET", ""),
					"allowed_origins":        []string{"shop.example.com"},
					"enable_client_messages": true,
					"max_connections":        10000,
					"ping_interval":          60, // seconds
					"activity_timeout":       30,
					"max_message_size":       10000,
				},
				map[string]any{"id": "2", "key": "admin-key", "secret": env.String("ADMIN_WS_SECRET", "")},
			},
			"scaling": map[string]any{"enabled": false, "connection": "default", "channel": "golara-websockets"},
		})
	})
}
```

### Running it from code

`wsserver.New` builds the server from a `wsserver.Config`, and `Run` serves until its context is done; `Handler` returns the `http.Handler` to mount in a server of your own:

```go ignore
srv, err := wsserver.New(wsserver.Config{
	Port: 8080,
	Apps: []wsserver.App{{ID: "1", Key: "my-key", Secret: "my-secret"}},
}, wsserver.WithLogger(logger))
if err != nil {
	return err
}
return srv.Run(ctx)
```

Options: `WithLogger`, `WithDebug` (log frames), `WithPubSub` (scaling), `WithSendBuffer` (messages queued per client, 256), `WithWriteTimeout` (10s), `WithShutdownTimeout` (10s). `srv.Stats()` counts connections and channels per application.

## The browser

Use `pusher-js` with the server's host and port, and the application's auth endpoint for private and presence channels ([Authorizing channels](broadcasting.md#authorizing-channels)):

```js
import Pusher from 'pusher-js';

const pusher = new Pusher(import.meta.env.VITE_PUSHER_APP_KEY, {
  wsHost: 'localhost',
  wsPort: 8080,
  wssPort: 443,
  forceTLS: false,          // true behind a TLS proxy
  enabledTransports: ['ws', 'wss'],
  cluster: '',              // unused, but required by some versions
  channelAuthorization: { endpoint: '/broadcasting/auth', transport: 'ajax' },
});

pusher.subscribe('private-orders.1').bind('order.shipped', (e) => console.log(e.status));
```

Clients that wrap `pusher-js` take the same options (`key`, `wsHost`, `wsPort`, `wssPort`, `forceTLS`, `enabledTransports`) with the `pusher` broadcaster.

## Channels

- **Public** channels need no authorization.
- **`private-`** channels need the `auth` signature that `/broadcasting/auth` returns: the server checks it with the application's secret.
- **`presence-`** channels are private channels whose signature also covers the member's `user_id` and `user_info`. The subscriber receives the current members, and the others hear `member_added` and `member_removed`. A user with several connections counts once.
- **`private-encrypted-`** channels are relayed as they are: the publisher encrypts with its master key and the browser decrypts, so the server never sees the content.

### Client events

With client messages enabled, a client may send events whose names start with `client-` on a private or presence channel it joined. They go to the other subscribers, not back to the sender; on a presence channel they carry the sender's `user_id`. Public channels, channels not joined and disabled applications answer with a `pusher:error` (code 4009).

## The HTTP API

The server implements the Pusher HTTP API under `/apps/{id}`, signed with the application's key and secret (`auth_key`, `auth_timestamp`, `auth_version`, `body_md5`, `auth_signature`); a bad signature answers 401.

| Request | Does |
|---|---|
| `POST /apps/{id}/events` | Publishes an event to up to 100 channels; `socket_id` leaves out one connection |
| `POST /apps/{id}/batch_events` | Publishes several events |
| `GET /apps/{id}/channels` | Lists occupied channels; `filter_by_prefix`, and `info=user_count` for presence channels |
| `GET /apps/{id}/channels/{name}` | `occupied`, with `info=user_count` or `subscription_count` |
| `GET /apps/{id}/channels/{name}/users` | The users of a presence channel |
| `POST /apps/{id}/users/{user}/terminate_connections` | Closes the connections of a signed-in user or presence member |

The `pusher` driver uses the first two, so `broadcast.ToOthers` excludes the sender as with a hosted service. Any Pusher server library works as well.

## Connections

The server pings a client that was silent for the ping interval and closes it with code 4201 when the pong does not come within the activity timeout. Each connection has a send buffer: a client that cannot keep up is disconnected with code 4200 and reconnects, rather than slowing down the broadcasts to everyone else. Messages over the size limit close the connection (code 1009). A connection from an origin that is not allowed, to an unknown key, or beyond the connection limit gets a `pusher:error` and is closed (4009, 4001, 4100).

On shutdown the server stops accepting connections and closes the open ones with code 4200, so clients reconnect at once, to another process or to this one when it is back.

## Scaling with Redis

Several processes can serve the same applications behind a load balancer. Set `WS_SCALING_ENABLED=true` (or `scaling.enabled`): each event published to one process, through the HTTP API or as a client event, is sent on a Redis channel and delivered by every process to its own clients. The Redis connection is one of the application's [Redis connections](../database/redis.md).

From code, pass `wsserver.WithPubSub(wsserver.RedisPubSub(conn, "golara-websockets"))`; when you mount `Handler` yourself instead of calling `Run`, also run `srv.Subscribe(ctx)`.

Presence members and the counts of the channels API stay per process: a presence channel lists the members connected to the process the client is on, and the channel and user counts are those of the process that answers the request. Route a presence channel's users to one process (sticky sessions by channel) when the member list must be complete.

## Behind a reverse proxy

Terminate TLS in the proxy and forward the WebSocket upgrade. For nginx:

```nginx
location /app/ {
    proxy_pass http://127.0.0.1:8080;
    proxy_http_version 1.1;
    proxy_set_header Upgrade $http_upgrade;
    proxy_set_header Connection "Upgrade";
    proxy_set_header Host $host;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_read_timeout 120s;
}

location /apps/ {
    proxy_pass http://127.0.0.1:8080;
}
```

Then the browser uses `wsHost: 'example.com'`, `wssPort: 443` and `forceTLS: true`. Keep `proxy_read_timeout` above the ping interval, or the proxy closes quiet connections. The HTTP API path is signed, so the proxy must not rewrite it.

## Production notes

- **Open files.** Each connection is a file descriptor. Raise the limit of the process (`ulimit -n`, or `LimitNOFILE=` in a systemd unit) above the connections you expect.
- **Supervision.** Run `ws:start` under a process supervisor that restarts it, as for queue workers, and send SIGTERM to stop it gracefully.
- **Timeouts.** Load balancers drop idle TCP connections; keep their idle timeout above `WS_PING_INTERVAL`.
- **Origins.** Set `WS_ALLOWED_ORIGINS` to your domains: `*` lets any site open connections to your server with your public key.

## Testing

`Handler` works with `net/http/httptest`, so a test can start a server in-process and connect to it with any WebSocket client:

```go ignore
srv, _ := wsserver.New(wsserver.Config{Apps: []wsserver.App{{ID: "1", Key: "key", Secret: "secret"}}})
ts := httptest.NewServer(srv.Handler())
defer ts.Close()
// Point the pusher connection at ts.URL and connect to ws://.../app/key.
```

To test the application's side without a server, use `broadcast.Recorder` ([Broadcasting](broadcasting.md#testing)).

API reference: [`contrib/wsserver`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/contrib/wsserver).
