package database

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/samehelhawary/golara-framework/config"
)

// Config is the database configuration: the default connection name and the
// configured connections, keyed by name.
type Config struct {
	Default     string
	Connections map[string]ConnectionConfig
}

// The pool of a connection whose configuration does not size it.
const (
	// DefaultMaxOpen is the most connections a pool opens at once.
	// Queries beyond it wait for a connection to come back.
	DefaultMaxOpen = 25
	// DefaultMaxIdle is the most idle connections a pool keeps when
	// MaxOpen is unlimited; otherwise the pool keeps up to MaxOpen.
	DefaultMaxIdle = 25
)

// PoolConfig tunes the database/sql pool of a connection. A zero MaxOpen
// or MaxIdle takes the default; a negative one turns the limit off.
//
// Keeping idle connections matters under load: a pool that keeps too few
// opens and closes a connection for most queries, which costs a connection
// handshake each time and, at a high rate, runs out of local ports.
type PoolConfig struct {
	// max_open: maximum open connections. 0 is DefaultMaxOpen; negative
	// is unlimited.
	MaxOpen int
	// max_idle: maximum idle connections kept for reuse. 0 is MaxOpen
	// (DefaultMaxIdle when MaxOpen is unlimited); negative keeps none.
	MaxIdle     int
	MaxLifetime time.Duration // conn_max_lifetime: seconds or a duration string
	MaxIdleTime time.Duration // conn_max_idle_time: seconds or a duration string
}

// ConnectionConfig is the resolved configuration of one connection.
//
// The common keys are decoded into fields. Options holds every key of the
// connection (after the URL and the read/write sections were merged), for
// the driver-specific settings: charset, collation, timezone, search_path,
// sslmode, strict, modes, foreign_key_constraints, busy_timeout and so on.
type ConnectionConfig struct {
	Name     string
	Driver   string
	Hosts    []string // "host": a string or a list; a list fails over in random order
	Port     int
	Socket   string // "unix_socket"
	Database string
	Username string
	Password string
	Prefix   string

	// Read and Write hold one config per "read" / "write" entry, each
	// merged over the base keys. Read is empty when the connection has no
	// read section; the connection then reads from the write pool.
	Read  []ConnectionConfig
	Write []ConnectionConfig
	// Sticky makes reads that follow a write in the same sticky scope (see
	// WithStickyScope) use the write pool.
	Sticky bool

	Pool    PoolConfig
	Options map[string]any
}

// String returns the option at key as a string, or "".
func (c ConnectionConfig) String(key string) string {
	s, _ := toString(c.Options[key])
	return s
}

// Has reports whether the option at key is set to a non-nil value.
func (c ConnectionConfig) Has(key string) bool { return c.Options[key] != nil }

// ConfigFromRepository reads database.default and database.connections from
// the configuration repository.
func ConfigFromRepository(r *config.Repository) (Config, error) {
	cfg := Config{Connections: map[string]ConnectionConfig{}}
	cfg.Default, _ = toString(r.Get("database.default"))
	raw, _ := r.Get("database.connections").(map[string]any)
	for name, v := range raw {
		var m map[string]any
		switch x := v.(type) {
		case map[string]any:
			m = x
		case string:
			m = map[string]any{"url": x}
		default:
			return Config{}, fmt.Errorf("database: connection [%s] must be a map, %T given", name, v)
		}
		cc, err := ParseConnectionConfig(name, m)
		if err != nil {
			return Config{}, err
		}
		cfg.Connections[name] = cc
	}
	return cfg, nil
}

// ParseConnectionConfig resolves the raw configuration of one connection:
// it merges the "url" key over the other keys, splits the "read" and
// "write" sections and decodes the common keys.
func ParseConnectionConfig(name string, raw map[string]any) (ConnectionConfig, error) {
	m := maps.Clone(raw)
	if m == nil {
		m = map[string]any{}
	}
	if u, _ := toString(m["url"]); u != "" {
		parsed, err := ParseURL(u)
		if err != nil {
			return ConnectionConfig{}, fmt.Errorf("database: connection [%s]: %w", name, err)
		}
		delete(m, "url")
		maps.Copy(m, parsed)
	}
	m["name"] = name

	readRaw, hasRead := m["read"]
	writeRaw, hasWrite := m["write"]
	delete(m, "read")
	delete(m, "write")

	base, err := decodeConnection(name, m)
	if err != nil {
		return ConnectionConfig{}, err
	}
	if !hasRead && !hasWrite {
		return base, nil
	}
	if hasWrite {
		base.Write, err = roleConfigs(name, m, writeRaw)
		if err != nil {
			return ConnectionConfig{}, err
		}
	}
	if hasRead {
		base.Read, err = roleConfigs(name, m, readRaw)
		if err != nil {
			return ConnectionConfig{}, err
		}
	}
	return base, nil
}

// roleConfigs merges each entry of a read or write section over base. An
// entry is a map, or the section is a list of maps.
func roleConfigs(name string, base map[string]any, section any) ([]ConnectionConfig, error) {
	var entries []map[string]any
	switch x := section.(type) {
	case map[string]any:
		entries = append(entries, x)
	case []any:
		for _, e := range x {
			em, ok := e.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("database: connection [%s]: read/write entries must be maps, %T given", name, e)
			}
			entries = append(entries, em)
		}
	case []map[string]any:
		entries = x
	case nil:
		entries = append(entries, map[string]any{})
	default:
		return nil, fmt.Errorf("database: connection [%s]: read/write section must be a map or a list, %T given", name, section)
	}
	out := make([]ConnectionConfig, 0, len(entries))
	for _, e := range entries {
		merged := maps.Clone(base)
		maps.Copy(merged, e)
		cc, err := decodeConnection(name, merged)
		if err != nil {
			return nil, err
		}
		out = append(out, cc)
	}
	return out, nil
}

func decodeConnection(name string, m map[string]any) (ConnectionConfig, error) {
	cc := ConnectionConfig{Name: name, Options: m}
	cc.Driver, _ = toString(m["driver"])
	if cc.Driver == "" {
		return cc, fmt.Errorf("database: a driver must be specified for connection [%s]", name)
	}
	switch h := m["host"].(type) {
	case nil:
	case string:
		if h != "" {
			cc.Hosts = []string{h}
		}
	default:
		hosts, ok := toStrings(h)
		if !ok {
			return cc, fmt.Errorf("database: connection [%s]: host must be a string or a list of strings", name)
		}
		cc.Hosts = hosts
	}
	if v := m["port"]; v != nil {
		p, ok := toInt(v)
		if !ok {
			return cc, fmt.Errorf("database: connection [%s]: port must be an integer, %v given", name, v)
		}
		cc.Port = p
	}
	cc.Socket, _ = toString(m["unix_socket"])
	cc.Database, _ = toString(m["database"])
	cc.Username, _ = toString(m["username"])
	cc.Password, _ = toString(m["password"])
	cc.Prefix, _ = toString(m["prefix"])
	cc.Sticky, _ = toBool(m["sticky"])

	pool, _ := m["pool"].(map[string]any)
	get := func(key string) any {
		if v, ok := pool[key]; ok {
			return v
		}
		return m[key]
	}
	var err error
	if cc.Pool.MaxOpen, err = optInt(name, "max_open", get("max_open")); err != nil {
		return cc, err
	}
	if cc.Pool.MaxIdle, err = optInt(name, "max_idle", get("max_idle")); err != nil {
		return cc, err
	}
	if cc.Pool.MaxLifetime, err = optDuration(name, "conn_max_lifetime", get("conn_max_lifetime")); err != nil {
		return cc, err
	}
	if cc.Pool.MaxIdleTime, err = optDuration(name, "conn_max_idle_time", get("conn_max_idle_time")); err != nil {
		return cc, err
	}
	return cc, nil
}

func optInt(name, key string, v any) (int, error) {
	if v == nil {
		return 0, nil
	}
	n, ok := toInt(v)
	if !ok {
		return 0, fmt.Errorf("database: connection [%s]: %s must be an integer, %v given", name, key, v)
	}
	return n, nil
}

func optDuration(name, key string, v any) (time.Duration, error) {
	if v == nil {
		return 0, nil
	}
	if d, ok := v.(time.Duration); ok {
		return d, nil
	}
	if n, ok := toInt(v); ok {
		return time.Duration(n) * time.Second, nil
	}
	if s, ok := v.(string); ok {
		if d, err := time.ParseDuration(s); err == nil {
			return d, nil
		}
	}
	return 0, fmt.Errorf("database: connection [%s]: %s must be seconds or a duration, %v given", name, key, v)
}

var (
	aliasMu       sync.RWMutex
	driverAliases = map[string]string{
		"mssql":      "sqlsrv",
		"mysql2":     "mysql",
		"postgres":   "pgsql",
		"postgresql": "pgsql",
		"sqlite3":    "sqlite",
	}
)

// AddDriverAlias maps a URL scheme to a driver name for ParseURL.
func AddDriverAlias(alias, driver string) {
	aliasMu.Lock()
	defer aliasMu.Unlock()
	driverAliases[alias] = driver
}

// DriverAliases returns a copy of the URL scheme aliases.
func DriverAliases() map[string]string {
	aliasMu.RLock()
	defer aliasMu.RUnlock()
	return maps.Clone(driverAliases)
}

// ParseURL parses a database URL such as
// "postgres://user:secret@host:5432/db?sslmode=require" into configuration
// keys: driver, host, port, username, password, database and one key per
// query parameter. Values that are valid JSON scalars ("5432", "true",
// "null") are converted to native values. "sqlite:///path" and
// "sqlite:///:memory:" name a database with no host.
func ParseURL(raw string) (map[string]any, error) {
	for _, scheme := range []string{"sqlite3", "sqlite"} {
		if rest, ok := strings.CutPrefix(raw, scheme+":///"); ok {
			raw = scheme + "://null/" + rest
			break
		}
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" {
		return nil, fmt.Errorf("the database configuration URL is malformed")
	}
	out := map[string]any{}
	aliasMu.RLock()
	drv, ok := driverAliases[u.Scheme]
	aliasMu.RUnlock()
	if !ok {
		drv = u.Scheme
	}
	out["driver"] = drv
	if p := u.Path; p != "" && p != "/" {
		out["database"] = nativeValue(p[1:])
	}
	if h := u.Hostname(); h != "" {
		if v := nativeValue(h); v != nil {
			out["host"] = v
		}
	}
	if p := u.Port(); p != "" {
		out["port"] = nativeValue(p)
	}
	if u.User != nil {
		out["username"] = nativeValue(u.User.Username())
		if pw, ok := u.User.Password(); ok {
			out["password"] = nativeValue(pw)
		}
	}
	for k, vs := range u.Query() {
		if len(vs) > 0 {
			out[k] = nativeValue(vs[len(vs)-1])
		}
	}
	return out, nil
}

// nativeValue decodes s as a JSON scalar when it is one.
func nativeValue(s string) any {
	var v any
	if err := json.Unmarshal([]byte(s), &v); err == nil {
		switch x := v.(type) {
		case float64:
			if x == float64(int(x)) && !strings.ContainsAny(s, ".eE") {
				return int(x)
			}
			return x
		case nil, bool, string:
			return x
		}
	}
	return s
}

func toString(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case int:
		return strconv.Itoa(x), true
	case int64:
		return strconv.FormatInt(x, 10), true
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), true
	case bool:
		if x {
			return "true", true
		}
		return "false", true
	case fmt.Stringer:
		return x.String(), true
	}
	return "", false
}

func toInt(v any) (int, bool) {
	switch x := v.(type) {
	case int:
		return x, true
	case int64:
		return int(x), true
	case int32:
		return int(x), true
	case uint16:
		return int(x), true
	case float64:
		if x == float64(int(x)) {
			return int(x), true
		}
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(x))
		return n, err == nil
	}
	return 0, false
}

func toBool(v any) (bool, bool) {
	switch x := v.(type) {
	case bool:
		return x, true
	case int:
		return x != 0, true
	case int64:
		return x != 0, true
	case string:
		b, err := strconv.ParseBool(x)
		return b, err == nil
	}
	return false, false
}

func toStrings(v any) ([]string, bool) {
	switch x := v.(type) {
	case []string:
		return x, true
	case string:
		return []string{x}, true
	case []any:
		out := make([]string, 0, len(x))
		for _, e := range x {
			s, ok := e.(string)
			if !ok {
				return nil, false
			}
			out = append(out, s)
		}
		return out, true
	}
	return nil, false
}
