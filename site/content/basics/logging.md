# Logging

<!-- go:prelude
var err error
-->

Golara logs with the standard library's `log/slog`. The `log` package adds Laravel's channels: named loggers configured in the `logging` configuration section, writing to files, stderr, syslog, Slack and more.

## Writing log messages

```go
log.Info(ctx, "order placed", "order_id", 42, "total", 99.5)
log.Warning(ctx, "slow query", "took", 3*time.Second)
log.Error(ctx, "payment failed", "err", err)
log.Debug(ctx, "cache miss", "key", "users:1")
```

The levels are Laravel's eight: `Debug`, `Info`, `Notice`, `Warning`, `Error`, `Critical`, `Alert` and `Emergency`. Arguments after the message are key/value pairs, as with `slog`. Inside a handler, pass `c` as the context.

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

The application builds a `logging` section from the environment, like Laravel's `config/logging.php`. By default everything is written as text to stderr; these variables change that:

| Variable | Default | Meaning |
|---|---|---|
| `LOG_CHANNEL` | `stderr` | The default channel: `stderr`, `stdout`, `single`, `daily`, `stack`, `slack`, `papertrail`, `syslog`, `errorlog` or `null` |
| `LOG_STACK` | `single` | The channels of the `stack` channel, separated by commas |
| `LOG_LEVEL` | `debug` | The lowest level written |
| `LOG_FORMAT` | `text` | `text` or `json` |
| `LOG_DAILY_DAYS` | `14` | How many daily files to keep |
| `LOG_SLACK_WEBHOOK_URL`, `LOG_SLACK_USERNAME`, `LOG_SLACK_EMOJI` | | The `slack` channel |
| `PAPERTRAIL_URL`, `PAPERTRAIL_PORT` | | The `papertrail` channel |

The `single` and `daily` channels write `storage/logs/golara.log` (`golara-2026-12-13.log` for `daily`). Unlike Laravel, the default is `stderr`, not a `stack` over a file: a supervisor or a container runtime collects standard error.

For channels of your own, set the whole section in configuration; it replaces the one built from the environment:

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
func AssignTenant(next http.Handler) http.Handler {
	return func(c *http.Ctx) error {
		c.R = c.R.WithContext(ctxdata.Add(c.R.Context(), "tenant", c.Host()))
		return next(c)
	}
}
```

For a request ID, use the built-in [`middleware.RequestID`](middleware.md#security-headers-and-request-ids): it reuses an ID a proxy sent, makes one otherwise, and returns it in the response.

`ctxdata.AddHidden` adds a value that travels with the context but is never logged. To add attributes to one logger, use `slog`'s `With`: `app.Logger().With("user_id", 1)`.

For values that live in the context in another form, `app.LogManager().ShareContextFunc(fn)` adds the attributes `fn` returns for each record's context, on every channel. [Tracing](../deeper/tracing.md) adds the trace and span ids this way. `fn` runs for every record, so keep it cheap.

API reference: [`log`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/log).
