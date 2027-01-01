# Serving the application

## During development

```sh
golara serve --watch
```

`golara serve` compiles the Katana templates in `resources/views`, builds the application's main package and runs it. With `--watch` it polls the project for changed Go files, templates and `go.mod`; on a change it regenerates the views, rebuilds and restarts the application. A build that fails leaves the running application in place and prints the compiler errors. A change to `.env` (or `.env.staging` and the like, but not `.env.example`) in the watched directory restarts the application without a build, because it reads its settings when it starts.

A `golara` older than the framework version in `go.mod` does not regenerate the views, which may need the newer compiler: it prints `not regenerated: this golara is v1.7.29 and the application requires the framework at v1.7.30` and keeps the running application. Install the newer `golara`; in [`golara dock`](dock.md), `golara dock build` and then `golara dock up -d` do it ([Upgrading the framework](dock.md#upgrading-the-framework)). This happens, for example, when you switch a checkout to a newer version while its dock is running.

The arguments after `--` name the console command to run, `serve` without any, so `golara serve ./cmd/app --watch -- queue:work` keeps a queue worker up to date in the same way. On Ctrl+C or `SIGTERM`, and before each restart, the application gets up to five seconds to finish its requests and jobs (on Windows it is ended at once).

To serve the application in Docker, next to its database and other services, see the [Docker development environment](dock.md).

<!-- starter-layout -->
| Flag | Default | Meaning |
|---|---|---|
| `[package]` | `.` | The main package to build; a new application uses `./cmd/app` |
| `--watch` | off | Rebuild and restart on changes |
| `--interval` | `300ms` | How often `--watch` polls |
| `--views` | `resources/views` | The Katana views directory |
| `--root` | `.` | The directory watched |
| `-- args` | | Arguments passed to the application |

## How a request is handled

The application is booted once. For each request:

1. The global middleware stack runs: path validation, trusted hosts and proxies, CORS, the maintenance mode check, the body size limit, and input trimming.
2. The router matches the path against a tree compiled at boot. A request for an ordinary route does not allocate.
3. The route's middleware run (for web routes: cookie encryption, the session, CSRF protection, route model binding), composed into one handler at boot.
4. The handler returns `nil` after writing a response, or an error. Errors go to the [error handler](../basics/errors.md), which reports them and renders a response.
5. After the response is written, the session is saved and the after-response callbacks and terminable middleware run.

Because the router, middleware chains, views and container are built at boot, a running application never changes them; register everything in the builder.

## Serving with your own server

`App.Handler()` returns the application as a `net/http` handler, so it can be served by any server or mounted in another mux:

```go
srv := &stdhttp.Server{
	Addr:              ":8080",
	Handler:           app.Handler(),
	ReadHeaderTimeout: 5 * time.Second,
}
go func() {
	_ = srv.ListenAndServe()
}()
```

`App.Serve` does this for you, with a graceful shutdown on interrupt or `SIGTERM`:

```go
err := app.Serve(ctx, foundation.ServeOptions{
	Addr:            ":8080",
	ShutdownTimeout: 30 * time.Second,
})
```

The shutdown timeout defaults to 10 seconds. Set it for the whole application, console commands included, with `Builder.WithShutdownTimeout`; `ServeOptions.ShutdownTimeout` overrides it for one server.

## Static files

Files in `public/` are not served automatically. Serve them with a route, or (better in production) from a reverse proxy or CDN:

```go
fs := stdhttp.StripPrefix("/assets/", stdhttp.FileServer(stdhttp.Dir(app.PublicPath("assets"))))
r.Get("/assets/{path}", func(c *http.Ctx) error {
	fs.ServeHTTP(c.W, c.R)
	return nil
}).Where("path", ".*")
```
