# Bridge

Golara Bridge builds single-page applications with React, Vue or Svelte while keeping the routing, controllers, middleware, validation and sessions on the server. A controller answers with a page, a frontend component and its props, instead of a view. The browser loads the application once, and from then on the Bridge client turns each link click and form submission into an XHR. The server answers it with the next page as JSON, and the client swaps the component and updates the browser history. There is no API to design and no client-side router.

The server side is the `bridge` package. The clients are npm packages: `@golara/bridge` holds the protocol, and `@golara/bridge-react`, `@golara/bridge-vue` and `@golara/bridge-svelte` hold the components and hooks for each framework.

## Rendering pages

```go
func showPost(c *http.Ctx) error {
	return bridge.Render(c, "Posts/Show", bridge.Props{
		"post": map[string]any{"id": 1, "title": "Hello"},
	})
}
```

`bridge.Render` sends the component name and its props. The client resolves the name to a component, here `resources/js/Pages/Posts/Show.jsx` (or `.vue`, `.svelte`), and renders it with the props. Props are anything `encoding/json` encodes, such as Strata models: their `hidden` fields stay out, as in any JSON response.

### The root view

The first visit gets HTML: the root view, a Katana view called `app` (set `Config.RootView` for another). It loads the scripts and prints the page in the `data-page` attribute of the element the client mounts on:

```html
@props(page string)
<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
@vite(["resources/js/app.jsx"])
</head>
<body>
<div id="app" data-page="{{ page }}"></div>
</body>
</html>
```

### Shared props

Some props belong to every page, such as the signed-in user or a flash message. Return them from `Config.Share`, or add them for one request with `bridge.Share`, typically in a middleware:

```go
func shareUser(next http.Handler) http.Handler {
	return func(c *http.Ctx) error {
		u, _ := auth.User(c)
		bridge.Share(c, bridge.Props{"auth": map[string]any{"user": u}})
		return next(c)
	}
}
```

A page's own props win over shared ones, and `bridge.Share` wins over `Config.Share`.

### Validation errors

Every page has an `errors` prop: the validation errors of the request that redirected to it, with the first message of each field. A form posts with the client, and a failed validation redirects back as it does for any form. The page that follows shows the messages from `errors`, and the client keeps the form's state.

When a page has several forms, the client names an error bag (the `X-Bridge-Error-Bag` header), and `errors` holds that bag's messages under its name. The controller flashes them with `WithErrors(errs, "createPost")`.

### Lazy, optional and always props

A prop can be a function, which runs only when the prop is sent: `func() any`, `func() (any, error)`, `func(*http.Ctx) any` or `func(*http.Ctx) (any, error)`. A partial reload that asks for other props never computes it.

```go
func listUsers(c *http.Ctx) error {
	return bridge.Render(c, "Users/Index", bridge.Props{
		"users": func(c *http.Ctx) (any, error) { return loadUsers(c) },
		// Only when a partial reload asks for "stats".
		"stats": bridge.Optional(func(c *http.Ctx) (any, error) { return loadStats(c) }),
		// Even when a partial reload leaves it out.
		"flash": bridge.Always("saved"),
	})
}
```

<!-- go:prelude
func loadUsers(c *http.Ctx) (any, error) { return nil, nil }
func loadStats(c *http.Ctx) (any, error) { return nil, nil }
-->

### Leaving the application

`bridge.Location(c, url)` sends the browser to a page outside the single-page application, such as a payment provider's, with a full page load. A Bridge visit gets a 409 with `X-Bridge-Location`, which the client follows with `window.location`, and a plain request gets a redirect.

## The middleware

Add `bridge.Middleware` to the `web` group, after the session middleware:

```go
func configure(b *foundation.Builder) *foundation.Builder {
	return b.WithMiddleware(func(m *foundation.Middleware) {
		m.WebAppend(bridge.Middleware)
	})
}
```

It handles the protocol for the routes it wraps:

- **Asset version.** A visit made by a client loaded with another version of the assets (after a deploy) gets a 409 with `X-Bridge-Location`, so the client reloads the page and gets the new scripts. The flashed session data is kept for that reload.
- **Redirects.** A 302 after a `PUT`, `PATCH` or `DELETE` becomes a 303, so the browser follows it with a `GET`.
- **Caching.** Responses carry `Vary: X-Bridge`, because the same URL answers with HTML or JSON.

## Configuration

```go
func boot() {
	bridge.SetDefault(bridge.New(bridge.Config{
		RootView: "app",
		Version:  func(*http.Ctx) string { return "2026-12-15" },
		Share: func(c *http.Ctx) (bridge.Props, error) {
			return bridge.Props{"appName": "Blog"}, nil
		},
	}))
}
```

| Field | Default | Does |
|---|---|---|
| `RootView` | `app` | The Katana view of the first visit, rendered with the prop `page` |
| `Version` | The hash of the Vite build manifest; empty while the Vite dev server runs | The asset version a client must have |
| `Share` | None | Props for every page |

Call `bridge.SetDefault` in a service provider's `Boot`. The package functions `Render` and `Middleware` use the default Bridge.

## Testing

`AssertBridge` checks the component of a page and, optionally, some of its props, by dotted path. It reads the JSON of a Bridge visit or the root view's page on a first visit:

```go
func TestPostsPage(t *testing.T) {
	app := gtest.NewApp(t, configureApp)

	app.Get("/posts/1").
		AssertOk().
		AssertBridge("Posts/Show", map[string]any{"post.title": "Hello"}).
		AssertBridgeMissing("post.password")
}
```

<!-- go:prelude
func configureApp() *foundation.Builder { return nil }
-->

Props are compared as JSON, so `2` equals `2.0`. `BridgePage` returns the whole page for other checks.

## The protocol

This is what the clients implement. A client for another framework needs nothing else.

### The page object

| Field | Holds |
|---|---|
| `component` | The component name, such as `Posts/Show` |
| `props` | The props, with `errors` always present |
| `url` | The path and query string of the page |
| `version` | The asset version |

### Requests

| Header | Sent by | Means |
|---|---|---|
| `X-Bridge: true` | Client | A Bridge visit, made with XHR; the response is the page as JSON |
| `X-Bridge-Version` | Client | The asset version of the page the client was loaded with |
| `X-Bridge-Partial-Component` | Client | A partial reload of this component; the next two headers apply only when it is the page's component |
| `X-Bridge-Partial-Data` | Client | The props to send, separated by commas; `Always` props are sent too |
| `X-Bridge-Partial-Except` | Client | The props to leave out |
| `X-Bridge-Error-Bag` | Client | The error bag whose errors `errors` holds, under its name |
| `X-Requested-With: XMLHttpRequest` | Client | Marks the request as XHR |

The client sends `Accept: text/html, application/xhtml+xml`, so a failed validation redirects back instead of answering with JSON.

### Responses

| Response | Means | The client |
|---|---|---|
| 200 with `X-Bridge: true` and the page as JSON | The next page | Renders the component and pushes `url` to the history (or replaces it) |
| 302 or 303 | A redirect | The browser follows it with the XHR; the client renders the page at its end |
| 409 with `X-Bridge-Location` | A full page load is needed: another asset version, or `bridge.Location` | Sets `window.location` to the header's URL |
| Any other response | Not a page, such as an error page | Shows it in a dialog in development |

The first visit is a normal request. Its response is HTML in which the root view prints the page object in `data-page`, and the client starts from there. When the user goes back or forward, the client renders the page it stored in `history.state`, without a request.

API reference: [`bridge`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/bridge).
