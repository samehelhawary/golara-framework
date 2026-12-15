package feature

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/http"
)

// Manager holds the feature definitions and resolves, stores and changes
// their values. The application builds one from the "features"
// configuration (app.Features()) and makes it the package default, which
// the package functions use.
type Manager struct {
	store Store

	mu       sync.RWMutex
	defs     map[string]Resolver
	scope    func(ctx context.Context) (any, error)
	report   func(ctx context.Context, err error)
	events   *events.Dispatcher
	inactive func(c *http.Ctx, names []string) error
}

// New returns a manager that stores values in store.
func New(store Store) *Manager {
	return &Manager{store: store, defs: map[string]Resolver{}}
}

// Store returns the manager's store.
func (m *Manager) Store() Store { return m.store }

// Define defines a feature: r decides its value for each scope, the
// first time the feature is checked for it.
func (m *Manager) Define(name string, r Resolver) *Manager {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.defs[name] = r
	return m
}

// Defined returns the names of the defined features, in order.
func (m *Manager) Defined() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	names := make([]string, 0, len(m.defs))
	for n := range m.defs {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}

// ResolveScopeUsing sets the scope of checks that name none: the
// application sets the current user (nil for a guest).
func (m *Manager) ResolveScopeUsing(fn func(ctx context.Context) (any, error)) *Manager {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.scope = fn
	return m
}

// ReportErrorsUsing sets where Active and the other checks that cannot
// return an error report one; they then count the feature inactive.
func (m *Manager) ReportErrorsUsing(fn func(ctx context.Context, err error)) *Manager {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.report = fn
	return m
}

// SetEvents sets the dispatcher of the manager's events (Resolved and
// the others).
func (m *Manager) SetEvents(d *events.Dispatcher) *Manager {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.events = d
	return m
}

func (m *Manager) reportError(ctx context.Context, err error) {
	m.mu.RLock()
	fn := m.report
	m.mu.RUnlock()
	if fn != nil {
		fn(ctx, err)
	}
}

func dispatch[E any](ctx context.Context, m *Manager, e E) {
	m.mu.RLock()
	d := m.events
	m.mu.RUnlock()
	if d != nil {
		if err := events.DispatchTo(ctx, d, e); err != nil {
			m.reportError(ctx, err)
		}
	}
}

// For returns the checks and changes of features for scope: a user, a
// team (see Scoper), a string or an integer; nil is the null scope.
//
//	feature.For(team).Active(ctx, "billing-v2")
func (m *Manager) For(scope any) Scoped { return Scoped{m: m, scope: scope, fixed: true} }

// current is the scope of the checks that name none.
func (m *Manager) current() Scoped { return Scoped{m: m} }

// Active reports whether the feature is active for the current user.
func (m *Manager) Active(ctx context.Context, name string) bool { return m.current().Active(ctx, name) }

// Inactive reports whether the feature is inactive for the current user.
func (m *Manager) Inactive(ctx context.Context, name string) bool {
	return m.current().Inactive(ctx, name)
}

// AllActive reports whether every one of the features is active for the
// current user.
func (m *Manager) AllActive(ctx context.Context, names ...string) bool {
	return m.current().AllActive(ctx, names...)
}

// SomeActive reports whether any of the features is active for the
// current user.
func (m *Manager) SomeActive(ctx context.Context, names ...string) bool {
	return m.current().SomeActive(ctx, names...)
}

// Value returns the feature's value for the current user.
func (m *Manager) Value(ctx context.Context, name string) (any, error) {
	return m.current().Value(ctx, name)
}

// Values returns the features' values for the current user, by name.
func (m *Manager) Values(ctx context.Context, names ...string) (map[string]any, error) {
	return m.current().Values(ctx, names...)
}

// Activate stores the feature's value for the current user: value, or
// true.
func (m *Manager) Activate(ctx context.Context, name string, value ...any) error {
	return m.current().Activate(ctx, name, value...)
}

// Deactivate stores false as the feature's value for the current user.
func (m *Manager) Deactivate(ctx context.Context, name string) error {
	return m.current().Deactivate(ctx, name)
}

// Forget removes the feature's stored value for the current user: the
// next check resolves it again.
func (m *Manager) Forget(ctx context.Context, name string) error {
	return m.current().Forget(ctx, name)
}

// ActivateForEveryone stores value, or true, for every scope that has a
// stored value. Scopes that have none yet resolve with the definition:
// change it to turn the feature on for them too.
func (m *Manager) ActivateForEveryone(ctx context.Context, name string, value ...any) error {
	v := any(true)
	if len(value) > 0 {
		v = value[0]
	}
	return m.setForEveryone(ctx, name, v)
}

// DeactivateForEveryone stores false for every scope that has a stored
// value; see ActivateForEveryone.
func (m *Manager) DeactivateForEveryone(ctx context.Context, name string) error {
	return m.setForEveryone(ctx, name, false)
}

func (m *Manager) setForEveryone(ctx context.Context, name string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := m.store.SetForAllScopes(ctx, name, raw); err != nil {
		return err
	}
	m.flushRequestCache(ctx)
	dispatch(ctx, m, UpdatedForEveryone{Name: name, Value: v})
	return nil
}

// Purge removes the stored values of the features, or of every feature:
// each scope resolves again. Purge a feature you removed from the code,
// or one whose definition changed.
func (m *Manager) Purge(ctx context.Context, names ...string) error {
	if err := m.store.Purge(ctx, names...); err != nil {
		return err
	}
	m.flushRequestCache(ctx)
	dispatch(ctx, m, Purged{Names: names})
	return nil
}

// Stored returns the names of the features with stored values.
func (m *Manager) Stored(ctx context.Context) ([]string, error) { return m.store.Stored(ctx) }

// Scoped checks and changes features for one scope (Manager.For), or for
// the current user.
type Scoped struct {
	m     *Manager
	scope any
	fixed bool
}

func (s Scoped) resolveScope(ctx context.Context) (any, error) {
	if s.fixed {
		return s.scope, nil
	}
	s.m.mu.RLock()
	fn := s.m.scope
	s.m.mu.RUnlock()
	if fn == nil {
		return nil, nil
	}
	return fn(ctx)
}

// Active reports whether the feature is active: its value is neither
// false nor nil. An error is reported (ReportErrorsUsing) and counts as
// inactive.
func (s Scoped) Active(ctx context.Context, name string) bool {
	v, err := s.Value(ctx, name)
	if err != nil {
		s.m.reportError(ctx, err)
		return false
	}
	return IsActive(v)
}

// Inactive reports whether the feature is inactive, an error included.
func (s Scoped) Inactive(ctx context.Context, name string) bool { return !s.Active(ctx, name) }

// AllActive reports whether every one of the features is active.
func (s Scoped) AllActive(ctx context.Context, names ...string) bool {
	for _, n := range names {
		if !s.Active(ctx, n) {
			return false
		}
	}
	return true
}

// SomeActive reports whether any of the features is active.
func (s Scoped) SomeActive(ctx context.Context, names ...string) bool {
	return slices.ContainsFunc(names, func(n string) bool { return s.Active(ctx, n) })
}

// Value returns the feature's value, as JSON decodes it: a bool, a
// string, a float64, a map[string]any... ValueAs decodes it into a type.
// A feature neither defined nor stored is false.
func (s Scoped) Value(ctx context.Context, name string) (any, error) {
	raw, err := s.raw(ctx, name)
	if err != nil {
		return nil, err
	}
	return decode(raw)
}

// Values returns the features' values by name.
func (s Scoped) Values(ctx context.Context, names ...string) (map[string]any, error) {
	out := make(map[string]any, len(names))
	for _, n := range names {
		v, err := s.Value(ctx, n)
		if err != nil {
			return nil, err
		}
		out[n] = v
	}
	return out, nil
}

// Activate stores the feature's value: value, or true.
func (s Scoped) Activate(ctx context.Context, name string, value ...any) error {
	v := any(true)
	if len(value) > 0 {
		v = value[0]
	}
	return s.set(ctx, name, v)
}

// Deactivate stores false as the feature's value.
func (s Scoped) Deactivate(ctx context.Context, name string) error { return s.set(ctx, name, false) }

func (s Scoped) set(ctx context.Context, name string, v any) error {
	scope, key, err := s.key(ctx)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := s.m.store.Set(ctx, name, key, raw); err != nil {
		return err
	}
	s.m.cacheFor(ctx).put(name, key, raw)
	dispatch(ctx, s.m, Updated{Name: name, Scope: scope, Value: v})
	return nil
}

// Forget removes the feature's stored value: the next check resolves it
// again.
func (s Scoped) Forget(ctx context.Context, name string) error {
	scope, key, err := s.key(ctx)
	if err != nil {
		return err
	}
	if err := s.m.store.Delete(ctx, name, key); err != nil {
		return err
	}
	s.m.cacheFor(ctx).forget(name, key)
	dispatch(ctx, s.m, Deleted{Name: name, Scope: scope})
	return nil
}

func (s Scoped) key(ctx context.Context) (any, string, error) {
	scope, err := s.resolveScope(ctx)
	if err != nil {
		return nil, "", err
	}
	key, err := ScopeKey(scope)
	return scope, key, err
}

// falseJSON is the value of inactive features.
var falseJSON = json.RawMessage("false")

// raw returns the feature's value: faked, else cached for the request,
// else stored, else resolved by its definition and stored.
func (s Scoped) raw(ctx context.Context, name string) (json.RawMessage, error) {
	if v, ok := fakeValue(name); ok {
		return v, nil
	}
	scope, key, err := s.key(ctx)
	if err != nil {
		return nil, err
	}
	cache := s.m.cacheFor(ctx)
	if v, ok := cache.get(name, key); ok {
		return v, nil
	}
	v, ok, err := s.m.store.Get(ctx, name, key)
	if err != nil {
		return nil, err
	}
	if !ok {
		v, err = s.resolve(ctx, name, scope, key)
		if err != nil {
			return nil, err
		}
	}
	cache.put(name, key, v)
	return v, nil
}

func (s Scoped) resolve(ctx context.Context, name string, scope any, key string) (json.RawMessage, error) {
	s.m.mu.RLock()
	r, ok := s.m.defs[name]
	s.m.mu.RUnlock()
	if !ok {
		dispatch(ctx, s.m, UnknownResolved{Name: name, Scope: scope})
		return falseJSON, nil
	}
	v, err := r(ctx, scope)
	if errors.Is(err, errSkip) {
		return falseJSON, nil
	}
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	stored, err := s.m.store.Add(ctx, name, key, raw)
	if err != nil {
		return nil, err
	}
	dispatch(ctx, s.m, Resolved{Name: name, Scope: scope, Value: v})
	return stored, nil
}

// IsActive reports whether a feature with value v is active: v is
// neither false nor nil.
func IsActive(v any) bool { return v != nil && v != false }

func decode(raw json.RawMessage) (any, error) {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, err
	}
	return v, nil
}

// The package default.

var defaultManager atomic.Pointer[Manager]

// Default returns the default manager: the application's, once it
// booted; until then one with a memory store.
func Default() *Manager {
	if m := defaultManager.Load(); m != nil {
		return m
	}
	defaultManager.CompareAndSwap(nil, New(NewMemory()))
	return defaultManager.Load()
}

// SetDefault makes m the default manager and returns the previous one.
func SetDefault(m *Manager) *Manager { return defaultManager.Swap(m) }

// Define defines a feature on the default manager.
func Define(name string, r Resolver) *Manager { return Default().Define(name, r) }

// For returns the checks of the default manager for scope.
func For(scope any) Scoped { return Default().For(scope) }

// Active reports whether the feature is active for the current user.
func Active(ctx context.Context, name string) bool { return Default().Active(ctx, name) }

// Inactive reports whether the feature is inactive for the current user.
func Inactive(ctx context.Context, name string) bool { return Default().Inactive(ctx, name) }

// AllActive reports whether every one of the features is active for the
// current user.
func AllActive(ctx context.Context, names ...string) bool { return Default().AllActive(ctx, names...) }

// SomeActive reports whether any of the features is active for the
// current user.
func SomeActive(ctx context.Context, names ...string) bool {
	return Default().SomeActive(ctx, names...)
}

// Value returns the feature's value for the current user.
func Value(ctx context.Context, name string) (any, error) { return Default().Value(ctx, name) }

// Values returns the features' values for the current user.
func Values(ctx context.Context, names ...string) (map[string]any, error) {
	return Default().Values(ctx, names...)
}

// Activate stores the feature's value, or true, for the current user.
func Activate(ctx context.Context, name string, value ...any) error {
	return Default().Activate(ctx, name, value...)
}

// Deactivate stores false for the current user.
func Deactivate(ctx context.Context, name string) error { return Default().Deactivate(ctx, name) }

// ValueAs returns the feature's value for the current user decoded into
// a T, or for scope when one is given. An inactive feature (false) gives
// the zero T:
//
//	color, err := feature.ValueAs[string](ctx, "purchase-button") // "" when inactive
func ValueAs[T any](ctx context.Context, name string, scope ...any) (T, error) {
	s := Default().current()
	if len(scope) > 0 {
		s = Default().For(scope[0])
	}
	return valueAs[T](ctx, s, name)
}

func valueAs[T any](ctx context.Context, s Scoped, name string) (T, error) {
	var out T
	raw, err := s.raw(ctx, name)
	if err != nil {
		return out, err
	}
	if string(raw) == "false" {
		if _, isBool := any(out).(bool); !isBool {
			return out, nil
		}
	}
	err = json.Unmarshal(raw, &out)
	return out, err
}
