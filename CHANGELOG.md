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
- Request plumbing is no longer exported by `http`: `AcquireCtx`,
  `ReleaseCtx`, `Finish`, `RunAfterResponse` and `Ctx.AddParam`,
  `ResetParams`, `SetRoute`, `SetSession`, `SetTrustedProxy`,
  `SetCookieEncoder` and `SetCookieDecoder`. The router, middleware and
  kernel reach them internally. Tests that built a `Ctx` by hand use
  `httptest.NewCtx(t, w, r, opts...)` from `http/httptest`, with
  `httptest.WithParam` and `httptest.WithSession`.
- `katana.Request` (implemented by `*http.Ctx`) names its methods
  `LookupSession` and `LookupOld`. Only custom implementations, such as
  test fakes, need renaming.
- `middleware.SignatureChecker` has one method,
  `VerifySignature(c, opts...) error`, which `*routing.URLGenerator`
  implements. Custom checkers must implement it instead of
  `HasValidSignature`.
- An expired signed URL fails with the new `routing.ErrSignatureExpired`
  instead of `routing.ErrInvalidSignature`. Both render as the same 403;
  code that matched expired URLs with `errors.Is(err,
  routing.ErrInvalidSignature)` must also check `ErrSignatureExpired`.
- `routing.WithErrorHandler` and `Router.SetErrorHandler` take an
  `http.ErrorWriter`. Function literals and functions keep working; only a
  variable declared with the plain func type needs a conversion.

### Deprecated

- `foundation.BasePath`: use `foundation.UseBasePath`.
- `Middleware.Web` and `Middleware.API`: use `WebAppend`, `WebPrepend`,
  `APIAppend` and `APIPrepend`.
- `http`: `Ctx.QueryValue`, `SessionValue` and `OldInput`: use
  `LookupQuery`, `LookupSession` and `LookupOld` (or `Old` for a value with
  a default). `Ctx.AnyFilled` and `IsNotFilled`: use `FilledAny` and
  `Blank`. `http.Bind`: use `http.BindJSON`. `http.WantsJSON(c, err)`: use
  `http.ErrorWantsJSON`, which no longer reads like `Ctx.WantsJSON()`.
- `routing`: the resource option functions (`routing.Only`, `Except`,
  `Names`, `Parameters`, `Shallow`, `Creatable`, `Destroyable`) and the
  `ResourceOption` parameters of `Resource`, `APIResource`, `Resources`,
  `Singleton` and the rest: call the same methods on the returned
  resource, as in `r.Resource("photos", c).Only("index", "show")`.
- `routing.Is` and `routing.CurrentRouteName`: use `c.RouteIs(...)` and
  `c.Route().Name()`.
- `routing.Name` (group option): use `routing.As`, like `Route.As`.
- `routing.Bind`: use `routing.RegisterBinding`.
- `URLGenerator.HasValidSignature`, `HasValidSignatureFunc`,
  `HasCorrectSignature`, `HasCorrectSignatureFunc` and
  `SignatureHasNotExpired`: use `VerifySignature(c, opts...)`, which
  returns why a URL failed, with `routing.Relative()`,
  `routing.Ignore(...)` and `routing.IgnoreFunc(fn)`.
- `URLGenerator.GetDefaults`: use `DefaultValues`.
- `Route.WhereUuid` and `WhereUlid`: use `WhereUUID` and `WhereULID`.
- `Router.Redirect` and `PermanentRedirect`: use `RedirectRoute` and
  `PermanentRedirectRoute`; `routing.Redirect(c)` builds a redirect
  response.

### Added

- `Builder.WithShutdownTimeout`, `App.ForgetDeferred`,
  `foundation.UseBasePath`, `Middleware.WebAppend`/`WebPrepend`/
  `APIAppend`/`APIPrepend`.
- `Builder.WithBindings`, `WithConfig`, `WithExceptions`, `WithSchedule`,
  `Booting` and `Booted` accept several hooks, and `ProhibitSeeding` and
  `ProhibitSchemaDump` can be called without an argument, like the other
  `Prohibit*` functions.
- `http`: `Ctx.Request()` and `Ctx.Response()` (the `R` and `W` fields),
  `http.NewCookie(name, value, minutes)` with the source framework's
  defaults, and `httptest.NewCtx` for unit tests of handlers.
- `routing`: `URL.VerifySignature`, so a handler can check a signed URL
  with `routing.URLFor(c).VerifySignature()`.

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
