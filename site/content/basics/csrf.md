# CSRF protection

A cross-site request forgery makes a logged-in user's browser send a request the user did not intend: a hidden form on another site posts to your application, and the browser attaches the session cookie. The application cannot tell that request from a real one by the cookie alone.

Golara closes the hole the way the source framework does. Each session holds a random token that only your own pages can read. Every `POST`, `PUT`, `PATCH` or `DELETE` request must send it back, or it is rejected with 419 "CSRF token mismatch.". Routes in the `web` middleware group are protected without any setup.

<!-- go:prelude
func saveProfile(c *http.Ctx) error { return nil }
func stripeHook(c *http.Ctx) error  { return nil }

var bootstrap struct{ App func() *foundation.Builder }
-->

## How it works

The token is a 40-character random string stored in the [session](sessions.md) under the key `_token`. It is created with the session and replaced whenever the session is regenerated, as logging in through the `auth` package does. `c.Session().RegenerateToken()` replaces it by hand, which the starter's logout handler does after invalidating the session.

The check is the `PreventRequestForgery` middleware, registered under the alias `csrf`. It is part of the `web` group, after cookie encryption and the session, which it needs. The `api` group does not have it. For each request it decides in this order:

1. `GET`, `HEAD` and `OPTIONS` requests pass. They must not change state, so do not write data in a `GET` handler.
2. A request whose path is [excluded](#excluding-paths) passes.
3. A request with the header `Sec-Fetch-Site: same-origin` passes. Browsers set this header themselves and page scripts cannot change it, so it proves the request came from your own origin.
4. Otherwise the request must carry the session's token: in the `_token` form field, the `X-CSRF-TOKEN` header, or the `X-XSRF-TOKEN` header. The comparison takes constant time.

A request that fails gets the 419 error. A request that passes gets an `XSRF-TOKEN` cookie on its response, described below.

The middleware needs the application key, because the cookie is encrypted. Without `APP_KEY` the `web` group fails with "No application encryption key has been specified."; run `golara key:generate`.

## Sending the token

### In forms

In a Katana form, `@csrf` writes a hidden `_token` field:

```html
<form method="POST" action="/profile">
    @csrf
    <input name="name">
    <button>Save</button>
</form>
```

It renders as `<input type="hidden" name="_token" value="..." autocomplete="off">`. Every form that does not use `GET` needs it, including forms that use `@method("PUT")` to send another verb.

In a handler, `c.CSRFToken()` returns the token, for a response that is not a Katana view:

```go
func tokenForClient(c *http.Ctx) error {
	return c.JSON(200, map[string]string{"csrf_token": c.CSRFToken()})
}
```

It returns an empty string on a route without a session.

### In JavaScript requests

A script that sends its own requests can pass the token in the `X-CSRF-TOKEN` header. Put the token in a meta tag of the layout:

```html
<meta name="csrf-token" content="{{ csrf_token() }}">
```

and read it when sending:

```html
<script>
const token = document.querySelector('meta[name="csrf-token"]').content;

fetch("/profile", {
    method: "POST",
    headers: { "X-CSRF-TOKEN": token, "Content-Type": "application/json" },
    body: JSON.stringify({ name: "Ann" }),
});
</script>
```

`csrf_token()` is the view helper for the token; `katana.CSRFToken(w)` is the Go function behind it.

### The XSRF-TOKEN cookie

The middleware also sets an encrypted `XSRF-TOKEN` cookie on every response that passed the check. The cookie is readable by scripts (it is not `HttpOnly`) and otherwise has the session cookie's lifetime, path, domain, `Secure` and `SameSite` settings. HTTP libraries that read it and send it back in an `X-XSRF-TOKEN` header (as Axios and Angular do) work without configuration: the middleware decrypts the header and compares it with the session's token.

The cookie is written when the response headers are, so after a login it already carries the new token.

## Excluding paths

Webhooks from other services cannot send the token. Exclude their paths in the middleware configuration:

```go
func Configure(m *foundation.Middleware) {
	m.ValidateCSRFTokens("stripe/*", "https://example.com/hooks/*")
}
```

Pass that function to `WithMiddleware` in the application's builder (see [middleware](middleware.md#built-in-middleware-configuration)). A pattern is a path without its leading slash, where `*` matches any run of characters, or a full URL for a pattern that should match one host only.

Or register such routes outside the `web` group, or remove the check from one route:

```go
func Hooks(r *routing.Router) {
	r.Post("/stripe/webhook", stripeHook).WithoutMiddleware("csrf")
}
```

An excluded route has no CSRF protection at all. Authenticate the caller another way, for example by verifying the signature the service sends with the webhook.

## Origin checks

Step 3 above accepts a request by its `Sec-Fetch-Site` header alone. `m.PreventRequestForgery` gives access to the options that control this and the rest of the check:

```go
func Configure(m *foundation.Middleware) {
	m.PreventRequestForgery(func(cfg *middleware.CSRFConfig) {
		cfg.Except = append(cfg.Except, "webhooks/*")
		cfg.AllowSameSite = true
	})
}
```

| Field | Effect |
|---|---|
| `Except` | The excluded patterns; `m.ValidateCSRFTokens` appends to it |
| `AllowSameSite` | Also accept `Sec-Fetch-Site: same-site`, that is, requests from other subdomains of your site. Off by default |
| `OriginOnly` | Verify by `Sec-Fetch-Site` alone. Tokens are not checked, no `XSRF-TOKEN` cookie is sent, and any other request fails with 403 "Origin mismatch." |
| `DisableCookie` | Do not send the `XSRF-TOKEN` cookie |
| `SerializedCookie` | Read the `X-XSRF-TOKEN` header as a PHP-serialized value, for an application that shares cookies with a source framework application that serializes them |
| `Skip` | A function that lets a request through unchecked when it returns true |

`OriginOnly` suits an application whose users all have current browsers: forms need no `@csrf` field. Clients that do not send the header, such as command-line tools and old browsers, are then refused on protected routes.

## When the token is wrong

A failed check returns `middleware.ErrTokenMismatch`, an HTTP error with status 419. The usual cause is not an attack but an expired session: the user left a form open longer than the session lifetime, or logged in in another tab, and the token in the page no longer matches.

The error is rendered like any other [HTTP error](errors.md#rendering):

- a request that expects JSON gets `{"message":"CSRF token mismatch."}`;
- a browser gets the view `errors.419` (`resources/views/errors/419.katana.html`) when it exists, else `errors.4xx`, else a minimal built-in page that says "Page Expired".

It is not written to the error log. To send the user back to the form instead of showing a page, wrap the rendering in the builder:

```go
func App() *foundation.Builder {
	return foundation.Configure(foundation.UseBasePath(".")).
		WithExceptions(func(h *errors.Handler) {
			http.Respond(h, func(c *http.Ctx, err error, render func() error) error {
				if errors.StatusOf(err) == 419 && !c.ExpectsJSON() {
					return routing.Redirect(c).Back().
						With("status", "The page expired. Please try again.").
						Send()
				}
				return render()
			})
		})
}
```

A script can treat a 419 response as a signal to reload the page and get a fresh token.

## SPAs and APIs

Whether a route needs CSRF protection depends on how the client is authenticated:

- **Session cookies** (a server-rendered site, or a single-page application served from the same site): the browser attaches the cookie by itself, so the routes need the check. Keep them in the `web` group. A same-origin single-page application passes by `Sec-Fetch-Site` in current browsers. For the others, send the token: a library that handles the `XSRF-TOKEN` cookie does it by itself.
- **Tokens in an `Authorization` header** (mobile applications, other servers, API clients): another site cannot make the browser send that header, so there is nothing to forge. Register these routes in the `api` group, which has no session and no CSRF check. An application created with `golara new --api` has neither.

A front end on another subdomain is a same-site, not a same-origin, client. Either set `AllowSameSite`, or have it read the `XSRF-TOKEN` cookie, which needs `SESSION_DOMAIN` set to the parent domain so that both hosts see the cookie.

## Testing

The check is skipped while the application runs in the `testing` environment, which is the default of `gtest.NewApp`, as in the source framework. An [HTTP test](../testing/http.md) posts without a token:

```go
func TestProfileIsSaved(t *testing.T) {
	app := gtest.NewApp(t, bootstrap.App)
	app.Post("/profile", map[string]any{"name": "Ann"}).AssertRedirect()
}
```

To test the protection itself, set `Skip` so that the bypass is not installed. The test client keeps the session between requests, so the token of a first request is valid for the next:

```go
func TestProfileNeedsTheToken(t *testing.T) {
	app := gtest.NewApp(t, bootstrap.App, gtest.Builder(func(b *foundation.Builder) {
		b.WithMiddleware(func(m *foundation.Middleware) {
			m.PreventRequestForgery(func(cfg *middleware.CSRFConfig) {
				cfg.Skip = func(*http.Ctx) bool { return false }
			})
		})
	}))

	app.Post("/profile", map[string]any{"name": "Ann"}).AssertStatus(419)

	app.Get("/profile").AssertOk() // starts the session
	token, _ := app.SessionData()["_token"].(string)

	app.Post("/profile", map[string]any{"name": "Ann", "_token": token}).AssertRedirect()
	app.Post("/profile", map[string]any{"name": "Ann"}, map[string]string{"X-CSRF-TOKEN": token}).AssertRedirect()
}
```

`app.WithoutMiddleware("csrf")` skips the check by name in an application that runs its tests in another environment.

## Related

- [Sessions](sessions.md): where the token is stored, and the cookie settings.
- [Middleware](middleware.md): the `web` group and the middleware configuration.
- [Views](views.md): `@csrf`, `@method` and the form helpers.
- [Error handling](errors.md): rendering and error pages.
- [`http/middleware` on pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/http/middleware)
