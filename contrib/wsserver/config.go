package wsserver

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Defaults of an application's settings.
const (
	DefaultPingInterval    = 60 * time.Second
	DefaultActivityTimeout = 30 * time.Second
	DefaultMaxMessageSize  = 10_000
)

// Config is the server's configuration: where it listens, the
// applications it serves and how several processes share events.
type Config struct {
	// Host and Port are the address Run listens on (0.0.0.0:8080 by
	// default).
	Host string
	Port int
	// Apps are the applications clients connect to, by key, and the
	// HTTP API publishes to, by ID.
	Apps []App
	// Scaling shares events between server processes through Redis.
	Scaling Scaling
}

// Scaling configures the Redis pub/sub that carries events between
// server processes, and the Redis keys where they share presence
// members and channel counts.
type Scaling struct {
	// Enabled turns scaling on; the command then subscribes through the
	// application's Redis connection and keeps the shared state there
	// (RedisPresenceStore).
	Enabled bool
	// Connection is the Redis connection name ("default" when empty).
	Connection string
	// Channel is the Redis channel ("golara-websockets" when empty), also
	// the prefix of the shared state's keys.
	Channel string
}

// App is one application: its credentials and its limits.
type App struct {
	ID, Key, Secret string
	// AllowedOrigins are the host patterns (path.Match syntax, such as
	// "*.example.com") browsers may connect from; "*" allows any origin.
	// Empty means "*". A request without an Origin header is allowed.
	AllowedOrigins []string
	// MaxConnections caps the open connections; 0 is unlimited.
	MaxConnections int
	// EnableClientMessages lets clients send client- events on the
	// private and presence channels they joined.
	EnableClientMessages bool
	// PingInterval is how long a connection may stay silent before the
	// server sends pusher:ping (60s by default).
	PingInterval time.Duration
	// ActivityTimeout is sent to clients, which ping after that much
	// silence, and is how long the server waits for an answer to its own
	// ping before closing the connection (30s by default).
	ActivityTimeout time.Duration
	// MaxMessageSize is the largest message a client may send and the
	// largest event data the HTTP API accepts, in bytes (10000 by
	// default).
	MaxMessageSize int64
}

// withDefaults fills the zero settings.
func (a App) withDefaults() App {
	if len(a.AllowedOrigins) == 0 {
		a.AllowedOrigins = []string{"*"}
	}
	if a.PingInterval <= 0 {
		a.PingInterval = DefaultPingInterval
	}
	if a.ActivityTimeout <= 0 {
		a.ActivityTimeout = DefaultActivityTimeout
	}
	if a.MaxMessageSize <= 0 {
		a.MaxMessageSize = DefaultMaxMessageSize
	}
	return a
}

// ErrNoApps is returned by New for a configuration without applications.
var ErrNoApps = errors.New("wsserver: no application configured (an app needs an id, a key and a secret)")

// validate checks the applications: each needs credentials, and IDs and
// keys are unique.
func (c Config) validate() error {
	if len(c.Apps) == 0 {
		return ErrNoApps
	}
	ids, keys := map[string]bool{}, map[string]bool{}
	for i, a := range c.Apps {
		if a.ID == "" || a.Key == "" || a.Secret == "" {
			return fmt.Errorf("wsserver: app %d: id, key and secret are required", i)
		}
		if ids[a.ID] || keys[a.Key] {
			return fmt.Errorf("wsserver: app %d: duplicate id %q or key %q", i, a.ID, a.Key)
		}
		ids[a.ID], keys[a.Key] = true, true
	}
	return nil
}

// Addr returns Host:Port with the defaults applied.
func (c Config) Addr() string {
	host, port := c.Host, c.Port
	if host == "" {
		host = "0.0.0.0"
	}
	if port == 0 {
		port = 8080
	}
	return host + ":" + strconv.Itoa(port)
}

// ConfigFromMap reads a configuration section:
//
//	{"host": "0.0.0.0", "port": 8080,
//	 "apps": [{"id", "key", "secret", "allowed_origins", "max_connections",
//	           "enable_client_messages", "ping_interval", "activity_timeout",
//	           "max_message_size"}],
//	 "scaling": {"enabled", "connection", "channel"}}
//
// Intervals are in seconds; allowed_origins is a list or a
// comma-separated string.
func ConfigFromMap(m map[string]any) (Config, error) {
	c := Config{Host: str(m["host"])}
	if p, ok := num(m["port"]); ok {
		c.Port = p
	}
	apps, _ := m["apps"].([]any)
	if typed, ok := m["apps"].([]map[string]any); ok {
		for _, a := range typed {
			apps = append(apps, a)
		}
	}
	for i, raw := range apps {
		am, ok := raw.(map[string]any)
		if !ok {
			return c, fmt.Errorf("wsserver: apps[%d] is not a map", i)
		}
		c.Apps = append(c.Apps, appFromMap(am))
	}
	if s, ok := m["scaling"].(map[string]any); ok {
		c.Scaling = Scaling{Enabled: boolean(s["enabled"]), Connection: str(s["connection"]), Channel: str(s["channel"])}
	}
	return c, nil
}

func appFromMap(m map[string]any) App {
	a := App{
		ID:                   str(m["id"]),
		Key:                  str(m["key"]),
		Secret:               str(m["secret"]),
		AllowedOrigins:       list(m["allowed_origins"]),
		EnableClientMessages: boolean(m["enable_client_messages"]),
	}
	if n, ok := num(m["max_connections"]); ok {
		a.MaxConnections = n
	}
	if n, ok := num(m["ping_interval"]); ok {
		a.PingInterval = time.Duration(n) * time.Second
	}
	if n, ok := num(m["activity_timeout"]); ok {
		a.ActivityTimeout = time.Duration(n) * time.Second
	}
	if n, ok := num(m["max_message_size"]); ok {
		a.MaxMessageSize = int64(n)
	}
	return a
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
		n, err := strconv.Atoi(strings.TrimSpace(x))
		return n, err == nil
	}
	return 0, false
}

func boolean(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		b, _ := strconv.ParseBool(x)
		return b
	case int:
		return x != 0
	}
	return false
}

// list reads a list of strings or a comma-separated string.
func list(v any) []string {
	var out []string
	switch x := v.(type) {
	case string:
		for _, s := range strings.Split(x, ",") {
			if s = strings.TrimSpace(s); s != "" {
				out = append(out, s)
			}
		}
	case []string:
		out = append(out, x...)
	case []any:
		for _, s := range x {
			if s := str(s); s != "" {
				out = append(out, s)
			}
		}
	}
	return out
}
