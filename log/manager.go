package log

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"slices"
	"sync"

	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/http/client"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

var (
	// ErrChannelNotDefined is returned when the logging config has no entry
	// for a channel.
	ErrChannelNotDefined = errors.New("log: channel not defined")
	// ErrDriverNotSupported is returned for an unknown driver.
	ErrDriverNotSupported = errors.New("log: driver not supported")
)

// Channel configuration keys, as in the source framework's config/logging.php.
const (
	keyDriver           = "driver"
	keyPath             = "path"
	keyLevel            = "level"
	keyDays             = "days"
	keyChannels         = "channels"
	keyFormat           = "format"
	keyFormatter        = "formatter"
	keyIgnoreExceptions = "ignore_exceptions"
	keyPermission       = "permission"
	keyAsync            = "async"
	keyBuffer           = "buffer"
	keyOverflow         = "overflow"
	keyName             = "name"
)

// Builder creates the handler for a custom driver. cfg is the channel's
// configuration. Writers that need closing can be registered with
// Manager.OnClose. The manager wraps the handler to add context
// attributes.
type Builder func(m *Manager, cfg map[string]any) (slog.Handler, error)

// Manager builds and caches log channels.
type Manager struct {
	cfg    *config.Repository
	clock  chrono.Clock
	stdout io.Writer
	stderr io.Writer
	http   *client.Factory
	shared sharedContext

	mu       sync.Mutex
	channels map[string]*channel
	creators map[string]Builder
	closers  []io.Closer
	files    map[string]*lockedWriter
	def      string
}

type channel struct {
	name    string
	handler slog.Handler // without the context wrapper
	logger  *slog.Logger
}

// Option configures a Manager.
type Option func(*Manager)

// WithClock sets the clock that the daily and monthly drivers use to choose
// a file. The default is chrono.Default().
func WithClock(c chrono.Clock) Option { return func(m *Manager) { m.clock = c } }

// WithStreams replaces the writers used by the stdout, stderr and errorlog
// drivers. Tests use it to capture output.
func WithStreams(stdout, stderr io.Writer) Option {
	return func(m *Manager) { m.stdout, m.stderr = stdout, stderr }
}

// WithDriver registers a custom driver before the default channel is built.
// Use it when the default channel uses a custom driver; otherwise Extend
// works too.
func WithDriver(driver string, b Builder) Option {
	return func(m *Manager) { m.creators[driver] = b }
}

// defaultLogging is used when the config has no logging section.
var defaultLogging = map[string]any{
	"default":  "default",
	"channels": map[string]any{"default": map[string]any{keyDriver: "stderr"}},
}

// NewManager returns a Manager configured from the "logging" section of cfg.
// When cfg is nil or has no logging section, the default channel is
// "default", writing text to stderr. The default channel is built at once, so
// a broken configuration fails here rather than on the first log call.
func NewManager(cfg *config.Repository, opts ...Option) (*Manager, error) {
	if cfg == nil || !cfg.Has("logging") {
		cfg = config.New(map[string]any{"logging": defaultLogging})
	}
	m := &Manager{
		cfg:      cfg,
		clock:    chrono.Default(),
		stdout:   os.Stdout,
		stderr:   os.Stderr,
		channels: map[string]*channel{},
		creators: map[string]Builder{},
		files:    map[string]*lockedWriter{},
	}
	for _, o := range opts {
		o(m)
	}
	if _, err := m.Channel(m.DefaultChannel()); err != nil {
		return nil, err
	}
	return m, nil
}

// DefaultChannel returns the name of the default channel.
func (m *Manager) DefaultChannel() string {
	m.mu.Lock()
	def := m.def
	m.mu.Unlock()
	if def != "" {
		return def
	}
	return config.Get(m.cfg, "logging.default", "stack")
}

// SetDefaultChannel changes the default channel.
func (m *Manager) SetDefaultChannel(name string) {
	m.mu.Lock()
	m.def = name
	m.mu.Unlock()
}

// Logger returns the default channel's logger. When it cannot be built, it
// returns an emergency logger that writes to stderr and logs why.
func (m *Manager) Logger() *slog.Logger {
	l, err := m.Channel(m.DefaultChannel())
	if err != nil {
		el := m.emergency()
		el.Log(context.Background(), LevelEmergency, "Unable to create configured logger. Using emergency logger.", "error", err.Error())
		return el
	}
	return l
}

func (m *Manager) emergency() *slog.Logger {
	return slog.New(m.wrap(slog.NewTextHandler(m.stderr, &slog.HandlerOptions{Level: LevelDebug, ReplaceAttr: replaceLevel})))
}

// Channel returns the logger for the named channel, building it on first use.
func (m *Manager) Channel(name string) (*slog.Logger, error) {
	c, err := m.resolve(name)
	if err != nil {
		return nil, err
	}
	return c.logger, nil
}

// Channels returns the names of the channels built so far.
func (m *Manager) Channels() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	names := make([]string, 0, len(m.channels))
	for n := range m.channels {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}

// Forget removes a built channel from the cache, so the next call builds it
// again. Its writers stay open until Close.
func (m *Manager) Forget(name string) {
	m.mu.Lock()
	delete(m.channels, name)
	m.mu.Unlock()
}

// Extend registers a builder for a custom driver name. A channel whose driver
// is name is built with it. Custom builders take priority over the built-in
// drivers.
func (m *Manager) Extend(driver string, b Builder) {
	m.mu.Lock()
	m.creators[driver] = b
	m.mu.Unlock()
}

// OnClose registers c to be closed by Close. Custom builders use it for the
// writers they open.
func (m *Manager) OnClose(c io.Closer) {
	m.mu.Lock()
	m.closers = append(m.closers, c)
	m.mu.Unlock()
}

// ShareContext adds attributes to every record on every channel, including
// channels that are already built. Attributes with an existing key replace it.
func (m *Manager) ShareContext(attrs ...slog.Attr) {
	m.mu.Lock()
	defer m.mu.Unlock()
	next := slices.Clone(m.shared.load())
	for _, a := range attrs {
		if i := slices.IndexFunc(next, func(b slog.Attr) bool { return b.Key == a.Key }); i >= 0 {
			next[i] = a
		} else {
			next = append(next, a)
		}
	}
	m.shared.attrs.Store(&next)
}

// ShareContextFunc adds the attributes fn returns for each record's
// context to the record, on every channel, including channels that are
// already built: values that live in the context, such as the trace and
// span ids of a tracing span. fn runs for every record logged with a
// context, so it must be cheap; it returns nil to add nothing.
func (m *Manager) ShareContextFunc(fn func(ctx context.Context) []slog.Attr) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var next []func(context.Context) []slog.Attr
	if p := m.shared.funcs.Load(); p != nil {
		next = append(next, *p...)
	}
	next = append(next, fn)
	m.shared.funcs.Store(&next)
}

// SharedContext returns a copy of the shared attributes.
func (m *Manager) SharedContext() []slog.Attr {
	return slices.Clone(m.shared.load())
}

// FlushSharedContext removes every shared attribute.
func (m *Manager) FlushSharedContext() {
	m.shared.attrs.Store(nil)
}

// Build returns a logger for an on-demand channel configuration that is not
// in the config. It is not cached.
func (m *Manager) Build(cfg map[string]any) (*slog.Logger, error) {
	h, err := m.handler("ondemand", cfg)
	if err != nil {
		return nil, err
	}
	return slog.New(m.wrap(h)), nil
}

// Stack returns a logger that writes to every named channel. It is not
// cached.
func (m *Manager) Stack(names ...string) (*slog.Logger, error) {
	return m.Build(map[string]any{keyDriver: "stack", keyChannels: names})
}

// Close closes every file and asynchronous writer the manager opened, after
// flushing queued records. Built channels are forgotten.
func (m *Manager) Close() error {
	m.mu.Lock()
	closers := m.closers
	m.closers = nil
	m.files = map[string]*lockedWriter{}
	m.channels = map[string]*channel{}
	m.mu.Unlock()
	var errs []error
	// Close in reverse order, so async writers flush before the files
	// beneath them close.
	for i := len(closers) - 1; i >= 0; i-- {
		if err := closers[i].Close(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (m *Manager) wrap(h slog.Handler) slog.Handler {
	return &ctxHandler{inner: h, shared: &m.shared}
}

// resolve builds or returns a cached channel. Building runs without the lock,
// because stack channels resolve their children. Two goroutines that build
// the same channel at once both build it and the first one stored wins; the
// loser's writers are still closed by Close.
func (m *Manager) resolve(name string) (*channel, error) {
	return m.resolvePath(name, []string{name})
}

// resolvePath is resolve with the chain of stack channels being built, to
// detect a stack that includes itself.
func (m *Manager) resolvePath(name string, path []string) (*channel, error) {
	m.mu.Lock()
	c, ok := m.channels[name]
	m.mu.Unlock()
	if ok {
		return c, nil
	}
	cfg, err := m.channelConfig(name)
	if err != nil {
		return nil, err
	}
	h, err := m.handlerFor(name, cfg, path)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if existing, ok := m.channels[name]; ok {
		return existing, nil
	}
	c = &channel{name: name, handler: h, logger: slog.New(m.wrap(h))}
	m.channels[name] = c
	return c, nil
}

func (m *Manager) channelConfig(name string) (map[string]any, error) {
	v, ok := m.cfg.Lookup("logging.channels." + name)
	if !ok {
		return nil, fmt.Errorf("%w: [%s]", ErrChannelNotDefined, name)
	}
	cfg, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("log: channel [%s] config is %T, want a map", name, v)
	}
	return cfg, nil
}
