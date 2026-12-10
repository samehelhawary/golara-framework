// Package redis provides the Redis connection manager: named connections
// configured under database.redis, as in the source framework, opened
// lazily and cached.
//
//	m := redis.NewManager(cfg)
//	conn, err := m.Connection("cache")
//	conn.Set(ctx, conn.Key("greeting"), "hi", 0)
//
// A Conn embeds a go-redis client, so every Redis command is available on
// it. The source framework's phpredis connections add the configured
// prefix (options.prefix) to every key transparently; go-redis has no
// such option, so code that should honour the prefix builds its keys
// with Conn.Key. The framework's cache store, locks and queue do.
//
// Only single-node connections are configured now; clusters and sentinel
// connections, command events and the throttle and funnel limiters come
// with the rest of the cache and Redis work.
package redis
