# Show custom error pages

Use this when the plain built-in "404 Not Found" page should look like the rest of your site, while API clients keep getting `{"message": "..."}`. You add Katana views; no Go code renders them. [Error handling](../basics/errors.md#rendering) explains the rendering order; this page fills in the views and tests them.

## What the framework looks for

For an HTML response with status 404, the error handler renders the first view that exists of `errors.404` and `errors.4xx`; for a 503, `errors.503` and then `errors.5xx`. Views are named after their path under `resources/views`, so these are the files:

```
resources/views/errors/layout.katana.html   shared by the pages below
resources/views/errors/403.katana.html
resources/views/errors/404.katana.html
resources/views/errors/503.katana.html      maintenance mode
resources/views/errors/5xx.katana.html      500 and every other server error
```

The handler passes the props `status` (an `int`), `message` (a `string`) and `error` (the `error` value), each only if the view declares it. `message` is the status text ("Not Found", "Service Unavailable"), except on a 403 from `errors.Abort(403, "...")`, where it is the message you gave. When no view matches, the minimal built-in page is used.

## The views

A small layout, so the pages share their markup. It reuses the starter's `layouts.styles`:

```html
@props(status int = 500, title string = "Error")
<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{ title }} - {{ config("app.name") }}</title>
@include("layouts.styles")
</head>
<body class="guest">
<a class="brand" href="/">{{ config("app.name") }}</a>
<div class="card">
<p class="muted">Error {{ status }}</p>
@yield("content")
</div>
</body>
</html>
```

`errors/404.katana.html`:

```html
@props(status int = 404)
@extends("errors.layout", {status: status, title: "Page not found"})
@section("content")
<h1>We could not find that page</h1>
<p>Check the address, or go back to the <a href="/">home page</a>.</p>
@endsection
```

`errors/403.katana.html` shows the reason the handler gave:

```html
@props(status int = 403, message string = "Forbidden")
@extends("errors.layout", {status: status, title: "Forbidden"})
@section("content")
<h1>You cannot open this page</h1>
<p>{{ message }}</p>
@endsection
```

`errors/503.katana.html` is what visitors see after the `down` command (`go run ./cmd/app down`, or `./bin/app down` in production). `errors/5xx.katana.html` is the same file with other wording; never print `error` in it, since the error's text can hold internal details:

```html
@props(status int = 503)
@extends("errors.layout", {status: status, title: "Down for maintenance"})
@section("content")
<h1>Back soon</h1>
<p>We are updating the site. Please try again in a few minutes.</p>
@endsection
```

Run `golara gen views resources/views` (`golara serve` does it for you). An error page can be rendered for a request that matched no route, so the `web` middleware has not run: use helpers that work without a session, such as `config` and `asset`, and none that read it, such as `old`, `session` or `csrf_token`.

With `APP_DEBUG=true`, an error without an HTTP status (a 500 from a failed query, a panic) shows the debug page with the stack instead of `errors.5xx`. HTTP errors (404, 403, 503) use the views in every environment.

## JSON stays JSON

A request that accepts JSON gets `{"message": "Not Found"}` whatever views exist. A browser opening an API URL sends no `Accept: application/json`, so to answer JSON for every path under `/api`, say so in `bootstrap/app.go`:

```go
func App() *foundation.Builder {
	return foundation.Configure(foundation.UseBasePath(".")).
		WithExceptions(func(h *errors.Handler) {
			http.ShouldRenderJSONWhen(h, func(c *http.Ctx, err error) bool {
				return c.Is("api/*") || c.ExpectsJSON()
			})
		})
}
```

## Testing it

The test environment turns `APP_DEBUG` on; `gtest.Config("app.debug", false)` turns it off, as in production. For maintenance mode, the `array` driver keeps the state in memory, so the test does not write `storage/framework/down`. The maintenance check caches its answer for a second, so the second test runs `down` before its first request:

```go
func TestErrorPages(t *testing.T) {
	app := gtest.NewApp(t, bootstrap.App, gtest.Config("app.debug", false))

	app.Get("/no-such-page").AssertNotFound().AssertSee("We could not find that page")
	app.Get("/members").AssertForbidden().AssertSee("This page is for members.")
	app.Get("/boom").AssertInternalServerError().
		AssertSee("Something went wrong on our side").
		AssertDontSee("hunter2")

	app.Get("/api/no-such-thing").AssertNotFound().AssertExactJSON(map[string]any{"message": "Not Found"})
	app.GetJSON("/boom").AssertInternalServerError().AssertExactJSON(map[string]any{"message": "Server Error"})
}

func TestMaintenancePage(t *testing.T) {
	app := gtest.NewApp(t, bootstrap.App,
		gtest.Config("app.maintenance.driver", "array"), gtest.Config("app.debug", false))

	app.Command("down", "--retry=60").AssertSuccessful()
	app.Get("/").AssertServiceUnavailable().AssertSee("Back soon").AssertHeader("Retry-After", "60")
	app.GetJSON("/api/ping").AssertServiceUnavailable().
		AssertExactJSON(map[string]any{"message": "Service Unavailable"})
}
```

`/members` returns `errors.Abort(403, "This page is for members.")` and `/boom` returns `errors.New("the database password is hunter2")`.

## Related

- [Error handling](../basics/errors.md): renderers, reporting and the JSON format.
- [Views](../basics/views.md): layouts, sections and props.
- [Deployment](../getting-started/deployment.md#maintenance-mode): `down`, `up` and the bypass secret.

<!-- go:prelude
var bootstrap struct{ App func() *foundation.Builder }
-->
