# Configuration

Configuration is a tree of values read with dot paths (`app.name`, `database.connections.sqlite.database`). The framework builds it at boot from environment variables, then runs your `WithConfig` hooks. After boot it is frozen: reads take no locks, and `Set` returns `config.ErrFrozen`.

## Environment variables and .env

At boot the application reads `.env` from the base path. When `APP_ENV` is set (in the process environment or with `--env=staging`) and `.env.staging` exists, that file is read **instead of** `.env`, as in the source framework. Variables already set in the process environment win over both files, and the process environment is never modified.

```sh
APP_NAME=Blog
APP_ENV=local
APP_KEY=base64:2fl+Ktvkfl+Fuz4Qp/A75G2RTiWVA/ZoKZvp6fiiM10=
APP_DEBUG=true
APP_URL=http://localhost:8000

# Comments start with "#". Values may be quoted; double quotes allow
# escapes, multiple lines and ${VAR} interpolation.
DB_CONNECTION=sqlite
MAIL_FROM_ADDRESS="hello@example.com"
MAIL_FROM_NAME="${APP_NAME}"
export QUEUE_CONNECTION=database
```

The special values `true`, `false`, `null` and `empty` (also in parentheses, `(true)`) are read as in the source framework. `.env` holds secrets: keep it out of version control and commit an `.env.example` instead.

Read variables in configuration hooks with the `env` package:

```go
debug := env.Bool("APP_DEBUG", false)
workers := env.Int("QUEUE_WORKERS", 4)
timeout := env.Duration("HTTP_TIMEOUT", 10*time.Second)
hosts := env.List("TRUSTED_HOSTS", nil) // comma-separated
```

`key:generate` writes a new `APP_KEY` into `.env`:

```sh
go run ./cmd/app key:generate
```

## The built-in sections

These sections exist with the source framework's defaults, read from the same environment variables:

| Section | Main variables |
|---|---|
| `app` | `APP_NAME`, `APP_ENV`, `APP_DEBUG`, `APP_URL`, `APP_TIMEZONE`, `APP_LOCALE`, `APP_KEY`, `APP_PREVIOUS_KEYS` |
| `database` | `DB_CONNECTION`, `DB_URL`, `DB_HOST`, `DB_PORT`, `DB_DATABASE`, `DB_USERNAME`, `DB_PASSWORD`, `DB_MAX_OPEN`, `DB_MAX_IDLE` ([pool](../database/queries.md#connection-pool)) |
| `cache` | `CACHE_STORE`, `CACHE_PREFIX` |
| `queue` | `QUEUE_CONNECTION` |
| `session` | `SESSION_DRIVER`, `SESSION_LIFETIME`, `SESSION_ENCRYPT`, `SESSION_COOKIE`, ... |
| `mail` | `MAIL_MAILER`, `MAIL_HOST`, `MAIL_PORT`, `MAIL_FROM_ADDRESS`, ... |
| `filesystems` | `FILESYSTEM_DISK` |
| `hashing` | `HASH_DRIVER`, `BCRYPT_ROUNDS` |
| `broadcasting` | `BROADCAST_CONNECTION` |

Sections without defaults, such as `logging` and `auth`, fall back to the package defaults until you set them.

## Setting values

Add values, or replace defaults, in a `WithConfig` hook. Hooks run in order after the environment is loaded:

<!-- starter-layout -->
```go
func Configure(b *foundation.Builder) *foundation.Builder {
	return b.WithConfig(func(r *config.Repository) error {
		return r.SetMany(map[string]any{
			"app.timezone": "Europe/Paris",
			"logging": map[string]any{
				"default": "stack",
				"channels": map[string]any{
					"stack": map[string]any{"driver": "stack", "channels": []any{"daily"}},
					"daily": map[string]any{"driver": "daily", "path": "storage/logs/app.log", "days": 14},
				},
			},
			"services.stripe.key": env.String("STRIPE_KEY", ""),
		})
	})
}
```

In a new application, the `config/` directory holds these hooks, one file per section.

## Reading values

```go
cfg := app.Config()
name := config.Get[string](cfg, "app.name")
perPage := config.Get(cfg, "blog.per_page", 15) // with a default
if cfg.Has("services.stripe.key") {
	// ...
}
```

`config.Get` converts between compatible types (an `int` setting read as `int64`, a numeric string as `int`); the getters on the repository (`String`, `Integer`, `Boolean`, ...) return an error instead.

### Typed sections

A section can also hold a Go struct. Register it in a hook and load it where it is used, without dot paths:

```go
type StripeConfig struct {
	Key     string
	Webhook string
}

func registerStripe(r *config.Repository) error {
	return config.Register(r, "stripe", StripeConfig{Key: env.String("STRIPE_KEY", "")})
}

func stripeKey(app *foundation.App) (string, error) {
	cfg, err := config.Load[StripeConfig](app.Config(), "stripe")
	return cfg.Key, err
}
```

## The environment

```go
if app.IsLocal() {
	// ...
}
if app.IsEnvironment("staging", "production") {
	// ...
}
env := app.Environment() // "production" when APP_ENV is not set
```

`go run ./cmd/app about` prints the environment, the drivers in use and other details; `config:show app` prints a section.

## Debug mode

`APP_DEBUG=true` shows the error type, message and stack trace on error pages and in JSON error responses. Never enable it in production: the error page would show your configuration and code to anyone.

API reference: [`config`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/config), [`config/env`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/config/env).
