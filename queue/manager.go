package queue

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/support/chrono"
	"github.com/samehelhawary/golara-framework/support/manager"
)

// Config is the "queue" configuration: the default connection and each
// connection's settings, with its "driver".
type Config struct {
	Default     string
	Connections map[string]map[string]any
}

// DriverConfig is what a driver factory gets.
type DriverConfig struct {
	// Name is the connection's name.
	Name string
	// Options is the connection's configuration.
	Options map[string]any
	// Manager is the queue manager.
	Manager *Manager
}

// String returns the option key, or def.
func (c DriverConfig) String(key, def string) string {
	if s, ok := c.Options[key].(string); ok && s != "" {
		return s
	}
	return def
}

// Int returns the option key, or def.
func (c DriverConfig) Int(key string, def int) int {
	switch v := c.Options[key].(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	}
	return def
}

// Bool returns the option key, or def.
func (c DriverConfig) Bool(key string, def bool) bool {
	if b, ok := c.Options[key].(bool); ok {
		return b
	}
	return def
}

// DriverFactory builds a driver for a connection.
type DriverFactory func(cfg DriverConfig) (Driver, error)

// Manager holds the queue connections, the source framework's
// QueueManager. Connections are built on first use and cached.
type Manager struct {
	cfgMu   sync.RWMutex
	cfg     Config
	conns   *manager.Manager[*Connection]
	routes  Routes
	events  *events.Dispatcher
	ctr     *container.Container
	failer  FailedJobProvider
	reportF func(ctx context.Context, err error)
	now     func() time.Time
	hooksMu sync.RWMutex
	hooks   []PayloadHook
	// wrappers are the WrapJobs functions, replaced (never modified) under
	// hooksMu.
	wrappers atomic.Pointer[[]JobWrapper]
	// signals: the cache and encrypter (signals.go).
	sig signalState
	// jobHooks: chains and batches (hooks.go).
	jobHooks atomic.Pointer[jobHooks]
	// fake, when set, records pushes instead (fake.go).
	fake atomic.Pointer[QueueFake]
}

// PayloadHook adds fields to every payload the manager creates, the
// source framework's Queue::createPayloadUsing. It returns the fields to
// set (they are kept after createdAt).
type PayloadHook func(ctx context.Context, connection, queue string, p *Payload) ([]Field, error)

// JobWrapper runs around each attempt of a job (WrapJobs): it calls run,
// with ctx or a context derived from it, and returns run's error. The
// job's events, its handler and its failure or release handling all run
// inside, with the context passed to run.
type JobWrapper func(ctx context.Context, connection string, job *Job, run func(ctx context.Context) error) error

// Option configures a Manager.
type Option func(*Manager)

// WithEvents dispatches the queue's events on d instead of the
// dispatcher in ctx.
func WithEvents(d *events.Dispatcher) Option { return func(m *Manager) { m.events = d } }

// WithContainer gives each job the worker runs a scope of c.
func WithContainer(c *container.Container) Option { return func(m *Manager) { m.ctr = c } }

// WithFailer stores failed jobs with p.
func WithFailer(p FailedJobProvider) Option { return func(m *Manager) { m.failer = p } }

// WithReporter reports errors that cannot be returned (from after-commit,
// background and deferred jobs, and the worker) with fn.
func WithReporter(fn func(ctx context.Context, err error)) Option {
	return func(m *Manager) { m.reportF = fn }
}

// WithClock sets the clock for createdAt, retryUntil and delays.
func WithClock(c chrono.Clock) Option { return func(m *Manager) { m.now = c.Now } }

// NewManager returns a manager for cfg with the built-in drivers: sync,
// null, background, deferred and memory.
func NewManager(cfg Config, opts ...Option) *Manager {
	m := &Manager{cfg: cfg, failer: NullFailedJobProvider{}, now: time.Now}
	for _, o := range opts {
		o(m)
	}
	m.conns = manager.New[*Connection](m.DefaultConnection, manager.WithConfig(m.connectionConfig))
	m.Extend("sync", func(DriverConfig) (Driver, error) { return syncDriver{}, nil })
	m.Extend("null", func(DriverConfig) (Driver, error) { return nullDriver{}, nil })
	m.Extend("background", func(c DriverConfig) (Driver, error) {
		return &backgroundDriver{sem: make(chan struct{}, c.Int("limit", 64))}, nil
	})
	m.Extend("deferred", func(DriverConfig) (Driver, error) { return deferredDriver{}, nil })
	m.Extend("memory", func(c DriverConfig) (Driver, error) { return NewMemoryDriver(m.now), nil })
	m.Extend("failover", failoverFactory)
	return m
}

func (m *Manager) connectionConfig(name string) (string, map[string]any, bool) {
	if name == "null" {
		return "null", map[string]any{"driver": "null"}, true
	}
	m.cfgMu.RLock()
	c, ok := m.cfg.Connections[name]
	m.cfgMu.RUnlock()
	if !ok {
		if name == "sync" {
			// DispatchSync needs it even when it is not configured.
			return "sync", map[string]any{"driver": "sync"}, true
		}
		return "", nil, false
	}
	d, _ := c["driver"].(string)
	return d, c, true
}

// Extend registers a driver.
func (m *Manager) Extend(driver string, f DriverFactory) {
	m.conns.Extend(driver, func(name string, cfg map[string]any) (*Connection, error) {
		d, err := f(DriverConfig{Name: name, Options: cfg, Manager: m})
		if err != nil {
			return nil, err
		}
		return newConnection(m, name, d, cfg), nil
	})
}

// DefaultConnection is the default connection's name.
func (m *Manager) DefaultConnection() string {
	m.cfgMu.RLock()
	defer m.cfgMu.RUnlock()
	return m.cfg.Default
}

// SetDefaultConnection changes the default connection.
func (m *Manager) SetDefaultConnection(name string) {
	m.cfgMu.Lock()
	m.cfg.Default = name
	m.cfgMu.Unlock()
}

// ErrNotConfigured is returned for a connection missing from the
// configuration.
var ErrNotConfigured = errors.New("queue: connection not configured")

// Connection returns the named connection, or the default one.
func (m *Manager) Connection(name ...string) (*Connection, error) {
	n := ""
	if len(name) > 0 {
		n = name[0]
	}
	if n == "" {
		n = m.DefaultConnection()
	}
	c, err := m.conns.Driver(n)
	if errors.Is(err, manager.ErrInstanceNotDefined) {
		return nil, fmt.Errorf("%w: the [%s] queue connection has not been configured", ErrNotConfigured, n)
	}
	if err != nil {
		return nil, fmt.Errorf("queue: connection %s: %w", n, err)
	}
	return c, nil
}

// Connected reports whether the named connection has been built.
func (m *Manager) Connected(name string) bool {
	_, ok := m.conns.Drivers()[name]
	return ok
}

// Routes returns the job routes.
func (m *Manager) Routes() *Routes { return &m.routes }

// CreatePayloadUsing adds a payload hook.
func (m *Manager) CreatePayloadUsing(h PayloadHook) {
	m.hooksMu.Lock()
	m.hooks = append(m.hooks, h)
	m.hooksMu.Unlock()
}

// WrapJobs adds fn around every job the manager's workers process and its
// sync connections run, for code that needs the job to run in a context
// of its own, such as a tracing span whose parent the payload carries.
// The first one added is the outermost.
func (m *Manager) WrapJobs(fn JobWrapper) {
	m.hooksMu.Lock()
	defer m.hooksMu.Unlock()
	var next []JobWrapper
	if p := m.wrappers.Load(); p != nil {
		next = append(next, *p...)
	}
	next = append(next, fn)
	m.wrappers.Store(&next)
}

// wrapJob runs run inside the WrapJobs functions.
func (m *Manager) wrapJob(ctx context.Context, connection string, job *Job, run func(ctx context.Context) error) error {
	p := m.wrappers.Load()
	if p == nil {
		return run(ctx)
	}
	ws := *p
	var next func(i int) func(context.Context) error
	next = func(i int) func(context.Context) error {
		if i == len(ws) {
			return run
		}
		return func(ctx context.Context) error { return ws[i](ctx, connection, job, next(i+1)) }
	}
	return next(0)(ctx)
}

// Failer returns the failed-job provider.
func (m *Manager) Failer() FailedJobProvider { return m.failer }

// Close closes the connections whose drivers hold resources.
func (m *Manager) Close() error { return m.conns.Close() }

func (m *Manager) report(ctx context.Context, err error) {
	if err == nil {
		return
	}
	if m != nil && m.reportF != nil {
		m.reportF(ctx, err)
		return
	}
	slog.ErrorContext(ctx, "queue: "+err.Error())
}

func (m *Manager) clock() time.Time {
	if m == nil || m.now == nil {
		return time.Now()
	}
	return m.now()
}
