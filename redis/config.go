package redis

import (
	"fmt"
	"maps"
	"net/url"
	"slices"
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
	// Clusters are the "clusters" key, keyed by name. A name that is both
	// a connection and a cluster opens the connection, as in the source.
	Clusters map[string]ClusterConfig
}

// ClusterConfig is the resolved configuration of one cluster: its seed
// nodes and the client settings shared by all of them.
type ClusterConfig struct {
	Name string
	// Addrs are the host:port of the seed nodes.
	Addrs []string
	// Nodes are the parsed seed nodes.
	Nodes []ConnectionConfig
	// Client holds the settings applied to every node: the first node's
	// keys under the shared options, then clusters.options, then the
	// cluster's own options (PhpRedisConnector::connectToCluster). Its
	// Prefix is the cluster's key prefix.
	Client ConnectionConfig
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
	// MaxRetries is how often a failed command is retried: 0 keeps the
	// client's default and a negative value disables retries. A
	// configured max_retries of 0 means no retries, as in the source
	// framework, so ParseConnectionConfig reads it as -1.
	MaxRetries  int
	BackoffBase time.Duration // backoff_base, in milliseconds
	BackoffCap  time.Duration // backoff_cap, in milliseconds
	PoolSize    int           // pool_size (a Go addition)
	Options     map[string]any

	// Sentinels are the host:port of the Redis Sentinel nodes: the
	// connection's "sentinels" list, or the predis-style list given as
	// the connection itself, used when options.replication is "sentinel".
	// With sentinels the connection asks them for the master of Service
	// (go-redis's failover client).
	Sentinels []string
	// Service is the monitored master's name: options.service, "mymaster"
	// when unset (the predis default).
	Service string
	// SentinelUsername and SentinelPassword authenticate against the
	// sentinels (sentinel_username, sentinel_password).
	SentinelUsername string
	SentinelPassword string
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
	cfg := Config{Connections: map[string]ConnectionConfig{}, Clusters: map[string]ClusterConfig{}}
	cfg.Client, _ = raw["client"].(string)
	if o, ok := raw["options"].(map[string]any); ok {
		cfg.Options = o
	}
	if cl, ok := raw["clusters"].(map[string]any); ok {
		clusterOpts, _ := cl["options"].(map[string]any)
		for name, v := range cl {
			if name == "options" {
				continue
			}
			if l, ok := v.([]any); ok && len(l) == 0 {
				continue // an empty list declares no cluster
			}
			cc, err := parseClusterConfig(name, v, cfg.Options, clusterOpts)
			if err != nil {
				return Config{}, err
			}
			cfg.Clusters[name] = cc
		}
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
		case []any:
			// predis: a list of sentinel URLs, with options.replication
			// set to "sentinel".
			m = map[string]any{"sentinels": x}
		default:
			return Config{}, fmt.Errorf("redis: connection [%s] must be a map, %T given", name, v)
		}
		cc, err := parseConnectionConfig(name, m, cfg.Options)
		if err != nil {
			return Config{}, err
		}
		cfg.Connections[name] = cc
	}
	return cfg, nil
}

// parseConnectionConfig resolves one connection: its "url" is merged over
// its keys, then the shared options, the connection's options and its
// prefix are applied in the source framework's order.
func parseConnectionConfig(name string, raw, shared map[string]any) (ConnectionConfig, error) {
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
		if c.MaxRetries <= 0 {
			c.MaxRetries = -1
		}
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
	if err := parseSentinels(&c, m, merged); err != nil {
		return ConnectionConfig{}, fmt.Errorf("redis: connection [%s]: %w", name, err)
	}
	return c, nil
}

// parseSentinels fills the sentinel settings when merged asks for
// sentinel replication or the connection lists sentinels.
func parseSentinels(c *ConnectionConfig, m, merged map[string]any) error {
	list, hasList := m["sentinels"].([]any)
	replication := strings.ToLower(str(merged["replication"]))
	if !hasList && replication != "sentinel" {
		return nil
	}
	if replication != "" && replication != "sentinel" {
		return fmt.Errorf("unsupported replication %q", replication)
	}
	for _, v := range list {
		switch x := v.(type) {
		case string:
			if strings.Contains(x, "://") {
				p, err := parseURL(x)
				if err != nil {
					return err
				}
				x = str(p["host"]) + ":" + defaultStr(str(p["port"]), "26379")
			}
			c.Sentinels = append(c.Sentinels, x)
		case map[string]any:
			c.Sentinels = append(c.Sentinels, defaultStr(str(x["host"]), "127.0.0.1")+":"+defaultStr(str(x["port"]), "26379"))
		default:
			return fmt.Errorf("sentinel must be a string or a map, %T given", v)
		}
	}
	if len(c.Sentinels) == 0 {
		return fmt.Errorf("sentinel replication needs a sentinels list")
	}
	c.Service = defaultStr(str(merged["service"]), "mymaster")
	c.SentinelUsername = str(merged["sentinel_username"])
	c.SentinelPassword = str(merged["sentinel_password"])
	return nil
}

// parseClusterConfig resolves one entry of the "clusters" key: a list of
// nodes (maps or URLs), or a map of them that may hold the cluster's own
// "options". shared are the top-level options, clusterOpts the
// clusters.options.
func parseClusterConfig(name string, raw any, shared, clusterOpts map[string]any) (ClusterConfig, error) {
	var nodes []any
	var own map[string]any
	switch x := raw.(type) {
	case []any:
		nodes = x
	case map[string]any:
		own, _ = x["options"].(map[string]any)
		keys := make([]string, 0, len(x))
		for k := range x {
			if k != "options" {
				keys = append(keys, k)
			}
		}
		slices.Sort(keys)
		for _, k := range keys {
			nodes = append(nodes, x[k])
		}
	default:
		return ClusterConfig{}, fmt.Errorf("redis: cluster [%s] must be a list of nodes, %T given", name, raw)
	}
	if len(nodes) == 0 {
		return ClusterConfig{}, fmt.Errorf("redis: cluster [%s] has no nodes", name)
	}
	cc := ClusterConfig{Name: name}
	var first map[string]any
	for i, n := range nodes {
		var m map[string]any
		switch x := n.(type) {
		case map[string]any:
			m = x
		case string:
			if !strings.Contains(x, "://") {
				x = "tcp://" + x // host:port
			}
			m = map[string]any{"url": x}
		default:
			return ClusterConfig{}, fmt.Errorf("redis: cluster [%s] node %d must be a map, %T given", name, i, n)
		}
		node, err := parseConnectionConfig(name, m, nil)
		if err != nil {
			return ClusterConfig{}, err
		}
		if i == 0 {
			first = m
		}
		cc.Nodes = append(cc.Nodes, node)
		cc.Addrs = append(cc.Addrs, node.Addr())
	}
	// options, then clusters.options, then the cluster's own options.
	opts := map[string]any{}
	for k, v := range shared {
		if k != "parameters" && k != "cluster" {
			opts[k] = v
		}
	}
	maps.Copy(opts, clusterOpts)
	maps.Copy(opts, own)
	client, err := parseConnectionConfig(name, first, opts)
	if err != nil {
		return ClusterConfig{}, err
	}
	cc.Client = client
	return cc, nil
}

func defaultStr(s, def string) string {
	if s == "" {
		return def
	}
	return s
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
