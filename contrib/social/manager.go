package social

import (
	"fmt"
	stdhttp "net/http"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

// Manager holds the configured services and builds their drivers.
type Manager struct {
	cfg    Config
	client *stdhttp.Client

	mu         sync.Mutex
	drivers    map[string]Driver
	extensions map[string]Factory
	fakes      map[string]*User
}

// Option configures a Manager.
type Option func(*Manager)

// WithHTTPClient sets the client that exchanges codes and reads
// accounts; by default one with a 10 second timeout.
func WithHTTPClient(c *stdhttp.Client) Option { return func(m *Manager) { m.client = c } }

// WithDriver adds a driver, as Extend does: services whose Driver is
// name use f.
func WithDriver(name string, f Factory) Option { return func(m *Manager) { m.Extend(name, f) } }

// New returns a Manager for cfg.
func New(cfg Config, opts ...Option) *Manager {
	m := &Manager{cfg: cfg, client: &stdhttp.Client{Timeout: 10 * time.Second}, drivers: map[string]Driver{}, extensions: map[string]Factory{}}
	if m.cfg.Services == nil {
		m.cfg.Services = map[string]ServiceConfig{}
	}
	for _, o := range opts {
		o(m)
	}
	return m
}

// Extend adds a driver: services whose Driver is name use f.
func (m *Manager) Extend(name string, f Factory) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.extensions[name] = f
	clear(m.drivers)
}

// Service returns the configuration of the service called name, and
// whether it is enabled: configured with a client id, or faked.
func (m *Manager) Service(name string) (ServiceConfig, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.cfg.Services[name]
	if _, faked := m.fakes[name]; faked {
		if !ok {
			s = ServiceConfig{Driver: name, Label: labelFor(name)}
		}
		return s, true
	}
	return s, ok && s.ClientID != ""
}

func labelFor(name string) string {
	if l, ok := labels[name]; ok {
		return l
	}
	return name
}

// driver returns the driver of an enabled service.
func (m *Manager) driver(name string) (Driver, ServiceConfig, error) {
	s, ok := m.Service(name)
	if !ok {
		return nil, s, fmt.Errorf("%w: %q", ErrUnknownProvider, name)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if d, ok := m.drivers[name]; ok {
		return d, s, nil
	}
	f, ok := m.extensions[s.Driver]
	if !ok {
		f, ok = factories[s.Driver]
	}
	if !ok {
		return nil, s, fmt.Errorf("social: %s: unknown driver %q", name, s.Driver)
	}
	d, err := f(s)
	if err != nil {
		return nil, s, err
	}
	m.drivers[name] = d
	return d, s, nil
}

func (m *Manager) fake(name string) (*User, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.fakes[name]
	return u, ok
}

// Service is an enabled service, for a sign-in button.
type Service struct {
	// Name is the service's name in the URLs: /auth/{name}/redirect.
	Name string `json:"name"`
	// Label is the name to show: "GitHub".
	Label string `json:"label"`
}

// Enabled returns the enabled services: the built-in ones in the order
// of Builtin, then the others by name.
func (m *Manager) Enabled() []Service {
	m.mu.Lock()
	names := make([]string, 0, len(m.cfg.Services)+len(m.fakes))
	for n := range m.cfg.Services {
		names = append(names, n)
	}
	for n := range m.fakes {
		if _, ok := m.cfg.Services[n]; !ok {
			names = append(names, n)
		}
	}
	m.mu.Unlock()
	slices.SortFunc(names, func(a, b string) int {
		ia, ib := slices.Index(Builtin, a), slices.Index(Builtin, b)
		switch {
		case ia >= 0 && ib >= 0:
			return ia - ib
		case ia >= 0:
			return -1
		case ib >= 0:
			return 1
		}
		return compare(a, b)
	})
	var out []Service
	for _, n := range names {
		if s, ok := m.Service(n); ok {
			out = append(out, Service{Name: n, Label: s.Label})
		}
	}
	return out
}

func compare(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

var defaultManager atomic.Pointer[Manager]

// Default returns the manager the package functions use: the one the
// Provider installed, or nil.
func Default() *Manager { return defaultManager.Load() }

// SetDefault installs m as the default manager and returns the previous
// one.
func SetDefault(m *Manager) *Manager { return defaultManager.Swap(m) }
