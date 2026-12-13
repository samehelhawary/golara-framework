package broadcast

import (
	"context"
	stderrors "errors"
	"fmt"
	"log/slog"
	"sync"

	"github.com/samehelhawary/golara-framework/bus"
	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/queue"
	"github.com/samehelhawary/golara-framework/redis"
)

// Config is the "broadcasting" configuration: the default connection and
// each connection's settings, with a "driver" key.
type Config struct {
	Default     string
	Connections map[string]map[string]any
}

// ConfigFromRepository reads the "broadcasting" section.
func ConfigFromRepository(r *config.Repository) Config {
	cfg := Config{Default: config.Get[string](r, "broadcasting.default"), Connections: map[string]map[string]any{}}
	conns, _ := r.Map("broadcasting.connections")
	for name, v := range conns {
		if m, ok := v.(map[string]any); ok {
			cfg.Connections[name] = m
		}
	}
	return cfg
}

// DriverFactory builds a connection's broadcaster from its configuration.
type DriverFactory func(m *Manager, name string, cfg map[string]any) (Broadcaster, error)

// Option configures a Manager.
type Option func(*Manager)

// WithRedis sets the Redis manager of the redis driver.
func WithRedis(r *redis.Manager) Option { return func(m *Manager) { m.redis = r } }

// WithLogger sets the logger of the log driver.
func WithLogger(l *slog.Logger) Option { return func(m *Manager) { m.logger = l } }

// WithBus sets the dispatcher broadcast jobs are queued with (bus.From(ctx)
// by default).
func WithBus(d *bus.Dispatcher) Option { return func(m *Manager) { m.bus = d } }

// WithReporter sets where the errors of ShouldRescue events go (slog by
// default).
func WithReporter(fn func(ctx context.Context, err error)) Option {
	return func(m *Manager) { m.report = fn }
}

// Manager builds the broadcasting connections and queues broadcasts: the
// source framework's BroadcastManager. It holds the channel authorization
// callbacks (Channels), shared by every connection.
type Manager struct {
	mu        sync.Mutex
	cfg       Config
	def       string
	drivers   map[string]Broadcaster
	factories map[string]DriverFactory
	channels  *Channels
	redis     *redis.Manager
	logger    *slog.Logger
	bus       *bus.Dispatcher
	report    func(ctx context.Context, err error)
}

// NewManager returns a manager for cfg with the redis, log and null
// drivers; contrib modules add pusher, reverb, ably and mercure with
// Extend.
func NewManager(cfg Config, opts ...Option) *Manager {
	m := &Manager{cfg: cfg, def: cfg.Default, drivers: map[string]Broadcaster{}, channels: NewChannels()}
	m.factories = map[string]DriverFactory{
		"redis": func(m *Manager, _ string, cfg map[string]any) (Broadcaster, error) {
			if m.redis == nil {
				return nil, stderrors.New("no Redis manager (broadcast.WithRedis)")
			}
			conn, _ := cfg["connection"].(string)
			prefix := ""
			if c, err := m.redis.Connection(connName(conn)...); err == nil {
				prefix = c.Prefix()
			}
			return NewRedisBroadcaster(m.redis, conn, prefix), nil
		},
		"log": func(m *Manager, _ string, _ map[string]any) (Broadcaster, error) {
			return NewLogBroadcaster(m.logger), nil
		},
		"null": func(*Manager, string, map[string]any) (Broadcaster, error) { return NullBroadcaster{}, nil },
	}
	for _, o := range opts {
		o(m)
	}
	return m
}

// Channels returns the channel authorization callbacks.
func (m *Manager) Channels() *Channels { return m.channels }

// Redis returns the Redis manager, for drivers.
func (m *Manager) Redis() *redis.Manager { return m.redis }

// Logger returns the logger (slog.Default when none was set), for drivers.
func (m *Manager) Logger() *slog.Logger {
	if m.logger == nil {
		return slog.Default()
	}
	return m.logger
}

// DefaultDriver returns the default connection name ("null" when unset).
func (m *Manager) DefaultDriver() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.def == "" {
		return "null"
	}
	return m.def
}

// SetDefaultDriver changes the default connection.
func (m *Manager) SetDefaultDriver(name string) {
	m.mu.Lock()
	m.def = name
	m.mu.Unlock()
}

// Extend registers a driver: connections configured with it are built by
// f (the source framework's extend).
func (m *Manager) Extend(driver string, f DriverFactory) *Manager {
	m.mu.Lock()
	m.factories[driver] = f
	m.mu.Unlock()
	return m
}

// Set installs a broadcaster as a connection, for tests and for
// connections built by hand.
func (m *Manager) Set(name string, b Broadcaster) {
	m.mu.Lock()
	m.drivers[name] = b
	m.mu.Unlock()
}

// Connection returns a connection's broadcaster, built on first use; ""
// is the default connection. The connection "null" needs no
// configuration.
func (m *Manager) Connection(name ...string) (Broadcaster, error) {
	n := ""
	if len(name) > 0 {
		n = name[0]
	}
	if n == "" {
		n = m.DefaultDriver()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if b, ok := m.drivers[n]; ok {
		return b, nil
	}
	b, err := m.resolve(n)
	if err != nil {
		return nil, err
	}
	m.drivers[n] = b
	return b, nil
}

// Driver is Connection.
func (m *Manager) Driver(name ...string) (Broadcaster, error) { return m.Connection(name...) }

func (m *Manager) resolve(name string) (Broadcaster, error) {
	cfg := map[string]any{"driver": "null"}
	if name != "null" {
		c, ok := m.cfg.Connections[name]
		if !ok {
			return nil, fmt.Errorf("broadcast: Broadcast connection [%s] is not defined", name)
		}
		cfg = c
	}
	driver, _ := cfg["driver"].(string)
	f, ok := m.factories[driver]
	if !ok {
		return nil, fmt.Errorf("broadcast: Driver [%s] is not supported", driver)
	}
	b, err := f(m, name, cfg)
	if err != nil {
		return nil, fmt.Errorf("broadcast: Failed to create broadcaster for connection %q with error: %w", name, err)
	}
	return b, nil
}

// Purge forgets a built connection (the default when ""), so it is built
// again on next use.
func (m *Manager) Purge(name ...string) {
	n := ""
	if len(name) > 0 {
		n = name[0]
	}
	if n == "" {
		n = m.DefaultDriver()
	}
	m.mu.Lock()
	delete(m.drivers, n)
	m.mu.Unlock()
}

// ForgetDrivers forgets every built connection.
func (m *Manager) ForgetDrivers() {
	m.mu.Lock()
	m.drivers = map[string]Broadcaster{}
	m.mu.Unlock()
}

// Broadcast sends an event on the default connection at once (the source
// framework's forwarding of broadcast() to the default driver).
func (m *Manager) Broadcast(ctx context.Context, channels []string, event string, payload map[string]any) error {
	b, err := m.Connection()
	if err != nil {
		return err
	}
	return b.Broadcast(ctx, channels, event, payload)
}

// Queue broadcasts a ShouldBroadcast event: at once when it broadcasts
// now, else as a job on its queue (the source framework's
// BroadcastManager::queue). It is what the events dispatcher calls for
// broadcast events (Install); dispatch-time options (ToOthers, Via) come
// from ctx. An event whose BroadcastWhen is false is skipped.
func (m *Manager) Queue(ctx context.Context, event any) error {
	ev, ok := event.(ShouldBroadcast)
	if !ok {
		return fmt.Errorf("broadcast: %T is not a ShouldBroadcast event", event)
	}
	p := takePending(ctx)
	if c, ok := ev.(Conditional); ok && !c.BroadcastWhen() {
		return nil
	}
	job, err := newJob(ev, p.socket, p.connections)
	if err == nil {
		err = m.push(ctx, ev, job)
	}
	if err != nil {
		if _, ok := ev.(Rescuer); ok {
			m.reportErr(ctx, err)
			return nil
		}
	}
	return err
}

func (m *Manager) push(ctx context.Context, ev ShouldBroadcast, job queue.Handler) error {
	d := m.bus
	if d == nil {
		d = bus.From(ctx)
	}
	ctx = WithManager(ctx, m)
	if n, ok := ev.(NowBroadcaster); ok && n.ShouldBroadcastNow() {
		if d == nil {
			return job.Handle(ctx)
		}
		return d.DispatchNow(ctx, job)
	}
	if d == nil {
		return job.Handle(ctx)
	}
	var opts []bus.Option
	q := ""
	if qq, ok := ev.(Queuer); ok {
		q = qq.BroadcastQueue()
	}
	if c, ok := ev.(queue.Configurable); ok {
		o := c.Options()
		if q == "" {
			q = o.Queue
		}
		if o.Connection != "" {
			opts = append(opts, bus.OnConnection(o.Connection))
		}
	}
	if q != "" {
		opts = append(opts, bus.OnQueue(q))
	}
	return d.Dispatch(ctx, job, opts...)
}

func (m *Manager) reportErr(ctx context.Context, err error) {
	if m.report != nil {
		m.report(ctx, err)
		return
	}
	slog.ErrorContext(ctx, "broadcast: rescued", "error", err)
}

// Install makes the events dispatcher broadcast ShouldBroadcast events
// through m before their listeners run, and makes m the default manager.
func Install(d *events.Dispatcher, m *Manager) {
	d.SetBroadcast(isBroadcast, m.Queue)
	SetDefault(m)
}
