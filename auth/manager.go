package auth

import (
	"context"
	"fmt"
	"maps"
	"sync"
	"sync/atomic"
	"time"

	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/http"
)

// GuardFactory builds a guard of a custom driver for one request, the
// source framework's Auth::extend callback. cfg is the guard's section of
// the configuration.
type GuardFactory func(c *http.Ctx, name string, cfg map[string]any) (Guard, error)

// ProviderFactory builds a user provider of a custom driver, the source
// framework's Auth::provider callback. cfg is the provider's section of
// the configuration.
type ProviderFactory func(cfg map[string]any) (UserProvider, error)

// ModelProviderFactory builds the user provider of a Strata model; see
// Manager.Model.
type ModelProviderFactory func(h Hasher) UserProvider

// Option configures a Manager.
type Option func(*Manager)

// WithHasher sets the function returning the password hasher, called
// when a provider or guard first needs it.
func WithHasher(fn func() (Hasher, error)) Option { return func(m *Manager) { m.hasherFn = fn } }

// WithDatabase sets the connections the "database" provider and the
// database password token repository use.
func WithDatabase(db ConnectionResolver) Option { return func(m *Manager) { m.db = db } }

// WithEvents sets the dispatcher of the auth events; without it the
// request's dispatcher is used (events.From).
func WithEvents(d *events.Dispatcher) Option { return func(m *Manager) { m.events = d } }

// WithCookieOptions sets the attributes of the "remember me" cookie.
func WithCookieOptions(o CookieOptions) Option { return func(m *Manager) { m.cookie = o } }

// Manager creates guards and user providers from the configuration: the
// source framework's AuthManager. It is shared by all requests; the
// guards it returns belong to one request and are cached on it.
type Manager struct {
	cfg      Config
	defGuard atomic.Pointer[string]
	hasherFn func() (Hasher, error)
	db       ConnectionResolver
	events   *events.Dispatcher
	cookie   CookieOptions

	mu            sync.RWMutex
	creators      map[string]GuardFactory
	providerFuncs map[string]ProviderFactory
	models        map[string]ModelProviderFactory
	providers     map[string]UserProvider

	hasherOnce sync.Once
	hasher     Hasher
	hasherErr  error
}

// NewManager returns a manager for the configuration.
func NewManager(cfg Config, opts ...Option) *Manager {
	m := &Manager{
		cfg:           cfg,
		creators:      map[string]GuardFactory{},
		providerFuncs: map[string]ProviderFactory{},
		models:        map[string]ModelProviderFactory{},
		providers:     map[string]UserProvider{},
	}
	for _, o := range opts {
		o(m)
	}
	return m
}

// Config returns the configuration.
func (m *Manager) Config() Config { return m.cfg }

// Events returns the dispatcher set with WithEvents, or nil.
func (m *Manager) Events() *events.Dispatcher { return m.events }

// Database returns the connections set with WithDatabase, or nil.
func (m *Manager) Database() ConnectionResolver { return m.db }

// Hasher returns the password hasher.
func (m *Manager) Hasher() (Hasher, error) {
	m.hasherOnce.Do(func() {
		if m.hasherFn == nil {
			m.hasherErr = fmt.Errorf("auth: no password hasher is configured")
			return
		}
		m.hasher, m.hasherErr = m.hasherFn()
	})
	return m.hasher, m.hasherErr
}

// DefaultDriver returns the default guard name: defaults.guard, or the
// one set with SetDefaultDriver.
func (m *Manager) DefaultDriver() string {
	if p := m.defGuard.Load(); p != nil {
		return *p
	}
	return m.cfg.DefaultGuard
}

// SetDefaultDriver changes the default guard for all requests. Use
// ShouldUse to change it for one request.
func (m *Manager) SetDefaultDriver(name string) { m.defGuard.Store(&name) }

// Extend registers a custom guard driver, the source framework's
// Auth::extend.
func (m *Manager) Extend(driver string, f GuardFactory) *Manager {
	m.mu.Lock()
	m.creators[driver] = f
	m.mu.Unlock()
	return m
}

// ViaRequest registers a guard driver that authenticates with fn, the
// source framework's Auth::viaRequest. The guard's provider is the one
// its configuration names.
func (m *Manager) ViaRequest(driver string, fn RequestGuardFunc) *Manager {
	return m.Extend(driver, func(c *http.Ctx, name string, cfg map[string]any) (Guard, error) {
		p, err := m.CreateUserProvider(stringOpt(cfg, "provider"))
		if err != nil {
			return nil, err
		}
		return NewRequestGuard(name, fn, c, p), nil
	})
}

// Provider registers a custom user provider driver, the source
// framework's Auth::provider.
func (m *Manager) Provider(driver string, f ProviderFactory) *Manager {
	m.mu.Lock()
	m.providerFuncs[driver] = f
	m.mu.Unlock()
	return m
}

// Model registers the user provider of a Strata model under the name the
// "model" option of a "strata" provider gives (the source framework's
// model class name). foundation.AuthModel registers authprovider.New[T]:
//
//	m.Model("User", func(h auth.Hasher) auth.UserProvider { return authprovider.New[*User](h) })
func (m *Manager) Model(name string, f ModelProviderFactory) *Manager {
	m.mu.Lock()
	m.models[name] = f
	for k := range m.providers {
		delete(m.providers, k)
	}
	m.mu.Unlock()
	return m
}

// CreateUserProvider returns the user provider configured under name, or
// under defaults.provider when name is empty. It returns nil without an
// error when there is no such configuration, as the source does.
// Providers are built once and shared.
func (m *Manager) CreateUserProvider(name string) (UserProvider, error) {
	if name == "" {
		name = m.cfg.DefaultProvider
	}
	if name == "" {
		return nil, nil
	}
	m.mu.RLock()
	p, ok := m.providers[name]
	m.mu.RUnlock()
	if ok {
		return p, nil
	}
	cfg, ok := m.cfg.Providers[name]
	if !ok {
		return nil, nil
	}
	p, err := m.buildProvider(cfg)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	m.providers[name] = p
	m.mu.Unlock()
	return p, nil
}

func (m *Manager) buildProvider(cfg map[string]any) (UserProvider, error) {
	driver := stringOpt(cfg, "driver")
	m.mu.RLock()
	custom, ok := m.providerFuncs[driver]
	m.mu.RUnlock()
	if ok {
		return custom(maps.Clone(cfg))
	}
	switch driver {
	case "database":
		if m.db == nil {
			return nil, fmt.Errorf("auth: the database user provider needs a database (WithDatabase)")
		}
		h, err := m.Hasher()
		if err != nil {
			return nil, err
		}
		table := stringOpt(cfg, "table")
		if table == "" {
			table = "users"
		}
		return NewDatabaseUserProvider(m.db, stringOpt(cfg, "connection"), table, h), nil
	case "strata", "eloquent":
		model := stringOpt(cfg, "model")
		m.mu.RLock()
		f, ok := m.models[model]
		m.mu.RUnlock()
		if !ok {
			return nil, fmt.Errorf("auth: the user model [%s] is not registered (register it with foundation.AuthModel or Manager.Model)", model)
		}
		h, err := m.Hasher()
		if err != nil {
			return nil, err
		}
		return f(h), nil
	}
	return nil, fmt.Errorf("Authentication user provider [%s] is not defined.", driver) //nolint:revive,staticcheck // the source framework's message
}

// requestState is the auth state of one request: its guards and the
// guard ShouldUse selected.
type requestState struct {
	c      *http.Ctx
	guards map[string]Guard
	def    string
	acting *acting
}

type stateKey struct{ m *Manager }

func (m *Manager) state(c *http.Ctx) *requestState {
	if v, ok := c.Get(stateKey{m}); ok {
		return v.(*requestState)
	}
	st := &requestState{c: c, guards: map[string]Guard{}}
	if a, ok := c.Context().Value(actingKey{}).(*acting); ok {
		st.acting, st.def = a, a.def
	}
	c.Set(stateKey{m}, st)
	return st
}

// DefaultGuard returns the request's default guard: the one ShouldUse
// selected, else DefaultDriver.
func (m *Manager) DefaultGuard(c *http.Ctx) string {
	if c != nil {
		// state applies the users a test acts as, which pick the default.
		if d := m.state(c).def; d != "" {
			return d
		}
	}
	return m.DefaultDriver()
}

// ShouldUse makes name the default guard for the rest of the request, as
// the auth middleware does for the guard that authenticated it.
func (m *Manager) ShouldUse(c *http.Ctx, name string) {
	if name == "" {
		name = m.DefaultDriver()
	}
	m.state(c).def = name
}

// Guard returns the request's guard named name, or its default guard.
// Guards are built on first use and cached on the request.
func (m *Manager) Guard(c *http.Ctx, name ...string) (Guard, error) {
	n := ""
	if len(name) > 0 {
		n = name[0]
	}
	if n == "" {
		n = m.DefaultGuard(c)
	}
	if c == nil {
		return m.resolve(nil, n)
	}
	st := m.state(c)
	if g, ok := st.guards[n]; ok {
		return g, nil
	}
	g, err := m.resolve(c, n)
	if err != nil {
		return nil, err
	}
	st.guards[n] = g
	if st.acting != nil {
		if u, ok := st.acting.users[n]; ok && u != nil {
			if err := g.SetUser(u); err != nil {
				return nil, err
			}
			if fn, ok := c.Context().Value(actingObserverKey{}).(func(string, Authenticatable)); ok && fn != nil {
				c.AfterResponse(func(*http.Ctx) {
					u, _ := g.User()
					fn(n, u)
				})
			}
		}
	}
	return g, nil
}

// HasResolvedGuards reports whether the request built any guard.
func (m *Manager) HasResolvedGuards(c *http.Ctx) bool {
	v, ok := c.Get(stateKey{m})
	return ok && len(v.(*requestState).guards) > 0
}

// ForgetGuards drops the request's guards.
func (m *Manager) ForgetGuards(c *http.Ctx) {
	if v, ok := c.Get(stateKey{m}); ok {
		clear(v.(*requestState).guards)
	}
}

func (m *Manager) resolve(c *http.Ctx, name string) (Guard, error) {
	cfg, ok := m.cfg.Guards[name]
	if !ok {
		return nil, fmt.Errorf("Auth guard [%s] is not defined.", name) //nolint:revive,staticcheck // the source framework's message
	}
	driver := stringOpt(cfg, "driver")
	m.mu.RLock()
	custom, ok := m.creators[driver]
	m.mu.RUnlock()
	if ok {
		return custom(c, name, maps.Clone(cfg))
	}
	switch driver {
	case "session":
		return m.createSessionGuard(c, name, cfg)
	case "token":
		p, err := m.CreateUserProvider(stringOpt(cfg, "provider"))
		if err != nil {
			return nil, err
		}
		return NewTokenGuard(name, p, c, TokenGuardOptions{
			InputKey:   stringOpt(cfg, "input_key"),
			StorageKey: stringOpt(cfg, "storage_key"),
			Hash:       boolOpt(cfg, "hash"),
		}), nil
	}
	return nil, fmt.Errorf("Auth driver [%s] for guard [%s] is not defined.", driver, name) //nolint:revive,staticcheck // the source framework's message
}

func (m *Manager) createSessionGuard(c *http.Ctx, name string, cfg map[string]any) (Guard, error) {
	p, err := m.CreateUserProvider(stringOpt(cfg, "provider"))
	if err != nil {
		return nil, err
	}
	// The hasher is only needed by LogoutOtherDevices; a missing one is
	// reported there as a password mismatch.
	h, _ := m.Hasher()
	opts := SessionGuardOptions{
		Hasher:        h,
		Events:        m.events,
		Timebox:       m.cfg.Timebox,
		RehashOnLogin: m.cfg.RehashOnLogin,
		HashKey:       m.cfg.HashKey,
		Cookie:        m.cookie,
	}
	if mins := intOpt(cfg, "remember", 0); mins > 0 {
		opts.RememberDuration = time.Duration(mins) * time.Minute
	}
	return NewSessionGuard(name, p, c, opts), nil
}

// User returns the authenticated user of the request's guard named name
// (the default guard when omitted).
func (m *Manager) User(c *http.Ctx, guard ...string) (Authenticatable, error) {
	g, err := m.Guard(c, guard...)
	if err != nil {
		return nil, err
	}
	return g.User()
}

// RequestFrom returns the request ctx belongs to: ctx is the request's
// *http.Ctx or a context derived from it (the context views render
// with, for one).
func (m *Manager) RequestFrom(ctx context.Context) (*http.Ctx, bool) {
	if ctx == nil {
		return nil, false
	}
	if st, ok := ctx.Value(stateKey{m}).(*requestState); ok {
		return st.c, true
	}
	c := http.FromContext(ctx)
	return c, c != nil
}

// CheckFrom reports whether the request ctx belongs to is authenticated
// on the guard (the default guard when ""); false outside requests.
func (m *Manager) CheckFrom(ctx context.Context, guard string) bool {
	c, ok := m.RequestFrom(ctx)
	if !ok {
		return false
	}
	g, err := m.Guard(c, guard)
	return err == nil && g.Check()
}

// UserFrom returns the authenticated user of the request ctx belongs to:
// ctx is the request's *http.Ctx or a context derived from it. It returns
// nil for other contexts. Gates use it to find the current user.
func (m *Manager) UserFrom(ctx context.Context) (Authenticatable, error) {
	if c, ok := m.RequestFrom(ctx); ok {
		return m.User(c)
	}
	return nil, nil
}

// ActingAs authenticates user for the rest of the request on the guard
// (the default guard when omitted) and makes that guard the default, as
// the source framework's actingAs does in tests.
func (m *Manager) ActingAs(c *http.Ctx, user Authenticatable, guard ...string) error {
	g, err := m.Guard(c, guard...)
	if err != nil {
		return err
	}
	if err := g.SetUser(user); err != nil {
		return err
	}
	m.ShouldUse(c, g.Name())
	return nil
}

// acting is the users a test authenticates its requests as, by guard.
type acting struct {
	users map[string]Authenticatable
	def   string
}

type actingKey struct{}

// WithActingAs returns a copy of ctx whose requests are authenticated as
// user on the named guard, which also becomes their default guard: the
// request-scoped form of ActingAs that test clients put in each request's
// context (the source framework's actingAs in HTTP tests). guard must be
// a guard name, not "". Calls stack: each guard keeps its latest user. A
// nil user only makes guard the default: it authenticates as usual.
func WithActingAs(ctx context.Context, user Authenticatable, guard string) context.Context {
	next := &acting{users: map[string]Authenticatable{}, def: guard}
	if prev, ok := ctx.Value(actingKey{}).(*acting); ok {
		maps.Copy(next.users, prev.users)
	}
	next.users[guard] = user
	return context.WithValue(ctx, actingKey{}, next)
}

type actingObserverKey struct{}

// WithActingAsObserver returns a copy of ctx whose requests tell fn, after
// the response, the user each guard given a WithActingAs user ended the
// request with: nil when the request logged it out, another user when it
// logged one in. Test clients use it to carry that into later requests,
// as the source framework's test application keeps its guards between
// requests.
func WithActingAsObserver(ctx context.Context, fn func(guard string, user Authenticatable)) context.Context {
	return context.WithValue(ctx, actingObserverKey{}, fn)
}
