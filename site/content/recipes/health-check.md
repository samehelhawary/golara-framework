# Add a health-check endpoint for a load balancer

Use this when a load balancer or an orchestrator should stop sending traffic to a server that cannot reach its database, cache or queue. `r.Health("/up")` ([Routing](../basics/routing.md#fallback-and-health-routes)) only says the process answers; this endpoint checks the dependencies, each with a timeout, and answers 503 when one fails.

## The checks

Each check gets a context with a deadline and returns an error. Put them in `app/http/controllers/health.go`:

```go group=health
const healthTimeout = 2 * time.Second // per check

var healthChecks = map[string]func(ctx context.Context, app *foundation.App) error{
	"database": func(ctx context.Context, app *foundation.App) error {
		conn, err := app.DB().Connection()
		if err != nil {
			return err
		}
		return conn.Ping(ctx)
	},
	"cache": func(ctx context.Context, app *foundation.App) error {
		store, err := app.Cache().Repository()
		if err != nil {
			return err
		}
		return store.Put(ctx, "health-check", []byte("ok"), time.Minute)
	},
	"queue": func(ctx context.Context, app *foundation.App) error {
		conn, err := app.Queue().Connection()
		if err != nil {
			return err
		}
		_, err = conn.Size(ctx, "")
		return err
	},
}
```

Each check uses the default connection or store, the one requests use. The cache check writes a key; `Size` asks the queue backend how many jobs wait on the default queue, which fails when the backend cannot be reached. Add checks for anything else a server needs, such as `app.Redis()` or a payment provider.

## The handler

The checks run in parallel, so the endpoint answers within one timeout, not the sum of them:

```go group=health
// Health answers 200 when every check passes, and 503 otherwise.
func Health(c *http.Ctx) error {
	app := foundation.FromContext(c)
	results := make(map[string]string, len(healthChecks))
	var mu sync.Mutex
	var wg sync.WaitGroup
	for name, check := range healthChecks {
		wg.Go(func() {
			err := withTimeout(c, healthTimeout, func(ctx context.Context) error { return check(ctx, app) })
			result := "ok"
			if err != nil {
				result = "failed"
				log.Warn(c, "health check failed", "check", name, "error", err)
			}
			mu.Lock()
			results[name] = result
			mu.Unlock()
		})
	}
	wg.Wait()

	status, overall := 200, "ok"
	if slices.Contains(slices.Collect(maps.Values(results)), "failed") {
		status, overall = 503, "failed"
	}
	c.W.Header().Set("Cache-Control", "no-store")
	return c.JSON(status, map[string]any{"status": overall, "checks": results})
}

// withTimeout gives up on fn after d, even when fn ignores its context.
func withTimeout(ctx context.Context, d time.Duration, fn func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- fn(ctx) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}
```

A driver that ignores its context would otherwise hold the request until the load balancer gives up on it; `withTimeout` answers at the deadline and leaves the stuck call to finish in the background. The response names the failed check but not the error, since anyone can request the URL; the error goes to the log. A healthy server answers `{"checks":{"cache":"ok","database":"ok","queue":"ok"},"status":"ok"}`.

## Keep it out of the web stack

Register the route in `bootstrap/app.go`, outside the `web` group, and let it through during maintenance:

```go group=health
func App() *foundation.Builder {
	return foundation.Configure(foundation.UseBasePath(".")).
		WithRouting(func(r *routing.Router) {
			r.Get("/health", Health)
			r.Group(routes.Web, routing.Middleware("web"))
		}).
		WithMiddleware(func(m *foundation.Middleware) {
			m.PreventRequestsDuringMaintenance("/health")
		})
}
```

- Outside the `web` group only the global middleware run: no session, cookies or CSRF check, so a check every few seconds starts no session and gets no cookie.
- During maintenance the servers stay in the load balancer, and visitors see your 503 page instead of the balancer's own error.
- The framework logs no requests by default. If you add a global middleware that logs requests, skip `/health` in it, or the checks fill the log.
- With `m.TrustHosts(...)`, configure the balancer's check to send a `Host` header the application trusts.

## Testing it

The `array` maintenance driver keeps `down` in memory. A cache store name that does not exist makes the cache check fail without touching the others:

```go group=health
func TestHealthCheck(t *testing.T) {
	app := gtest.NewApp(t, bootstrap.App, gtest.Config("app.maintenance.driver", "array"))

	app.Get("/health").AssertOk().AssertExactJSON(map[string]any{
		"status": "ok",
		"checks": map[string]any{"database": "ok", "cache": "ok", "queue": "ok"},
	})

	app.Command("down").AssertSuccessful()
	app.Get("/").AssertServiceUnavailable()
	app.Get("/health").AssertOk()
}

func TestHealthCheckFails(t *testing.T) {
	app := gtest.NewApp(t, bootstrap.App, gtest.Config("cache.default", "missing"))

	app.Get("/health").AssertServiceUnavailable().
		AssertJSONPath("status", "failed").
		AssertJSONPath("checks.cache", "failed").
		AssertJSONPath("checks.database", "ok")
}
```

## Related

- [Deployment](../getting-started/deployment.md): running behind a load balancer, and maintenance mode.
- [Middleware](../basics/middleware.md#built-in-middleware-configuration): the global stack and its options.
- [Database](../database/queries.md), [Cache](../deeper/cache.md) and [Queues](../deeper/queues.md): the connections the checks use.

<!-- go:prelude
var bootstrap struct{ App func() *foundation.Builder }
var routes struct{ Web func(r *routing.Router) }
-->
