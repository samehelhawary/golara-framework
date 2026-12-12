package broadcast

import "strings"

// Channel is a channel an event is broadcast on: the source framework's
// Channel, PrivateChannel, PresenceChannel and EncryptedPrivateChannel are
// all a name with a prefix ("private-", "presence-",
// "private-encrypted-").
type Channel struct {
	Name string
}

// String returns the channel name.
func (c Channel) String() string { return c.Name }

// HasBroadcastChannel is a model with its own channel: the source
// framework's HasBroadcastChannel contract. BroadcastChannel is the
// channel of this model ("App.Models.User.1"), BroadcastChannelRoute the
// pattern its authorization callback is registered under
// ("App.Models.User.{user}").
type HasBroadcastChannel interface {
	BroadcastChannel() string
	BroadcastChannelRoute() string
}

// Public returns a public channel, the source framework's new Channel.
func Public(name string) Channel { return Channel{Name: name} }

// Private returns a private channel ("private-" + name).
func Private(name string) Channel { return Channel{Name: "private-" + name} }

// Presence returns a presence channel ("presence-" + name).
func Presence(name string) Channel { return Channel{Name: "presence-" + name} }

// EncryptedPrivate returns an end-to-end encrypted private channel
// ("private-encrypted-" + name), supported by the Pusher protocol.
func EncryptedPrivate(name string) Channel { return Channel{Name: "private-encrypted-" + name} }

// PublicOf returns the public channel of a model.
func PublicOf(m HasBroadcastChannel) Channel { return Public(m.BroadcastChannel()) }

// PrivateOf returns the private channel of a model.
func PrivateOf(m HasBroadcastChannel) Channel { return Private(m.BroadcastChannel()) }

// EncryptedPrivateOf returns the encrypted private channel of a model.
func EncryptedPrivateOf(m HasBroadcastChannel) Channel {
	return EncryptedPrivate(m.BroadcastChannel())
}

// channelNames returns the names of channels, the source framework's
// formatChannels.
func channelNames(channels []Channel) []string {
	out := make([]string, len(channels))
	for i, c := range channels {
		out[i] = c.Name
	}
	return out
}

// IsGuardedChannel reports whether a channel needs authorization: it is
// private or presence (UsePusherChannelConventions::isGuardedChannel).
func IsGuardedChannel(channel string) bool {
	return strings.HasPrefix(channel, "private-") || strings.HasPrefix(channel, "presence-")
}

// NormalizeChannelName removes the first matching prefix of
// "private-encrypted-", "private-" and "presence-", giving the name the
// authorization callbacks are matched against
// (UsePusherChannelConventions::normalizeChannelName).
func NormalizeChannelName(channel string) string {
	for _, prefix := range []string{"private-encrypted-", "private-", "presence-"} {
		if rest, ok := strings.CutPrefix(channel, prefix); ok {
			return rest
		}
	}
	return channel
}
