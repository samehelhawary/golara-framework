# Directory structure

<!-- starter-layout -->
A new application looks like this:

```text
blog/
├── cmd/app/main.go          the entry point: serves HTTP or runs a command
├── bootstrap/
│   ├── app.go               func App() *foundation.Builder: the application's configuration
│   └── providers.go         func Providers() []foundation.Provider
├── app/
│   ├── http/controllers/    controllers
│   ├── http/middleware/     middleware
│   ├── http/requests/       form requests
│   ├── models/              Strata models (+ zz_generated_models.go)
│   └── providers/           service providers
├── routes/                  route registration (web, api, console)
├── config/                  configuration hooks
├── database/
│   ├── migrations/          migrations
│   ├── factories/           model factories
│   └── seeders/             seeders
├── resources/views/         Katana templates (+ generated *.katana.go)
├── tests/feature/           HTTP and feature tests
├── tests/unit/              unit tests
├── storage/                 logs, sessions, cache files, uploads
├── public/                  static files served as they are
├── .env                     local environment variables (not committed)
├── AGENTS.md, CLAUDE.md     instructions for coding agents
├── .agents/skills/          step-by-step guides for coding agents
└── go.mod
```

The `make:*` generators write into these directories: `make:controller` into `app/http/controllers`, `make:model` into `app/models`, `make:migration` into `database/migrations`, and so on. See [Generators](../generators.md).

## The entry point

`cmd/app/main.go` serves HTTP when it is run without arguments and runs a console command otherwise. In essence:

```go group=main
func main() {
	if len(os.Args) > 1 {
		// go run ./cmd/app migrate, queue:work, route:list, ...
		os.Exit(App().RunConsole(os.Args[1:]))
	}
	app := App().MustCreate()
	if err := app.Serve(context.Background(), foundation.ServeOptions{Addr: ":8000"}); err != nil {
		slog.Error("serve", "err", err)
		os.Exit(1)
	}
}
```

<!-- starter-layout -->
The starter's `main.go` also accepts `serve [--host=127.0.0.1] [--port=8000]`, so `go run ./cmd/app serve --port=9000` works too.

`Serve` listens until it receives an interrupt or `SIGTERM`, then shuts down gracefully: it stops accepting connections, waits for requests in flight, runs the terminating callbacks and waits for deferred work.

## The application builder

`bootstrap/app.go` returns a `*foundation.Builder`. Each `With*` method adds one part of the configuration; nothing runs until the application is created:

```go group=main
func App() *foundation.Builder {
	return foundation.Configure(foundation.UseBasePath(".")).
		WithRouting(func(r *routing.Router) {
			r.Get("/", func(c *http.Ctx) error { return c.String(200, "Hello") })
		}).
		WithMiddleware(func(m *foundation.Middleware) {
			m.TrustProxies("*")
		}).
		WithExceptions(func(h *errors.Handler) {
			errors.DontReport[*errors.HTTPError](h)
		})
}
```

Tests build the same application from the same function: `gtest.NewApp(t, bootstrap.App)` (see [Testing](../testing/getting-started.md)).

### Console mode

`app.RunningInConsole()` reports whether the application runs a console command rather than serving HTTP; providers use it to skip work that only one of the two needs. `RunConsole` turns it on. A `main` function of your own that does console work without `RunConsole` (a worker binary, a one-off script) turns it on with `WithConsoleMode`:

```go group=main
func worker() *foundation.App {
	return App().WithConsoleMode().MustCreate()
}
```

Setting `APP_RUNNING_IN_CONSOLE=true` in the environment does the same without a code change.

## Generated files

Files named `zz_generated_*.go` and `*.katana.go` are written by `golara gen` and start with a `// Code generated ... DO NOT EDIT.` line. Commit them: building never requires running a generator. `golara serve --watch` regenerates the views as you edit them.

API reference: [`foundation`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/foundation).
