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
	name    string
	prefix  string
	cluster bool
}

// NewConn wraps a go-redis client as a named connection. A
// *goredis.ClusterClient makes a cluster connection.
func NewConn(name, prefix string, client goredis.UniversalClient) *Conn {
	_, cluster := client.(*goredis.ClusterClient)
	return &Conn{UniversalClient: client, name: name, prefix: prefix, cluster: cluster}
}

// IsCluster reports whether the connection is a Redis Cluster connection,
// where the keys of one script must share a hash slot.
func (c *Conn) IsCluster() bool { return c.cluster }

// Name returns the connection's name.
func (c *Conn) Name() string { return c.name }

// Prefix returns the key prefix (options.prefix).
func (c *Conn) Prefix() string { return c.prefix }

// Key returns key with the connection's prefix, the key phpredis would
// use for it.
func (c *Conn) Key(key string) string { return c.prefix + key }

// Connector opens the client of a connection.
type Connector func(cfg ConnectionConfig) (goredis.UniversalClient, error)

// ClusterConnector opens the client of a cluster.
type ClusterConnector func(cfg ClusterConfig) (goredis.UniversalClient, error)

// Manager holds the configured connections and opens them on first use.
// It is safe for concurrent use.
type Manager struct {
	cfg       Config
	connector Connector
	clusterFn ClusterConnector
	events    eventsHook

	mu    sync.Mutex
	conns map[string]*Conn
}

// NewManager returns a manager for cfg. Nothing is opened until a
// connection is used.
func NewManager(cfg Config) *Manager {
	if cfg.Connections == nil {
		cfg.Connections = map[string]ConnectionConfig{}
	}
	if cfg.Clusters == nil {
		cfg.Clusters = map[string]ClusterConfig{}
	}
	return &Manager{cfg: cfg, connector: Connect, clusterFn: ConnectCluster, conns: map[string]*Conn{}}
}

// SetConnector replaces how clients are opened, for tests or custom
// clients.
func (m *Manager) SetConnector(fn Connector) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.connector = fn
}

// SetClusterConnector replaces how cluster clients are opened.
func (m *Manager) SetClusterConnector(fn ClusterConnector) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.clusterFn = fn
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
	var (
		client goredis.UniversalClient
		prefix string
		err    error
	)
	if cc, ok := m.cfg.Connections[n]; ok {
		client, err = m.connector(cc)
		prefix = cc.Prefix
	} else if cl, ok := m.cfg.Clusters[n]; ok {
		client, err = m.clusterFn(cl)
		prefix = cl.Client.Prefix
	} else {
		return nil, fmt.Errorf("redis: connection [%s] not configured", n)
	}
	if err != nil {
		return nil, fmt.Errorf("redis: connection [%s]: %w", n, err)
	}
	c := NewConn(n, prefix, client)
	client.AddHook(&commandHook{name: n, events: &m.events})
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
// command. A connection with sentinels opens a failover client that asks
// them for the master.
func Connect(cfg ConnectionConfig) (goredis.UniversalClient, error) {
	tlsCfg, err := tlsFor(cfg)
	if err != nil {
		return nil, err
	}
	if len(cfg.Sentinels) > 0 {
		fo := &goredis.FailoverOptions{
			MasterName:       cfg.Service,
			SentinelAddrs:    cfg.Sentinels,
			SentinelUsername: cfg.SentinelUsername,
			SentinelPassword: cfg.SentinelPassword,
			Username:         cfg.Username,
			Password:         cfg.Password,
			DB:               cfg.Database,
			ClientName:       cfg.ClientName,
			DialTimeout:      cfg.Timeout,
			ReadTimeout:      cfg.ReadTimeout,
			PoolSize:         cfg.PoolSize,
			MinRetryBackoff:  cfg.BackoffBase,
			MaxRetryBackoff:  cfg.BackoffCap,
			MaxRetries:       retries(cfg),
			TLSConfig:        tlsCfg,
		}
		return goredis.NewFailoverClient(fo), nil
	}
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
	opts.MaxRetries = retries(cfg)
	opts.TLSConfig = tlsCfg
	return goredis.NewClient(opts), nil
}

// ConnectCluster opens a go-redis cluster client for cfg; it discovers
// the cluster from the seed nodes on the first command.
func ConnectCluster(cfg ClusterConfig) (goredis.UniversalClient, error) {
	c := cfg.Client
	tlsCfg, err := tlsFor(c)
	if err != nil {
		return nil, err
	}
	if tlsCfg != nil {
		tlsCfg.ServerName = ""
		if len(cfg.Nodes) > 0 {
			tlsCfg.ServerName = cfg.Nodes[0].Host
		}
	}
	return goredis.NewClusterClient(&goredis.ClusterOptions{
		Addrs:           cfg.Addrs,
		Username:        c.Username,
		Password:        c.Password,
		ClientName:      c.ClientName,
		DialTimeout:     c.Timeout,
		ReadTimeout:     c.ReadTimeout,
		PoolSize:        c.PoolSize,
		MinRetryBackoff: c.BackoffBase,
		MaxRetryBackoff: c.BackoffCap,
		MaxRetries:      retries(c),
		TLSConfig:       tlsCfg,
	}), nil
}

// retries maps max_retries to go-redis: unset keeps its default (0), and
// a configured 0 becomes -1, which disables retries.
func retries(cfg ConnectionConfig) int {
	if !cfg.hasRetries {
		return 0
	}
	if cfg.MaxRetries == 0 {
		return -1
	}
	return cfg.MaxRetries
}

func tlsFor(cfg ConnectionConfig) (*tls.Config, error) {
	switch cfg.Scheme {
	case "tls":
		return &tls.Config{ServerName: cfg.Host, MinVersion: tls.VersionTLS12}, nil
	case "tcp", "":
		return nil, nil
	}
	return nil, fmt.Errorf("unsupported scheme %q", cfg.Scheme)
}
