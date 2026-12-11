package foundation

import (
	"github.com/samehelhawary/golara-framework/config/env"
	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/hash"
)

// Hash returns the application's hash manager: it hashes with the
// configured default driver (hashing.driver).
func (a *App) Hash() *hash.Manager { return a.hash }

// defaultHashingConfig is the source framework's config/hashing.php.
func defaultHashingConfig(e *env.Env) map[string]any {
	return map[string]any{
		"driver": e.String("HASH_DRIVER", "bcrypt"),
		"bcrypt": map[string]any{
			"rounds": e.Int("BCRYPT_ROUNDS", 12),
			"verify": e.Bool("HASH_VERIFY", true),
			"limit":  e.Int("BCRYPT_LIMIT", 0),
		},
		"argon": map[string]any{
			"memory":  e.Int("ARGON_MEMORY", 65536),
			"threads": e.Int("ARGON_THREADS", 1),
			"time":    e.Int("ARGON_TIME", 4),
			"verify":  e.Bool("HASH_VERIFY", true),
		},
		"rehash_on_login": true,
	}
}

// registerHash builds the hash manager from the configuration and binds
// it, as *hash.Manager and as hash.Hasher.
func (a *App) registerHash() {
	a.hash = hash.NewManager(hash.ConfigFromRepository(a.config))
	container.Instance(a.container, a.hash)
	container.Instance[hash.Hasher](a.container, a.hash)
}
