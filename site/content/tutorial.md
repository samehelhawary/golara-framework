# Tutorial: a blog with authentication

This tutorial builds a small blog: anyone can read posts, signed-in users write them, and only a post's author can edit or delete it. It takes about half an hour and touches the main parts of Golara: the starter application, models and migrations, routes and controllers, validation, Katana views, authorization and tests.

You need Go 1.27 and the `golara` CLI ([Installation](getting-started/installation.md)). This page is replayed automatically, from its own commands and listings, every time the framework or the page changes, so what it shows is what runs.

## 1. Create the application

<!-- tutorial-step -->
```sh
golara new blog --auth=plain --module=example.com/blog
cd blog
```

`--auth=plain` adds registration, login, password reset, email verification and a profile page, with their tests, built with the plain-CSS views this tutorial edits (the other stacks are on [Starter kits](security/starter-kits.md)). The application uses SQLite by default (`database/database.sqlite`).

<!-- tutorial-step -->
```sh
go run ./cmd/app migrate
go run ./cmd/app
```

Open http://localhost:8000 and register an account. Stop the server with Ctrl+C. During development, `golara serve ./cmd/app --watch` rebuilds and restarts on every change.

## 2. Generate the post files

<!-- tutorial-step -->
```sh
golara make:model Post -mfsc -r --policy
```

This creates the model (`app/models/post.go`), a migration, a factory, a seeder, a resource controller (`app/http/controllers/post_controller.go`) and a policy (`app/policies/post_policy.go`).

## 3. The migration

Edit the new file in `database/migrations` (its name starts with today's date) so the table has an author, a title and a body:

<!-- tutorial-patch database/migrations/*_create_posts_table.go
<<<<
				t.ID()
				t.Timestamps()
====
				t.ID()
				t.ForeignID("user_id").Constrained().CascadeOnDelete()
				t.String("title")
				t.Text("body")
				t.Timestamps()
>>>>
-->
```go ignore
			return s.Create(ctx, "posts", func(t *schema.Blueprint) {
				t.ID()
				t.ForeignID("user_id").Constrained().CascadeOnDelete()
				t.String("title")
				t.Text("body")
				t.Timestamps()
			})
```

## 4. The model

Replace `app/models/post.go`:

<!-- tutorial-file app/models/post.go -->
```go ignore
package models

import (
	"github.com/samehelhawary/golara-framework/database/strata"
)

// Post is a blog post written by a user.
//
//golara:model
type Post struct {
	strata.IDModel
	UserID int64  `db:"user_id"`
	Title  string `db:"title" fillable:""`
	Body   string `db:"body" fillable:""`
	User   *User  `rel:"belongsTo"`
}
```

Then generate the model code and run the migration:

<!-- tutorial-step -->
```sh
golara gen models app/models
go run ./cmd/app migrate
```

## 5. Validation

Create `app/http/requests/post_request.go`, a [form request](basics/validation.md#form-requests):

<!-- tutorial-file app/http/requests/post_request.go -->
```go ignore
package requests

import "github.com/samehelhawary/golara-framework/validation"

// PostRequest validates the post form.
type PostRequest struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

// Rules are the validation rules.
func (r *PostRequest) Rules() validation.Rules {
	return validation.Rules{
		"title": "required|string|max:255",
		"body":  "required|string",
	}
}
```

## 6. The controller

Replace `app/http/controllers/post_controller.go`:

<!-- tutorial-file app/http/controllers/post_controller.go -->
```go ignore
package controllers

import (
	"github.com/samehelhawary/golara-framework/auth"
	"github.com/samehelhawary/golara-framework/auth/gate"
	"github.com/samehelhawary/golara-framework/database/strata"
	"github.com/samehelhawary/golara-framework/database/strata/routebind"
	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
	"github.com/samehelhawary/golara-framework/validation"

	"example.com/blog/app/http/requests"
	"example.com/blog/app/models"
	"example.com/blog/resources/views"
)

// PostController manages blog posts.
type PostController struct{ Controller }

// Index lists the posts, newest first.
func (PostController) Index(c *http.Ctx) error {
	posts, err := strata.Query[*models.Post](c).Latest().Get(c)
	if err != nil {
		return err
	}
	return http.RenderView(c, 200, views.PostsIndex, views.PostsIndexData{Posts: posts})
}

// Create shows the form for a new post.
func (PostController) Create(c *http.Ctx) error {
	return http.RenderView(c, 200, views.PostsForm, views.PostsFormData{Action: "/posts", Method: "POST"})
}

// Store validates and saves a new post.
func (PostController) Store(c *http.Ctx) error {
	req, err := validation.Validated[requests.PostRequest](c)
	if err != nil {
		return err
	}
	user, ok := auth.UserAs[*models.User](c)
	if !ok || user == nil {
		return errors.Abort(401)
	}
	post := &models.Post{UserID: user.ID, Title: req.Title, Body: req.Body}
	if err := strata.Save(c, post); err != nil {
		return err
	}
	return routing.Redirect(c).Route("posts.index").With("status", "Post created.").Send()
}

// Show displays one post.
func (PostController) Show(c *http.Ctx) error {
	post, _ := routebind.Get[*models.Post](c, "post")
	return http.RenderView(c, 200, views.PostsShow, views.PostsShowData{Post: *post})
}

// Edit shows the form for editing a post.
func (PostController) Edit(c *http.Ctx) error {
	post, _ := routebind.Get[*models.Post](c, "post")
	if err := gate.Authorize(c, "update", post); err != nil {
		return err
	}
	return http.RenderView(c, 200, views.PostsForm, views.PostsFormData{
		Post: *post, Action: routing.URLFor(c).MustRoute("posts.update", post.ID), Method: "PUT",
	})
}

// Update validates and saves the changes.
func (PostController) Update(c *http.Ctx) error {
	post, _ := routebind.Get[*models.Post](c, "post")
	if err := gate.Authorize(c, "update", post); err != nil {
		return err
	}
	req, err := validation.Validated[requests.PostRequest](c)
	if err != nil {
		return err
	}
	post.Title, post.Body = req.Title, req.Body
	if err := strata.Save(c, post); err != nil {
		return err
	}
	return routing.Redirect(c).Route("posts.show", post.ID).With("status", "Post updated.").Send()
}

// Destroy deletes a post.
func (PostController) Destroy(c *http.Ctx) error {
	post, _ := routebind.Get[*models.Post](c, "post")
	if err := gate.Authorize(c, "delete", post); err != nil {
		return err
	}
	if err := strata.Delete(c, post); err != nil {
		return err
	}
	return routing.Redirect(c).Route("posts.index").With("status", "Post deleted.").Send()
}
```

- `routebind.Get` reads the post bound to the `{post}` route parameter (step 9); a missing post is a 404.
- `validation.Validated` redirects back with the errors and the input when validation fails.
- `gate.Authorize` answers 403 unless the policy allows the action.

## 7. The views

Create `resources/views/posts/index.katana.html`:

<!-- tutorial-file resources/views/posts/index.katana.html -->
```html
@use("example.com/blog/app/models")
@props(posts []*models.Post)
@extends("layouts.app", {title: "Posts"})
@section("content")
<section class="panel">
    @session("status")
        <p class="status">{{ value }}</p>
    @endsession
    <h1>Posts</h1>
    @auth
        <a href="{{ route("posts.create") }}">New post</a>
    @endauth
    @forelse(posts as post)
        <article>
            <h2><a href="{{ route("posts.show", post.ID) }}">{{ post.Title }}</a></h2>
        </article>
    @empty
        <p>No posts yet.</p>
    @endforelse
</section>
@endsection
```

`resources/views/posts/show.katana.html`:

<!-- tutorial-file resources/views/posts/show.katana.html -->
```html
@use("example.com/blog/app/models")
@props(post models.Post)
@extends("layouts.app", {title: post.Title})
@section("content")
<section class="panel">
    @session("status")
        <p class="status">{{ value }}</p>
    @endsession
    <h1>{{ post.Title }}</h1>
    <p>{{ post.Body }}</p>
    @can("update", &post)
        <a href="{{ route("posts.edit", post.ID) }}">Edit</a>
        <form method="POST" action="{{ route("posts.destroy", post.ID) }}">
            @csrf
            @method("DELETE")
            <button>Delete</button>
        </form>
    @endcan
</section>
@endsection
```

`resources/views/posts/form.katana.html`, used to create and to edit:

<!-- tutorial-file resources/views/posts/form.katana.html -->
```html
@use("example.com/blog/app/models")
@props(post models.Post, action string, method string)
@extends("layouts.app", {title: "Write a post"})
@section("content")
<section class="panel">
    <form method="POST" action="{{ action }}">
        @csrf
        @method(method)
        <label>Title
            <input name="title" value="{{ old("title", post.Title) }}">
        </label>
        @error("title")<p class="error">{{ message }}</p>@enderror
        <label>Body
            <textarea name="body">{{ old("body", post.Body) }}</textarea>
        </label>
        @error("body")<p class="error">{{ message }}</p>@enderror
        <button>Save</button>
    </form>
</section>
@endsection
```

`route()` and `old()` are the source framework's view helpers; see [views](basics/views.md#helpers). Compile the views:

<!-- tutorial-step -->
```sh
golara gen views resources/views
```

## 8. The policy

Replace `app/policies/post_policy.go`:

<!-- tutorial-file app/policies/post_policy.go -->
```go ignore
package policies

import (
	"context"

	models "example.com/blog/app/models"
)

// PostPolicy authorizes actions on posts.
type PostPolicy struct{}

// Update allows the author to edit the post.
func (PostPolicy) Update(ctx context.Context, user *models.User, post *models.Post) bool {
	return user.ID == post.UserID
}

// Delete allows the author to delete the post.
func (PostPolicy) Delete(ctx context.Context, user *models.User, post *models.Post) bool {
	return user.ID == post.UserID
}
```

<!-- tutorial-step -->
```sh
golara gen policies app/policies
```

The starter's `models.User` implements `auth.Authenticatable`, so policy methods receive it as `*models.User`.

## 9. Routes and wiring

In `routes/web.go`, before `Auth(r)`, register the resource: reading is public, writing needs a signed-in user:

<!-- tutorial-patch routes/web.go
<<<<
	Auth(r)
====
	r.Resource("posts", controllers.PostController{}).Only("index", "show")
	r.Group(func(r *routing.Router) {
		r.Resource("posts", controllers.PostController{}).Except("index", "show")
	}, routing.Middleware("auth"))

	Auth(r)
>>>>
-->
```go ignore
	r.Resource("posts", controllers.PostController{}).Only("index", "show")
	r.Group(func(r *routing.Router) {
		r.Resource("posts", controllers.PostController{}).Except("index", "show")
	}, routing.Middleware("auth"))

```

In `app/providers/app_service_provider.go`, register the policies and the route model binding (import `routebind` and the `policies` package):

<!-- tutorial-patch app/providers/app_service_provider.go
<<<<
	"github.com/samehelhawary/golara-framework/foundation"

	"example.com/blog/app/models"
====
	"github.com/samehelhawary/golara-framework/database/strata/routebind"
	"github.com/samehelhawary/golara-framework/foundation"

	"example.com/blog/app/models"
	"example.com/blog/app/policies"
>>>>
<<<<
// Boot bootstraps services.
func (AppServiceProvider) Boot(ctx context.Context, app *foundation.App) error {
	return nil
}
====
// Boot bootstraps services.
func (AppServiceProvider) Boot(ctx context.Context, app *foundation.App) error {
	policies.RegisterPolicies(app.Gate())
	routebind.Model[*models.Post](app.Router(), "post")
	return nil
}
>>>>
-->
```go ignore
func (AppServiceProvider) Boot(ctx context.Context, app *foundation.App) error {
	policies.RegisterPolicies(app.Gate())
	routebind.Model[*models.Post](app.Router(), "post")
	return nil
}
```

<!-- tutorial-step -->
```sh
go build ./...
go run ./cmd/app
```

Visit http://localhost:8000/posts, sign in and write a post.

## 10. Tests

Create `tests/feature/post_test.go`:

<!-- tutorial-file tests/feature/post_test.go -->
```go ignore
package feature

import (
	"fmt"
	"testing"

	"github.com/samehelhawary/golara-framework/database/strata"
	gtest "github.com/samehelhawary/golara-framework/testing"

	"example.com/blog/app/models"
	"example.com/blog/bootstrap"
	"example.com/blog/database/factories"
)

func newPostApp(t *testing.T) (*gtest.App, *models.User) {
	t.Helper()
	app := gtest.NewApp(t, bootstrap.App, gtest.RefreshDatabase())
	u, err := factories.UserFactory.CreateOne(app.Context())
	if err != nil {
		t.Fatal(err)
	}
	return app, u
}

func TestGuestsCanReadPosts(t *testing.T) {
	app, _ := newPostApp(t)

	app.Get("/posts").AssertOk().AssertSee("No posts yet.")
}

func TestGuestsCannotCreatePosts(t *testing.T) {
	app, _ := newPostApp(t)

	app.Get("/posts/create").AssertRedirect("/login")
}

func TestUsersCanCreatePosts(t *testing.T) {
	app, user := newPostApp(t)

	app.ActingAs(user).
		Post("/posts", map[string]any{"title": "Hello", "body": "My first post"}).
		AssertSessionHasNoErrors().
		AssertRedirect("/posts")

	app.AssertDatabaseHas("posts", map[string]any{"title": "Hello", "user_id": user.ID})
	app.Get("/posts").AssertSee("Hello")
}

func TestPostsAreValidated(t *testing.T) {
	app, user := newPostApp(t)

	app.ActingAs(user).
		Post("/posts", map[string]any{"title": ""}).
		AssertSessionHasErrors([]string{"title", "body"})
}

func TestOnlyTheAuthorCanEditAPost(t *testing.T) {
	app, author := newPostApp(t)
	post := &models.Post{UserID: author.ID, Title: "Mine", Body: "Text"}
	if err := strata.Save(app.Context(), post); err != nil {
		t.Fatal(err)
	}
	other, err := factories.UserFactory.CreateOne(app.Context())
	if err != nil {
		t.Fatal(err)
	}

	app.ActingAs(other).Get(fmt.Sprintf("/posts/%d/edit", post.ID)).AssertForbidden()
	app.ActingAs(author).Get(fmt.Sprintf("/posts/%d/edit", post.ID)).AssertOk()
}
```

<!-- tutorial-step -->
```sh
go test ./...
```

`gtest.RefreshDatabase()` migrates an in-memory database and rolls back after each test; `ActingAs` signs the requests in.

## Where next

- [Routing](basics/routing.md), [Validation](basics/validation.md) and [Views](basics/views.md) in depth.
- [Strata models](strata/models.md): relationships, eager loading, events.
- [Queues](deeper/queues.md) for slow work, and [Deployment](getting-started/deployment.md).
