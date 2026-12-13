# Cache

The cache stores the results of expensive work (queries, API calls, rendered fragments) for later requests.

## Configuration

`CACHE_STORE` selects the default store:

| Store | Keeps data in |
|---|---|
| `array` | Process memory (the default); lost on restart and not shared between servers |
| `file` | `storage/framework/cache/data` |
| `database` | The `cache` table (create it with `go run ./cmd/app make:cache-table` and migrate) |
| `redis` | [Redis](../database/redis.md) (the `cache` connection) |
| `failover` | The first working store of a list |
| `null` | Nowhere |

Memcached and DynamoDB stores are in the `contrib` modules. `CACHE_PREFIX` prefixes every key.

## Using the cache

`app.Cache()` returns the cache manager. `Repository()` returns the default store, `Repository("redis")` another one. The package functions are generic: values are encoded as JSON, and decoded into the type you ask for.

```go
func cacheExamples(ctx context.Context, app *foundation.App) error {
	store, err := app.Cache().Repository()
	if err != nil {
		return err
	}

	if err := cache.Put(ctx, store, "greeting", "hello", 10*time.Minute); err != nil {
		return err
	}
	greeting, ok, err := cache.Get[string](ctx, store, "greeting")
	if err != nil {
		return err
	}
	if !ok {
		greeting = "missing"
	}

	count, err := cache.GetOr(ctx, store, "visits", 0)
	if err != nil {
		return err
	}

	added, err := cache.Add(ctx, store, "lock-key", true, time.Minute) // only when missing
	if err != nil {
		return err
	}

	_, _ = store.Increment(ctx, "visits", 1)
	_, _ = store.Forget(ctx, "greeting")
	_ = cache.Forever(ctx, store, "settings", map[string]string{"theme": "dark"})

	log.Info(ctx, "cache", "greeting", greeting, "count", count, "added", added)
	return nil
}
```

### Retrieve or compute

`Remember` returns the cached value, or computes it, stores it for the given time and returns it:

```go
type Stats struct {
	Users int `json:"users"`
	Posts int `json:"posts"`
}

func stats(ctx context.Context, store *cache.Repository) (Stats, error) {
	return cache.Remember(ctx, store, "stats", time.Hour, func(ctx context.Context) (Stats, error) {
		return computeStats(ctx)
	})
}

func computeStats(ctx context.Context) (Stats, error) { return Stats{Users: 10, Posts: 20}, nil }
```

`RememberForever` stores without an expiry. `Flexible` serves a stale value while it is recomputed in the background ("stale while revalidate"), as the source framework's `Cache::flexible` does.

## Tags

The `array` and `redis` stores (not `file` or `database`, as in the source framework) can tag keys and flush them together:

```go
func tagged(ctx context.Context, store *cache.Repository) error {
	people, err := store.Tags("people", "artists")
	if err != nil {
		return err
	}
	if err := cache.Put(ctx, people, "john", "John", time.Hour); err != nil {
		return err
	}
	return people.Flush(ctx) // removes every key with these tags
}
```

## Atomic locks

A lock makes sure only one process does something at a time, across servers when the store is shared:

```go
func processPodcast(ctx context.Context, app *foundation.App) error {
	lock, err := app.Cache().Lock("podcast:42", 10*time.Second)
	if err != nil {
		return err
	}
	acquired, err := cache.WithLock(ctx, lock, func(ctx context.Context) error {
		// Only one process runs this at a time.
		return nil
	})
	if err != nil {
		return err
	}
	if !acquired {
		log.Info(ctx, "another process is working on it")
	}
	return nil
}
```

`lock.Block(ctx, 5*time.Second)` waits for the lock instead, and `Release` frees it.

## Clearing the cache

```sh
go run ./cmd/app cache:clear
go run ./cmd/app cache:forget greeting
```

API reference: [`cache`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/cache).
