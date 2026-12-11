package passwords

import (
	"encoding/base64"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/samehelhawary/golara-framework/auth"
)

// CacheResolver returns cache stores by name ("" for the default store).
type CacheResolver func(store string) (CacheStore, error)

// Manager builds the brokers configured under auth.passwords: the source
// framework's PasswordBrokerManager. Brokers are built once.
type Manager struct {
	auth  *auth.Manager
	cache CacheResolver

	mu      sync.Mutex
	brokers map[string]*Broker
	def     string
}

// NewManager returns a manager reading the configuration of a; cache
// resolves the stores of "cache" brokers and may be nil.
func NewManager(a *auth.Manager, cache CacheResolver) *Manager {
	return &Manager{auth: a, cache: cache, brokers: map[string]*Broker{}}
}

// DefaultDriver returns the default broker name (defaults.passwords).
func (m *Manager) DefaultDriver() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.def != "" {
		return m.def
	}
	return m.auth.Config().DefaultPasswords
}

// SetDefaultDriver changes the default broker.
func (m *Manager) SetDefaultDriver(name string) {
	m.mu.Lock()
	m.def = name
	m.mu.Unlock()
}

// Broker returns the broker named name, or the default one.
func (m *Manager) Broker(name ...string) (*Broker, error) {
	n := ""
	if len(name) > 0 {
		n = name[0]
	}
	if n == "" {
		n = m.DefaultDriver()
	}
	m.mu.Lock()
	b, ok := m.brokers[n]
	m.mu.Unlock()
	if ok {
		return b, nil
	}
	b, err := m.resolve(n)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	m.brokers[n] = b
	m.mu.Unlock()
	return b, nil
}

func (m *Manager) resolve(name string) (*Broker, error) {
	cfg, ok := m.auth.Config().Passwords[name]
	if !ok {
		return nil, fmt.Errorf("Password resetter [%s] is not defined.", name) //nolint:revive,staticcheck // the source framework's message
	}
	tokens, err := m.tokenRepository(cfg)
	if err != nil {
		return nil, err
	}
	provider, _ := cfg["provider"].(string)
	users, err := m.auth.CreateUserProvider(provider)
	if err != nil {
		return nil, err
	}
	if users == nil {
		return nil, fmt.Errorf("auth: password broker [%s]: user provider [%s] is not defined", name, provider)
	}
	return NewBroker(tokens, users, m.auth.Events(), m.auth.Config().Timebox), nil
}

func (m *Manager) tokenRepository(cfg map[string]any) (TokenRepository, error) {
	h, err := m.auth.Hasher()
	if err != nil {
		return nil, err
	}
	key := m.auth.Config().HashKey
	var keyBytes []byte
	if rest, ok := strings.CutPrefix(key, "base64:"); ok {
		keyBytes, _ = base64.StdEncoding.DecodeString(rest)
	} else {
		keyBytes = []byte(key)
	}
	opts := RepositoryOptions{
		Hasher:   h,
		HashKey:  keyBytes,
		Expire:   time.Duration(intOpt(cfg["expire"], 60)) * time.Minute,
		Throttle: time.Duration(intOpt(cfg["throttle"], 0)) * time.Second,
	}
	str := func(k string) string { s, _ := cfg[k].(string); return s }
	if str("driver") == "cache" {
		if m.cache == nil {
			return nil, fmt.Errorf("auth: cache password brokers need a cache")
		}
		store, err := m.cache(str("store"))
		if err != nil {
			return nil, err
		}
		return NewCacheTokenRepository(store, opts), nil
	}
	db := m.auth.Database()
	if db == nil {
		return nil, fmt.Errorf("auth: database password brokers need a database")
	}
	table := str("table")
	if table == "" {
		table = "password_reset_tokens"
	}
	return NewDatabaseTokenRepository(db, str("connection"), table, opts), nil
}

func intOpt(v any, def int) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	}
	return def
}
