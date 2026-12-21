# Routing

<!-- go:prelude
func index(c *http.Ctx) error   { return nil }
func store(c *http.Ctx) error   { return nil }
func update(c *http.Ctx) error  { return nil }
func destroy(c *http.Ctx) error { return nil }
func options(c *http.Ctx) error { return nil }
func search(c *http.Ctx) error  { return nil }
func webhook(c *http.Ctx) error { return nil }
func show(c *http.Ctx) error    { return nil }
func byName(c *http.Ctx) error  { return nil }
func order(c *http.Ctx) error   { return nil }
func category(c *http.Ctx) error { return nil }
func file(c *http.Ctx) error    { return nil }
func setLocale(c *http.Ctx) error { return nil }
func profile(c *http.Ctx) error { return nil }
func adminUsers(c *http.Ctx) error { return nil }
func adminSettings(c *http.Ctx) error { return nil }
-->

Routes are registered on a `*routing.Router` in the application builder's `WithRouting` hook. They are compiled into a tree when the application boots.

```go
func Web(r *routing.Router) {
	r.Get("/", func(c *http.Ctx) error {
		return c.String(200, "Hello World")
	})
}

func App() *foundation.Builder {
	return foundation.Configure(foundation.UseBasePath(".")).WithRouting(Web)
}
```

A handler is a `func(c *http.Ctx) error` (the type `http.Handler`). It writes the response with a method of `c` and returns `nil`, or returns an error, which the [error handler](errors.md) renders.

<!-- starter-layout -->
In a new application, `routes/web.go` registers the browser routes inside the `web` middleware group, and `routes/api.go` the API routes under `/api` with the `api` group.

## Methods

```go
r.Get("/posts", index)
r.Post("/posts", store)
r.Put("/posts/{post}", update)
r.Patch("/posts/{post}", update)
r.Delete("/posts/{post}", destroy)
r.Options("/posts", options)
r.Match([]string{"GET", "POST"}, "/search", search)
r.Any("/webhook", webhook)
```

A `GET` route also answers `HEAD`. A path that only matches other methods answers 405 with an `Allow` header. Trailing slashes are ignored.

HTML forms can only send `GET` and `POST`. For `PUT`, `PATCH` and `DELETE`, send `POST` with a `_method` field: the Katana directive `@method("DELETE")` writes it. An `X-HTTP-Method-Override` header does the same. Only these three methods can be set this way, and only when no `POST` route is registered for the same path: a `POST` route always handles a `POST` request.

## Redirect routes

```go
r.RedirectRoute("/here", "/there")             // 302
r.RedirectRoute("/old", "/new", 301)
r.PermanentRedirectRoute("/legacy", "/modern") // 301
```

## Parameters

```go
r.Get("/users/{id}", func(c *http.Ctx) error {
	return c.String(200, "User "+c.Param("id"))
})

r.Get("/posts/{post}/comments/{comment}", func(c *http.Ctx) error {
	post, comment := c.Param("post"), c.Param("comment")
	return c.String(200, post+"/"+comment)
})
```

A parameter followed by `?` is optional when it is the last segment. Give it a default with `Defaults`, or read it with `LookupParam`:

```go
r.Get("/archive/{year?}", func(c *http.Ctx) error {
	year, ok := c.LookupParam("year")
	if !ok {
		year = "2026"
	}
	return c.String(200, year)
})

r.Get("/lang/{locale?}", setLocale).Defaults("locale", "en")
```

### Constraints

```go
r.Get("/users/{id}", show).WhereNumber("id")
r.Get("/users/{name}", byName).WhereAlpha("name")
r.Get("/orders/{uuid}", order).WhereUUID("uuid")
r.Get("/category/{category}", category).WhereIn("category", "movies", "songs")
r.Get("/files/{path}", file).Where("path", ".*") // a catch-all: matches slashes
```

A request whose parameter does not match gets 404. A constraint for every route with a parameter of that name is set once:

```go
r.Pattern("id", routing.PatternNumber)
```

Unlike Laravel, which tries routes in registration order, the router prefers static segments, then constrained parameters, then unconstrained ones: `/posts/create` beats `/posts/{post}` whatever the order.

## Named routes

```go
r.Get("/user/profile", profile).As("profile")
```

Generate URLs and redirects with the name:

```go
url, err := routing.URLFor(c).Route("profile")
postURL := routing.URLFor(c).MustRoute("posts.show", 42) // "/posts/42"
return routing.Redirect(c).Route("profile").Send()
```

Check the current route with `c.RouteIs("posts.*")`, or read its name with `c.Route().Name()` after checking `c.Route()` for nil.

## Groups

Groups share options with the routes registered inside them:

```go
r.Group(func(r *routing.Router) {
	r.Get("/users", adminUsers).As("users") // name "admin.users", path /admin/users
	r.Get("/settings", adminSettings).As("settings")
}, routing.Prefix("admin"), routing.As("admin."), routing.Middleware("auth"))
```

The same, written as a chain:

```go
r.Prefix("admin").As("admin.").Middleware("auth").Group(func(r *routing.Router) {
	r.Get("/users", adminUsers).As("users")
})
```

Other group options: `routing.Domain("{account}.example.com")` (sub-domain routing; the account is a parameter), `routing.Where(param, pattern)` and `routing.WithoutMiddleware(names...)`.

## Route model binding

Bind a parameter to a Strata model once, and every route with the parameter receives the model. A missing model answers 404 with the same error `FindOrFail` returns: a JSON request gets `{"message": "No query results for model [Post] 7"}`, and a browser gets the normal 404 page:

```go group=binding
type Post struct {
	strata.IDModel
	Slug  string
	Title string
}

func Routes(r *routing.Router) {
	routebind.Model[*Post](r, "post")

	r.Get("/posts/{post}", func(c *http.Ctx) error {
		post, _ := routebind.Get[*Post](c, "post")
		return c.JSON(200, post)
	}).Middleware("bindings")

	// Bind by another column: {post:slug}.
	r.Get("/blog/{post:slug}", func(c *http.Ctx) error {
		post, _ := routebind.Get[*Post](c, "post")
		return c.String(200, post.Title)
	}).Middleware("bindings")
}
```

The `web` and `api` middleware groups include `bindings`, so routes in those groups do not need it.

Nested parameters can be scoped: in `/users/{user}/posts/{post:slug}`, `ScopeBindings()` makes the post be looked up among the user's posts. Use `routing.RegisterBinding` to bind a parameter to anything else, and `routebind.Enum` for a string or integer enum.

## Resource controllers

`Resource` registers the conventional routes for a controller, one for each action the controller implements (`Index`, `Create`, `Store`, `Show`, `Edit`, `Update`, `Destroy`):

```go group=resource
type PhotoController struct{}

func (PhotoController) Index(c *http.Ctx) error { return c.String(200, "all photos") }
func (PhotoController) Show(c *http.Ctx) error  { return c.String(200, "photo "+c.Param("photo")) }
func (PhotoController) Store(c *http.Ctx) error { return c.NoContent(201) }

func Routes(r *routing.Router) {
	r.Resource("photos", PhotoController{})
	r.APIResource("videos", VideoController{}).Only("index", "show")
}

type VideoController struct{ PhotoController }
```

| Verb | URI | Action | Route name |
|---|---|---|---|
| GET | `/photos` | Index | photos.index |
| GET | `/photos/create` | Create | photos.create |
| POST | `/photos` | Store | photos.store |
| GET | `/photos/{photo}` | Show | photos.show |
| GET | `/photos/{photo}/edit` | Edit | photos.edit |
| PUT/PATCH | `/photos/{photo}` | Update | photos.update |
| DELETE | `/photos/{photo}` | Destroy | photos.destroy |

`APIResource` leaves out `create` and `edit`. Options: `Only`, `Except`, `Names`, `Parameters`, `Shallow`, `Middleware`, `WithTrashed`. `MiddlewareFor` and `WithoutMiddlewareFor` add or remove middleware on some actions only, as Laravel's `middlewareFor`; the first argument is one action or a `[]string`:

```go group=resource
func GalleryRoutes(r *routing.Router) {
	r.Resource("photos", PhotoController{}).
		Middleware("auth").
		MiddlewareFor("store", "throttle:uploads").
		WithoutMiddlewareFor([]string{"index", "show"}, "auth")
}
```

Here anyone may look at the photos; the other pages need a signed-in user, who may upload as often as the `uploads` limiter allows. Nested resources use a dot: `r.Resource("photos.comments", ...)` registers `/photos/{photo}/comments/{comment}`. `Singleton` registers a resource without an index or key (`/profile`). See [Controllers](controllers.md).

## Fallback and health routes

```go
r.Fallback(func(c *http.Ctx) error {
	return c.String(404, "Nothing here")
})
r.Health("/up") // answers 200 "OK"
```

## Listing routes

```sh
go run ./cmd/app route:list
go run ./cmd/app route:list --path=api --method=GET --json
```

## Rate limiting

Apply a named limiter with the `throttle` middleware: `.Middleware("throttle:api")`, or `throttle:60,1` for 60 requests a minute. See [Rate limiting](../deeper/rate-limiting.md).

API reference: [`database/strata/routebind`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/database/strata/routebind), [`routing`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/routing).
