# Controllers

<!-- go:prelude
type User struct {
	strata.IDModel
	Name string
}
-->

A controller groups related handlers as methods of a type. Generate one with `golara make:controller`:

```sh
golara make:controller UserController            # empty
golara make:controller PhotoController --resource # the seven resource actions
golara make:controller PhotoController --api      # without create and edit
golara make:controller PostController --model=Post --resource --requests
golara make:controller ProvisionServer --invokable
```

## Basic controllers

```go
type UserController struct{}

// Show shows the profile of a user.
func (UserController) Show(c *http.Ctx) error {
	user, err := strata.FindOrFail[*User](c, c.Param("id"))
	if err != nil {
		return err
	}
	return c.JSON(200, user)
}

func Routes(r *routing.Router) {
	r.Get("/user/{id}", UserController{}.Show)
}
```

Methods are passed as method values (`UserController{}.Show`), so a route's handler is an ordinary function and calls it without reflection.

## Dependencies

Controllers are values you build, so they receive their dependencies through their fields. Build them when registering routes, from the application:

```go
type ReportController struct {
	Cache  *cache.Manager
	Logger *slog.Logger
}

func (rc ReportController) Index(c *http.Ctx) error {
	rc.Logger.Info("reports viewed")
	return c.String(200, "reports")
}

func Routes(app *foundation.App, r *routing.Router) {
	ctrl := ReportController{Cache: app.Cache(), Logger: app.Logger()}
	r.Get("/reports", ctrl.Index)
}
```

Or let `golara gen di` generate the wiring from directives. A method marked `//golara:inject` gets a generated `<Method>Handler()` that resolves its extra parameters from the container, the route and the request on each call:

```go ignore
type PostController struct{}

//golara:inject post=route:post
func (PostController) Show(c *http.Ctx, posts *PostRepository, post int64) error {
	p, err := posts.Find(c, post)
	if err != nil {
		return err
	}
	return c.JSON(200, p)
}

// After golara gen di:
r.Get("/posts/{post}", PostController{}.ShowHandler())
```

See [Service container](../deeper/container.md).

## Single action controllers

A controller for one action has a `Handle` method:

```go
type ProvisionServer struct{}

func (ProvisionServer) Handle(c *http.Ctx) error {
	return c.NoContent(202)
}

func Routes(r *routing.Router) {
	r.Post("/server", ProvisionServer{}.Handle)
}
```

## Controller middleware

A controller that implements `Middleware() []routing.ControllerMiddleware` declares middleware for its resource routes; see [Middleware](middleware.md#controller-middleware).

## Resource controllers

A resource controller implements some of `Index`, `Create`, `Store`, `Show`, `Edit`, `Update` and `Destroy`. `r.Resource("photos", PhotoController{})` registers a route for each one it implements. See [Routing](routing.md#resource-controllers) for the routes, names and options.

```go group=resource
type PhotoController struct{}

func (PhotoController) Index(c *http.Ctx) error   { return c.String(200, "index") }
func (PhotoController) Create(c *http.Ctx) error  { return c.String(200, "create form") }
func (PhotoController) Store(c *http.Ctx) error   { return c.NoContent(201) }
func (PhotoController) Show(c *http.Ctx) error    { return c.String(200, c.Param("photo")) }
func (PhotoController) Edit(c *http.Ctx) error    { return c.String(200, "edit form") }
func (PhotoController) Update(c *http.Ctx) error  { return c.NoContent(204) }
func (PhotoController) Destroy(c *http.Ctx) error { return c.NoContent(204) }

func Routes(r *routing.Router) {
	r.Resource("photos", PhotoController{})
	r.Resource("photos.comments", CommentController{}).Shallow()
	r.Singleton("profile", ProfileController{})
}

type CommentController struct{ PhotoController }
type ProfileController struct{ PhotoController }
```

`Singleton` resources (`/profile`) have `Show`, `Edit` and `Update`; `Creatable()` and `Destroyable()` add the others.
