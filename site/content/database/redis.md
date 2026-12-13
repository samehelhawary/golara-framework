# Redis

The `redis` package manages named connections to Redis. A connection is a [go-redis](https://pkg.go.dev/github.com/redis/go-redis/v9) client, so every Redis command is a method on it, plus the key prefix of the connection, pub/sub helpers and two distributed limiters. The cache, the queue, sessions, broadcasting and rate limiting can all run on the same connections.

## Configuration

Connections are read from the `database.redis` configuration section, which the framework fills from the environment:

| Variable | Default | Meaning |
|---|---|---|
| `REDIS_HOST` | `127.0.0.1` | Host |
| `REDIS_PORT` | `6379` | Port |
| `REDIS_USERNAME`, `REDIS_PASSWORD` | | Credentials |
| `REDIS_URL` | | A `redis://` or `rediss://` (TLS) URL; it wins over the variables above |
| `REDIS_DB` | `0` | The database of the `default` connection |
| `REDIS_CACHE_DB` | `1` | The database of the `cache` connection |
| `REDIS_PREFIX` | the application name and `-database-` | The key prefix of every connection |
| `REDIS_MAX_RETRIES` | `3` | Retries of a failed command; 0 disables them |
| `REDIS_BACKOFF_BASE`, `REDIS_BACKOFF_CAP` | `100`, `1000` | Retry backoff, in milliseconds |

Two connections exist from the start: `default` and `cache`. They point at the same server and differ in the database number. `REDIS_CLIENT` is kept for compatibility with the source framework's configuration; the client is always go-redis.

Add or change connections in `config.Configure`. A connection is a map, or just a URL:

```go
func Configure(r *config.Repository) error {
	if err := r.Set("database.redis.sessions", map[string]any{
		"host":         "10.0.0.5",
		"port":         6379,
		"password":     "secret",
		"database":     2,
		"read_timeout": 1.5, // seconds
		"pool_size":    20,
	}); err != nil {
		return err
	}
	return r.Set("database.redis.metrics", "rediss://user:secret@metrics.example.com:6380/0")
}
```

The keys a connection understands are `url`, `scheme` (`tcp` or `tls`), `host`, `port`, `username`, `password`, `database`, `prefix`, `timeout` and `read_timeout` (seconds), `name` (the client name), `max_retries`, `backoff_base` and `backoff_cap` (milliseconds) and `pool_size`.

### Sentinel and cluster

A connection with a `sentinels` list asks the sentinels for the current master; `options.service` names the monitored master (`mymaster` by default):

```go
func Configure(r *config.Repository) error {
	return r.Set("database.redis.default", map[string]any{
		"sentinels": []any{"10.0.0.1:26379", "10.0.0.2:26379", "10.0.0.3:26379"},
		"password":  "secret",
		"options":   map[string]any{"service": "primary"},
	})
}
```

A Redis Cluster is a list of seed nodes under `database.redis.clusters`. The rest of the cluster is discovered from them:

```go
func Configure(r *config.Repository) error {
	return r.Set("database.redis.clusters.jobs", []any{
		map[string]any{"host": "10.0.1.1", "port": 7000},
		"redis://10.0.1.2:7001",
	})
}
```

`app.Redis().Connection("jobs")` then returns a cluster connection, and `conn.IsCluster()` reports true. When a connection and a cluster share a name, the connection is used.

## Running commands

`app.Redis()` returns the manager. `Connection()` returns the `default` connection and `Connection("cache")` a named one. Connections open on first use and are kept until the application shuts down.

```go
import goredis "github.com/redis/go-redis/v9"

func visits(ctx context.Context, app *foundation.App) (int64, error) {
	conn, err := app.Redis().Connection()
	if err != nil {
		return 0, err
	}

	if err := conn.Set(ctx, conn.Key("greeting"), "hello", 10*time.Minute).Err(); err != nil {
		return 0, err
	}

	greeting, err := conn.Get(ctx, conn.Key("greeting")).Result()
	switch {
	case errors.Is(err, goredis.Nil):
		greeting = "" // the key does not exist
	case err != nil:
		return 0, err
	}
	_ = greeting

	return conn.Incr(ctx, conn.Key("visits")).Result()
}
```

Commands are the methods of go-redis: each returns a command value whose `Err()`, `Result()` or typed accessors give the outcome. A missing key is the error `goredis.Nil`.

### The key prefix

The source framework's Redis client adds the configured prefix to every key by itself. go-redis does not, so the prefix is explicit here: `conn.Key("visits")` returns the prefixed key, and `conn.Prefix()` the prefix. The framework's own cache store, locks, queue and limiters use it. Use it for your keys too, so that several applications can share a server, and always when a PHP application reads the same keys.

## Pipelines and transactions

A pipeline sends several commands in one round trip. `TxPipelined` does the same inside `MULTI`/`EXEC`, so the commands run atomically. Both are go-redis methods:

```go
import goredis "github.com/redis/go-redis/v9"

func recordOrder(ctx context.Context, conn *redis.Conn, orderID string) error {
	// One round trip.
	_, err := conn.Pipelined(ctx, func(pipe goredis.Pipeliner) error {
		pipe.Incr(ctx, conn.Key("orders:count"))
		pipe.LPush(ctx, conn.Key("orders:recent"), orderID)
		pipe.LTrim(ctx, conn.Key("orders:recent"), 0, 99)
		return nil
	})
	if err != nil {
		return err
	}

	// Atomic: both commands or none.
	_, err = conn.TxPipelined(ctx, func(pipe goredis.Pipeliner) error {
		pipe.SAdd(ctx, conn.Key("orders:open"), orderID)
		pipe.Expire(ctx, conn.Key("orders:open"), 24*time.Hour)
		return nil
	})
	return err
}
```

For optimistic locking, `conn.Watch(ctx, fn, keys...)` runs `fn` with a transaction that fails when a watched key changed. Lua scripts run with `conn.Eval`. On a cluster, the keys of one transaction or script must be in the same hash slot.

## Pub/sub

`Publish` is a normal command. `Subscribe` blocks: it calls the function for each message until the context ends, then returns the context's error. Run it in a console command or a goroutine of its own, not in a request:

```go
func listen(ctx context.Context, conn *redis.Conn) error {
	return conn.Subscribe(ctx, func(m redis.Message) {
		log.Info(ctx, "message", "channel", m.Channel, "payload", m.Payload)
	}, "orders", "refunds")
}

func announce(ctx context.Context, conn *redis.Conn) error {
	return conn.Publish(ctx, "orders", `{"id":42}`).Err()
}
```

`PSubscribe` takes patterns such as `orders.*`; `m.Pattern` is then the pattern that matched. Channel names are not prefixed.

## Limiters

Two limiters coordinate work between processes and servers through Redis.

`Throttle` allows a number of runs per time window:

```go
func callAPI(ctx context.Context, conn *redis.Conn) error {
	return conn.Throttle("partner-api").Allow(60).Every(time.Minute).Block(5*time.Second).
		Then(ctx, func(ctx context.Context) error {
			return nil // call the API
		})
}
```

`Funnel` allows a number of runs at the same time:

```go
func rebuildReport(ctx context.Context, conn *redis.Conn) error {
	return conn.Funnel("report").Limit(1).ReleaseAfter(10*time.Minute).Block(0).
		Then(ctx, func(ctx context.Context) error {
			return nil // only one process is here at a time
		}, func(err error) error {
			return nil // somebody else is rebuilding: skip
		})
}
```

`Block` is how long `Then` waits for a free place (3 seconds by default), and `Sleep` the pause between tries. When the wait runs out, `Then` returns `redis.ErrLimiterTimeout`, or calls the optional failure function with it. `ReleaseAfter` frees a funnel slot whose holder crashed (60 seconds by default).

The limiters use the source framework's scripts and key layout, so Go and PHP processes can share a limit.

## Command events

`Listen` registers a function that receives every command a connection of the manager ran; `ListenForFailures` receives the ones that returned an error. Commands cost nothing extra until a listener is registered.

```go
func logRedis(app *foundation.App) {
	app.Redis().Listen(func(ctx context.Context, e redis.CommandExecuted) error {
		log.Debug(ctx, "redis", "command", e.Command, "took", e.Time, "connection", e.ConnectionName)
		return nil
	})
}
```

`app.Redis().EnableEvents(app.Events())` dispatches `redis.CommandExecuted` and `redis.CommandFailed` as ordinary [events](../deeper/events.md) instead.

## Where the framework uses Redis

| Service | How to select Redis | Connection |
|---|---|---|
| [Cache](../deeper/cache.md) | `CACHE_STORE=redis` | `REDIS_CACHE_CONNECTION` (`cache`); locks on `REDIS_CACHE_LOCK_CONNECTION` (`default`) |
| [Queues](../deeper/queues.md) | `QUEUE_CONNECTION=redis` | `REDIS_QUEUE_CONNECTION` (`default`), queue `REDIS_QUEUE` |
| [Sessions](../basics/sessions.md) | `SESSION_DRIVER=redis` | `SESSION_CONNECTION` (`default`) |
| [Broadcasting](../deeper/broadcasting.md) | `BROADCAST_CONNECTION=redis` | `BROADCAST_REDIS_CONNECTION` (`default`) |
| [Rate limiting](../deeper/rate-limiting.md) | The rate limiter counts in the cache store, so a Redis cache puts it in Redis; `m.ThrottleWithRedis()` makes the `throttle` middleware use the `Throttle` limiter above | `default` |

Queue jobs can be limited with the same scripts: the job middleware `RateLimitedWithRedis` and `ThrottlesExceptionsWithRedis` of `queue/middleware`.

## Testing

There is no fake for Redis. Tests either point `REDIS_HOST` at a real server, or avoid Redis by selecting drivers that need no server in `.env.testing`. The starter application's file does that: `CACHE_STORE=array`, `QUEUE_CONNECTION=sync`, `SESSION_DRIVER=cookie`.

Code that takes a `*redis.Conn` can be given one built from any go-redis client with `redis.NewConn(name, prefix, client)`, and `Manager.SetConnector` replaces how a manager opens its clients.

## Related

- [Cache](../deeper/cache.md), [Queues](../deeper/queues.md), [Sessions](../basics/sessions.md), [Broadcasting](../deeper/broadcasting.md), [Rate limiting](../deeper/rate-limiting.md)
- [Configuration](../getting-started/configuration.md)

Package reference: [redis](https://pkg.go.dev/github.com/samehelhawary/golara-framework/redis)
