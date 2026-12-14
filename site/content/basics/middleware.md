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

Middleware run in the order they are listed, but some must run before others (the session before authentication, for example). Like the source framework, the router sorts each route's middleware by a priority list; change it with `m.Priority(...)`.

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
| `m.MaxPostSize(16 << 20)` | The request body limit |
| `m.PreventRequestsDuringMaintenance("api/*")` | Paths that work during maintenance |
| `m.RedirectGuestsTo(fn)`, `m.RedirectUsersTo(fn)` | Where `auth` and `guest` redirect |
| `m.ThrottleAPI()` | Add `throttle:api` to the `api` group |

API reference: [`http/middleware`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/http/middleware).
