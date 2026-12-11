// Package cache provides the cache: stores, the Repository over them,
// typed helpers, tags, atomic locks and the store manager, ported from
// the source framework's Illuminate\Cache.
//
// Stores keep raw bytes (the Store contract: get, many, put, putMany,
// add, forget, increment, decrement, forever, touch, flush):
//
//   - memory: in-process (the source's array store), a sharded LRU bounded
//     in size;
//   - file: one file per key in the source's format (expiration then
//     value, sha1-named), with OS file locks;
//   - database: the source's cache and cache_locks tables;
//   - redis: the source's key names, Lua scripts and tag sets;
//   - null, failover (the first store that works) and memoized (per
//     request, see Manager.Memo).
//
// A Repository adds the source framework's cache API on top: Remember
// (with singleflight: concurrent misses compute once), Flexible
// (stale-while-revalidate, refreshed after the request through
// concurrency.Defer under a lock), tags, locks and the cache events. The
// typed helpers encode values once, with the Repository's Codec (JSON by
// default, PHPCodec for values shared with PHP applications):
//
//	repo, _ := app.Cache().Repository()
//	n, err := cache.Remember(ctx, repo, "users:count", 10*time.Minute, countUsers)
//	u, ok, err := cache.Get[User](ctx, repo, "user:1")
//	stats, err := cache.Flexible(ctx, repo, "stats", 5*time.Minute, 15*time.Minute, computeStats)
//	tagged, _ := repo.Tags("people", "authors")
//
// Locks are shared with PHP applications using the same store and
// prefix:
//
//	lock := store.Lock("reports", 10*time.Second)
//	ok, err := cache.WithLock(ctx, lock, func(ctx context.Context) error { ... })
//	err = cache.BlockWith(ctx, lock, 5*time.Second, fn) // waits up to 5s, ErrLockTimeout after
//
// The Manager picks a store from the cache configuration: Store returns
// the raw store (what the queue and the scheduler use), Repository the
// cache API over it.
package cache
