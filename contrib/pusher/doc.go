// Package pusher provides the Pusher-protocol broadcaster for Golara: the
// source framework's PusherBroadcaster, used for Pusher Channels and for
// Reverb and other Pusher-compatible servers, with its own HTTP API client
// (no SDK).
//
// Register adds the "pusher" and "reverb" drivers to the broadcast
// manager:
//
//	pusher.Register(app.Broadcast())
//
// Connections take the source framework's settings: key, secret, app_id,
// options (host, port, scheme, useTLS, cluster, path,
// encryption_master_key_base64, timeout) and jsonp. Events go to the HTTP
// API signed as the Pusher protocol requires; private-encrypted- channels
// are end-to-end encrypted with the master key. Channel authorization and
// user authentication answer in the format Pusher clients (Laravel Echo)
// expect.
//
// It is a separate Go module, so applications that do not use it do not
// build it.
package pusher
