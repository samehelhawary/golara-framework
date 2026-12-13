package mercure

import (
	"context"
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
)

// Config is a Mercure connection.
type Config struct {
	// URL is the hub the application publishes to, such as
	// "https://example.com/.well-known/mercure".
	URL string
	// PublicURL is the hub as browsers reach it (URL by default).
	PublicURL string
	// JWT is a ready-made publisher token. When it is empty, the
	// publisher token is signed with JWTSecret.
	JWT string
	// JWTSecret is the HS256 key of the publisher token: the hub's
	// publisher key.
	JWTSecret string
	// PublisherClaims are the claims of the signed publisher token
	// ({"mercure": {"publish": ["*"]}} by default).
	PublisherClaims map[string]any
	// SubscriberJWTSecret is the HS256 key of the subscriber tokens the
	// channel authorization issues: the hub's subscriber key (JWTSecret
	// by default).
	SubscriberJWTSecret string
	// SubscriberTTL is how long a subscriber token is valid (1 hour by
	// default).
	SubscriberTTL time.Duration
	// TopicPrefix is put before a channel name to make its topic, such as
	// "https://example.com/" ("orders.1" becomes
	// "https://example.com/orders.1").
	TopicPrefix string
	// Retry is the reconnection delay sent with each update (none by
	// default).
	Retry time.Duration
	// Cookie configures the subscriber cookie.
	Cookie CookieConfig
	// Timeout bounds a publish request (10s by default).
	Timeout time.Duration
}

// CookieConfig is the subscriber cookie the channel authorization sets.
type CookieConfig struct {
	// Disabled stops the cookie: the token is only returned in the JSON
	// answer.
	Disabled bool
	// Name is the cookie name ("mercureAuthorization" by default, the
	// name the hub reads).
	Name string
	// Path is the cookie path (the public hub URL's path by default, so
	// the browser sends it to the hub only).
	Path string
	// Domain is the cookie domain, needed when the hub is on another
	// subdomain (".example.com").
	Domain string
	// Secure marks the cookie secure (by default, when the public hub
	// URL is https).
	Secure *bool
	// SameSite is the cookie's SameSite mode (Strict by default).
	SameSite http.SameSite
}

// DefaultCookieName is the cookie a Mercure hub reads the subscriber
// token from.
const DefaultCookieName = "mercureAuthorization"

// ConfigFromMap reads a broadcasting connection's settings: url,
// public_url, jwt, jwt_secret, publisher_claims, subscriber_jwt_secret,
// subscriber_ttl, topic_prefix, retry, timeout and cookie (name, path,
// domain, secure, same_site, disabled). Durations are seconds or a Go
// duration string ("1h"); retry is milliseconds or a duration string.
func ConfigFromMap(cfg map[string]any) (Config, error) {
	c := Config{
		URL:                 str(cfg["url"]),
		PublicURL:           str(cfg["public_url"]),
		JWT:                 str(cfg["jwt"]),
		JWTSecret:           str(cfg["jwt_secret"]),
		SubscriberJWTSecret: str(cfg["subscriber_jwt_secret"]),
		TopicPrefix:         str(cfg["topic_prefix"]),
	}
	if m, ok := cfg["publisher_claims"].(map[string]any); ok {
		c.PublisherClaims = m
	}
	var err error
	if c.Timeout, err = duration(cfg["timeout"], time.Second); err != nil {
		return c, fmt.Errorf("mercure: timeout: %w", err)
	}
	if c.SubscriberTTL, err = duration(cfg["subscriber_ttl"], time.Second); err != nil {
		return c, fmt.Errorf("mercure: subscriber_ttl: %w", err)
	}
	if c.Retry, err = duration(cfg["retry"], time.Millisecond); err != nil {
		return c, fmt.Errorf("mercure: retry: %w", err)
	}
	ck, _ := cfg["cookie"].(map[string]any)
	c.Cookie.Name = str(ck["name"])
	c.Cookie.Path = str(ck["path"])
	c.Cookie.Domain = str(ck["domain"])
	c.Cookie.Disabled, _ = ck["disabled"].(bool)
	if b, ok := ck["secure"].(bool); ok {
		c.Cookie.Secure = &b
	}
	switch strings.ToLower(str(ck["same_site"])) {
	case "":
	case "lax":
		c.Cookie.SameSite = http.SameSiteLaxMode
	case "strict":
		c.Cookie.SameSite = http.SameSiteStrictMode
	case "none":
		c.Cookie.SameSite = http.SameSiteNoneMode
	default:
		return c, fmt.Errorf("mercure: cookie same_site %q is not lax, strict or none", ck["same_site"])
	}
	return c, nil
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

// duration reads a number of units or a Go duration string.
func duration(v any, unit time.Duration) (time.Duration, error) {
	switch x := v.(type) {
	case nil:
		return 0, nil
	case int:
		return time.Duration(x) * unit, nil
	case int64:
		return time.Duration(x) * unit, nil
	case float64:
		return time.Duration(x * float64(unit)), nil
	case time.Duration:
		return x, nil
	case string:
		if x == "" {
			return 0, nil
		}
		if n, err := strconv.ParseFloat(x, 64); err == nil {
			return time.Duration(n * float64(unit)), nil
		}
		return time.ParseDuration(x)
	}
	return 0, fmt.Errorf("unsupported value %v", v)
}

// Option configures New.
type Option func(*Broadcaster)

// WithHTTPClient sets the client publish requests are sent with (a
// client with the configured timeout by default).
func WithHTTPClient(c *http.Client) Option { return func(b *Broadcaster) { b.http = c } }

// WithClock sets the clock subscriber tokens are dated with (time.Now by
// default), for tests.
func WithClock(now func() time.Time) Option { return func(b *Broadcaster) { b.now = now } }

// WithUpdateID sets a function that returns the ID of each update; the
// hub generates one when it is absent or returns "".
func WithUpdateID(fn func(event string, payload map[string]any) string) Option {
	return func(b *Broadcaster) { b.updateID = fn }
}

// Broadcaster publishes broadcasts to a Mercure hub and answers the
// channel authorization endpoint with subscriber tokens.
type Broadcaster struct {
	cfg       Config
	publisher string
	http      *http.Client
	now       func() time.Time
	updateID  func(event string, payload map[string]any) string
}

// ErrNoURL is returned without a hub URL.
var ErrNoURL = errors.New("mercure: a hub url is required")

// ErrNoCredentials is returned without a publisher token or key.
var ErrNoCredentials = errors.New("mercure: a jwt or a jwt_secret is required")

// ErrNoSubscriberKey is returned by the channel authorization when there
// is no key to sign subscriber tokens with.
var ErrNoSubscriberKey = errors.New("mercure: a subscriber_jwt_secret (or jwt_secret) is required to authorize channels")

// New returns a broadcaster for cfg. The publisher token is cfg.JWT, or
// signed once with cfg.JWTSecret.
func New(cfg Config, opts ...Option) (*Broadcaster, error) {
	if cfg.URL == "" {
		return nil, ErrNoURL
	}
	if cfg.PublicURL == "" {
		cfg.PublicURL = cfg.URL
	}
	if cfg.SubscriberJWTSecret == "" {
		cfg.SubscriberJWTSecret = cfg.JWTSecret
	}
	if cfg.SubscriberTTL <= 0 {
		cfg.SubscriberTTL = time.Hour
	}
	if cfg.Cookie.Name == "" {
		cfg.Cookie.Name = DefaultCookieName
	}
	pub, err := url.Parse(cfg.PublicURL)
	if err != nil {
		return nil, fmt.Errorf("mercure: public url: %w", err)
	}
	if cfg.Cookie.Path == "" {
		cfg.Cookie.Path = pub.Path
		if cfg.Cookie.Path == "" {
			cfg.Cookie.Path = "/"
		}
	}
	if cfg.Cookie.Secure == nil {
		secure := pub.Scheme == "https"
		cfg.Cookie.Secure = &secure
	}
	if cfg.Cookie.SameSite == 0 {
		cfg.Cookie.SameSite = http.SameSiteStrictMode
	}
	b := &Broadcaster{cfg: cfg, publisher: cfg.JWT, now: time.Now}
	if b.publisher == "" {
		if cfg.JWTSecret == "" {
			return nil, ErrNoCredentials
		}
		claims := cfg.PublisherClaims
		if claims == nil {
			claims = map[string]any{"mercure": map[string]any{"publish": []string{"*"}}}
		}
		if b.publisher, err = SignToken([]byte(cfg.JWTSecret), claims); err != nil {
			return nil, fmt.Errorf("mercure: publisher claims: %w", err)
		}
	}
	for _, o := range opts {
		o(b)
	}
	if b.http == nil {
		t := cfg.Timeout
		if t <= 0 {
			t = 10 * time.Second
		}
		b.http = &http.Client{Timeout: t}
	}
	return b, nil
}

// Register adds the "mercure" driver to a broadcast manager; opts apply
// to every connection it builds.
func Register(m *broadcast.Manager, opts ...Option) {
	m.Extend("mercure", func(_ *broadcast.Manager, _ string, cfg map[string]any) (broadcast.Broadcaster, error) {
		c, err := ConfigFromMap(cfg)
		if err != nil {
			return nil, err
		}
		return New(c, opts...)
	})
}

// Config returns the configuration, with its defaults filled in.
func (b *Broadcaster) Config() Config { return b.cfg }

// HubURL returns the hub URL browsers subscribe to.
func (b *Broadcaster) HubURL() string { return b.cfg.PublicURL }

// Topic returns the topic of a channel: the topic prefix and the channel
// name, prefix included ("private-orders.1").
func (b *Broadcaster) Topic(channel string) string { return b.cfg.TopicPrefix + channel }

// HubError is a hub's answer other than 2xx.
type HubError struct {
	// Status is the HTTP status code.
	Status int
	// Body is the start of the answer (at most 512 bytes).
	Body string
}

func (e *HubError) Error() string {
	msg := "mercure: hub answered " + strconv.Itoa(e.Status)
	if e.Body != "" {
		msg += ": " + e.Body
	}
	return msg
}

// message is the update data: the shape the redis driver publishes.
type message struct {
	Event  string `json:"event"`
	Data   any    `json:"data"`
	Socket any    `json:"socket"`
}

// Broadcast publishes the event as one update for the public channels
// and one private update for the private and presence channels. The data
// is {"event", "data", "socket"}, the update type is the event name.
func (b *Broadcaster) Broadcast(ctx context.Context, channels []string, event string, payload map[string]any) error {
	var data any = payload
	if len(payload) == 0 {
		data = []any{}
	}
	body, err := json.Marshal(message{Event: event, Data: data, Socket: payload["socket"]})
	if err != nil {
		return fmt.Errorf("mercure: encoding payload: %w", err)
	}
	var public, private []string
	for _, ch := range channels {
		if broadcast.IsGuardedChannel(ch) {
			private = append(private, b.Topic(ch))
		} else {
			public = append(public, b.Topic(ch))
		}
	}
	id := ""
	if b.updateID != nil {
		id = b.updateID(event, payload)
	}
	for _, u := range []struct {
		topics   []string
		private  bool
		idSuffix string
	}{{public, false, ""}, {private, true, "-private"}} {
		if len(u.topics) == 0 {
			continue
		}
		form := url.Values{"topic": u.topics, "data": {string(body)}, "type": {event}}
		if u.private {
			form.Set("private", "on")
		}
		if id != "" {
			// Two updates cannot share an ID.
			form.Set("id", id+u.idSuffix)
		}
		if b.cfg.Retry > 0 {
			form.Set("retry", strconv.FormatInt(b.cfg.Retry.Milliseconds(), 10))
		}
		if err := b.publish(ctx, form); err != nil {
			return err
		}
	}
	return nil
}

// Publish posts an update to the hub as it is (the form fields of the
// Mercure protocol), for updates a broadcast cannot express.
func (b *Broadcaster) Publish(ctx context.Context, form url.Values) error {
	return b.publish(ctx, form)
}

func (b *Broadcaster) publish(ctx context.Context, form url.Values) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.cfg.URL, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+b.publisher)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := b.http.Do(req)
	if err != nil {
		return &broadcast.Error{Message: "Mercure error: " + err.Error(), Err: err}
	}
	defer func() { _ = res.Body.Close() }()
	excerpt, _ := io.ReadAll(io.LimitReader(res.Body, 512))
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
	if res.StatusCode >= 200 && res.StatusCode < 300 {
		return nil
	}
	he := &HubError{Status: res.StatusCode, Body: strings.TrimSpace(string(excerpt))}
	return &broadcast.Error{Message: "Mercure error: " + strings.TrimPrefix(he.Error(), "mercure: "), Err: he}
}

var (
	_ broadcast.Broadcaster = (*Broadcaster)(nil)
	_ broadcast.Authorizer  = (*Broadcaster)(nil)
)
