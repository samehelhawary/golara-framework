# Tutorial: deploying the blog

<!-- tutorial-continues tutorial.md -->

This tutorial takes the blog of the [first tutorial](../tutorial.md) to production. It sets up a production configuration, builds one static binary, runs the migrations, serves the blog with production settings and puts it in maintenance mode and back. Then it packages the same binary in a container image and runs the web server, a queue worker and the scheduler next to a PostgreSQL database with Docker Compose.

You need the blog from the first tutorial, Go 1.27, and for the second half Docker with Compose v2. This page is replayed automatically from its own commands and listings on every change, so what it shows is what runs. The replay builds the blog first, then follows this page. The Docker steps run only where a Docker daemon answers. The commands are written for a POSIX shell; on Windows use Git Bash.

## 1. What production changes

The environment is `APP_ENV`. When it is not set at all, the application assumes `production`, so a binary started on a server with no configuration is already in production mode. In production:

- commands that change data or files ask for confirmation first: `migrate`, `migrate:fresh`, `db:seed`, `key:generate` over an existing key, and the other commands with a `--force` option. A command run without a terminal gets no answer and stops, so scripts and containers pass `--force`;
- `APP_DEBUG=false` keeps error pages and JSON errors to the status and a short message. With `APP_DEBUG=true` they show the error, the stack trace and your configuration to anyone, so never turn it on in production;
- views see `@production` as true, and the Vite helper stops looking for the development server's hot file.

Everything else comes from configuration: the database, the session, cache and queue drivers, mail, logging. Nothing is cached at deploy time: configuration and routes are built when the binary starts, and the templates are compiled into it.

## 2. Logs, a health check and proxies

Three small changes make the blog easier to run on a server.

**Logs.** Without a `logging` section, logs are written as text to standard error. A supervisor or a container runtime collects standard output and standard error, so you do not need log files; in production you usually want one JSON object per line that a log collector can read. Add a `logging` section to `config/config.go` that writes to standard output, with the format and the level read from the environment:

<!-- tutorial-patch config/config.go
<<<<
	"github.com/samehelhawary/golara-framework/config"
====
	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/config/env"
>>>>
<<<<
func Configure(r *config.Repository) error {
====
func Configure(r *config.Repository) error {
	// Logs go to standard output, where a supervisor or a container
	// runtime collects them.
	if err := r.Set("logging", map[string]any{
		"default": "stdout",
		"channels": map[string]any{
			"stdout": map[string]any{
				"driver": "stdout",
				"format": env.String("LOG_FORMAT", "text"),
				"level":  env.String("LOG_LEVEL", "debug"),
			},
		},
	}); err != nil {
		return err
	}
>>>>
-->
```go ignore
func Configure(r *config.Repository) error {
	// Logs go to standard output, where a supervisor or a container
	// runtime collects them.
	if err := r.Set("logging", map[string]any{
		"default": "stdout",
		"channels": map[string]any{
			"stdout": map[string]any{
				"driver": "stdout",
				"format": env.String("LOG_FORMAT", "text"),
				"level":  env.String("LOG_LEVEL", "debug"),
			},
		},
	}); err != nil {
		return err
	}
	// ...
```

With `LOG_FORMAT=json`, an error looks like this on standard output:

```text
{"time":"2026-12-13T15:06:00.9972931+02:00","level":"ERROR","msg":"session: read: Database file at path [database/missing.sqlite] does not exist. ...","error_type":"*fmt.wrapError"}
```

See [Logging](../basics/logging.md) for the other drivers.

**A health check.** A load balancer, a container runtime or an uptime monitor needs a URL that answers 200 while the process can serve requests. `Router.Health` registers one that answers `OK`. **Proxies.** Behind a reverse proxy or a load balancer, every request comes from the proxy's address, and the client's address, scheme and host are in the `X-Forwarded-*` headers. The application ignores those headers until you name the proxies it trusts. Edit `bootstrap/app.go`:

<!-- tutorial-patch bootstrap/app.go
<<<<
	"github.com/samehelhawary/golara-framework/foundation"
====
	"github.com/samehelhawary/golara-framework/config/env"
	"github.com/samehelhawary/golara-framework/foundation"
>>>>
<<<<
		WithRouting(func(r *routing.Router) {
====
		WithRouting(func(r *routing.Router) {
			r.Health("/up")
>>>>
<<<<
		WithMiddleware(func(m *foundation.Middleware) {
			//
		}).
====
		WithMiddleware(func(m *foundation.Middleware) {
			m.TrustProxies(env.List("TRUSTED_PROXIES", nil)...)
			m.PreventRequestsDuringMaintenance("/up")
		}).
>>>>
-->
```go ignore
		WithRouting(func(r *routing.Router) {
			r.Health("/up")
			r.Group(routes.Web, routing.Middleware("web"))
			r.Group(routes.API, routing.Prefix("api"), routing.Middleware("api"))
		}).
		WithMiddleware(func(m *foundation.Middleware) {
			m.TrustProxies(env.List("TRUSTED_PROXIES", nil)...)
			m.PreventRequestsDuringMaintenance("/up")
		}).
```

- `/up` is registered outside the `web` group, so it does not start a session or touch the database.
- `TRUSTED_PROXIES` is a comma-separated list of addresses and CIDR ranges (`10.0.0.0/8,192.168.0.0/16`), or `*` to trust whichever peer connects. With the proxy trusted, a guest sent to the login page from behind a proxy that sets `X-Forwarded-Proto: https` and `X-Forwarded-Host: blog.example.com` is redirected to `https://blog.example.com/login`; without it, to the address the proxy connected to. Never trust `*` when the application can be reached without going through the proxy: a client could then set the headers itself.
- `PreventRequestsDuringMaintenance("/up")` keeps the health check answering in maintenance mode (step 6), so a runtime does not restart a server that is only down on purpose.

## 3. The production configuration

At boot the application reads `.env` from its base directory. When `APP_ENV` is set in the process environment and `.env.{APP_ENV}` exists, it reads that file **instead of** `.env`, and variables of the process environment win over both ([Configuration](../getting-started/configuration.md)). On a server you can therefore keep the settings in `.env.production` and start every process with `APP_ENV=production`. The starter's `.gitignore` already leaves `.env` and `.env.production` out of version control.

Create `.env.production`:

<!-- tutorial-file .env.production -->
```sh
APP_NAME=Blog
APP_ENV=production
APP_KEY=
APP_DEBUG=false
APP_URL=https://blog.example.com
TRUSTED_PROXIES=127.0.0.1

LOG_FORMAT=json
LOG_LEVEL=info

DB_CONNECTION=sqlite
DB_DATABASE=database/production.sqlite

SESSION_DRIVER=database
SESSION_SECURE_COOKIE=true
CACHE_STORE=database
QUEUE_CONNECTION=database
MAIL_MAILER=log
```

- `APP_URL` is used for the links the application writes when there is no request, in mail and in the maintenance bypass message.
- `TRUSTED_PROXIES=127.0.0.1` trusts a reverse proxy (nginx, Caddy) on the same machine that terminates TLS.
- `SESSION_SECURE_COOKIE=true` sends the session cookie over HTTPS only.
- The session, cache and queue use the database, so several processes, and later several servers, share them. A file or in-memory driver would give each process its own.
- `MAIL_MAILER=log` writes mail to the log. Set the `MAIL_*` variables of your mail service instead ([Mail](../deeper/mail.md)).

The SQLite database is enough for one server. Step 8 moves to PostgreSQL.

## 4. Build the binary

<!-- tutorial-step -->
```sh
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/ ./cmd/app
```

- `CGO_ENABLED=0` makes a static binary that runs on any Linux of the same architecture, including an image with no C library. Golara does not need cgo: the SQLite driver (`modernc.org/sqlite`), the PostgreSQL driver (`pgx`) and the MySQL driver are written in Go. You only need cgo if you add a package that calls C yourself.
- `-trimpath` leaves the paths of your machine out of the binary, and `-ldflags="-s -w"` leaves out the symbol table and the debug information, which makes it smaller.
- `-o bin/` names the binary after its package: `bin/app` (`bin/app.exe` on Windows). To build for a server with another system or architecture, set `GOOS` and `GOARCH`, for example `GOOS=linux GOARCH=arm64`.

The binary holds the routes, the migrations, the seeders, the generated model code and the compiled views (`resources/views` is not read at run time). At run time it reads, from its base directory:

| Path | What for |
|---|---|
| `.env`, `.env.production` | configuration; optional when the variables are in the process environment |
| `storage/` | must be writable: the local disk (`storage/app`), the file session and cache drivers, file logs, the file maintenance driver (`storage/framework/down`) |
| `public/` | only if a route of yours serves files from it; usually the reverse proxy or a CDN serves them |
| `lang/` | only if you add translation files; the framework's own messages are compiled in |
| `database/production.sqlite` | the SQLite database, when you use SQLite |

The base directory is `APP_BASE_PATH` when it is set, else the nearest directory holding a `go.mod` above the working directory, else the working directory. On a server, start the binary from the directory that holds `storage/`.

Commit the generated files (`zz_generated_*.go` and the compiled views), so that the build needs only `go build`. [Deployment](../getting-started/deployment.md#build) shows how to check in CI that they are current.

## 5. The key and the migrations

Every server of an application uses the same `APP_KEY`: it encrypts the cookies and the sessions and signs URLs. Generate one for production:

<!-- tutorial-step -->
```sh
APP_ENV=production ./bin/app key:generate
```

```text
   INFO  Application key set successfully.
```

`key:generate` writes the key into the environment file in use, here `.env.production`. When the key lives in a secret store instead of a file, print a new one with `key:generate --show` and store that. Keep the key once it is in use: a new key signs out every user and makes encrypted data unreadable. To change it, put the old key in `APP_PREVIOUS_KEYS` so existing cookies still decrypt.

Run the migrations. In production, `migrate` asks for confirmation, and a deploy script has nobody to answer:

```sh
APP_ENV=production ./bin/app migrate
```

```text
                           APPLICATION IN PRODUCTION.

 Are you sure you want to run this command? (yes/no) [no]:
 >
   ERROR  console: aborted, no answer given.
```

`--force` runs it without asking. It also creates the SQLite file when it does not exist (or, on MySQL and PostgreSQL, the database when the user may create it):

<!-- tutorial-step -->
```sh
APP_ENV=production ./bin/app migrate --force
```

```text
   INFO  Preparing database.

  Creating migration table ...................................... 10.06ms DONE

   INFO  Running migrations.

  0001_01_01_000000_create_users_table .......................... 35.00ms DONE
  0001_01_01_000001_create_cache_table .......................... 24.97ms DONE
  0001_01_01_000002_create_jobs_table ........................... 28.42ms DONE
  2026_12_13_145935_create_posts_table ........................... 6.57ms DONE
```

Run the migrations once per deploy, from one place (the deploy script, a CI job, a one-off container), before the new version starts serving. A second run finds nothing to do. Check what the application sees with `about`:

<!-- tutorial-step -->
```sh
APP_ENV=production ./bin/app about --only=environment
```

```text
    Environment ..............................................................
  Application Name ...................................................... Blog
  Golara Version ..................................................... (devel)
  Go Version .......................................................... 1.27.5
  Environment ..................................................... production
  Debug Mode ............................................................. OFF
  URL ....................................................... blog.example.com
  Maintenance Mode ....................................................... OFF
  Timezone ............................................................... UTC
  Locale .................................................................. en
```

## 6. Run it

The binary serves HTTP with `serve`. Its default host is `127.0.0.1`, which only a proxy on the same machine can reach; `--host=0.0.0.0` listens on every interface:

<!-- tutorial-step
APP_ENV=production go run ./cmd/app
-->
```sh
APP_ENV=production ./bin/app serve --host=0.0.0.0 --port=8000
```

<!-- tutorial-step -->
```sh
curl http://localhost:8000/up
curl http://localhost:8000/posts
```

The first request answers `OK`, the second the list of posts from the new database: `No posts yet.`

The blog has two more long-running processes. The queue worker runs the jobs, queued mail and queued listeners:

```sh
APP_ENV=production ./bin/app queue:work --tries=3
```

and the scheduler runs the tasks of `routes/console.go` at their times:

```sh
APP_ENV=production ./bin/app schedule:work
```

Instead of `schedule:work` you can run `schedule:run` from cron once a minute. Run one scheduler for the whole application: with several servers, run it on one of them, or mark the tasks that must run once with `OnOneServer` ([Task scheduling](../deeper/scheduling.md)). The blog has no jobs and no tasks yet, so here both have nothing to do; `--stop-when-empty` makes the worker stop when the queue is empty:

<!-- tutorial-step -->
```sh
APP_ENV=production ./bin/app queue:work --stop-when-empty
```

```text
   INFO  Processing jobs from the [default] queue.
```

On a server, run each of the three processes under a supervisor that starts it at boot and restarts it when it exits: systemd, or a container runtime as in the next steps. A systemd unit for the web server looks like this; the worker and the scheduler differ only in `ExecStart`:

```ini
[Unit]
Description=Blog web server
After=network.target

[Service]
User=blog
WorkingDirectory=/srv/blog
Environment=APP_ENV=production
ExecStart=/srv/blog/bin/app serve --host=127.0.0.1 --port=8000
Restart=always
TimeoutStopSec=15

[Install]
WantedBy=multi-user.target
```

## 7. Maintenance mode

`down` puts the application in maintenance mode: every request is answered 503 with the maintenance page, except the paths you excluded (`/up`) and the requests that carry the bypass cookie, which you get by visiting the secret path once:

<!-- tutorial-step -->
```sh
APP_ENV=production ./bin/app down --secret=let-me-in --retry=60
```

```text
   INFO  Application is now in maintenance mode.

   INFO  You may bypass maintenance mode via [https://blog.example.com/let-me-in].
```

```sh
curl -i http://localhost:8000/posts
```

```text
HTTP/1.1 503 Service Unavailable
Content-Type: text/html; charset=utf-8
Retry-After: 60
...
```

The health check still answers:

<!-- tutorial-step -->
```sh
curl http://localhost:8000/up
```

`up` brings the application back:

<!-- tutorial-step -->
```sh
APP_ENV=production ./bin/app up
```

```text
   INFO  Application is now live.
```

A running server checks the maintenance state at most once a second, so the change reaches it within a second. The default driver writes the file `storage/framework/down`, which only the processes that share that directory see. With several servers or containers, set `APP_MAINTENANCE_DRIVER=cache` to keep the state in the cache store (the store named by `APP_MAINTENANCE_STORE`, `database` by default), which they share. Queue workers do not take jobs while the application is down, unless they were started with `--force`.

## 8. A container image

The rest of this page runs the blog in containers. Two files tell Docker how to build the image. `.dockerignore` keeps the secrets, the local databases and earlier builds out of the build context:

<!-- tutorial-file .dockerignore -->
```text
.git
.env
.env.*
bin/
database/*.sqlite
storage/logs/*
storage/framework/down
```

The `Dockerfile` builds the binary in a Go image, then copies it into a small Alpine image that runs it as a user without privileges:

<!-- tutorial-file Dockerfile -->
```dockerfile
# syntax=docker/dockerfile:1

# Build stage: compile a static binary.
FROM golang:1.27 AS build
WORKDIR /src
COPY . .
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/ ./cmd/app

# Runtime stage: the binary, the public files and a writable storage tree.
FROM alpine:3.22
RUN addgroup -S app && adduser -S -G app app
WORKDIR /srv
COPY --from=build /src/bin/app /srv/app
COPY public /srv/public
COPY --chown=app:app storage /srv/storage
USER app
ENV APP_ENV=production
EXPOSE 8000
ENTRYPOINT ["/srv/app"]
CMD ["serve", "--host=0.0.0.0"]
```

- The build stage uses the same flags as step 4. The cache mounts keep the downloaded modules and the build cache between builds.
- The runtime image holds the binary, `public/` and `storage/`, and nothing of the source. Alpine adds a shell and `wget` for the health check (about 8 MB); a distroless image such as `gcr.io/distroless/static` is smaller, but then the health check must come from outside the container.
- `storage/` belongs to the `app` user, which runs the binary; the rest of `/srv` belongs to root, so the process cannot change its own binary. With several containers, the database or Redis holds the sessions, the cache and the maintenance state, and only the local disk `storage/app` would need a shared volume.
- The working directory `/srv` holds no `go.mod`, so it is the application's base directory.
- `ENTRYPOINT` is the binary, so the command of a container is the console command: `serve` by default, `queue:work` or `migrate --force` when you name it. The exec form makes the binary the container's first process, so it receives `docker stop`'s `SIGTERM` itself (step 10).
- `ENV APP_ENV=production` is the production default; no `.env` file is copied: the configuration comes from the environment of the container.

The build stage copies the module and builds it. If your `go.mod` has a `replace` line that points to a directory outside the project (an application created with `golara new --framework`, as the replay of this page does), the build stage cannot see that directory. Vendor the dependencies first, and the build uses `vendor/`:

<!-- tutorial-step needs=docker -->
```sh
go mod vendor
```

## 9. Docker Compose

`compose.yaml` runs four services from that image and the database: PostgreSQL, the web server, a queue worker and the scheduler. The `x-app` block holds what the three application services share:

<!-- tutorial-file compose.yaml -->
```yaml
x-app: &app
  build: .
  image: blog-app
  restart: unless-stopped
  env_file: .env.production
  environment:
    DB_CONNECTION: pgsql
    DB_HOST: db
    DB_PORT: "5432"
    DB_DATABASE: blog
    DB_USERNAME: blog
    DB_PASSWORD: secret
    APP_MAINTENANCE_DRIVER: cache
  depends_on:
    db:
      condition: service_healthy

services:
  db:
    image: postgres:17-alpine
    restart: unless-stopped
    environment:
      POSTGRES_USER: blog
      POSTGRES_PASSWORD: secret
      POSTGRES_DB: blog
    volumes:
      - db-data:/var/lib/postgresql/data
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U blog -d blog"]
      interval: 5s
      timeout: 3s
      retries: 20

  web:
    <<: *app
    command: ["serve", "--host=0.0.0.0"]
    ports:
      - "8080:8000"
    healthcheck:
      test: ["CMD", "wget", "-q", "-O", "/dev/null", "http://127.0.0.1:8000/up"]
      interval: 10s
      timeout: 3s
      retries: 3
      start_period: 5s
    stop_grace_period: 15s

  queue:
    <<: *app
    command: ["queue:work", "--tries=3", "--timeout=60"]
    stop_grace_period: 75s

  scheduler:
    <<: *app
    command: ["schedule:work"]
    stop_grace_period: 75s

volumes:
  db-data:
```

- `env_file` passes `.env.production` (with its key) to the containers as environment variables, and `environment` overrides the database settings: process variables win over `.env` files, and a value in `environment` wins over the same name in `env_file`. In real use, keep `DB_PASSWORD` and `APP_KEY` in your orchestrator's secrets rather than in the compose file.
- `APP_MAINTENANCE_DRIVER: cache` makes `down` reach all three containers through the shared database cache (step 7).
- The web service publishes the container's port 8000 on port 8080 of the host. The queue worker and the scheduler listen on nothing, so they have no health check; their supervisor is `restart: unless-stopped`.
- Only `web` gets a health check. `wget` exits with an error when `/up` does not answer 200, and the container becomes `unhealthy`.

Build the image, run the migrations in a one-off container, then start everything. `run` starts the database first and waits until it is healthy; `--wait` returns once the web container is healthy and the others are running:

<!-- tutorial-step needs=docker -->
```sh
docker compose build
docker compose run --rm web migrate --force
docker compose up -d --wait
```

<!-- tutorial-step needs=docker -->
```sh
curl http://localhost:8080/up
curl http://localhost:8080/posts
```

The logs of the three application services are their standard output, in JSON:

```sh
docker compose logs -f web queue scheduler
```

Maintenance mode is a console command in any application container:

```sh
docker compose exec web /srv/app down --secret=let-me-in
docker compose exec web /srv/app up
```

<!-- tutorial-step needs=docker -->
```sh
docker compose down
```

`down` stops and removes the containers; the database volume `db-data` stays. `docker compose down --volumes` removes it too.

## 10. Graceful shutdown

`serve`, `queue:work` and `schedule:work` stop gracefully on `SIGTERM` (and on Ctrl+C):

- `serve` stops accepting connections, lets the requests in flight finish, then runs the application's terminating callbacks and deferred work. It waits up to 10 seconds, the shutdown timeout, which `Builder.WithShutdownTimeout` changes.
- `queue:work` takes no new job and lets the jobs it is running finish. A job may run up to the worker's `--timeout` (60 seconds by default).
- `schedule:work` starts no new run and lets the runs in flight finish.

A second signal ends the process at once.

`docker stop` (and `docker compose stop`, `down`, and a rolling update) sends `SIGTERM`, waits for the stop grace period, 10 seconds by default, and then kills the process with `SIGKILL`. Give each service more time than its own shutdown needs, as the compose file does: 15 seconds for the web server, more than `--timeout` for the worker, and more than your longest scheduled task for the scheduler. A job killed half way is attempted again after the queue's `retry_after` (90 seconds for the database queue), so it must be safe to run twice; the right grace period keeps that rare. The same applies to systemd's `TimeoutStopSec` and to Kubernetes's `terminationGracePeriodSeconds`.

## 11. Updating without downtime

Each new version is a new binary or image. Keep these in mind:

- **Several web processes.** Run at least two web servers or containers behind a load balancer that uses `/up`, and replace them one at a time (a rolling update). Each old process finishes its requests on `SIGTERM`.
- **Migrations first, and compatible.** Migrations run before the new version starts, while the old one still serves. Make each migration work with both: add a nullable column or a new table in one release, use it in the next, drop the old one later.
- **One key.** Every version and every server uses the same `APP_KEY`, or sessions and encrypted cookies break.
- **Workers.** Containers are replaced with the image. On a server where a supervisor restarts the same command, run `queue:restart` after installing the new binary: each worker stops after its current job and the supervisor starts it again on the new binary.
- **Shared state.** Sessions, cache, queue, maintenance state and uploaded files must live in services every process shares (the database, Redis, S3), not in a process's memory or on one server's disk.

## 12. Tests

Add a test for the health check, in `tests/feature/health_test.go`:

<!-- tutorial-file tests/feature/health_test.go -->
```go ignore
package feature

import (
	"testing"

	gtest "github.com/samehelhawary/golara-framework/testing"

	"example.com/blog/bootstrap"
)

func TestTheHealthCheckAnswers(t *testing.T) {
	app := gtest.NewApp(t, bootstrap.App)

	app.Get("/up").AssertOk().AssertSee("OK")
}
```

<!-- tutorial-step -->
```sh
go test ./...
```

The tests read `.env.testing`, so the production settings do not change them. Run them, and the generators' `--check`, in CI before you build the image.

## Where next

- [Deployment](../getting-started/deployment.md): the reference for building and running the binary.
- [Configuration](../getting-started/configuration.md): environment files and every built-in section.
- [Queues](../deeper/queues.md) and [Task scheduling](../deeper/scheduling.md): workers, retries and scheduled tasks in depth.
- [Logging](../basics/logging.md): channels, drivers and levels.
