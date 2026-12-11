package auth

import (
	"maps"
	"time"

	"github.com/samehelhawary/golara-framework/config"
)

// Config mirrors the source framework's config/auth.php, plus the
// settings the guards read from other files (hashing.rehash_on_login,
// app.key).
type Config struct {
	// DefaultGuard is defaults.guard ("web").
	DefaultGuard string
	// DefaultPasswords is defaults.passwords ("users").
	DefaultPasswords string
	// DefaultProvider is defaults.provider, the provider of guards that
	// name none; usually empty.
	DefaultProvider string
	// Guards are the guards by name: driver ("session", "token" or a
	// custom driver), provider, and driver options (remember for
	// session; input_key, storage_key and hash for token).
	Guards map[string]map[string]any
	// Providers are the user providers by name: driver ("strata" or its
	// alias "eloquent" with model, "database" with table and connection,
	// or a custom driver).
	Providers map[string]map[string]any
	// Passwords are the password brokers by name: provider, table or
	// driver "cache" with store, expire (minutes), throttle (seconds),
	// connection.
	Passwords map[string]map[string]any
	// PasswordTimeout is how long a password confirmation lasts
	// (password_timeout, 10800 seconds).
	PasswordTimeout time.Duration
	// Timebox is the minimum duration of a failed login attempt
	// (timebox_duration, in microseconds in the file; 200ms).
	Timebox time.Duration
	// RehashOnLogin is hashing.rehash_on_login (true).
	RehashOnLogin bool
	// HashKey is app.key.
	HashKey string
	// VerificationExpire is how long an email verification link is valid
	// (verification.expire, 60 minutes).
	VerificationExpire time.Duration
}

// DefaultConfig returns the source framework's skeleton configuration,
// with the users provider on the Strata model registered as "User" (see
// Manager.Model).
func DefaultConfig() Config {
	return Config{
		DefaultGuard:     "web",
		DefaultPasswords: "users",
		Guards: map[string]map[string]any{
			"web": {"driver": "session", "provider": "users"},
		},
		Providers: map[string]map[string]any{
			"users": {"driver": "strata", "model": "User"},
		},
		Passwords: map[string]map[string]any{
			"users": {"provider": "users", "table": "password_reset_tokens", "expire": 60, "throttle": 60},
		},
		PasswordTimeout:    10800 * time.Second,
		Timebox:            DefaultTimebox,
		RehashOnLogin:      true,
		VerificationExpire: 60 * time.Minute,
	}
}

// ConfigFromRepository reads the "auth" section over DefaultConfig. A
// guards, providers or passwords map in the file replaces the default one.
func ConfigFromRepository(r *config.Repository) Config {
	c := DefaultConfig()
	str := func(key string, dst *string) {
		if v, err := r.String(key); err == nil && v != "" {
			*dst = v
		}
	}
	str("auth.defaults.guard", &c.DefaultGuard)
	str("auth.defaults.passwords", &c.DefaultPasswords)
	str("auth.defaults.provider", &c.DefaultProvider)
	str("app.key", &c.HashKey)
	sections := func(key string, dst *map[string]map[string]any) {
		m, err := r.Map(key)
		if err != nil || m == nil {
			return
		}
		out := make(map[string]map[string]any, len(m))
		for name, v := range m {
			if sub, ok := v.(map[string]any); ok {
				out[name] = maps.Clone(sub)
			}
		}
		*dst = out
	}
	sections("auth.guards", &c.Guards)
	sections("auth.providers", &c.Providers)
	sections("auth.passwords", &c.Passwords)
	if r.Has("auth.password_timeout") {
		c.PasswordTimeout = time.Duration(config.Get[int](r, "auth.password_timeout")) * time.Second
	}
	if r.Has("auth.timebox_duration") {
		c.Timebox = time.Duration(config.Get[int](r, "auth.timebox_duration")) * time.Microsecond
	}
	if r.Has("auth.verification.expire") {
		c.VerificationExpire = time.Duration(config.Get[int](r, "auth.verification.expire")) * time.Minute
	}
	if r.Has("hashing.rehash_on_login") {
		c.RehashOnLogin = config.Get[bool](r, "hashing.rehash_on_login")
	}
	return c
}

// stringOpt returns the string option key of a config section.
func stringOpt(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return s
}

// intOpt returns the integer option key of a config section, or def.
func intOpt(m map[string]any, key string, def int) int {
	switch v := m[key].(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	}
	return def
}

// boolOpt returns the boolean option key of a config section.
func boolOpt(m map[string]any, key string) bool {
	b, _ := m[key].(bool)
	return b
}
