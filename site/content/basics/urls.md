# URL generation

<!-- go:prelude
func show(c *http.Ctx) error        { return nil }
func unsubscribe(c *http.Ctx) error { return nil }
-->

`routing.URLFor(c)` builds URLs for the current request: absolute, with the request's scheme and host (or `APP_URL` outside a request).

```go
u := routing.URLFor(c)

current := u.Current()            // without the query string
full := u.Full()                  // with it
previous := u.Previous("/")       // the previous URL from the session, or "/"
home := u.To("/posts/1")          // "https://example.com/posts/1"
asset := u.Asset("css/app.css")
search := u.Query("/posts", map[string]any{"search": "golara", "page": 2})
```

## Named routes

```go
r.Get("/posts/{post}", show).As("posts.show")
```

```go
url, err := routing.URLFor(c).Route("posts.show", 1)            // https://example.com/posts/1
withQuery := routing.URLFor(c).MustRoute("posts.show", 1, routing.KV{Key: "page", Value: 2}) // ...?page=2
byName := routing.URLFor(c).MustRoute("posts.show", map[string]any{"post": 1})
path, err := routing.URLFor(c).RoutePath("posts.show", 1)       // /posts/1
```

Parameters are positional, named (`routing.KV`, a map), or a Strata model, whose route key is used. Named parameters that are not in the route become the query string. `Route` returns an error for an unknown route or a missing parameter; `MustRoute` panics.

## Signed URLs

A signed URL carries a signature that the application checks, so a link can be shared without login while it cannot be changed, for example an "unsubscribe" link in an email:

```go
signed, err := routing.URLFor(c).SignedRoute("unsubscribe", map[string]any{"user": 1})
temporary, err := routing.URLFor(c).TemporarySignedRouteFor("unsubscribe", 30*time.Minute, map[string]any{"user": 1})
```

Protect the route with the `signed` middleware; a missing or wrong signature answers 403:

```go
r.Get("/unsubscribe/{user}", unsubscribe).As("unsubscribe").Middleware("signed")
```

To check a signature in a handler instead, call `VerifySignature`. It returns `routing.ErrInvalidSignature` for a missing or wrong signature and `routing.ErrSignatureExpired` for an expired one; both answer 403. `routing.Relative()` checks a URL made with `SignedRoutePath`, and `routing.Ignore("utm_source")` leaves query parameters added after signing out of the check:

```go
if err := routing.URLFor(c).VerifySignature(routing.Ignore("utm_source")); err != nil {
	return err
}
```

Signatures use `APP_KEY`, so changing the key invalidates every signed URL. Email verification links are signed this way; see [Email verification](../security/verification.md).

## Default values

`u.Defaults(map[string]string{"locale": "en"})` sets a value used for every route parameter of that name, for example from middleware that reads the locale from the request.

## In templates

Katana templates have the same helpers: `{{ route("posts.show", post.ID) }}`, `{{ url("about") }}` and `{{ asset("css/app.css") }}`. An unknown route name fails the render, so a typo shows up on the first visit and in the tests. See [Views](views.md#helpers).
