// Package wsserver is a WebSocket server speaking the Pusher Channels
// protocol (version 7), the counterpart of the source framework's
// first-party WebSocket server: an application runs its own real-time
// server instead of a hosted service, and browsers keep using the
// standard Pusher-protocol JavaScript clients.
//
// It serves:
//
//   - the WebSocket endpoint /app/{key}: public, private-, presence- and
//     private-encrypted- channels (the server relays encrypted events
//     without reading them), client- events when the application enables
//     them, pings, and user sign-in;
//   - the Pusher HTTP API under /apps/{id}: events, batch_events, channels,
//     channel, users and terminate_connections, signed as the protocol
//     requires, so the pusher broadcasting driver (contrib/pusher)
//     publishes to it;
//   - GET /up, a health check.
//
// Run it from the console with the ws:start command (Command), or
// programmatically:
//
//	srv, err := wsserver.New(wsserver.Config{Apps: []wsserver.App{{ID: "1", Key: "key", Secret: "secret"}}})
//	...
//	err = srv.Run(ctx) // or mount srv.Handler()
//
// Several processes share events through a PubSub (RedisPubSub), and
// the presence members and the channel counts of the HTTP API through a
// PresenceStore (RedisPresenceStore), where each process keeps a
// heartbeat so that the members of a process that died are removed.
//
// It is a separate Go module, so applications that do not use it do not
// build it.
package wsserver
