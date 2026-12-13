// Package mercure provides the Mercure broadcaster for Golara: broadcasts
// are published to a Mercure hub over its HTTP protocol (no SDK), and
// browsers receive them with the standard EventSource API.
//
// Register adds the "mercure" driver to the broadcast manager:
//
//	mercure.Register(app.Broadcast())
//
// with a connection such as {"driver": "mercure", "url":
// "https://example.com/.well-known/mercure", "jwt_secret": "...",
// "topic_prefix": "https://example.com/"}.
//
// A channel's topic is the topic prefix followed by the channel name
// ("https://example.com/private-orders.1"). Each broadcast is an update
// whose type is the event name and whose data is the JSON
// {"event", "data", "socket"}, the shape the redis driver publishes;
// private and presence channels get private updates. Requests are
// authorized with a publisher JWT, either given (jwt) or signed with
// HS256 from jwt_secret.
//
// The channel authorization endpoint (/broadcasting/auth) answers a
// granted channel with a subscriber JWT for its topic, set as the
// mercureAuthorization cookie that the hub reads (EventSource with
// withCredentials) and returned in the JSON answer (Authorization).
// The cookie must be left out of cookie encryption.
//
// It is a separate Go module, so applications that do not use Mercure do
// not build it.
package mercure
