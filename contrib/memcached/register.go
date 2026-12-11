package memcached

import (
	"fmt"

	"github.com/samehelhawary/golara-framework/cache"
)

// Factory builds "memcached" stores from their configuration: the source
// framework's CacheManager::createMemcachedDriver. The prefix is the
// store's "prefix", or the cache prefix.
func Factory(m *cache.Manager, name string, cfg map[string]any) (cache.LockStore, error) {
	c, err := ConfigFrom(cfg)
	if err != nil {
		return nil, fmt.Errorf("cache: store [%s]: %w", name, err)
	}
	if p, ok := cfg["prefix"]; !ok || p == nil {
		c.Prefix = m.Prefix()
	}
	cl, err := NewClient(c)
	if err != nil {
		return nil, fmt.Errorf("cache: store [%s]: %w", name, err)
	}
	return New(cl, c.Prefix), nil
}

// Register adds the "memcached" driver to m.
func Register(m *cache.Manager) { m.Extend("memcached", Factory) }
