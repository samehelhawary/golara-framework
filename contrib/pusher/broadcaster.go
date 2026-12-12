package pusher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"

	"github.com/samehelhawary/golara-framework/broadcast"
	"github.com/samehelhawary/golara-framework/http"
)

// Broadcaster broadcasts through the Pusher Channels HTTP API and answers
// the channel authorization requests of Pusher clients (Laravel Echo): the
// source framework's PusherBroadcaster. Reverb speaks the same protocol.
type Broadcaster struct {
	client *Client
	jsonp  bool
}

// New returns a broadcaster over client.
func New(client *Client, opts ...Option) *Broadcaster {
	b := &Broadcaster{client: client}
	for _, opt := range opts {
		opt(b)
	}
	return b
}

// Option configures New.
type Option func(*Broadcaster)

// JSONP makes the auth endpoint answer JSONP requests (a "callback"
// query parameter), as pusher-php-server's does.
func JSONP() Option { return func(b *Broadcaster) { b.jsonp = true } }

// Client returns the API client.
func (b *Broadcaster) Client() *Client { return b.client }

// Register adds the "pusher" and "reverb" drivers to a broadcast manager,
// built from the connection's key, secret, app_id, options and jsonp
// settings.
func Register(m *broadcast.Manager) {
	f := func(_ *broadcast.Manager, _ string, cfg map[string]any) (broadcast.Broadcaster, error) {
		c, err := ConfigFromMap(cfg)
		if err != nil {
			return nil, err
		}
		client, err := NewClient(c)
		if err != nil {
			return nil, err
		}
		jsonp, _ := cfg["jsonp"].(bool)
		if jsonp {
			return New(client, JSONP()), nil
		}
		return New(client), nil
	}
	m.Extend("pusher", f).Extend("reverb", f)
}

// Broadcast triggers the event: the "socket" key of the payload becomes
// the excluded socket, channels go 100 at a time and encrypted channels
// one by one.
func (b *Broadcaster) Broadcast(ctx context.Context, channels []string, event string, payload map[string]any) error {
	payload = maps.Clone(payload)
	socket, _ := payload["socket"].(string)
	delete(payload, "socket")
	data, err := broadcast.MarshalPayload(payload)
	if err != nil {
		return fmt.Errorf("pusher: encoding payload: %w", err)
	}
	var plain, encrypted []string
	for _, ch := range channels {
		if isEncrypted(ch) {
			encrypted = append(encrypted, ch)
		} else {
			plain = append(plain, ch)
		}
	}
	var batches [][]string
	for len(plain) > 0 {
		n := min(100, len(plain))
		batches = append(batches, plain[:n])
		plain = plain[n:]
	}
	for _, ch := range encrypted {
		batches = append(batches, []string{ch})
	}
	for _, chs := range batches {
		if err := b.client.Trigger(ctx, chs, event, json.RawMessage(data), socket); err != nil {
			var api *APIError
			if errors.As(err, &api) {
				return &broadcast.Error{Message: "Pusher error: " + api.Body + ".", Err: err}
			}
			return err
		}
	}
	return nil
}

// Auth authorizes a channel subscription: private channels are signed,
// presence channels carry the member's identifier and the callback's
// result as user_info.
func (b *Broadcaster) Auth(c *http.Ctx, channels *broadcast.Channels) (any, error) {
	channel, ok := broadcast.ChannelName(c)
	if !ok {
		return nil, broadcast.ErrAccessDenied
	}
	name := broadcast.NormalizeChannelName(channel)
	return broadcast.AuthorizeGuarded(c, channels, channel, name, func(result any) (any, error) {
		socket := broadcast.SocketID(c)
		var (
			res map[string]any
			err error
		)
		if strings.HasPrefix(channel, "private") {
			res, err = b.client.AuthorizeChannel(channel, socket, "")
		} else {
			var user any
			if user, err = channels.User(c, name); err == nil {
				res, err = b.client.AuthorizePresenceChannel(channel, socket, broadcast.IdentifierOf(user), result)
			}
		}
		if err != nil {
			return nil, err
		}
		return b.respond(c, res), nil
	})
}

// respond answers JSON, or JSONP when allowed and asked for.
func (b *Broadcaster) respond(c *http.Ctx, res map[string]any) any {
	if cb, _ := c.Input("callback").(string); b.jsonp && cb != "" {
		return broadcast.JSONP{Callback: cb, Data: res}
	}
	return res
}

// AuthenticateUser signs the user data of the user authentication
// endpoint.
func (b *Broadcaster) AuthenticateUser(c *http.Ctx, user map[string]any) (any, error) {
	return b.client.AuthenticateUser(broadcast.SocketID(c), user)
}

var (
	_ broadcast.Broadcaster       = (*Broadcaster)(nil)
	_ broadcast.Authorizer        = (*Broadcaster)(nil)
	_ broadcast.UserAuthenticator = (*Broadcaster)(nil)
)
