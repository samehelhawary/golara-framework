package cache

import (
	"context"
	"fmt"
	"io/fs"
	"sync"
	"time"

	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/redis"
	"github.com/samehelhawary/golara-framework/support/str"
)

// Config is the cache configuration.
type Config struct {
	Default string // cache.default: "array" when unset
	// Prefix is cache.prefix: slug(app.name) + "-cache-" when unset, as
	// in the source framework.
	Prefix string
	// Stores are cache.stores, keyed by name; each has a "driver" and the
	// driver's keys.
	Stores map[string]map[string]any
}

// ConfigFromRepository reads the cache section.
func ConfigFromRepository(r *config.Repository) Config {
	c := Config{Default: "array", Stores: map[string]map[string]any{}}
	if v, err := r.String("cache.default"); err == nil && v != "" {
		c.Default = v
	}
	app := "golara"
	if v, err := r.String("app.name"); err == nil && v != "" {
		app = v
	}
	c.Prefix = str.Slug(app) + "-cache-"
	if v, ok := r.Lookup("cache.prefix"); ok && v != nil {
		c.Prefix = fmt.Sprint(v)
	}
	if raw, ok := r.Get("cache.stores").(map[string]any); ok {
		for name, v := range raw {
			if m, ok := v.(map[string]any); ok {
				c.Stores[name] = m
			}
		}
	}
	return c
}

// StoreFactory builds a store from its configuration.
type StoreFactory func(m *Manager, name string, cfg map[string]any) (LockStore, error)

// Manager resolves the configured stores by name and caches them: the
// source framework's CacheManager. Store returns a raw store (what the
// queue and the scheduler use); Repository returns the cache API over
// it. The database and redis drivers need the resolvers given to
// NewManager.
//
// Besides the source framework's keys, a store's configuration may set
// "serialization": "php" to keep values in PHP's serialize() format
// (PHPCodec, shared with PHP applications), and an array store
// "max_bytes" to bound its size (DefaultMemoryMaxBytes by default).
type Manager struct {
	cfg   Config
	db    DBResolver
	redis *redis.Manager

	mu        sync.Mutex
	stores    map[string]LockStore
	repos     map[string]*Repository
	factories map[string]StoreFactory
	events    *events.Dispatcher
}

// NewManager returns a manager for cfg; db and rds may be nil when no
// store uses them.
func NewManager(cfg Config, db DBResolver, rds *redis.Manager) *Manager {
	if cfg.Default == "" {
		cfg.Default = "array"
	}
	if cfg.Stores == nil {
		cfg.Stores = map[string]map[string]any{}
	}
	return &Manager{cfg: cfg, db: db, redis: rds, stores: map[string]LockStore{}, repos: map[string]*Repository{}, factories: map[string]StoreFactory{}}
}

// SetEvents sets the dispatcher of the cache events; Repositories
// resolved afterwards use it, except those of stores configured with
// "events": false.
func (m *Manager) SetEvents(d *events.Dispatcher) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.events = d
}

// Events returns the dispatcher of the cache events.
func (m *Manager) Events() *events.Dispatcher {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.events
}

func (m *Manager) storeName(name []string) string {
	if len(name) > 0 && name[0] != "" {
		return name[0]
	}
	return m.cfg.Default
}

// Repository returns the Repository of the named store, the default one
// without a name.
func (m *Manager) Repository(name ...string) (*Repository, error) {
	n := m.storeName(name)
	m.mu.Lock()
	r, ok := m.repos[n]
	m.mu.Unlock()
	if ok {
		return r, nil
	}
	s, err := m.Store(n)
	if err != nil {
		return nil, err
	}
	cfg := m.cfg.Stores[n]
	opts := []RepositoryOption{WithName(n), WithCodec(codecFor(cfg))}
	m.mu.Lock()
	defer m.mu.Unlock()
	if r, ok := m.repos[n]; ok {
		return r, nil
	}
	if ev, ok := cfg["events"].(bool); m.events != nil && (!ok || ev) && strOf(cfg["driver"]) != "failover" {
		opts = append(opts, WithEvents(m.events))
	}
	r = NewRepository(s, opts...)
	m.repos[n] = r
	return r, nil
}

func phpValues(cfg map[string]any) bool { return strOf(cfg["serialization"]) == "php" }

func codecFor(cfg map[string]any) Codec {
	if phpValues(cfg) {
		return PHPCodec{RawNumbers: strOf(cfg["driver"]) == "redis"}
	}
	return JSONCodec{}
}

// Memo returns the memoized Repository of the named store for the
// request or job of ctx (the source framework's Cache::memo()): reads of
// a key reach the store once. The memo lives in ctx's container scope
// (or a WithMemos context); without one each call returns a new memo.
func (m *Manager) Memo(ctx context.Context, name ...string) (*Repository, error) {
	n := m.storeName(name)
	memos := memosFrom(ctx)
	if memos != nil {
		memos.mu.Lock()
		r, ok := memos.repos[n]
		memos.mu.Unlock()
		if ok {
			return r, nil
		}
	}
	inner, err := m.Repository(n)
	if err != nil {
		return nil, err
	}
	r := NewRepository(NewMemoized(inner), WithName(n), WithCodec(inner.codec), WithDefaultTTL(inner.defaultTTL))
	if memos == nil {
		return r, nil
	}
	memos.mu.Lock()
	defer memos.mu.Unlock()
	if prev, ok := memos.repos[n]; ok {
		return prev, nil
	}
	memos.repos[n] = r
	return r, nil
}

// Forget drops the resolved store and Repository of name (the default
// one without a name), so the next use builds them again: the source's
// forgetDriver.
func (m *Manager) Forget(name ...string) {
	n := m.storeName(name)
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.stores, n)
	delete(m.repos, n)
}

// Config returns the configuration.
func (m *Manager) Config() Config { return m.cfg }

// Prefix returns the cache prefix.
func (m *Manager) Prefix() string { return m.cfg.Prefix }

// DefaultStore returns the default store's name.
func (m *Manager) DefaultStore() string { return m.cfg.Default }

// Extend registers a driver.
func (m *Manager) Extend(driver string, f StoreFactory) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.factories[driver] = f
}

// Set installs a store under name, replacing any resolved one: for tests
// and custom stores.
func (m *Manager) Set(name string, s LockStore) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stores[name] = s
	delete(m.repos, name)
}

// Store returns the named store, the default one without a name. A store
// named "array" or "memory" that is not configured is a memory store.
func (m *Manager) Store(name ...string) (LockStore, error) {
	n := m.storeName(name)
	m.mu.Lock()
	if s, ok := m.stores[n]; ok {
		m.mu.Unlock()
		return s, nil
	}
	cfg, ok := m.cfg.Stores[n]
	m.mu.Unlock()
	if !ok {
		if n != "array" && n != "memory" {
			return nil, fmt.Errorf("cache: store [%s] is not defined", n)
		}
		cfg = map[string]any{"driver": "array"}
	}
	// The store is built without the lock held, so a factory may resolve
	// other stores of the manager. When two goroutines build the same
	// store at once, the first one stored wins.
	s, err := m.build(n, cfg)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if prev, ok := m.stores[n]; ok {
		return prev, nil
	}
	m.stores[n] = s
	return s, nil
}

// Lock returns a lock from the default store.
func (m *Manager) Lock(name string, ttl time.Duration, owner ...string) (Lock, error) {
	s, err := m.Store()
	if err != nil {
		return nil, err
	}
	return s.Lock(name, ttl, owner...), nil
}

func (m *Manager) build(name string, cfg map[string]any) (LockStore, error) {
	driver := strOf(cfg["driver"])
	m.mu.Lock()
	f, ok := m.factories[driver]
	m.mu.Unlock()
	if ok {
		return f(m, name, cfg)
	}
	prefix := m.cfg.Prefix
	if p, ok := cfg["prefix"]; ok && p != nil {
		prefix = strOf(p)
	}
	switch driver {
	case "array", "memory":
		return NewMemoryWith(MemoryOptions{MaxBytes: int64(intOf(cfg["max_bytes"]))}), nil
	case "file":
		path := strOf(cfg["path"])
		if path == "" {
			return nil, fmt.Errorf("cache: store [%s] needs a path", name)
		}
		return NewFile(FileOptions{
			Path:       path,
			LockPath:   strOf(cfg["lock_path"]),
			Permission: fs.FileMode(intOf(cfg["permission"])), //nolint:gosec // file modes fit
			PHPValues:  phpValues(cfg),
		}), nil
	case "failover":
		var names []string
		switch x := cfg["stores"].(type) {
		case []string:
			names = x
		case []any:
			for _, v := range x {
				names = append(names, strOf(v))
			}
		}
		if len(names) == 0 {
			return nil, fmt.Errorf("cache: store [%s] has no stores to fail over", name)
		}
		return NewFailover(names, func(n string) (LockStore, error) { return m.Store(n) }, m.events), nil
	case "null":
		return Null{}, nil
	case "database":
		if m.db == nil {
			return nil, fmt.Errorf("cache: store [%s] needs a database", name)
		}
		opts := DatabaseOptions{
			Connection:     strOf(cfg["connection"]),
			Table:          strOf(cfg["table"]),
			LockConnection: strOf(cfg["lock_connection"]),
			LockTable:      strOf(cfg["lock_table"]),
			Prefix:         prefix,
			PHPValues:      phpValues(cfg),
		}
		if l, ok := cfg["lock_lottery"].([]any); ok && len(l) == 2 {
			opts.LockLottery = [2]int{intOf(l[0]), intOf(l[1])}
		}
		if t := intOf(cfg["lock_timeout"]); t > 0 {
			opts.LockTimeout = time.Duration(t) * time.Second
		}
		return NewDatabase(m.db, opts), nil
	case "redis":
		if m.redis == nil {
			return nil, fmt.Errorf("cache: store [%s] needs redis", name)
		}
		connName := strOf(cfg["connection"])
		if connName == "" {
			connName = "default"
		}
		conn, err := m.redis.Connection(connName)
		if err != nil {
			return nil, fmt.Errorf("cache: store [%s]: %w", name, err)
		}
		lockConn := conn
		if ln := strOf(cfg["lock_connection"]); ln != "" {
			if lockConn, err = m.redis.Connection(ln); err != nil {
				return nil, fmt.Errorf("cache: store [%s]: %w", name, err)
			}
		}
		return NewRedis(conn, lockConn, prefix), nil
	case "":
		return nil, fmt.Errorf("cache: store [%s] has no driver", name)
	}
	return nil, fmt.Errorf("cache: driver [%s] is not supported", driver)
}

func strOf(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	}
	return fmt.Sprint(v)
}

func intOf(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case int64:
		return int(x)
	case float64:
		return int(x)
	case string:
		var n int
		_, _ = fmt.Sscan(x, &n)
		return n
	}
	return 0
}
