package ably

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/samehelhawary/golara-framework/broadcast"
	ghttp "github.com/samehelhawary/golara-framework/http"
)

// Config is an Ably application: the source framework's "key" setting and
// the Ably REST client options it passes along.
type Config struct {
	// Key is the API key, "<public>:<secret>".
	Key string
	// RestHost is the REST host ("rest.ably.io" by default, or
	// "<environment>-rest.ably.io").
	RestHost    string
	Environment string
	// TLS is true unless set otherwise (nil).
	TLS *bool
	// Port overrides the port (443 with TLS, else 80).
	Port int
	// Timeout bounds a request (10s by default).
	Timeout time.Duration
	// HTTPClient sends the requests.
	HTTPClient *http.Client
}

// ConfigFromMap reads a broadcasting connection's settings: key, and the
// Ably options restHost, environment, tls, port, tlsPort and
// httpRequestTimeout (milliseconds).
func ConfigFromMap(cfg map[string]any) Config {
	c := Config{}
	c.Key, _ = cfg["key"].(string)
	c.RestHost, _ = cfg["restHost"].(string)
	c.Environment, _ = cfg["environment"].(string)
	if b, ok := cfg["tls"].(bool); ok {
		c.TLS = &b
	}
	port := "port"
	if c.TLS == nil || *c.TLS {
		port = "tlsPort"
	}
	c.Port = num(cfg[port])
	if ms := num(cfg["httpRequestTimeout"]); ms > 0 {
		c.Timeout = time.Duration(ms) * time.Millisecond
	}
	return c
}

func num(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case int64:
		return int(x)
	case float64:
		return int(x)
	case string:
		n, _ := strconv.Atoi(x)
		return n
	}
	return 0
}

// Broadcaster publishes through the Ably REST API and answers the channel
// authorization requests of Ably's Laravel Echo client: the source
// framework's AblyBroadcaster.
type Broadcaster struct {
	key     string
	baseURL string
	http    *http.Client
}

// ErrNoKey is returned without an API key.
var ErrNoKey = errors.New("ably: a key \"<public>:<secret>\" is required")

// New returns a broadcaster for cfg.
func New(cfg Config) (*Broadcaster, error) {
	if !strings.Contains(cfg.Key, ":") {
		return nil, ErrNoKey
	}
	tls := cfg.TLS == nil || *cfg.TLS
	host := cfg.RestHost
	if host == "" {
		host = "rest.ably.io"
		if cfg.Environment != "" && cfg.Environment != "production" {
			host = cfg.Environment + "-rest.ably.io"
		}
	}
	scheme, port := "https", 443
	if !tls {
		scheme, port = "http", 80
	}
	if cfg.Port != 0 {
		port = cfg.Port
	}
	hc := cfg.HTTPClient
	if hc == nil {
		t := cfg.Timeout
		if t == 0 {
			t = 10 * time.Second
		}
		hc = &http.Client{Timeout: t}
	}
	return &Broadcaster{key: cfg.Key, baseURL: scheme + "://" + host + ":" + strconv.Itoa(port), http: hc}, nil
}

// Register adds the "ably" driver to a broadcast manager.
func Register(m *broadcast.Manager) {
	m.Extend("ably", func(_ *broadcast.Manager, _ string, cfg map[string]any) (broadcast.Broadcaster, error) {
		return New(ConfigFromMap(cfg))
	})
}

// BaseURL returns the REST scheme, host and port.
func (b *Broadcaster) BaseURL() string { return b.baseURL }

// publicToken is the key name, before the colon.
func (b *Broadcaster) publicToken() string { k, _, _ := strings.Cut(b.key, ":"); return k }

// privateToken is the key secret, after the colon.
func (b *Broadcaster) privateToken() string { _, s, _ := strings.Cut(b.key, ":"); return s }

// FormatChannel turns a channel name into Ably's: "private-x" is
// "private:x", "presence-x" is "presence:x", others are "public:x".
func FormatChannel(ch string) string {
	switch {
	case strings.HasPrefix(ch, "private-"):
		return "private:" + strings.TrimPrefix(ch, "private-")
	case strings.HasPrefix(ch, "presence-"):
		return "presence:" + strings.TrimPrefix(ch, "presence-")
	}
	return "public:" + ch
}

// NormalizeChannelName removes the private- or presence- prefix (Ably's
// own rule: private-encrypted- is a private channel named encrypted-...).
func NormalizeChannelName(ch string) string {
	if strings.HasPrefix(ch, "private-") {
		return strings.TrimPrefix(ch, "private-")
	}
	return strings.TrimPrefix(ch, "presence-")
}

// message is an Ably REST message: data is the JSON payload as a string.
type message struct {
	Name          string `json:"name"`
	Data          string `json:"data"`
	Encoding      string `json:"encoding"`
	ConnectionKey string `json:"connectionKey,omitempty"`
}

// Broadcast publishes the event on every channel; the payload, "socket"
// included, is the data and its socket the connectionKey.
func (b *Broadcaster) Broadcast(ctx context.Context, channels []string, event string, payload map[string]any) error {
	data, err := broadcast.MarshalPayload(payload)
	if err != nil {
		return fmt.Errorf("ably: encoding payload: %w", err)
	}
	socket, _ := payload["socket"].(string)
	body, err := json.Marshal(message{Name: event, Data: string(data), Encoding: "json", ConnectionKey: socket})
	if err != nil {
		return err
	}
	for _, ch := range channels {
		if err := b.publish(ctx, FormatChannel(ch), body); err != nil {
			return err
		}
	}
	return nil
}

func (b *Broadcaster) publish(ctx context.Context, channel string, body []byte) error {
	u := b.baseURL + "/channels/" + url.PathEscape(channel) + "/messages"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.SetBasicAuth(b.publicToken(), b.privateToken())
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	res, err := b.http.Do(req)
	if err != nil {
		return &broadcast.Error{Message: "Ably error: " + err.Error(), Err: err}
	}
	defer func() { _ = res.Body.Close() }()
	data, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	if res.StatusCode < 300 {
		return nil
	}
	var e struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	msg := strings.TrimSpace(string(data))
	if json.Unmarshal(data, &e) == nil && e.Error.Message != "" {
		msg = e.Error.Message
	}
	return &broadcast.Error{Message: "Ably error: " + msg, Err: fmt.Errorf("ably: status %d", res.StatusCode)}
}

// Signature is the HMAC-SHA256, with the key secret, of
// "socket:channel" and, for presence, ":" and the user data JSON.
func (b *Broadcaster) Signature(channel, socketID string, userData []byte) string {
	s := socketID + ":" + channel
	if userData != nil {
		s += ":" + string(userData)
	}
	m := hmac.New(sha256.New, []byte(b.privateToken()))
	m.Write([]byte(s))
	return hex.EncodeToString(m.Sum(nil))
}

// Auth authorizes a channel subscription: {"auth": "<public>:<signature>"}
// and, for presence channels, the signed "channel_data".
func (b *Broadcaster) Auth(c *ghttp.Ctx, channels *broadcast.Channels) (any, error) {
	channel, ok := broadcast.ChannelName(c)
	if !ok {
		return nil, broadcast.ErrAccessDenied
	}
	name := NormalizeChannelName(channel)
	return broadcast.AuthorizeGuarded(c, channels, channel, name, func(result any) (any, error) {
		socket := broadcast.SocketID(c)
		if strings.HasPrefix(channel, "private") {
			return map[string]any{"auth": b.publicToken() + ":" + b.Signature(channel, socket, nil)}, nil
		}
		user, err := channels.User(c, name)
		if err != nil {
			return nil, err
		}
		data, err := userData(broadcast.IdentifierOf(user), result)
		if err != nil {
			return nil, err
		}
		var signed []byte
		if string(data) != "[]" {
			signed = data
		}
		return map[string]any{
			"auth":         b.publicToken() + ":" + b.Signature(channel, socket, signed),
			"channel_data": string(data),
		}, nil
	})
}

// userData is the source's json_encode(array_filter(["user_id" =>
// (string) id, "user_info" => result])).
func userData(id, info any) ([]byte, error) {
	sid := fmt.Sprint(id)
	if id == nil {
		sid = ""
	}
	var parts []string
	if broadcast.Truthy(sid) {
		b, _ := json.Marshal(sid)
		parts = append(parts, `"user_id":`+string(b))
	}
	if broadcast.Truthy(info) {
		b, err := json.Marshal(info)
		if err != nil {
			return nil, fmt.Errorf("ably: encoding user info: %w", err)
		}
		parts = append(parts, `"user_info":`+string(b))
	}
	if len(parts) == 0 {
		return []byte("[]"), nil
	}
	return []byte("{" + strings.Join(parts, ",") + "}"), nil
}

var (
	_ broadcast.Broadcaster = (*Broadcaster)(nil)
	_ broadcast.Authorizer  = (*Broadcaster)(nil)
)
