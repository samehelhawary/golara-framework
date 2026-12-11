package broadcast

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"

	goredis "github.com/redis/go-redis/v9"

	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/redis"
)

// Broadcaster sends events to channels: a connection's driver, the source
// framework's Broadcaster contract. payload is the event's data; its
// "socket" key holds the socket ID to exclude (nil for none), and each
// driver treats it as the source's driver does.
type Broadcaster interface {
	Broadcast(ctx context.Context, channels []string, event string, payload map[string]any) error
}

// Authorizer is a Broadcaster that answers the channel authorization
// endpoint (/broadcasting/auth): the source framework's auth and
// validAuthenticationResponse. channels holds the callbacks to verify
// the request against. The result is written as JSON (RawJSON as is,
// JSONP with its callback, nil as an empty response).
type Authorizer interface {
	Auth(c *http.Ctx, channels *Channels) (any, error)
}

// UserAuthenticator is a Broadcaster that signs the user data of the user
// authentication endpoint (/broadcasting/user-auth).
type UserAuthenticator interface {
	AuthenticateUser(c *http.Ctx, user map[string]any) (any, error)
}

// RawJSON is an auth response written as it is, with the JSON content
// type.
type RawJSON []byte

// JSONP is an auth response wrapped in a JSONP callback.
type JSONP struct {
	Callback string
	Data     any
}

// Error is a broadcasting failure, the source framework's
// BroadcastException.
type Error struct {
	Message string
	Err     error
}

func (e *Error) Error() string { return e.Message }

// Unwrap returns the cause.
func (e *Error) Unwrap() error { return e.Err }

// ChannelName returns the request's channel_name; ok is false when it is
// missing or not a string.
func ChannelName(c *http.Ctx) (name string, ok bool) {
	name, ok = c.Input("channel_name").(string)
	return name, ok
}

// SocketID returns the request's socket_id.
func SocketID(c *http.Ctx) string {
	s, _ := c.Input("socket_id").(string)
	return s
}

// AuthorizeGuarded is the authorization of the Pusher-convention drivers
// (pusher, reverb, redis, ably): a missing channel name, or a guarded
// channel without a user, is denied; otherwise the normalized name (the
// channel without its prefix) is verified and respond builds the
// response.
func AuthorizeGuarded(c *http.Ctx, channels *Channels, channel, name string, respond func(result any) (any, error)) (any, error) {
	if channel == "" {
		return nil, ErrAccessDenied
	}
	if IsGuardedChannel(channel) {
		u, err := channels.User(c, name)
		if err != nil {
			return nil, err
		}
		if u == nil {
			return nil, ErrAccessDenied
		}
	}
	return channels.Verify(c, name, respond)
}

// MarshalPayload encodes a payload as PHP's json_encode would shape it:
// an empty payload is "[]" (an empty PHP array).
func MarshalPayload(payload map[string]any) ([]byte, error) {
	if len(payload) == 0 {
		return []byte("[]"), nil
	}
	return json.Marshal(payload)
}

// payloadValue is the payload as a JSON value: an empty payload is an
// empty array, as in the source framework.
func payloadValue(payload map[string]any) any {
	if len(payload) == 0 {
		return []any{}
	}
	return payload
}

// RedisBroadcaster publishes events to Redis for Socket.IO-style servers
// (Laravel Echo Server and compatibles): the source framework's
// RedisBroadcaster. The message is {"event", "data", "socket"} published
// on every channel, prefixed with the connection's key prefix.
type RedisBroadcaster struct {
	redis      *redis.Manager
	connection string
	prefix     string
}

// NewRedisBroadcaster returns a Redis broadcaster on a connection of the
// manager ("" for the default); channel names get prefix.
func NewRedisBroadcaster(m *redis.Manager, connection, prefix string) *RedisBroadcaster {
	return &RedisBroadcaster{redis: m, connection: connection, prefix: prefix}
}

// broadcastMultipleChannelsScript publishes ARGV[1] on ARGV[2...], the
// source framework's Lua script.
const broadcastMultipleChannelsScript = `for i = 2, #ARGV do
  redis.call('publish', ARGV[i], ARGV[1])
end`

// redisMessage keeps the source framework's key order.
type redisMessage struct {
	Event  string `json:"event"`
	Data   any    `json:"data"`
	Socket any    `json:"socket"`
}

// Broadcast publishes the event. As in the source framework, the data
// keeps its "socket" key and the socket is repeated at the top level.
func (b *RedisBroadcaster) Broadcast(ctx context.Context, channels []string, event string, payload map[string]any) error {
	if len(channels) == 0 {
		return nil
	}
	conn, err := b.redis.Connection(connName(b.connection)...)
	if err != nil {
		return &Error{Message: fmt.Sprintf("Redis error: %s.", err), Err: err}
	}
	msg, err := json.Marshal(redisMessage{Event: event, Data: payloadValue(payload), Socket: payload["socket"]})
	if err != nil {
		return err
	}
	if conn.IsCluster() {
		for _, ch := range channels {
			if err := conn.Publish(ctx, b.prefix+ch, msg).Err(); err != nil {
				return &Error{Message: fmt.Sprintf("Redis error: %s.", err), Err: err}
			}
		}
		return nil
	}
	args := make([]any, 0, len(channels)+1)
	args = append(args, msg)
	for _, ch := range channels {
		args = append(args, b.prefix+ch)
	}
	if err := conn.Eval(ctx, broadcastMultipleChannelsScript, nil, args...).Err(); err != nil && !stderrors.Is(err, goredis.Nil) {
		return &Error{Message: fmt.Sprintf("Redis error: %s.", err), Err: err}
	}
	return nil
}

func connName(name string) []string {
	if name == "" {
		return nil
	}
	return []string{name}
}

// Auth authorizes the request: the channel name loses the key prefix and
// the Pusher prefixes, and the response is the JSON "true" for private
// channels or {"channel_data": {"user_id", "user_info"}} for presence
// ones (RedisBroadcaster::validAuthenticationResponse).
func (b *RedisBroadcaster) Auth(c *http.Ctx, channels *Channels) (any, error) {
	full, _ := ChannelName(c)
	stripped := full
	if b.prefix != "" {
		stripped = strings.ReplaceAll(full, b.prefix, "")
	}
	return AuthorizeGuarded(c, channels, full, NormalizeChannelName(stripped), func(result any) (any, error) {
		if v, ok := result.(bool); ok {
			out, err := json.Marshal(v)
			return RawJSON(out), err
		}
		user, err := channels.User(c, NormalizeChannelName(full))
		if err != nil {
			return nil, err
		}
		out, err := json.Marshal(map[string]any{"channel_data": map[string]any{
			"user_id":   IdentifierOf(user),
			"user_info": result,
		}})
		return RawJSON(out), err
	})
}

// LogBroadcaster writes events to a logger, the source framework's
// LogBroadcaster. It authorizes nothing.
type LogBroadcaster struct {
	logger *slog.Logger
}

// NewLogBroadcaster returns a broadcaster that logs to l (slog.Default
// when nil).
func NewLogBroadcaster(l *slog.Logger) *LogBroadcaster {
	if l == nil {
		l = slog.Default()
	}
	return &LogBroadcaster{logger: l}
}

// Broadcast logs "Broadcasting [event] on channels [a, b] with payload:"
// and the pretty-printed payload.
func (b *LogBroadcaster) Broadcast(ctx context.Context, channels []string, event string, payload map[string]any) error {
	var data []byte
	if len(payload) == 0 {
		data = []byte("[]")
	} else {
		var err error
		if data, err = json.MarshalIndent(payload, "", "    "); err != nil {
			return err
		}
	}
	b.logger.InfoContext(ctx, "Broadcasting ["+event+"] on channels ["+strings.Join(channels, ", ")+"] with payload:\n"+string(data))
	return nil
}

// Auth answers nothing, as the source framework's log driver.
func (b *LogBroadcaster) Auth(*http.Ctx, *Channels) (any, error) { return nil, nil }

// NullBroadcaster drops events, the source framework's NullBroadcaster.
type NullBroadcaster struct{}

// Broadcast does nothing.
func (NullBroadcaster) Broadcast(context.Context, []string, string, map[string]any) error {
	return nil
}

// Auth answers nothing.
func (NullBroadcaster) Auth(*http.Ctx, *Channels) (any, error) { return nil, nil }

// Message is one recorded broadcast.
type Message struct {
	Channels []string
	Event    string
	Payload  map[string]any
}

// Recorder is a Broadcaster that records what it is asked to broadcast,
// for tests (a Go addition, like the "memory" queue driver). It grants
// every channel the callbacks grant, answering with the callbacks'
// result.
type Recorder struct {
	mu   sync.Mutex
	msgs []Message
}

// NewRecorder returns an empty recorder.
func NewRecorder() *Recorder { return &Recorder{} }

// Broadcast records the message.
func (r *Recorder) Broadcast(_ context.Context, channels []string, event string, payload map[string]any) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.msgs = append(r.msgs, Message{Channels: slices.Clone(channels), Event: event, Payload: payload})
	return nil
}

// Auth verifies the channel with the Pusher conventions and answers the
// callback's result.
func (r *Recorder) Auth(c *http.Ctx, channels *Channels) (any, error) {
	name, ok := ChannelName(c)
	if !ok {
		return nil, ErrAccessDenied
	}
	return AuthorizeGuarded(c, channels, name, NormalizeChannelName(name), func(result any) (any, error) {
		return map[string]any{"result": result}, nil
	})
}

// Messages returns the recorded broadcasts.
func (r *Recorder) Messages() []Message {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.msgs)
}

// Reset forgets the recorded broadcasts.
func (r *Recorder) Reset() {
	r.mu.Lock()
	r.msgs = nil
	r.mu.Unlock()
}
