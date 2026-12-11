// Package memcached is the Memcached cache store for Golara: the source
// framework's MemcachedStore, MemcachedLock and MemcachedConnector on
// github.com/bradfitz/gomemcache.
//
// Register adds the "memcached" driver to a cache manager:
//
//	memcached.Register(app.Cache())
//
// with a store configured as the source framework's:
//
//	"memcached": {
//	    "driver":  "memcached",
//	    "servers": []any{map[string]any{"host": "127.0.0.1", "port": 11211, "weight": 100}},
//	}
//
// The store supports locks (add-based, as MemcachedLock) and tags (the
// generic tag set). Once a store named "memcached" exists, the
// "memcached" session driver keeps sessions in it: the application
// registers the cache-based session drivers at boot.
//
// It is a separate Go module, so applications that do not use it do not
// download its client.
package memcached
