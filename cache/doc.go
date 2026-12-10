// Package cache provides cache stores and atomic locks.
//
// This first part holds what the queue and the scheduler need: the Store
// contract on raw bytes (get, put, add, forget, increment), the Lock and
// LockProvider contracts, and three stores that implement both: memory
// (in-process), database (the source framework's cache and cache_locks
// tables) and redis (the source's key names and Lua scripts, so locks are
// shared with PHP applications using the same Redis and prefix). The
// Manager picks a store from the cache configuration.
//
//	lock := store.Lock("reports", 10*time.Second)
//	ok, err := cache.WithLock(ctx, lock, func(ctx context.Context) error { ... })
//	err = cache.BlockWith(ctx, lock, 5*time.Second, fn) // waits up to 5s, ErrLockTimeout after
//
// The typed Repository (remember, many, tags, flexible…), the file,
// failover and memoized stores and the cache commands are added on top of
// these contracts later. Values are stored as given: they are not the
// source framework's PHP serialize() format, so only locks, not values,
// are shared with PHP applications.
package cache
