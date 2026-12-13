package database

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
)

// Factory builds a connection from its configuration. Register one with
// Manager.Extend, under a connection name or a driver name.
type Factory func(cfg ConnectionConfig) (*Connection, error)

// Manager resolves and caches named connections. It is safe for
// concurrent use.
type Manager struct {
	mu          sync.RWMutex
	cfg         Config
	defaultName string
	conns       map[string]*Connection
	extensions  map[string]Factory
	resolved    []func(*Connection)
}

// NewManager returns a manager for cfg. Connections open lazily.
func NewManager(cfg Config) *Manager {
	cfg.Connections = maps.Clone(cfg.Connections)
	if cfg.Connections == nil {
		cfg.Connections = map[string]ConnectionConfig{}
	}
	return &Manager{
		cfg:         cfg,
		defaultName: cfg.Default,
		conns:       map[string]*Connection{},
		extensions:  map[string]Factory{},
	}
}

// Connection returns the named connection, or the default connection with
// no name. "name::read" and "name::write" return a connection that uses
// only the read or only the write configuration of name.
func (m *Manager) Connection(name ...string) (*Connection, error) {
	n := m.resolveName(name)
	m.mu.RLock()
	c := m.conns[n]
	m.mu.RUnlock()
	if c != nil {
		return c, nil
	}
	m.mu.Lock()
	if c = m.conns[n]; c != nil {
		m.mu.Unlock()
		return c, nil
	}
	c, err := m.make(n)
	if err != nil {
		m.mu.Unlock()
		return nil, err
	}
	m.conns[n] = c
	resolved := slices.Clone(m.resolved)
	m.mu.Unlock()
	for _, fn := range resolved {
		fn(c)
	}
	return c, nil
}

func (m *Manager) resolveName(name []string) string {
	if len(name) > 0 && name[0] != "" {
		return name[0]
	}
	return m.DefaultConnection()
}

// make builds a connection. The caller holds m.mu.
func (m *Manager) make(name string) (*Connection, error) {
	base, role, _ := strings.Cut(name, "::")
	cfg, ok := m.cfg.Connections[base]
	if !ok {
		return nil, fmt.Errorf("database: connection [%s] not configured", base)
	}
	switch role {
	case "":
	case "read":
		if len(cfg.Read) > 0 {
			cfg.Write = cfg.Read
		}
		cfg.Read = nil
	case "write":
		cfg.Read = nil
	default:
		return nil, fmt.Errorf("database: connection [%s]: unknown role [%s]", base, role)
	}
	cfg.Name = name
	if f, ok := m.extensions[base]; ok {
		return f(cfg)
	}
	if f, ok := m.extensions[cfg.Driver]; ok {
		return f(cfg)
	}
	return Open(cfg)
}

// Extend registers a factory for a connection name or a driver name. A
// factory registered under a connection name wins over one registered under
// its driver.
func (m *Manager) Extend(name string, f Factory) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.extensions[name] = f
}

// AfterResolving registers a callback run once for each connection the
// manager creates, such as to add listeners.
func (m *Manager) AfterResolving(fn func(*Connection)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.resolved = append(m.resolved, fn)
}

// AddConnection adds the configuration of a connection. It is an error
// when a connection of that name is already resolved; ReplaceConnection
// replaces it.
func (m *Manager) AddConnection(cfg ConnectionConfig) error { return m.addConnection(cfg, false) }

// ReplaceConnection adds or replaces the configuration of a connection
// and purges an already resolved connection of that name.
func (m *Manager) ReplaceConnection(cfg ConnectionConfig) error { return m.addConnection(cfg, true) }

func (m *Manager) addConnection(cfg ConnectionConfig, force bool) error {
	m.mu.Lock()
	if _, exists := m.conns[cfg.Name]; exists && !force {
		m.mu.Unlock()
		return fmt.Errorf("database: connection [%s] already exists", cfg.Name)
	}
	m.cfg.Connections[cfg.Name] = cfg
	m.mu.Unlock()
	return m.Purge(cfg.Name)
}

// ConnectUsing adds a connection from raw configuration and returns it.
// It is an error when a connection of that name is already resolved,
// unless opts has Replace.
func (m *Manager) ConnectUsing(name string, raw map[string]any, opts ...ConnectOption) (*Connection, error) {
	cfg, err := ParseConnectionConfig(name, raw)
	if err != nil {
		return nil, err
	}
	var o connectOptions
	for _, opt := range opts {
		opt(&o)
	}
	if err := m.addConnection(cfg, o.replace); err != nil {
		return nil, err
	}
	return m.Connection(name)
}

// ConnectOption configures ConnectUsing.
type ConnectOption func(*connectOptions)

type connectOptions struct{ replace bool }

// Replace lets ConnectUsing replace a connection that is already
// resolved (the source framework's $force).
func Replace() ConnectOption { return func(o *connectOptions) { o.replace = true } }

// Purge disconnects connections and forgets them, so the next Connection
// call builds them again from configuration.
func (m *Manager) Purge(name ...string) error {
	n := m.resolveName(name)
	m.mu.Lock()
	var victims []*Connection
	for key, c := range m.conns {
		if key == n || strings.HasPrefix(key, n+"::") {
			victims = append(victims, c)
			delete(m.conns, key)
		}
	}
	m.mu.Unlock()
	var errs []error
	for _, c := range victims {
		errs = append(errs, c.Disconnect())
	}
	return errors.Join(errs...)
}

// Disconnect closes the pools of a resolved connection; its next query
// opens new ones.
func (m *Manager) Disconnect(name ...string) error {
	n := m.resolveName(name)
	m.mu.RLock()
	c := m.conns[n]
	m.mu.RUnlock()
	if c == nil {
		return nil
	}
	return c.Disconnect()
}

// Reconnect reopens a connection's pools and pings it, resolving the
// connection first when needed.
func (m *Manager) Reconnect(ctx context.Context, name ...string) (*Connection, error) {
	c, err := m.Connection(name...)
	if err != nil {
		return nil, err
	}
	return c, c.Reconnect(ctx)
}

// Close disconnects every resolved connection.
func (m *Manager) Close() error {
	m.mu.RLock()
	conns := slices.Collect(maps.Values(m.conns))
	m.mu.RUnlock()
	var errs []error
	for _, c := range conns {
		errs = append(errs, c.Disconnect())
	}
	return errors.Join(errs...)
}

// DefaultConnection returns the default connection name.
func (m *Manager) DefaultConnection() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.defaultName
}

// SetDefaultConnection sets the default connection name.
func (m *Manager) SetDefaultConnection(name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.defaultName = name
}

// Connections returns the resolved connections, keyed by name.
func (m *Manager) Connections() map[string]*Connection {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return maps.Clone(m.conns)
}

// ConnectionConfig returns the configuration of a connection.
func (m *Manager) ConnectionConfig(name string) (ConnectionConfig, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	cfg, ok := m.cfg.Connections[name]
	return cfg, ok
}

// AvailableDrivers returns the drivers with a registered connector.
func AvailableDrivers() []string {
	connectorsMu.RLock()
	defer connectorsMu.RUnlock()
	return slices.Sorted(maps.Keys(connectors))
}

type connNameKey struct{}

// WithConnection returns a context whose default connection is name.
// Manager.For and ConnectionName read it; Get and Conn take no context
// and do not.
func WithConnection(ctx context.Context, name string) context.Context {
	return context.WithValue(ctx, connNameKey{}, name)
}

// ConnectionName returns the connection name set with WithConnection, or "".
func ConnectionName(ctx context.Context) string {
	n, _ := ctx.Value(connNameKey{}).(string)
	return n
}

// For returns the connection named by WithConnection in ctx, or the
// default connection.
func (m *Manager) For(ctx context.Context) (*Connection, error) {
	return m.Connection(ConnectionName(ctx))
}

// --- package facade -------------------------------------------------------

var defaultManager atomic.Pointer[Manager]

// SetDefault sets the manager the package functions use and returns the
// previous one. The application sets it at boot.
func SetDefault(m *Manager) *Manager { return defaultManager.Swap(m) }

// Default returns the manager set with SetDefault, or nil.
func Default() *Manager { return defaultManager.Load() }

type managerKey struct{}

// WithManager returns a copy of ctx that carries m. Code that takes a
// context (Strata, seeders) uses the manager of the context before the
// package default, so applications that run side by side in one process
// (parallel tests) each use their own databases. A nil m is ignored.
func WithManager(ctx context.Context, m *Manager) context.Context {
	if m == nil {
		return ctx
	}
	return context.WithValue(ctx, managerKey{}, m)
}

// ManagerIn returns the manager carried by ctx (WithManager), and whether
// there is one.
func ManagerIn(ctx context.Context) (*Manager, bool) {
	if ctx == nil {
		return nil, false
	}
	m, ok := ctx.Value(managerKey{}).(*Manager)
	return m, ok
}

// ManagerFrom returns the manager carried by ctx (WithManager), else
// Default.
func ManagerFrom(ctx context.Context) *Manager {
	if ctx != nil {
		if m, ok := ctx.Value(managerKey{}).(*Manager); ok {
			return m
		}
	}
	return Default()
}

// ErrNoManager is returned by the package functions before SetDefault.
var ErrNoManager = errors.New("database: no default manager is set")

// Get returns a connection of the default manager.
func Get(name ...string) (*Connection, error) {
	m := defaultManager.Load()
	if m == nil {
		return nil, ErrNoManager
	}
	return m.Connection(name...)
}

// Conn is Get for code that treats a missing or misconfigured
// connection as a programming error: it panics instead of returning the
// error.
func Conn(name ...string) *Connection {
	c, err := Get(name...)
	if err != nil {
		panic(err)
	}
	return c
}
