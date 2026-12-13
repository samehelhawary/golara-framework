# Logging

<!-- go:prelude
var err error
-->

Golara logs with the standard library's `log/slog`. The `log` package adds the source framework's channels: named loggers configured in the `logging` configuration section, writing to files, stderr, syslog, Slack and more.

## Writing log messages

```go
log.Info(ctx, "order placed", "order_id", 42, "total", 99.5)
log.Warning(ctx, "slow query", "took", 3*time.Second)
log.Error(ctx, "payment failed", "err", err)
log.Debug(ctx, "cache miss", "key", "users:1")
```

The levels are the source framework's eight: `Debug`, `Info`, `Notice`, `Warning`, `Error`, `Critical`, `Alert` and `Emergency`. Arguments after the message are key/value pairs, as with `slog`. Inside a handler, pass `c` as the context.

`app.Logger()` returns the default channel as a `*slog.Logger`, for code that takes one.

### Choosing a channel

```go
logger, err := log.Channel("slack")
if err != nil {
	return err
}
logger.Error("the site is down")

stack, err := log.Stack("single", "slack") // several channels at once
if err != nil {
	return err
}
stack.Info("deployed")
```

## Configuration

Without a `logging` section, everything is written as text to stderr. A typical configuration:

```go
func Logging(r *config.Repository) error {
	return r.Set("logging", map[string]any{
		"default": env.String("LOG_CHANNEL", "stack"),
		"channels": map[string]any{
			"stack": map[string]any{
				"driver":   "stack",
				"channels": []any{"daily", "stderr"},
			},
			"daily": map[string]any{
				"driver": "daily",
				"path":   "storage/logs/app.log",
				"level":  env.String("LOG_LEVEL", "debug"),
				"days":   14,
			},
			"stderr": map[string]any{
				"driver": "stderr",
				"level":  "warning",
				"format": "json",
			},
			"slack": map[string]any{
				"driver": "slack",
				"url":    env.String("LOG_SLACK_WEBHOOK_URL", ""),
				"level":  "critical",
			},
		},
	})
}
```

Register it with `WithConfig(Logging)` on the builder.

| Driver | Writes to |
|---|---|
| `single` | One file (`path`) |
| `daily`, `monthly` | One file per day or month, keeping `days` files |
| `stderr`, `stdout` | The process streams; `format: json` for JSON lines |
| `syslog` | The system log (Unix) |
| `errorlog` | The standard library's default logger |
| `slack` | A Slack incoming webhook |
| `papertrail` | Papertrail, over UDP, TCP or TLS |
| `null` | Nowhere |
| `stack` | Several channels |

Every channel takes `level`, the minimum level it writes. `async: true` buffers records in memory and writes them from a background goroutine.

## Contextual information

Values added to a context with the `ctxdata` package are added to every log entry written with that context, and travel with queued jobs dispatched from it:

```go
func AssignRequestID(next http.Handler) http.Handler {
	return func(c *http.Ctx) error {
		id := c.Header("X-Request-ID")
		c.R = c.R.WithContext(ctxdata.Add(c.R.Context(), "request_id", id))
		return next(c)
	}
}
```

`ctxdata.AddHidden` adds a value that travels with the context but is never logged. To add attributes to one logger, use `slog`'s `With`: `app.Logger().With("user_id", 1)`.

API reference: [`log`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/log).
