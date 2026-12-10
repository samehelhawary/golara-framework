package redis

import (
	"fmt"
	"maps"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/samehelhawary/golara-framework/config"
)

// Config is the database.redis configuration.
type Config struct {
	// Client is the source framework's client name (phpredis, predis);
	// the Go client is always go-redis, so it is informational.
	Client string
	// Options are the options shared by every connection (the "options"
	// key); a connection's own options win.
	Options map[string]any
	// Connections are keyed by name; "clusters" and "options" are not
	// connections.
	Connections map[string]ConnectionConfig
}

// ConnectionConfig is the resolved configuration of one connection.
type ConnectionConfig struct {
	Name     string
	Scheme   string // tcp (default) or tls
	Host     string
	Port     int
	Username string
	Password string
	Database int
	// Prefix is prepended to keys by Conn.Key: the connection's "prefix"
	// or options.prefix, else the shared options.prefix.
	Prefix string

	Timeout     time.Duration // timeout: the dial timeout, in seconds
	ReadTimeout time.Duration // read_timeout, in seconds
	ClientName  string        // name: CLIENT SETNAME
	MaxRetries  int           // max_retries; 0 keeps the client's default
	BackoffBase time.Duration // backoff_base, in milliseconds
	BackoffCap  time.Duration // backoff_cap, in milliseconds
	PoolSize    int           // pool_size (a Go addition)
	Options     map[string]any
	hasRetries  bool
}

// Addr returns host:port.
func (c ConnectionConfig) Addr() string {
	return c.Host + ":" + strconv.Itoa(c.Port)
}

// reserved are the keys of database.redis that are not connections.
var reserved = map[string]bool{"client": true, "options": true, "clusters": true}

// ConfigFromRepository reads database.redis.
func ConfigFromRepository(r *config.Repository) (Config, error) {
	raw, _ := r.Get("database.redis").(map[string]any)
	return ParseConfig(raw)
}

// ParseConfig resolves the database.redis section.
func ParseConfig(raw map[string]any) (Config, error) {
	cfg := Config{Connections: map[string]ConnectionConfig{}}
	cfg.Client, _ = raw["client"].(string)
	if o, ok := raw["options"].(map[string]any); ok {
		cfg.Options = o
	}
	for name, v := range raw {
		if reserved[name] {
			continue
		}
		var m map[string]any
		switch x := v.(type) {
		case map[string]any:
			m = x
		case string:
			m = map[string]any{"url": x}
		default:
			return Config{}, fmt.Errorf("redis: connection [%s] must be a map, %T given", name, v)
		}
		cc, err := ParseConnectionConfig(name, m, cfg.Options)
		if err != nil {
			return Config{}, err
		}
		cfg.Connections[name] = cc
	}
	return cfg, nil
}

// ParseConnectionConfig resolves one connection: its "url" is merged over
// its keys, then the shared options, the connection's options and its
// prefix are applied in the source framework's order.
func ParseConnectionConfig(name string, raw, shared map[string]any) (ConnectionConfig, error) {
	m := maps.Clone(raw)
	if m == nil {
		m = map[string]any{}
	}
	if u := str(m["url"]); u != "" {
		parsed, err := parseURL(u)
		if err != nil {
			return ConnectionConfig{}, fmt.Errorf("redis: connection [%s]: %w", name, err)
		}
		delete(m, "url")
		maps.Copy(m, parsed)
	}
	// config, then the shared options, then the connection's options and
	// prefix (PhpRedisConnector::connect).
	merged := map[string]any{}
	maps.Copy(merged, m)
	delete(merged, "options")
	for k, v := range shared {
		if k != "parameters" && k != "cluster" {
			merged[k] = v
		}
	}
	if own, ok := m["options"].(map[string]any); ok {
		maps.Copy(merged, own)
	}
	if p, ok := m["prefix"]; ok {
		merged["prefix"] = p
	}

	c := ConnectionConfig{Name: name, Scheme: "tcp", Host: "127.0.0.1", Port: 6379, Options: merged}
	if s := strings.ToLower(str(merged["scheme"])); s != "" {
		c.Scheme = s
	}
	if h := str(merged["host"]); h != "" {
		c.Host = h
	}
	var err error
	ints := []struct {
		key string
		dst *int
	}{{"port", &c.Port}, {"database", &c.Database}, {"pool_size", &c.PoolSize}}
	for _, f := range ints {
		if v, ok := merged[f.key]; ok && v != nil && str(v) != "" {
			if *f.dst, err = toInt(v); err != nil {
				return ConnectionConfig{}, fmt.Errorf("redis: connection [%s]: %s: %w", name, f.key, err)
			}
		}
	}
	if v, ok := merged["max_retries"]; ok && v != nil && str(v) != "" {
		if c.MaxRetries, err = toInt(v); err != nil {
			return ConnectionConfig{}, fmt.Errorf("redis: connection [%s]: max_retries: %w", name, err)
		}
		c.hasRetries = true
	}
	durs := []struct {
		key  string
		unit time.Duration
		dst  *time.Duration
	}{
		{"timeout", time.Second, &c.Timeout}, {"read_timeout", time.Second, &c.ReadTimeout},
		{"backoff_base", time.Millisecond, &c.BackoffBase}, {"backoff_cap", time.Millisecond, &c.BackoffCap},
	}
	for _, f := range durs {
		if v, ok := merged[f.key]; ok && v != nil && str(v) != "" {
			n, err := strconv.ParseFloat(str(v), 64)
			if err != nil {
				return ConnectionConfig{}, fmt.Errorf("redis: connection [%s]: %s: %w", name, f.key, err)
			}
			*f.dst = time.Duration(n * float64(f.unit))
		}
	}
	c.Username = str(merged["username"])
	c.Password = str(merged["password"])
	c.Prefix = str(merged["prefix"])
	c.ClientName = str(merged["name"])
	return c, nil
}

// parseURL reads redis://user:pass@host:port/db?opt=v (and rediss://,
// tls://, tcp://) into config keys, as the source framework's
// ConfigurationUrlParser does.
func parseURL(raw string) (map[string]any, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	m := map[string]any{}
	switch strings.ToLower(u.Scheme) {
	case "rediss", "tls":
		m["scheme"] = "tls"
	case "redis", "tcp", "":
		m["scheme"] = "tcp"
	default:
		return nil, fmt.Errorf("unsupported URL scheme %q", u.Scheme)
	}
	if h := u.Hostname(); h != "" {
		m["host"] = h
	}
	if p := u.Port(); p != "" {
		m["port"] = p
	}
	if u.User != nil {
		if n := u.User.Username(); n != "" {
			m["username"] = n
		}
		if p, ok := u.User.Password(); ok {
			m["password"] = p
		}
	}
	if db := strings.Trim(u.Path, "/"); db != "" {
		m["database"] = db
	}
	for k, v := range u.Query() {
		if len(v) > 0 {
			m[k] = v[len(v)-1]
		}
	}
	return m, nil
}

func str(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	default:
		return fmt.Sprint(x)
	}
}

func toInt(v any) (int, error) {
	switch x := v.(type) {
	case int:
		return x, nil
	case int64:
		return int(x), nil
	case float64:
		return int(x), nil
	}
	return strconv.Atoi(strings.TrimSpace(str(v)))
}
