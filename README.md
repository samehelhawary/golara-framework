<h1>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset=".github/assets/golara-logo-dark.svg">
    <img alt="Golara" src=".github/assets/golara-logo.svg" width="260">
  </picture>
</h1>

[![Go Reference](https://pkg.go.dev/badge/github.com/samehelhawary/golara-framework.svg)](https://pkg.go.dev/github.com/samehelhawary/golara-framework)
[![CI](https://github.com/samehelhawary/golara-framework/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/samehelhawary/golara-framework/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/samehelhawary/golara-framework)](https://github.com/samehelhawary/golara-framework/releases)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)
[![Sponsor](https://img.shields.io/github/sponsors/samehelhawary?label=Sponsor&logo=GitHub)](https://github.com/sponsors/samehelhawary)

**A batteries-included Go web framework modelled on Laravel: generics instead of reflection, templates compiled to Go, one fast binary.**

![A new app with the React starter kit: create it, register, verify the email, then edit a page and watch it hot-reload](.github/assets/demo.gif)

Golara gives you Laravel's conventions and productivity (routing, an ORM, templates, queues, mail, auth, starter kits) on a type-safe Go runtime. What Laravel does at run time with reflection, Golara does at build time with generics and generated code, so many mistakes become compile errors and the result is a single binary.

```go
func (PostController) Index(c *http.Ctx) error {
	posts, err := strata.Query[*models.Post](c).Latest().Get(c) // typed, no reflection
	if err != nil {
		return err
	}
	return http.RenderView(c, 200, views.PostsIndex, views.PostsIndexData{Posts: posts}) // a template compiled to Go
}
```

```sh
go install github.com/samehelhawary/golara-framework/cmd/golara@latest
golara new blog --auth=react && cd blog && golara serve --watch
```

**[Documentation](https://samehelhawary.github.io/golara-framework/)** · [Tutorial](site/content/tutorial.md) · [Coming from Laravel](site/content/migration-guide.md) · [Benchmarks](site/content/reference/benchmarks.md) · [Why Golara](site/content/why-golara.md)

> **Status: stable (v1.7).** Every planned part of the framework is implemented, tested and documented. Golara follows [semantic versioning](#api-stability): the exported API stays compatible across 1.x releases.

## Features

- **Core:** a type-keyed dependency injection container without reflection, providers, config and `.env` loading, structured logging (`log/slog`), the console with Laravel's command signatures, and maintenance mode
- **HTTP:**
  - a zero-allocation radix router with named and signed routes, model binding and resource controllers
  - middleware chains built once at startup
  - sessions, CSRF protection, encrypted cookies, CORS and rate limiting
  - API resources, pagination, Vite integration and an HTTP client with fakes
- **Validation:** rule sets compiled once, typed form requests, and rules generated from struct tags
- **Database:** a query builder and schema builder for PostgreSQL, MySQL, MariaDB, SQLite and SQL Server, migrations, seeders, read/write connections and transactions carried in `context.Context`
- **Strata:** an ORM with typed generic queries, generated row scanners, relations (including polymorphic and pivot relations), eager loading, casts, soft deletes, observers and factories
- **Katana:** templates compiled to Go code at build time, so template errors are build errors; components, layouts, fragments and a converter from Laravel's template syntax
- **Async:**
  - queues with goroutine worker pools on the database, Redis, SQS and Beanstalkd drivers
  - failed-job stores
  - events, a job bus with chains and batches
  - durable workflows on the queue workers: steps with retries, sleeps, waits for outside events, parallel steps, and tests on a fake clock
  - the scheduler and process/concurrency helpers
- **Services:**
  - cache with locks: array, file, database, Redis, Memcached, DynamoDB
  - Redis, including cluster and Sentinel
  - filesystem disks: local, S3, FTP, SFTP
  - image processing
  - mail: SMTP, SES, Mailgun, Postmark, Resend, Cloudflare
  - notifications
  - broadcasting: Redis, Pusher, Ably
  - auth with gates and policies, and social login with GitHub, Google, Microsoft or any OpenID Connect provider
  - OpenTelemetry tracing of requests, queries, jobs and outgoing HTTP calls
  - feature flags per user or team: rollouts, A/B variants, kill switches
  - hashing and encryption that are compatible with PHP in both directions
  - translation and JSON Schema
- **Starter kits and Bridge:**
  - `golara new --auth` and `golara auth:install` write registration, login, password reset, email verification and a profile page into your application, with Katana, React, Vue or Svelte pages, or as a JSON API with tokens
  - Golara Bridge builds single-page applications with React, Vue or Svelte on server-side routes and controllers, with the `@golara/bridge` npm clients, and renders their first visit on the server
  - every new application has `AGENTS.md` and skills for coding agents, and `golara docs` serves the docs of the framework version it uses
- **Testing:** the `testing` package (`gtest`), which boots a separate app for each test, sends HTTP requests in-process, and provides fluent response and JSON assertions and per-app time travel; plus fakes for events, mail, notifications, the HTTP client, processes, storage and sleep
- **The `golara` CLI:** code generation (`gen models|views|events|policies|rules|schemas`), `serve --watch`, a Docker development environment (`golara dock`), the Katana converter, and app commands such as `migrate`, `queue:work`, `schedule:run`, `route:list`, `about` and `key:generate`

These are its design principles:
- explicit code instead of runtime magic
- generics and code generation instead of reflection
- `context.Context` everywhere
- errors as values

## Get started

```sh
go install github.com/samehelhawary/golara-framework/cmd/golara@latest
golara new blog        # --auth adds login and registration (see Starter kits below), --api an API-only app
cd blog
go run ./cmd/app migrate
golara serve --watch
```

Or work in Docker, with no local database or Go toolchain needed beyond the `golara` tool. `golara dock` runs the application with PostgreSQL, MySQL or MariaDB, Redis, Mailpit, S3-compatible storage, Meilisearch and a WebSocket server, and rebuilds the application on every change:

```sh
golara new blog --dock     # or, in an existing application: golara dock:install --with=pgsql,redis,mailpit
cd blog
golara dock up -d          # serves on http://localhost:8000
golara dock app migrate    # console commands, tests (golara dock test) and database shells run in the containers
```

See [Docker development environment](site/content/getting-started/dock.md).

### Starter kits

A starter kit gives the application registration, login, password reset, email verification, password confirmation and a profile page. It writes them as code you own: controllers, routes, pages and feature tests. Choose a stack when you create the application, or add one later:

```sh
golara new blog --auth            # asks which stack, then whether to keep dark mode
golara new blog --auth=react --dark
golara auth:install vue           # in an existing application
```

| Stack | Gives | Needs Node |
|---|---|---|
| `katana` (default) | Katana views and components with Tailwind CSS and Alpine.js, built with Vite | yes |
| `react`, `vue`, `svelte` | A single-page application on [Golara Bridge](site/content/basics/bridge.md): the controllers render React, Vue or Svelte pages styled with Tailwind CSS | yes |
| `api` | An API-only application: JSON endpoints with API tokens, for a separate frontend or a mobile app | no |
| `plain` | Katana views with a small plain stylesheet; nothing to build | no |

See [Starter kits](site/content/security/starter-kits.md).

The documentation, including a tutorial and a guide for developers coming from Laravel, is in [`site/content`](site/content) and is published at https://samehelhawary.github.io/golara-framework/.

Drivers with heavy dependencies are separate modules under `contrib/`, for example:

```sh
go get github.com/samehelhawary/golara-framework/contrib/aws
```

## API stability

Golara follows [semantic versioning](https://semver.org). Within 1.x, an exported identifier is not removed or changed in a way that breaks code that uses it; breaking changes wait for v2. New features come in minor releases, fixes in patch releases, and the [CHANGELOG](CHANGELOG.md) lists both.

One exception: the surface that only generated code calls (the output of `golara gen`) may change in a minor release. The CHANGELOG then says what changed, and regenerating after the upgrade is enough.

The `contrib/*` modules are versioned on their own, and each states the framework version it needs. Security fixes go to the latest minor release; see [SECURITY.md](SECURITY.md).

## Repository layout

| Path | Contents |
|---|---|
| `/` (module `github.com/samehelhawary/golara-framework`) | Framework packages: `foundation`, `container`, `http`, `routing`, `validation`, `database`, `database/strata`, `katana`, `queue`, `bus`, `events`, `cache`, `mail`, `testing`, … |
| `cmd/golara` | The `golara` CLI |
| `contrib/*` | Separate modules for drivers with heavy dependencies: `aws` (S3, SES, SQS, DynamoDB), `pusher`, `ably`, `memcached`, `beanstalkd`, `ftp`, `sftp`, `mailproviders`, `sqlserver`, `vips`, `otel` (OpenTelemetry tracing), `social` (sign-in with GitHub, Google, Microsoft or OpenID Connect) |
| `tools/` | Pinned developer tools (benchstat, govulncheck), run with `go tool` |
| `internal/tools/dev` | Cross-platform task runner used locally and in CI |
| `bench/gated.txt` | Benchmarks the Benchmarks workflow protects against regressions |

## Development

Requirements: Go 1.27+. Docker is needed for integration services.

```sh
go run ./internal/tools/dev setup   # install the pinned golangci-lint and actionlint
go run ./internal/tools/dev ci      # vet, lint, test, govulncheck
go run ./internal/tools/dev help    # all tasks
docker compose up -d postgres redis # integration services
```

Integration tests run only when their service is configured through environment variables (for example `GOLARA_REDIS_URL`, or `GOLARA_DB_INTEGRATION=1` for the databases). `docker-compose.yml` defines every service the tests use: PostgreSQL, MySQL, MariaDB, SQL Server, Redis (standalone, cluster and Sentinel), Memcached, Beanstalkd, S3, SFTP, FTP, Mailpit, DynamoDB and SQS. The comments next to each service give the matching variable.

See [CONTRIBUTING.md](CONTRIBUTING.md) for conventions and quality gates.

## Sponsoring

Golara is built and maintained in the open. If it saves you time, you can support its development through [GitHub Sponsors](https://github.com/sponsors/samehelhawary).

## License

Golara is open-source software licensed under the [MIT license](LICENSE). See [NOTICE](NOTICE) for attribution of the work it is derived from.
