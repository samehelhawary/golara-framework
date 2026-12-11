package pusher

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/md5" //nolint:gosec // the Pusher protocol signs body_md5
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/nacl/secretbox"
)

// Config is a Pusher (or Reverb) application: the source framework's
// "key", "secret", "app_id" and "options" connection settings.
type Config struct {
	Key, Secret, AppID string
	// Host is the API host ("api-mt1.pusher.com" by default, or
	// "api-<cluster>.pusher.com"); a scheme prefix is dropped.
	Host    string
	Cluster string
	// Scheme and Port default to https and 443 (UseTLS), else http and
	// 80.
	Scheme string
	Port   int
	// UseTLS is true unless set otherwise (nil).
	UseTLS *bool
	// Path is put before /apps/<id>.
	Path string
	// EncryptionMasterKey is the 32-byte key of private-encrypted-
	// channels.
	EncryptionMasterKey []byte
	// Timeout bounds a request (30s by default).
	Timeout time.Duration
	// HTTPClient sends the requests (a client with Timeout by default).
	HTTPClient *http.Client
	// Now is the clock of the auth_timestamp (time.Now by default).
	Now func() time.Time
}

// ConfigFromMap reads a broadcasting connection's settings.
func ConfigFromMap(cfg map[string]any) (Config, error) {
	c := Config{Key: str(cfg["key"]), Secret: str(cfg["secret"]), AppID: str(cfg["app_id"])}
	opts, _ := cfg["options"].(map[string]any)
	c.Host = str(opts["host"])
	c.Cluster = str(opts["cluster"])
	c.Scheme = str(opts["scheme"])
	c.Path = str(opts["path"])
	if p, ok := num(opts["port"]); ok {
		c.Port = p
	}
	for _, k := range []string{"useTLS", "encrypted"} {
		if b, ok := opts[k].(bool); ok {
			c.UseTLS = &b
			break
		}
	}
	if t, ok := num(opts["timeout"]); ok {
		c.Timeout = time.Duration(t) * time.Second
	}
	if k := str(opts["encryption_master_key_base64"]); k != "" {
		key, err := base64.StdEncoding.DecodeString(k)
		if err != nil {
			return c, fmt.Errorf("pusher: encryption_master_key_base64: %w", err)
		}
		c.EncryptionMasterKey = key
	}
	return c, nil
}

func str(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return ""
}

func num(v any) (int, bool) {
	switch x := v.(type) {
	case int:
		return x, true
	case int64:
		return int(x), true
	case float64:
		return int(x), true
	case string:
		n, err := strconv.Atoi(x)
		return n, err == nil
	}
	return 0, false
}

// Client is a Pusher Channels HTTP API client: triggering events and
// signing channel authorizations, as the pusher-php-server library the
// source framework uses.
type Client struct {
	cfg     Config
	baseURL string
	http    *http.Client
	now     func() time.Time
}

// ErrConfig is returned for an incomplete application configuration.
var ErrConfig = errors.New("pusher: key, secret and app_id are required")

// NewClient returns a client for cfg.
func NewClient(cfg Config) (*Client, error) {
	if cfg.Key == "" || cfg.Secret == "" || cfg.AppID == "" {
		return nil, ErrConfig
	}
	if cfg.EncryptionMasterKey != nil && len(cfg.EncryptionMasterKey) != 32 {
		return nil, errors.New("pusher: the encryption master key must be 32 bytes")
	}
	useTLS := cfg.UseTLS == nil || *cfg.UseTLS
	scheme, port := cfg.Scheme, cfg.Port
	if scheme == "" {
		scheme = "http"
		if useTLS {
			scheme = "https"
		}
	}
	if port == 0 {
		port = 80
		if scheme == "https" {
			port = 443
		}
	}
	host := cfg.Host
	if host == "" {
		cluster := cfg.Cluster
		if cluster == "" {
			cluster = "mt1"
		}
		host = "api-" + cluster + ".pusher.com"
	}
	host = strings.TrimPrefix(strings.TrimPrefix(host, "https://"), "http://")
	cfg.Path = strings.TrimSuffix(cfg.Path, "/")
	hc := cfg.HTTPClient
	if hc == nil {
		timeout := cfg.Timeout
		if timeout == 0 {
			timeout = 30 * time.Second
		}
		hc = &http.Client{Timeout: timeout}
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	return &Client{cfg: cfg, baseURL: scheme + "://" + host + ":" + strconv.Itoa(port), http: hc, now: now}, nil
}

// Key returns the application key.
func (c *Client) Key() string { return c.cfg.Key }

// BaseURL returns the API scheme, host and port.
func (c *Client) BaseURL() string { return c.baseURL }

var (
	channelRe = regexp.MustCompile(`\A[-a-zA-Z0-9_=@,.;]+\z`)
	socketRe  = regexp.MustCompile(`\A\d+\.\d+\z`)
)

func validateChannel(ch string) error {
	if len(ch) > 200 || !channelRe.MatchString(ch) {
		return fmt.Errorf("pusher: invalid channel name %s", ch)
	}
	return nil
}

func validateSocket(socket string) error {
	if !socketRe.MatchString(socket) {
		return fmt.Errorf("pusher: invalid socket ID %s", socket)
	}
	return nil
}

// isEncrypted reports a private-encrypted- channel.
func isEncrypted(ch string) bool { return strings.HasPrefix(ch, "private-encrypted-") }

// APIError is a non-200 answer of the HTTP API: the library's
// ApiErrorException.
type APIError struct {
	Status int
	Body   string
}

func (e *APIError) Error() string { return e.Body }

// Event is one event of a batch.
type Event struct {
	Channel  string
	Name     string
	Data     any
	SocketID string
}

// Trigger sends an event to up to 100 channels. data that is a string or
// json.RawMessage is sent as it is, anything else is encoded as JSON;
// socketID, when not "", is excluded. An encrypted channel must be the
// only one.
func (c *Client) Trigger(ctx context.Context, channels []string, event string, data any, socketID string) error {
	if len(channels) > 100 {
		return errors.New("pusher: an event can be triggered on at most 100 channels")
	}
	for _, ch := range channels {
		if err := validateChannel(ch); err != nil {
			return err
		}
	}
	if socketID != "" {
		if err := validateSocket(socketID); err != nil {
			return err
		}
	}
	encoded, err := encodeData(data)
	if err != nil {
		return err
	}
	for _, ch := range channels {
		if !isEncrypted(ch) {
			continue
		}
		if len(channels) > 1 {
			return errors.New("pusher: you cannot trigger to multiple channels when using encrypted channels")
		}
		if encoded, err = c.encrypt(ch, encoded); err != nil {
			return err
		}
	}
	body := struct {
		Name     string   `json:"name"`
		Data     string   `json:"data"`
		Channels []string `json:"channels"`
		SocketID string   `json:"socket_id,omitempty"`
	}{event, encoded, channels, socketID}
	return c.post(ctx, "/events", body)
}

// TriggerBatch sends several events in one request.
func (c *Client) TriggerBatch(ctx context.Context, batch []Event) error {
	type item struct {
		Channel  string `json:"channel"`
		Name     string `json:"name"`
		Data     string `json:"data"`
		SocketID string `json:"socket_id,omitempty"`
	}
	items := make([]item, 0, len(batch))
	for _, e := range batch {
		if err := validateChannel(e.Channel); err != nil {
			return err
		}
		if e.SocketID != "" {
			if err := validateSocket(e.SocketID); err != nil {
				return err
			}
		}
		data, err := encodeData(e.Data)
		if err != nil {
			return err
		}
		if isEncrypted(e.Channel) {
			if data, err = c.encrypt(e.Channel, data); err != nil {
				return err
			}
		}
		items = append(items, item{e.Channel, e.Name, data, e.SocketID})
	}
	return c.post(ctx, "/batch_events", map[string]any{"batch": items})
}

func encodeData(data any) (string, error) {
	switch d := data.(type) {
	case string:
		return d, nil
	case json.RawMessage:
		return string(d), nil
	case []byte:
		return string(d), nil
	}
	b, err := marshal(data)
	if err != nil {
		return "", fmt.Errorf("pusher: encoding data: %w", err)
	}
	return string(b), nil
}

// marshal encodes JSON without HTML escaping.
func marshal(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// sharedSecret is the key of an encrypted channel: sha256 of the channel
// name and the master key.
func (c *Client) sharedSecret(channel string) (*[32]byte, error) {
	if c.cfg.EncryptionMasterKey == nil {
		return nil, errors.New("pusher: an encryption master key is required for encrypted channels")
	}
	sum := sha256.Sum256(append([]byte(channel), c.cfg.EncryptionMasterKey...))
	return &sum, nil
}

// encrypt seals data for an encrypted channel: {"nonce", "ciphertext"},
// both base64.
func (c *Client) encrypt(channel, data string) (string, error) {
	key, err := c.sharedSecret(channel)
	if err != nil {
		return "", err
	}
	var nonce [24]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return "", err
	}
	sealed := secretbox.Seal(nil, []byte(data), &nonce, key)
	b, err := marshal(map[string]string{
		"nonce":      base64.StdEncoding.EncodeToString(nonce[:]),
		"ciphertext": base64.StdEncoding.EncodeToString(sealed),
	})
	return string(b), err
}

// Decrypt opens an encrypted message, for tests and consumers.
func (c *Client) Decrypt(channel, message string) (string, error) {
	key, err := c.sharedSecret(channel)
	if err != nil {
		return "", err
	}
	var m struct{ Nonce, Ciphertext string }
	if err := json.Unmarshal([]byte(message), &m); err != nil {
		return "", err
	}
	n, err1 := base64.StdEncoding.DecodeString(m.Nonce)
	ct, err2 := base64.StdEncoding.DecodeString(m.Ciphertext)
	if err1 != nil || err2 != nil || len(n) != 24 {
		return "", errors.New("pusher: malformed encrypted message")
	}
	var nonce [24]byte
	copy(nonce[:], n)
	out, ok := secretbox.Open(nil, ct, &nonce, key)
	if !ok {
		return "", errors.New("pusher: decryption failed")
	}
	return string(out), nil
}

// post sends a signed request to /apps/<id><path>.
func (c *Client) post(ctx context.Context, path string, body any) error {
	b, err := marshal(body)
	if err != nil {
		return fmt.Errorf("pusher: encoding request: %w", err)
	}
	full := c.cfg.Path + "/apps/" + c.cfg.AppID + path
	sum := md5.Sum(b) //nolint:gosec // protocol
	query := SignQuery(c.cfg.Key, c.cfg.Secret, "POST", full, map[string]string{"body_md5": hex.EncodeToString(sum[:])}, c.now())
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+full+"?"+query, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Pusher-Library", "golara")
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	data, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	if res.StatusCode != http.StatusOK {
		return &APIError{Status: res.StatusCode, Body: string(data)}
	}
	return nil
}

// SignQuery returns the signed query string of an HTTP API request:
// auth_key, auth_timestamp, auth_version and params sorted by key, signed
// with HMAC-SHA256 of "METHOD\npath\nquery", then auth_signature.
func SignQuery(key, secret, method, path string, params map[string]string, now time.Time) string {
	all := map[string]string{
		"auth_key":       key,
		"auth_timestamp": strconv.FormatInt(now.Unix(), 10),
		"auth_version":   "1.0",
	}
	for k, v := range params {
		all[k] = v
	}
	keys := make([]string, 0, len(all))
	for k := range all {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = k + "=" + all[k]
	}
	q := strings.Join(parts, "&")
	sig := sign(secret, method+"\n"+path+"\n"+q)
	return q + "&auth_signature=" + url.QueryEscape(sig)
}

func sign(secret, s string) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(s))
	return hex.EncodeToString(m.Sum(nil))
}

// AuthorizeChannel signs a private channel subscription:
// {"auth": "key:signature"} plus "shared_secret" for an encrypted channel.
// customData, when not "", is signed too and returned as "channel_data".
func (c *Client) AuthorizeChannel(channel, socketID, customData string) (map[string]any, error) {
	if err := validateChannel(channel); err != nil {
		return nil, err
	}
	if err := validateSocket(socketID); err != nil {
		return nil, err
	}
	s := socketID + ":" + channel
	if customData != "" {
		s += ":" + customData
	}
	res := map[string]any{"auth": c.cfg.Key + ":" + sign(c.cfg.Secret, s)}
	if customData != "" {
		res["channel_data"] = customData
	}
	if isEncrypted(channel) {
		key, err := c.sharedSecret(channel)
		if err != nil {
			return nil, err
		}
		res["shared_secret"] = base64.StdEncoding.EncodeToString(key[:])
	}
	return res, nil
}

// AuthorizePresenceChannel signs a presence channel subscription with the
// member's channel_data {"user_id", "user_info"}; userInfo is left out
// when empty.
func (c *Client) AuthorizePresenceChannel(channel, socketID string, userID, userInfo any) (map[string]any, error) {
	data := presenceData{UserID: userID}
	if nonEmpty(userInfo) {
		data.UserInfo = userInfo
	}
	b, err := marshal(data)
	if err != nil {
		return nil, fmt.Errorf("pusher: encoding channel data: %w", err)
	}
	return c.AuthorizeChannel(channel, socketID, string(b))
}

type presenceData struct {
	UserID   any `json:"user_id"`
	UserInfo any `json:"user_info,omitempty"`
}

// nonEmpty is PHP's truthiness of the library's "if ($user_info)".
func nonEmpty(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != "" && x != "0"
	case map[string]any:
		return len(x) > 0
	case []any:
		return len(x) > 0
	}
	return true
}

// AuthenticateUser signs user data for user authentication: {"auth",
// "user_data"}. The data needs a non-empty string "id".
func (c *Client) AuthenticateUser(socketID string, user map[string]any) (map[string]any, error) {
	if err := validateSocket(socketID); err != nil {
		return nil, err
	}
	if id, ok := user["id"].(string); !ok || id == "" {
		return nil, errors.New("pusher: invalid user id")
	}
	b, err := marshal(user)
	if err != nil {
		return nil, fmt.Errorf("pusher: encoding user data: %w", err)
	}
	return map[string]any{
		"auth":      c.cfg.Key + ":" + sign(c.cfg.Secret, socketID+"::user::"+string(b)),
		"user_data": string(b),
	}, nil
}
