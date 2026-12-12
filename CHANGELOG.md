# Changelog

All notable changes to Golara are listed here. Versions follow
[semantic versioning](https://semver.org/); until 1.0 a minor version may
change the API.

## v0.10.0 (unreleased)

The API changes accepted in the review before 1.0. Renamed identifiers keep
a deprecated alias until 1.0 where Go allows one.

### Changed (breaking)

- `foundation.Provider.Register` takes the context the application is
  created with: `Register(ctx context.Context, app *foundation.App) error`.
  `App.Register(ctx, p)` and `ProviderFunc` change the same way. Add a
  `ctx context.Context` parameter to your providers'
  `Register` methods (in a new app, `app/providers/app_service_provider.go`).
- `App.Booting` returns an error, `ErrBooted`, once the application has
  booted.
- `foundation.Version` is renamed `VersionOverride`. Builds that set it with
  `-ldflags "-X ...foundation.Version=..."` must use
  `foundation.VersionOverride`. Code that shows the version calls
  `foundation.FrameworkVersion()`.
- The `foundation.ShutdownTimeout` variable is removed. Use
  `Builder.WithShutdownTimeout(d)`; the default is now 10 seconds for
  console commands as well as `Serve`.
- `foundation.DeferAlways` is a function: write `DeferAlways()`.
- Kernel internals are unexported: `foundation.SetDefault`,
  `App.SetRunningInConsole`, `Builder.InConsole`, `App.WithDeferred`,
  `App.Flush` and `Deferred`. To drop a named deferred callback, call
  `App.ForgetDeferred(ctx, name)`.

### Deprecated

- `foundation.BasePath`: use `foundation.UseBasePath`.
- `Middleware.Web` and `Middleware.API`: use `WebAppend`, `WebPrepend`,
  `APIAppend` and `APIPrepend`.

### Added

- `Builder.WithShutdownTimeout`, `App.ForgetDeferred`,
  `foundation.UseBasePath`, `Middleware.WebAppend`/`WebPrepend`/
  `APIAppend`/`APIPrepend`.
- `Builder.WithBindings`, `WithConfig`, `WithExceptions`, `WithSchedule`,
  `Booting` and `Booted` accept several hooks, and `ProhibitSeeding` and
  `ProhibitSchemaDump` can be called without an argument, like the other
  `Prohibit*` functions.

### Fixed

- The web starter's welcome page showed "Golara vv0.9.1": the template
  printed a "v" before the version, which already starts with one. In an
  application created with v0.9.1, change `Golara v{{ version() }}` to
  `Golara {{ version() }}` in `resources/views/welcome.katana.html`.

## v0.9.1 (2026-12-12)

### Fixed

- Applications created by `golara new` showed an empty framework version
  (the API starter's `/` route and the web starter's welcome page). They
  read `foundation.Version`, which is only the `-ldflags` override. The
  new `foundation.FrameworkVersion()` returns the version as
  `App.Version()` does, and the starter templates use it. In an
  application created with v0.9.0, replace `foundation.Version` with
  `foundation.FrameworkVersion()` in `routes/web.go` (API starter) or
  `resources/views/views.go` (web starter).

## v0.9.0 (2026-12-12)

The first tagged release: a release candidate for 1.0. The API may still
change before 1.0, which freezes it.

### Included

- **Core:** the type-keyed container, providers, config and `.env`
  loading, `log/slog` logging, the console, maintenance mode.
- **HTTP:** the radix router (named and signed routes, model binding,
  resource controllers), middleware, sessions, CSRF, encrypted cookies,
  CORS, rate limiting, API resources, pagination, Vite and the HTTP client.
- **Validation:** compiled rule sets, typed form requests, rules from
  struct tags.
- **Database:** query and schema builders for PostgreSQL, MySQL, MariaDB,
  SQLite and SQL Server; migrations, seeders, read/write connections and
  transactions in `context.Context`.
- **Strata ORM:** generic queries (`strata.Query[*Post]`), generated
  scanners, relations including polymorphic and pivot relations, eager
  loading, casts, soft deletes, observers and factories.
- **Katana:** templates compiled to Go at build time, components,
  layouts, fragments and a converter from the source framework's syntax.
- **Async:** queues (database, Redis, SQS, Beanstalkd), failed-job
  stores, events, the job bus with chains and batches, the scheduler,
  process and concurrency helpers.
- **Services:** cache, Redis, filesystem disks, images, mail,
  notifications, broadcasting, auth with gates and policies, hashing and
  encryption compatible with PHP, translation, JSON Schema.
- **Testing:** the `testing` package (`gtest`) with in-process HTTP
  tests, fluent assertions, time travel and fakes.
- **CLI:** `golara new` (web, `--api`, `--auth`), code generation,
  `make:*` generators, `serve --watch` and the application commands.
- **Docs:** 51 pages including a migration guide.

### Changed since the repository was published

- Strata model type arguments are pointers: `strata.Query[*Post]`,
  `Relation[*User, *Post]`, factories returning `*Post`, many-relation
  fields `[]*Post`. Builds with many models are about ten times cheaper
  (100 models: 213 s / 16.7 GB before, about 22 s / 2.4 GB now), and a CI
  check keeps them so.
- Rarely used query and relation methods became functions and `Clause`
  values for `q.Apply` (for example `strata.RelToggle`).
- `foundation.Version` defaults to the framework module version from the
  application's build info.
