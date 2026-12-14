# Deployment

A Golara application compiles to one binary. Deploying it means building that binary, copying it with the files it reads at run time, and running it under a supervisor.

## Build

```sh
go build -trimpath -ldflags="-s -w" -o bin/app ./cmd/app
```

The binary contains the routes, the compiled templates and the generated model code. At run time it reads:

- `.env` (or real environment variables, which win),
- `storage/` (logs, file sessions, file cache, local disks), which must be writable,
- `public/` for static files, if the application serves them.

Commit the generated files (`zz_generated_*.go`, `*.katana.go`) so a build needs only `go build`. In CI, check they are current:

```sh
golara gen models app/models
golara gen views resources/views
git diff --exit-code
```

`golara gen views`, `events`, `policies`, `di` and `schemas` also take `--check`, which fails when the output is out of date instead of writing it.

## Configure for production

```sh
APP_ENV=production
APP_DEBUG=false
APP_KEY=base64:...          # the same key on every server
APP_URL=https://example.com
```

- Keep `APP_KEY` secret and stable: it encrypts cookies and sessions and signs URLs. To rotate it, move the old key to `APP_PREVIOUS_KEYS` so existing cookies still decrypt.
- Use a shared session, cache and queue backend (database or Redis) when you run more than one server.
- Unless a proxy or a CDN in front already does it, add the [security headers and request ID middleware](../basics/middleware.md#security-headers-and-request-ids).
- Check the [database connection pool](../database/queries.md#connection-pool): each process opens up to 25 connections by default (`DB_MAX_OPEN`), and all processes together must stay under the database server's connection limit.
- Set `TrustProxies` in the middleware configuration when the application runs behind a load balancer, so `c.IP()`, `c.Scheme()` and URL generation see the client's values.

## Run

<!-- starter-layout -->
```sh
./bin/app migrate --force       # run the migrations
./bin/app serve --host=0.0.0.0  # serve HTTP on port 8000 (the default host is 127.0.0.1)
./bin/app queue:work            # in another process: the queue worker
./bin/app schedule:work         # or schedule:run from cron every minute
```

Run each process under a supervisor (systemd, a container orchestrator) that restarts it. `SIGTERM` stops the HTTP server, the queue worker and the schedule worker gracefully: requests, jobs and scheduled runs in flight finish first. A second signal ends the process at once.

A minimal container image:

```dockerfile
FROM golang:1.27 AS build
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /app ./cmd/app

FROM gcr.io/distroless/static
WORKDIR /srv
COPY --from=build /app /srv/app
COPY public /srv/public
ENV APP_ENV=production
EXPOSE 8000
ENTRYPOINT ["/srv/app", "serve", "--host=0.0.0.0"]
```

Mount `storage/` as a volume, or use Redis or a database for sessions and cache and S3 for files.

## Maintenance mode

```sh
./bin/app down --secret=let-me-in --retry=60
./bin/app up
```

While the application is down, requests get a 503 response, except requests carrying the bypass cookie set by visiting `/let-me-in`. The default driver writes `storage/framework/down`, so with several servers use the cache driver (`APP_MAINTENANCE_DRIVER=cache`).

## Optimizations you do not need

The source framework's `config:cache`, `route:cache`, `view:cache`, `event:cache` and `optimize` have no Golara equivalent: configuration and routes are built once at boot, and templates and event discovery are compiled into the binary.

API reference: [`foundation/maintenance`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/foundation/maintenance).
