package manager

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"sync"
	"sync/atomic"
)

var (
	// ErrDriverNotSupported is returned when no factory is registered for a
	// driver.
	ErrDriverNotSupported = errors.New("driver not supported")
	// ErrInstanceNotDefined is returned in instance mode when the
	// configuration has no entry for the requested name.
	ErrInstanceNotDefined = errors.New("instance not defined")
	// ErrNoDefault is returned when no name is given and there is no
	// default driver.
	ErrNoDefault = errors.New("no default driver")
)

// Factory builds the driver for name. cfg is the instance configuration in
// instance mode, and nil in simple mode.
type Factory[T any] func(name string, cfg map[string]any) (T, error)

// ConfigFunc returns the driver and configuration for an instance name. ok is
// false when the name is not configured.
type ConfigFunc func(name string) (driver string, cfg map[string]any, ok bool)

// Manager creates, caches and closes named drivers of type T. The zero value
// is not usable: create one with New.
type Manager[T any] struct {
	defaultName func() string
	override    atomic.Pointer[string]
	config      ConfigFunc

	mu        sync.Mutex
	factories map[string]Factory[T]
	building  map[string]*call[T]

	// cache is replaced, never modified, so readers need no lock.
	cache atomic.Pointer[map[string]T]
}

type call[T any] struct {
	done chan struct{}
	v    T
	err  error
}

// Option configures a Manager.
type Option func(*options)

type options struct{ config ConfigFunc }

// WithConfig switches the Manager to instance mode: names are looked up with
// fn, which returns the driver and the instance configuration.
func WithConfig(fn ConfigFunc) Option {
	return func(o *options) { o.config = fn }
}

// New returns a Manager. defaultName returns the default driver or instance
// name. It is called on each Driver call without a name, so it can read live
// configuration. It may be nil when there is no default.
func New[T any](defaultName func() string, opts ...Option) *Manager[T] {
	var o options
	for _, opt := range opts {
		opt(&o)
	}
	m := &Manager[T]{
		defaultName: defaultName,
		config:      o.config,
		factories:   map[string]Factory[T]{},
		building:    map[string]*call[T]{},
	}
	empty := map[string]T{}
	m.cache.Store(&empty)
	return m
}

// Extend registers the factory for driver, replacing any earlier one.
// Drivers that are already cached are not rebuilt; call Forget for that.
func (m *Manager[T]) Extend(driver string, f Factory[T]) {
	m.mu.Lock()
	m.factories[driver] = f
	m.mu.Unlock()
}

// DefaultName returns the current default name: the one set with SetDefault,
// otherwise the result of the defaultName function given to New.
func (m *Manager[T]) DefaultName() string {
	if p := m.override.Load(); p != nil {
		return *p
	}
	if m.defaultName == nil {
		return ""
	}
	return m.defaultName()
}

// SetDefault overrides the default name.
func (m *Manager[T]) SetDefault(name string) {
	m.override.Store(&name)
}

// Driver returns the driver for name, or the default driver when no name is
// given. The driver is built on first use and cached.
func (m *Manager[T]) Driver(name ...string) (T, error) {
	var n string
	if len(name) > 0 && name[0] != "" {
		n = name[0]
	} else {
		n = m.DefaultName()
		if n == "" {
			var zero T
			return zero, ErrNoDefault
		}
	}
	if v, ok := (*m.cache.Load())[n]; ok {
		return v, nil
	}
	return m.build(n)
}

// MustDriver is like Driver but panics on error.
func (m *Manager[T]) MustDriver(name ...string) T {
	v, err := m.Driver(name...)
	if err != nil {
		panic(err)
	}
	return v
}

func (m *Manager[T]) build(name string) (T, error) {
	m.mu.Lock()
	if v, ok := (*m.cache.Load())[name]; ok {
		m.mu.Unlock()
		return v, nil
	}
	if c, ok := m.building[name]; ok {
		m.mu.Unlock()
		<-c.done
		return c.v, c.err
	}
	c := &call[T]{done: make(chan struct{})}
	m.building[name] = c
	f, cfg, err := m.factoryLocked(name)
	m.mu.Unlock()

	if err == nil {
		c.v, c.err = f(name, cfg)
	} else {
		c.err = err
	}

	m.mu.Lock()
	delete(m.building, name)
	if c.err == nil {
		next := maps.Clone(*m.cache.Load())
		next[name] = c.v
		m.cache.Store(&next)
	}
	m.mu.Unlock()
	close(c.done)
	return c.v, c.err
}

func (m *Manager[T]) factoryLocked(name string) (Factory[T], map[string]any, error) {
	if m.config == nil {
		f, ok := m.factories[name]
		if !ok {
			return nil, nil, fmt.Errorf("%w: [%s]", ErrDriverNotSupported, name)
		}
		return f, nil, nil
	}
	driver, cfg, ok := m.config(name)
	if !ok {
		return nil, nil, fmt.Errorf("%w: [%s]", ErrInstanceNotDefined, name)
	}
	if driver == "" {
		return nil, nil, fmt.Errorf("instance [%s] does not specify a driver: %w", name, ErrDriverNotSupported)
	}
	f, ok := m.factories[driver]
	if !ok {
		return nil, nil, fmt.Errorf("%w: [%s] for instance [%s]", ErrDriverNotSupported, driver, name)
	}
	return f, cfg, nil
}

// Drivers returns a copy of the cached drivers, keyed by name.
func (m *Manager[T]) Drivers() map[string]T {
	return maps.Clone(*m.cache.Load())
}

// Forget removes the named drivers from the cache, so the next Driver call
// builds them again. With no names it removes the default. Forgotten drivers
// are not closed.
func (m *Manager[T]) Forget(names ...string) {
	if len(names) == 0 {
		names = []string{m.DefaultName()}
	}
	m.mu.Lock()
	next := maps.Clone(*m.cache.Load())
	for _, n := range names {
		delete(next, n)
	}
	m.cache.Store(&next)
	m.mu.Unlock()
}

// Close closes every cached driver that implements io.Closer, empties the
// cache, and returns the joined errors.
func (m *Manager[T]) Close() error {
	m.mu.Lock()
	old := *m.cache.Load()
	empty := map[string]T{}
	m.cache.Store(&empty)
	m.mu.Unlock()

	var errs []error
	for name, d := range old {
		if c, ok := any(d).(io.Closer); ok {
			if err := c.Close(); err != nil {
				errs = append(errs, fmt.Errorf("closing driver [%s]: %w", name, err))
			}
		}
	}
	return errors.Join(errs...)
}
