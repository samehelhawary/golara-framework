// Package ably provides the Ably broadcaster for Golara: the source
// framework's AblyBroadcaster, over Ably's REST API (no SDK).
//
// Register adds the "ably" driver to the broadcast manager:
//
//	ably.Register(app.Broadcast())
//
// with a connection such as {"driver": "ably", "key": env ABLY_KEY}.
// Broadcasts are published as JSON messages on "public:", "private:" and
// "presence:" channels; channel authorization answers the
// "<key name>:<signature>" tokens Ably's Laravel Echo client expects.
//
// It is a separate Go module, so applications that do not use Ably do not
// build it.
package ably
