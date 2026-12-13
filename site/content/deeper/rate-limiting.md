# Rate limiting

<!-- go:prelude
func upload(c *http.Ctx) error { return nil }
func search(c *http.Ctx) error { return nil }
-->

## Limiting routes

Define named limiters on the application's limiter, then apply them with the `throttle` middleware:

```go
func Limiters(app *foundation.App) {
	app.RateLimiter().For("api", func(c *http.Ctx) []ratelimit.Limit {
		return []ratelimit.Limit{ratelimit.PerMinute(60).By(c.IP())}
	})
	app.RateLimiter().For("uploads", func(c *http.Ctx) []ratelimit.Limit {
		return []ratelimit.Limit{
			ratelimit.PerMinute(10).By(c.IP()),
			ratelimit.PerDay(1000).By(c.IP()),
		}
	})
}
```

```go
r.Post("/upload", upload).Middleware("throttle:uploads")
r.Get("/search", search).Middleware("throttle:30,1") // 30 per minute, without a named limiter
```

A request over the limit gets 429 with `Retry-After` and `X-RateLimit-*` headers. The [middleware priority](../basics/middleware.md) puts `auth` before `throttle`, as in the source framework, so a request that fails authentication is answered with 401 before the limiter runs: it carries no rate-limit headers and does not count against the limit. `m.ThrottleAPI()` in the middleware configuration adds `throttle:api` to the `api` group, and `m.ThrottleWithRedis()` keeps counters in Redis.

## Limiting anything

```go
func sendMessage(ctx context.Context, app *foundation.App, userID string) error {
	ok, err := app.RateLimiter().Attempt(ctx, "send-message:"+userID, 5, time.Minute, func() error {
		return nil // send it
	})
	if err != nil {
		return err
	}
	if !ok {
		return errors.Abort(429, "Too many messages sent!")
	}
	return nil
}
```

`Hit`, `Attempts`, `Remaining`, `AvailableIn` and `Clear` manage counters directly.

API reference: [`cache/ratelimit`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/cache/ratelimit).
