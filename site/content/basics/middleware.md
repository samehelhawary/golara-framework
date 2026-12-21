# Middleware

<!-- go:prelude
func EnsureTokenIsValid(next http.Handler) http.Handler { return next }
func AddTiming(next http.Handler) http.Handler { return next }
func profile(c *http.Ctx) error   { return nil }
func dashboard(c *http.Ctx) error { return nil }
func settings(c *http.Ctx) error  { return nil }
func public(c *http.Ctx) error    { return nil }
-->

Middleware wrap handlers to inspect or change requests and responses. A middleware is a function from the next handler to a new handler:

```go
// EnsureTokenIsValid rejects requests without the right token.
func EnsureTokenIsValid(next http.Handler) http.Handler {
	return func(c *http.Ctx) error {
		if c.Input("token") != "my-secret-token" {
			return routing.Redirect(c).To("/home").Send()
		}
		return next(c)
	}
}
```

Create one with `golara make:middleware EnsureTokenIsValid`. Code before `next(c)` runs before the handler; code after it runs after the handler returned, with the response already written:

```go
func AddTiming(next http.Handler) http.Handler {
	return func(c *http.Ctx) error {
		start := time.Now()
		err := next(c)
		slog.Info("request", "path", c.Path(), "took", time.Since(start), "status", c.W.Status())
		return err
	}
}
```

## Registering middleware

### Global middleware

Global middleware run for every request, before routing. Configure them in the builder:

```go
func App() *foundation.Builder {
	return foundation.Configure(foundation.UseBasePath(".")).
		WithMiddleware(func(m *foundation.Middleware) {
			m.Append(AddTiming)
			m.Prepend(EnsureTokenIsValid)
		})
}
```

The default global stack is: path encoding validation, trusted hosts (when enabled), trusted proxies (when set), CORS, the maintenance mode check, the request size limit, `TrimStrings` and `ConvertEmptyStringsToNull`.

Errors that a middleware or a handler returns are rendered after the global middleware. To see every response, including the error pages and the 500 page of a panic, wrap the whole HTTP kernel in `net/http` middleware from a provider with `app.WrapHandler(mw)`. [Tracing](../deeper/tracing.md) and metrics middleware go there.

### Route middleware

Assign middleware to a route or a group, as values or by alias:

```go
r.Get("/profile", profile).Middleware(EnsureTokenIsValid)
r.Get("/admin", dashboard).Middleware("auth", "verified")
r.Group(func(r *routing.Router) {
	r.Get("/settings", settings)
}, routing.Middleware("auth"))
r.Get("/public", public).WithoutMiddleware("auth")
```

### Aliases

Register a short name for a middleware:

```go
func Configure(m *foundation.Middleware) {
	m.Alias("token", routing.Simple(EnsureTokenIsValid))
}
```

These aliases are built in:

| Alias | Middleware |
|---|---|
| `auth`, `auth:api` | Requires an authenticated user (of a guard) |
| `auth.basic` | HTTP basic authentication |
| `auth.session` | Logs the user out when their password changed elsewhere |
| `guest` | Redirects authenticated users away |
| `verified` | Requires a verified email address; see [Email verification](../security/verification.md) |
| `password.confirm` | Requires the password to have been confirmed recently |
| `can:ability,param` | Authorizes with the gate ([Authorization](../security/authorization.md)) |
| `features:name,...` | Requires active [feature flags](../deeper/feature-flags.md#routes) |
| `throttle:limiter` or `throttle:60,1` | Rate limiting |
| `signed` | Requires a valid [signed URL](urls.md#signed-urls) |
| `cache.headers:public;max_age=600;etag` | Sets cache headers |
| `bindings` | Route model binding |
| `precognitive` | Precognition requests |

### Middleware parameters

An alias can take parameters after a colon, separated by commas. Register a `routing.MiddlewareFactory` instead of a plain middleware:

```go
func EnsureUserHasRole(params []string) http.Middleware {
	role := params[0]
	return func(next http.Handler) http.Handler {
		return func(c *http.Ctx) error {
			if !userHasRole(c, role) {
				return errors.Abort(403)
			}
			return next(c)
		}
	}
}

func Configure(m *foundation.Middleware, r *routing.Router) {
	m.Alias("role", EnsureUserHasRole)
	r.Put("/posts/{id}", update).Middleware("role:editor")
}

func userHasRole(c *http.Ctx, role string) bool { return role != "" }
func update(c *http.Ctx) error                  { return nil }
```

### Groups

`web` and `api` are middleware groups. `web` holds cookie encryption, the session, the shared validation errors, CSRF protection and route model binding; `api` holds route model binding. Add your own entries to them, or define new groups:

```go
func Configure(m *foundation.Middleware, r *routing.Router) {
	m.WebAppend(AddTiming)           // appended to "web"
	m.APIPrepend(EnsureTokenIsValid) // prepended to "api"
	r.MiddlewareGroup("admin", "auth", "verified", "can:admin")
}
```

### Sorting

Middleware run in the order they are listed, but some must run before others (the session before authentication, for example). Like Laravel, the router sorts each route's middleware by a priority list; change it with `m.Priority(...)`.

### Resolving middleware by name

`r.ResolveMiddleware` turns middleware entries (aliases with their parameters, group names and `http.Middleware` values) into one middleware, as a route with those entries would run them: groups expanded, sorted by priority, duplicates removed. Use it in a middleware that runs other middleware only for some requests. Resolve the list on the first request, once every alias is registered, as [API tokens](../security/api-tokens.md)' `stateful` middleware does:

```go
func ForBrowsers(r *routing.Router) http.Middleware {
	resolve := sync.OnceValues(func() (http.Middleware, error) {
		return r.ResolveMiddleware("web", "auth")
	})
	return func(next http.Handler) http.Handler {
		return func(c *http.Ctx) error {
			if c.Header("Authorization") != "" {
				return next(c)
			}
			m, err := resolve()
			if err != nil {
				return err
			}
			return m(next)(c)
		}
	}
}
```

An unknown alias or group is an error.

## Terminable middleware

`routing.Terminable` adds a callback that runs after the response has been sent:

```go
var LogAfterResponse = routing.Terminable(
	func(next http.Handler) http.Handler { return next },
	func(c *http.Ctx) {
		slog.Info("finished", "path", c.Path())
	},
)
```

A handler can also register work for after the response with `c.AfterResponse(fn)`.

## Controller middleware

A controller can declare middleware for some of its actions:

```go
type UserController struct{}

func (UserController) Middleware() []routing.ControllerMiddleware {
	return []routing.ControllerMiddleware{
		{Middleware: "auth"},
		{Middleware: "log", Only: []string{"index"}},
		{Middleware: "subscribed", Except: []string{"store"}},
	}
}
```

## Built-in middleware configuration

| Method | Effect |
|---|---|
| `m.TrustProxies("10.0.0.0/8")` | Trust `X-Forwarded-*` headers from these proxies (`"*"` for all) |
| `m.TrustHosts(true, "example.com")` | Reject requests for other hosts. Patterns are regular expressions; with none, the host of `app.url` is trusted (its sub-domains too when `true`). `middleware.HostPattern(url)` and `HostPatternWithSubdomains(url)` build a pattern from a URL |
| `m.CORS(middleware.CORSOptions{...})` | Configure CORS |
| `m.ValidateCSRFTokens("stripe/*")` | Exclude paths from CSRF checks |
| `m.EncryptCookies("theme")` | Leave cookies unencrypted |
| `m.TrimStrings("password")` | Leave input fields untrimmed |
| `m.MaxPostSize(16 << 20)` | The request body limit (8 MiB by default). A larger body gets the 413 page; it is read first, up to `middleware.PostSizeDrain` (64 MiB) past the limit, so a browser still sending it shows the page instead of a network error |
| `m.PreventRequestsDuringMaintenance("api/*")` | Paths that work during maintenance |
| `m.RedirectGuestsTo(fn)`, `m.RedirectUsersTo(fn)` | Where `auth` and `guest` redirect |
| `m.ThrottleAPI()` | Add `throttle:api` to the `api` group |

## Security headers and request IDs

Two middleware are available but not in the default stack. Behind a proxy or a CDN that already sets these headers or IDs, leave them out; otherwise, add them in `bootstrap/app.go`:

```go
func App() *foundation.Builder {
	return foundation.Configure(foundation.UseBasePath(".")).
		WithMiddleware(func(m *foundation.Middleware) {
			m.Prepend(middleware.RequestID(middleware.RequestIDOptions{}))
			m.Append(middleware.SecurityHeaders(middleware.DefaultSecurityHeaders()))
		})
}
```

`middleware.SecurityHeaders` sets response headers that make browsers stricter with the application's pages. `DefaultSecurityHeaders()` sends:

| Header | Value | Effect |
|---|---|---|
| `X-Content-Type-Options` | `nosniff` | The browser uses the response's `Content-Type` and does not guess, so an uploaded text file is never run as a script |
| `X-Frame-Options` | `SAMEORIGIN` | Only the application's own pages can show it in a frame (against clickjacking) |
| `Referrer-Policy` | `strict-origin-when-cross-origin` | Other sites see the origin of a link, not its full URL |
| `Cross-Origin-Opener-Policy` | `same-origin` | A page opened from another site cannot reach the application's window |

Set a field of `middleware.SecurityHeadersOptions` to `""` to leave its header out. `ContentSecurityPolicy`, `PermissionsPolicy` and `StrictTransportSecurity` have no default: a policy depends on the scripts and hosts a site uses, and `Strict-Transport-Security` makes browsers refuse plain HTTP for its whole `max-age`, so turn it on once the site (and its sub-domains, with `includeSubDomains`) is served over HTTPS only. It is sent on HTTPS requests only.

```go
func securityHeaders() http.Middleware {
	o := middleware.DefaultSecurityHeaders()
	o.ContentSecurityPolicy = "default-src 'self'"
	o.StrictTransportSecurity = "max-age=31536000; includeSubDomains"
	return middleware.SecurityHeaders(o)
}
```

The headers are set before the handler runs, so a route can change one for its own responses: `c.W.Header().Del("X-Frame-Options")` lets that page be framed anywhere.

`middleware.RequestID` gives each request an ID, to find every log line of one request. The ID comes from the request's `X-Request-Id` header when a proxy or a client sent a reasonable one (up to 128 letters, digits, `-`, `_`, `.` and `:`), and is otherwise a random 32-character hex string. The middleware:

- adds the ID to the request's [context data](../deeper/context.md#contextual-data) under `request_id`, so every log entry written with the request's context has it, the error log included, and jobs dispatched with that context carry it to the worker;
- sends it back in the response's `X-Request-Id` header, so a user can quote it in a support request.

`middleware.RequestIDFrom(ctx)` returns the ID, from a request or a job's context. `RequestIDOptions.Header` names another header (`X-Correlation-Id`), and `IgnoreIncoming` gives every request a new ID even when it brings one. Prepend it, so the middleware after it log with the ID too.

Together they add about 0.7 µs to a request, most of it the request ID.

API reference: [`http/middleware`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/http/middleware).
