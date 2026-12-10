package redis

import (
	"crypto/tls"
	"errors"
	"fmt"
	"sync"

	goredis "github.com/redis/go-redis/v9"
)

// Conn is a named connection: a go-redis client with the connection's
// key prefix.
type Conn struct {
	goredis.UniversalClient
	name   string
	prefix string
}

// NewConn wraps a go-redis client as a named connection.
func NewConn(name, prefix string, client goredis.UniversalClient) *Conn {
	return &Conn{UniversalClient: client, name: name, prefix: prefix}
}

// Name returns the connection's name.
func (c *Conn) Name() string { return c.name }

// Prefix returns the key prefix (options.prefix).
func (c *Conn) Prefix() string { return c.prefix }

// Key returns key with the connection's prefix, the key phpredis would
// use for it.
func (c *Conn) Key(key string) string { return c.prefix + key }

// Connector opens the client of a connection.
type Connector func(cfg ConnectionConfig) (goredis.UniversalClient, error)

// Manager holds the configured connections and opens them on first use.
// It is safe for concurrent use.
type Manager struct {
	cfg       Config
	connector Connector

	mu    sync.Mutex
	conns map[string]*Conn
}

// NewManager returns a manager for cfg. Nothing is opened until a
// connection is used.
func NewManager(cfg Config) *Manager {
	if cfg.Connections == nil {
		cfg.Connections = map[string]ConnectionConfig{}
	}
	return &Manager{cfg: cfg, connector: Connect, conns: map[string]*Conn{}}
}

// SetConnector replaces how clients are opened, for tests or custom
// clients.
func (m *Manager) SetConnector(fn Connector) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.connector = fn
}

// Config returns the manager's configuration.
func (m *Manager) Config() Config { return m.cfg }

// Connection returns the named connection, "default" without a name.
func (m *Manager) Connection(name ...string) (*Conn, error) {
	n := "default"
	if len(name) > 0 && name[0] != "" {
		n = name[0]
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if c, ok := m.conns[n]; ok {
		return c, nil
	}
	cc, ok := m.cfg.Connections[n]
	if !ok {
		return nil, fmt.Errorf("redis: connection [%s] not configured", n)
	}
	client, err := m.connector(cc)
	if err != nil {
		return nil, fmt.Errorf("redis: connection [%s]: %w", n, err)
	}
	c := NewConn(n, cc.Prefix, client)
	m.conns[n] = c
	return c, nil
}

// Connections returns the names of the opened connections.
func (m *Manager) Connections() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, 0, len(m.conns))
	for n := range m.conns {
		out = append(out, n)
	}
	return out
}

// Purge closes the named connection ("default" without a name) and
// forgets it; the next use opens it again.
func (m *Manager) Purge(name ...string) error {
	n := "default"
	if len(name) > 0 && name[0] != "" {
		n = name[0]
	}
	m.mu.Lock()
	c, ok := m.conns[n]
	delete(m.conns, n)
	m.mu.Unlock()
	if !ok {
		return nil
	}
	return c.Close()
}

// Close closes every opened connection.
func (m *Manager) Close() error {
	m.mu.Lock()
	conns := m.conns
	m.conns = map[string]*Conn{}
	m.mu.Unlock()
	var errs []error
	for _, c := range conns {
		errs = append(errs, c.Close())
	}
	return errors.Join(errs...)
}

// Connect opens a go-redis client for cfg; it connects on the first
// command.
func Connect(cfg ConnectionConfig) (goredis.UniversalClient, error) {
	opts := &goredis.Options{
		Addr:            cfg.Addr(),
		Username:        cfg.Username,
		Password:        cfg.Password,
		DB:              cfg.Database,
		ClientName:      cfg.ClientName,
		DialTimeout:     cfg.Timeout,
		ReadTimeout:     cfg.ReadTimeout,
		PoolSize:        cfg.PoolSize,
		MinRetryBackoff: cfg.BackoffBase,
		MaxRetryBackoff: cfg.BackoffCap,
	}
	if cfg.hasRetries {
		opts.MaxRetries = cfg.MaxRetries
		if opts.MaxRetries == 0 {
			opts.MaxRetries = -1 // go-redis: -1 disables retries, 0 is its default
		}
	}
	switch cfg.Scheme {
	case "tls":
		opts.TLSConfig = &tls.Config{ServerName: cfg.Host, MinVersion: tls.VersionTLS12}
	case "tcp", "":
	default:
		return nil, fmt.Errorf("unsupported scheme %q", cfg.Scheme)
	}
	return goredis.NewClient(opts), nil
}
