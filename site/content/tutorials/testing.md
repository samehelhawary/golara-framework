# Tutorial: testing the blog

This tutorial adds tests to the blog of the [first tutorial](../tutorial.md), from the request a reader sends down to a single policy method. Along the way the blog gets comments, a mail to the author when someone comments, a weekly digest command and a 30-day limit on commenting, so that there is something to test for each tool: factories, acting as a user, response and database assertions, the clock, the notification and mail fakes, and console commands.

You need the blog from the [first tutorial](../tutorial.md); this page starts where it ends. This page is replayed automatically from its own commands and listings on every change, so what it shows is what runs. The commands are written for a POSIX shell; on Windows use Git Bash.

<!-- tutorial-continues tutorial.md -->

## 1. How the blog's tests run

The blog already has tests: the starter's tests in `tests/feature/auth` and `tests/feature/profile_test.go`, and the post tests from the last step of the first tutorial. Run them from the `blog` directory:

<!-- tutorial-step -->
```sh
go test ./...
```

Each test starts with `gtest.NewApp(t, bootstrap.App, ...)`. `bootstrap.App` is the function `cmd/app` uses to build the application, so the test boots the same application with the same providers, routes and policies. `NewApp` boots it in the `testing` environment, which changes a few things ([Testing](../testing/getting-started.md#the-testing-environment)):

- `.env.testing` is read instead of `.env`. The starter's file uses an in-memory SQLite database, the `array` mailer (mail is kept in memory, never sent), the `sync` queue and the `cookie` session driver.
- The CSRF check is skipped, so a test can post a form without a token.
- The application reads a fake clock that the test can stop and move.

Requests go straight to the application's HTTP handler; nothing listens on a port. The test application ends with the test.

### One database per test

A test that writes rows must not see the rows of another test. The blog's tests pass `gtest.RefreshDatabase()` to `NewApp`, and this page does the same. With the in-memory database of `.env.testing`, every test application gets a new, empty database, which `RefreshDatabase` migrates; the test then runs inside a transaction that is rolled back when it ends. The requests the test sends, the commands it runs and `app.Context()` all use that transaction, so the test sees what its requests wrote.

The other strategies exist for other setups ([Database tests](../testing/database.md#choosing-a-strategy)):

- `gtest.DatabaseTransactions()` wraps the test in a transaction too, but does not migrate. It is for a database that something else migrated before `go test`. An in-memory database starts empty, so it would have no tables.
- `gtest.DatabaseTruncation()` commits the test's rows and empties every table before the next test. That matters when the code under test opens its own connection and must see committed rows. With an in-memory database every test has a database of its own anyway, so it buys nothing here and is slower.
- `gtest.DatabaseMigrations()` runs the migrations up and down for each test, to test the migrations themselves.

### Shared helpers

Every test on this page boots the blog the same way and creates rows with factories. Put both in a helper file:

<!-- tutorial-file tests/feature/helpers_test.go -->
```go ignore
package feature

import (
	"testing"

	"github.com/samehelhawary/golara-framework/database/strata/factory"
	gtest "github.com/samehelhawary/golara-framework/testing"

	"example.com/blog/bootstrap"
)

// newBlogApp boots the blog on an empty, migrated database of its own.
func newBlogApp(t *testing.T) *gtest.App {
	t.Helper()
	return gtest.NewApp(t, bootstrap.App, gtest.RefreshDatabase())
}

// create makes one model with a factory, inside the test's transaction,
// and stops the test when it cannot.
func create[T any](t *testing.T, app *gtest.App, f *factory.Factory[T], states ...any) T {
	t.Helper()
	m, err := f.CreateOne(app.Context(), states...)
	if err != nil {
		t.Fatalf("create %T: %v", m, err)
	}
	return m
}
```

`create` passes `app.Context()` to the factory, so the rows are written inside the test's transaction. A row written with `context.Background()` would go around the transaction: the test would not see it, and it would not be rolled back.

## 2. Comments

Readers will comment on posts. Generate the model, its migration and its factory, and the other files this page fills in:

<!-- tutorial-step -->
```sh
golara make:model Comment -mf
golara make:request CommentRequest
golara make:notification NewComment
golara make:mail CommentDigest -n
golara make:command SendCommentDigests --command=comments:digest
```

A comment belongs to a post and to the user who wrote it. Edit the `create_comments_table` migration:

<!-- tutorial-patch database/migrations/*_create_comments_table.go
<<<<
				t.ID()
				t.Timestamps()
====
				t.ID()
				t.ForeignID("post_id").Constrained().CascadeOnDelete()
				t.ForeignID("user_id").Constrained().CascadeOnDelete()
				t.Text("body")
				t.Timestamps()
>>>>
-->
```go ignore
			return s.Create(ctx, "comments", func(t *schema.Blueprint) {
				t.ID()
				t.ForeignID("post_id").Constrained().CascadeOnDelete()
				t.ForeignID("user_id").Constrained().CascadeOnDelete()
				t.Text("body")
				t.Timestamps()
			})
```

Replace `app/models/comment.go`:

<!-- tutorial-file app/models/comment.go -->
```go ignore
package models

import (
	"github.com/samehelhawary/golara-framework/database/strata"
)

// Comment is a reader's comment on a post.
//
// Its factory is CommentFactory in database/factories.
//
//golara:model
type Comment struct {
	strata.IDModel
	PostID int64  `db:"post_id"`
	UserID int64  `db:"user_id"`
	Body   string `db:"body" fillable:""`
	Post   *Post  `rel:"belongsTo"`
	User   *User  `rel:"belongsTo"`
}
```

Give `Post` its comments. Replace `app/models/post.go`:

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
	UserID   int64      `db:"user_id"`
	Title    string     `db:"title" fillable:""`
	Body     string     `db:"body" fillable:""`
	User     *User      `rel:"belongsTo"`
	Comments []*Comment `rel:"hasMany"`
}
```

<!-- tutorial-step -->
```sh
golara gen models app/models
go run ./cmd/app migrate
```

### Who may comment, and until when

Any signed-in user may comment on a post, but only for 30 days after it was written. That rule is time-dependent, which makes it a good subject for the clock in step 7. Replace `app/policies/post_policy.go`:

<!-- tutorial-file app/policies/post_policy.go -->
```go ignore
package policies

import (
	"context"
	"time"

	"github.com/samehelhawary/golara-framework/support/chrono"

	models "example.com/blog/app/models"
)

// CommentWindow is how long a post stays open for comments.
const CommentWindow = 30 * 24 * time.Hour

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

// Comment allows any user to comment until the post is CommentWindow old.
func (PostPolicy) Comment(ctx context.Context, user *models.User, post *models.Post) bool {
	return chrono.Now(ctx).Before(post.CreatedAt.Add(CommentWindow))
}
```

`Comment` reads the time with `chrono.Now(ctx)`, not `time.Now()`. In a request, the context carries the application's clock, and in a test that clock is the fake one the test controls ([Time](../testing/time.md#what-follows-the-clock)). Generate the policy code again, since the policy has a new method:

<!-- tutorial-step -->
```sh
golara gen policies app/policies
```

### Telling the author

When someone comments on a post, its author gets an email. Replace `app/notifications/new_comment.go`:

<!-- tutorial-file app/notifications/new_comment.go -->
```go ignore
package notifications

import (
	"context"

	"github.com/samehelhawary/golara-framework/notify"
)

// NewComment tells an author that someone commented on their post.
type NewComment struct {
	PostTitle string `json:"post_title"`
	PostURL   string `json:"post_url"`
	Commenter string `json:"commenter"`
}

// Via returns the notification's delivery channels.
func (NewComment) Via(ctx context.Context, notifiable any) []string {
	return []string{notify.Mail}
}

// ToMail returns the mail representation of the notification.
func (n NewComment) ToMail(ctx context.Context, notifiable any) (notify.MailContent, error) {
	return notify.NewMail().
		WithSubject("New comment on "+n.PostTitle).
		Line(n.Commenter+" commented on your post.").
		Action("Read the comment", n.PostURL), nil
}
```

The starter's `User` model routes mail notifications to the user's address, so `notify.Send(ctx, user, notifications.NewComment{...})` is all the controller needs.

### The controller and the form

`app/http/requests/comment_request.go` validates the form:

<!-- tutorial-file app/http/requests/comment_request.go -->
```go ignore
package requests

import "github.com/samehelhawary/golara-framework/validation"

// CommentRequest validates the comment form.
type CommentRequest struct {
	Body string `json:"body"`
}

// Rules are the validation rules.
func (r *CommentRequest) Rules() validation.Rules {
	return validation.Rules{
		"body": "required|string|max:1000",
	}
}
```

Create `app/http/controllers/comment_controller.go`:

<!-- tutorial-file app/http/controllers/comment_controller.go -->
```go ignore
package controllers

import (
	"github.com/samehelhawary/golara-framework/auth"
	"github.com/samehelhawary/golara-framework/auth/gate"
	"github.com/samehelhawary/golara-framework/database/strata"
	"github.com/samehelhawary/golara-framework/database/strata/routebind"
	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/notify"
	"github.com/samehelhawary/golara-framework/routing"
	"github.com/samehelhawary/golara-framework/validation"

	"example.com/blog/app/http/requests"
	"example.com/blog/app/models"
	"example.com/blog/app/notifications"
)

// CommentController manages the comments of a post.
type CommentController struct{ Controller }

// Store adds a comment to a post and tells the post's author.
func (CommentController) Store(c *http.Ctx) error {
	post, _ := routebind.Get[*models.Post](c, "post")
	if err := gate.Authorize(c, "comment", post); err != nil {
		return err
	}
	req, err := validation.Validated[requests.CommentRequest](c)
	if err != nil {
		return err
	}
	user, ok := auth.UserAs[*models.User](c)
	if !ok || user == nil {
		return errors.Abort(401)
	}
	comment := &models.Comment{PostID: post.ID, UserID: user.ID, Body: req.Body}
	if err := strata.Save(c, comment); err != nil {
		return err
	}
	if post.UserID != user.ID {
		if err := strata.Load(c, post, models.PostRel.User); err != nil {
			return err
		}
		err := notify.Send(c, post.User, notifications.NewComment{
			PostTitle: post.Title,
			PostURL:   routing.URLFor(c).MustRoute("posts.show", post.ID),
			Commenter: user.Name,
		})
		if err != nil {
			return err
		}
	}
	return routing.Redirect(c).Route("posts.show", post.ID).With("status", "Comment added.").Send()
}
```

The order of the checks matters for the tests: a missing post is a 404 (the route binding), a closed post a 403 (`gate.Authorize`), and an empty comment a redirect back with errors (`validation.Validated`). An author who comments on their own post is not told about it.

The post page lists the comments with their authors. In `app/http/controllers/post_controller.go`, replace the `Show` action:

<!-- tutorial-patch app/http/controllers/post_controller.go
<<<<
// Show displays one post.
func (PostController) Show(c *http.Ctx) error {
	post, _ := routebind.Get[*models.Post](c, "post")
	return http.RenderView(c, 200, views.PostsShow, views.PostsShowData{Post: *post})
}
====
// Show displays one post with its comments.
func (PostController) Show(c *http.Ctx) error {
	post, _ := routebind.Get[*models.Post](c, "post")
	comments, err := strata.Query[*models.Comment](c).
		Where(models.CommentColPostID, post.ID).
		With(models.CommentRel.User).
		Oldest(models.CommentColID).
		Get(c)
	if err != nil {
		return err
	}
	return http.RenderView(c, 200, views.PostsShow, views.PostsShowData{Post: *post, Comments: comments})
}
>>>>
-->
```go ignore
// Show displays one post with its comments.
func (PostController) Show(c *http.Ctx) error {
	post, _ := routebind.Get[*models.Post](c, "post")
	comments, err := strata.Query[*models.Comment](c).
		Where(models.CommentColPostID, post.ID).
		With(models.CommentRel.User).
		Oldest(models.CommentColID).
		Get(c)
	if err != nil {
		return err
	}
	return http.RenderView(c, 200, views.PostsShow, views.PostsShowData{Post: *post, Comments: comments})
}
```

Replace `resources/views/posts/show.katana.html`:

<!-- tutorial-file resources/views/posts/show.katana.html -->
```html
@use("example.com/blog/app/models")
@props(post models.Post, comments []*models.Comment)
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
    <h2>Comments</h2>
    @forelse(comments as comment)
        <p><strong>{{ comment.User.Name }}</strong>: {{ comment.Body }}</p>
    @empty
        <p>No comments yet.</p>
    @endforelse
    @auth
        @can("comment", &post)
            <form method="POST" action="{{ route("posts.comments.store", post.ID) }}">
                @csrf
                <textarea name="body">{{ old("body") }}</textarea>
                @error("body")<p class="error">{{ message }}</p>@enderror
                <button>Comment</button>
            </form>
        @else
            <p>Comments are closed.</p>
        @endcan
    @endauth
</section>
@endsection
```

`@can("comment", &post)` asks the same policy method as the controller, so the form disappears when the controller would answer 403.

Register the route in `routes/web.go`, in the group that needs a signed-in user. The `verified` middleware also asks for a verified email address:

<!-- tutorial-patch routes/web.go
<<<<
		r.Resource("posts", controllers.PostController{}).Except("index", "show")
====
		r.Resource("posts", controllers.PostController{}).Except("index", "show")
		r.Post("/posts/{post}/comments", controllers.CommentController{}.Store).
			Middleware("verified").
			As("posts.comments.store")
>>>>
-->
```go ignore
	r.Group(func(r *routing.Router) {
		r.Resource("posts", controllers.PostController{}).Except("index", "show")
		r.Post("/posts/{post}/comments", controllers.CommentController{}.Store).
			Middleware("verified").
			As("posts.comments.store")
	}, routing.Middleware("auth"))
```

### A weekly digest

Once a week, each author gets one mail with the number of comments other users left on their posts in the last seven days. Replace the mailable in `app/mail/comment_digest.go`:

<!-- tutorial-file app/mail/comment_digest.go -->
```go ignore
package mail

import (
	"fmt"

	"github.com/samehelhawary/golara-framework/mail"
)

// CommentDigest tells an author how many comments their posts received
// in the last week.
type CommentDigest struct {
	Comments int `json:"comments"`
}

// Envelope returns the message envelope.
func (CommentDigest) Envelope() mail.Envelope {
	return mail.Envelope{Subject: "Your weekly comments"}
}

// Content returns the message content definition.
func (d CommentDigest) Content() mail.Content {
	return mail.Content{
		HTMLString: fmt.Sprintf("<p>Your posts received %d new comments this week.</p>", d.Comments),
	}
}
```

and the command in `app/console/commands/send_comment_digests.go`:

<!-- tutorial-file app/console/commands/send_comment_digests.go -->
```go ignore
package commands

import (
	"context"
	"fmt"
	"time"

	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/database/strata"
	"github.com/samehelhawary/golara-framework/mail"
	"github.com/samehelhawary/golara-framework/support/chrono"

	appmail "example.com/blog/app/mail"
	"example.com/blog/app/models"
)

// SendCommentDigests mails each author the number of comments other
// users left on their posts in the last seven days.
type SendCommentDigests struct{}

// Signature is the name and signature of the console command.
func (SendCommentDigests) Signature() string { return "comments:digest" }

// Description is the console command description.
func (SendCommentDigests) Description() string {
	return "Mail authors a digest of this week's comments"
}

// Handle executes the console command.
func (SendCommentDigests) Handle(ctx context.Context, io *console.IO) error {
	since := chrono.Now(ctx).Add(-7 * 24 * time.Hour)
	comments, err := strata.Query[*models.Comment](ctx).
		Where(models.CommentColCreatedAt, ">=", since).
		With(models.CommentRel.Post).
		Get(ctx)
	if err != nil {
		return err
	}
	counts := map[int64]int{} // author ID: comments by others
	for _, c := range comments {
		if c.UserID != c.Post.UserID {
			counts[c.Post.UserID]++
		}
	}
	for authorID, n := range counts {
		author, ok, err := strata.Find[*models.User](ctx, authorID)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		if _, err := mail.To(author.Email).Send(ctx, appmail.CommentDigest{Comments: n}); err != nil {
			return err
		}
	}
	io.Info(fmt.Sprintf("Digests sent: %d.", len(counts)))
	return nil
}
```

The command reads the time with `chrono.Now(ctx)` too, so a test can move the week. The application's package for mailables is also called `mail`, so the command imports it as `appmail`. In `routes/console.go`, list the command and schedule it:

<!-- tutorial-patch routes/console.go
<<<<
	"github.com/samehelhawary/golara-framework/schedule"
)
====
	"github.com/samehelhawary/golara-framework/schedule"

	"example.com/blog/app/console/commands"
)
>>>>
<<<<
		}).Describe("Display an inspiring quote"),
	}
====
		}).Describe("Display an inspiring quote"),
		commands.SendCommentDigests{},
	}
>>>>
<<<<
	// s.Command("inspire").Hourly()
====
	s.Command("comments:digest").Weekly()
>>>>
-->
```go ignore
func Commands() []console.Command {
	return []console.Command{
		console.NewClosure("inspire", func(_ context.Context, io *console.IO) error {
			io.Comment(quotes[rand.IntN(len(quotes))]) //nolint:gosec // a quote, not a secret
			return nil
		}).Describe("Display an inspiring quote"),
		commands.SendCommentDigests{},
	}
}

func Schedule(s *schedule.Schedule) {
	s.Command("comments:digest").Weekly()
}
```

<!-- tutorial-step -->
```sh
golara gen views resources/views
go build ./...
```

## 3. Factories: states and relations

Tests arrange their rows with [factories](../strata/factories.md). The generated factories for posts and comments are empty; fill them in. Replace `database/factories/post_factory.go`:

<!-- tutorial-file database/factories/post_factory.go -->
```go ignore
package factories

import (
	"github.com/samehelhawary/golara-framework/database/strata/factory"

	models "example.com/blog/app/models"
)

// PostFactory makes models.Post models, each by a new user unless the
// caller names the author.
var PostFactory = factory.New(func(f *factory.F) *models.Post {
	return &models.Post{
		Title: f.Sentence(4),
		Body:  f.Paragraph(2, 3, 12, " "),
	}
}).For(factory.Parent(models.PostRel.User, UserFactory))
```

and `database/factories/comment_factory.go`:

<!-- tutorial-file database/factories/comment_factory.go -->
```go ignore
package factories

import (
	"github.com/samehelhawary/golara-framework/database/strata/factory"

	models "example.com/blog/app/models"
)

// CommentFactory makes models.Comment models, on a new post by a new
// user unless the caller names them.
var CommentFactory = factory.New(func(f *factory.F) *models.Comment {
	return &models.Comment{
		Body: f.Sentence(10),
	}
}).For(
	factory.Parent(models.CommentRel.Post, PostFactory),
	factory.Parent(models.CommentRel.User, UserFactory),
)
```

The definition function fills the columns with fake data from `f`. `For(factory.Parent(...))` names the parent a model belongs to: here a new user for a post, and a new post and a new user for a comment. A parent made by a factory is made once per call and shared by every model of that call, so `CommentFactory.Count(3).Create(ctx)` makes one post with three comments by one user.

A test changes what the factory makes with states, passed to `CreateOne` or `Create` or set on the factory with `State`:

| State | Example |
|---|---|
| A map of columns | `map[string]any{"title": "Hello"}` |
| A function that changes the model | `func(c *models.Comment) { c.UserID = author.ID }` |
| A state named with `Define` | `"unverified"`: the starter's `UserFactory` defines it, and it leaves `email_verified_at` empty |

The relations are typed: `models.PostRel.User` is the generated descriptor of the `User` field. A later `For` of the same relation replaces the factory's own, so `PostFactory.For(factory.Parent(models.PostRel.User, author))` writes a post by `author` instead of by a new user. `Recycle(reader)` makes every parent of `reader`'s type come from `reader`, and `Sequence` gives successive models successive states. The first test of the comments uses all three:

<!-- tutorial-file tests/feature/comment_test.go -->
```go ignore
package feature

import (
	"fmt"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/database/strata/factory"

	"example.com/blog/app/models"
	"example.com/blog/database/factories"
)

func TestThePostPageListsItsComments(t *testing.T) {
	app := newBlogApp(t)
	author := create(t, app, factories.UserFactory, map[string]any{"name": "Ann"})
	reader := create(t, app, factories.UserFactory, map[string]any{"name": "Ben"})
	post := create(t, app, factories.PostFactory.For(factory.Parent(models.PostRel.User, author)),
		map[string]any{"title": "Hello"})

	_, err := factories.CommentFactory.
		Count(2).
		For(factory.Parent(models.CommentRel.Post, post)).
		Recycle(reader).
		Sequence(
			map[string]any{"body": "First!"},
			map[string]any{"body": "Nice post."},
		).
		Create(app.Context())
	if err != nil {
		t.Fatal(err)
	}

	app.AssertDatabaseCount("users", 2).AssertDatabaseCount("comments", 2)
	app.Get(fmt.Sprintf("/posts/%d", post.ID)).
		AssertOk().
		AssertSeeText("Hello").
		AssertSeeTextInOrder("Ben: First!", "Ben: Nice post.")
}

func TestGuestsCannotComment(t *testing.T) {
	app := newBlogApp(t)
	post := create(t, app, factories.PostFactory)

	app.Post(fmt.Sprintf("/posts/%d/comments", post.ID), map[string]any{"body": "Hi"}).
		AssertRedirect("/login")
	app.AssertDatabaseCount("comments", 0)
}

func TestUnverifiedUsersCannotComment(t *testing.T) {
	app := newBlogApp(t)
	post := create(t, app, factories.PostFactory)
	user := create(t, app, factories.UserFactory, "unverified")

	app.ActingAs(user).
		Post(fmt.Sprintf("/posts/%d/comments", post.ID), map[string]any{"body": "Hi"}).
		AssertRedirect("/verify-email")
	app.AssertDatabaseMissing("comments", map[string]any{"user_id": user.ID})
}

func TestUsersCanComment(t *testing.T) {
	app := newBlogApp(t)
	post := create(t, app, factories.PostFactory)
	user := create(t, app, factories.UserFactory, map[string]any{"name": "Ben"})

	app.ActingAs(user).
		Post(fmt.Sprintf("/posts/%d/comments", post.ID), map[string]any{"body": "Nice post."}).
		AssertSessionHasNoErrors().
		AssertRedirect(fmt.Sprintf("/posts/%d", post.ID)).
		AssertSessionHas("status", "Comment added.")

	app.AssertDatabaseHas("comments", map[string]any{
		"post_id": post.ID,
		"user_id": user.ID,
		"body":    "Nice post.",
	})
	app.Get(fmt.Sprintf("/posts/%d", post.ID)).AssertSeeText("Ben: Nice post.")
}

func TestCommentsAreValidated(t *testing.T) {
	app := newBlogApp(t)
	post := create(t, app, factories.PostFactory)
	user := create(t, app, factories.UserFactory)
	page := fmt.Sprintf("/posts/%d", post.ID)

	app.ActingAs(user).
		From(page).
		Post(page+"/comments", map[string]any{"body": ""}).
		AssertRedirect(page).
		AssertInvalid(map[string]any{"body": "required"})

	app.Post(page+"/comments", map[string]any{"body": strings.Repeat("a", 1001)}).
		AssertInvalid("body")

	app.AssertDatabaseCount("comments", 0)
}

func TestCommentingOnAMissingPost(t *testing.T) {
	app := newBlogApp(t)
	user := create(t, app, factories.UserFactory)

	app.ActingAs(user).
		Post("/posts/999/comments", map[string]any{"body": "Hi"}).
		AssertNotFound()
}
```

<!-- tutorial-step -->
```sh
go test ./tests/feature -run Comment
```

The same factories fill the development database. Replace the `PostSeeder` that the first tutorial generated, in `database/seeders/post_seeder.go`:

<!-- tutorial-file database/seeders/post_seeder.go -->
```go ignore
package seeders

import (
	"context"

	"github.com/samehelhawary/golara-framework/database/seed"
	"github.com/samehelhawary/golara-framework/database/strata/factory"

	"example.com/blog/app/models"
	"example.com/blog/database/factories"
)

func init() { seed.Register("PostSeeder", PostSeeder{}) }

// PostSeeder writes three posts with two comments each.
type PostSeeder struct{}

// Run seeds the database.
func (PostSeeder) Run(ctx context.Context) error {
	posts, err := factories.PostFactory.Count(3).Create(ctx)
	if err != nil {
		return err
	}
	for _, post := range posts {
		_, err := factories.CommentFactory.
			Count(2).
			For(factory.Parent(models.CommentRel.Post, post)).
			Create(ctx)
		if err != nil {
			return err
		}
	}
	return nil
}
```

Seed the database and start the server:

<!-- tutorial-step -->
```sh
go run ./cmd/app db:seed --class=PostSeeder
go run ./cmd/app
```

<!-- tutorial-step -->
```sh
curl http://localhost:8000/posts/1
```

The page shows the post and its two comments, each with the name of its author. Sign in and the comment form appears under them.

## 4. Requests as a user

The rest of `comment_test.go` drives the comment form the way a browser would. Read the tests from the previous step again with these in mind:

- `app.ActingAs(user)` makes every later request of the test come from `user`, without signing in through the login form. `TestGuestsCannotComment` sends no user, and the `auth` middleware answers with a redirect to `/login`; `AssertRedirect("/login")` checks the status and the `Location` header.
- `TestUnverifiedUsersCannotComment` creates the user with the `"unverified"` state, and the `verified` middleware sends it to `/verify-email`.
- `TestUsersCanComment` checks the whole round trip: no validation errors (`AssertSessionHasNoErrors`), a redirect to the post, the flashed `status` message (`AssertSessionHas`), the row (`AssertDatabaseHas`), and the comment on the page (`AssertSeeText`).
- `TestCommentsAreValidated` posts invalid forms. `From(page)` sets the `Referer`, so the redirect back with the errors goes to the post page. `AssertInvalid` takes the keys that must have errors, or a map of key to a part of the message.
- `TestCommentingOnAMissingPost` gets a 404 from the route binding, before the controller runs.

`AssertSeeText` compares against the page with its HTML tags removed, which is why `"Ben: Nice post."` matches `<strong>Ben</strong>: Nice post.`. `AssertSee` matches the HTML itself (after escaping the value), and `AssertSeeHTML` matches the value as it is, tags included; step 7 uses it for the form's button. [HTTP tests](../testing/http.md#response-assertions) lists every response assertion.

When a status assertion fails, the message says why: the error the request ended with, or the validation errors in the session. `Dump()` on a response logs its status, headers and body to the test output.

## 5. Database assertions

Deleting a post deletes its comments, through the foreign key's `CascadeOnDelete`. A test of that needs rows on both sides: a post that is deleted and one that stays. Create `tests/feature/post_delete_test.go`:

<!-- tutorial-file tests/feature/post_delete_test.go -->
```go ignore
package feature

import (
	"fmt"
	"testing"

	"github.com/samehelhawary/golara-framework/database/strata/factory"
	gtest "github.com/samehelhawary/golara-framework/testing"

	"example.com/blog/app/models"
	"example.com/blog/database/factories"
)

func TestDeletingAPostDeletesItsComments(t *testing.T) {
	app := newBlogApp(t)
	author := create(t, app, factories.UserFactory)
	post := create(t, app, factories.PostFactory.For(factory.Parent(models.PostRel.User, author)))
	other := create(t, app, factories.PostFactory.For(factory.Parent(models.PostRel.User, author)))
	for _, p := range []*models.Post{post, other} {
		if _, err := factories.CommentFactory.Count(2).
			For(factory.Parent(models.CommentRel.Post, p)).
			Create(app.Context()); err != nil {
			t.Fatal(err)
		}
	}

	app.ActingAs(author).
		Delete(fmt.Sprintf("/posts/%d", post.ID), nil).
		AssertRedirect("/posts").
		AssertSessionHas("status", "Post deleted.")

	gtest.AssertModelMissing(app, post)
	app.AssertDatabaseMissing("comments", map[string]any{"post_id": post.ID}).
		AssertDatabaseCount("comments", 2).
		AssertDatabaseHas("posts", map[string]any{"id": other.ID})
}
```

- `AssertDatabaseHas(table, columns)` passes when a row matches every column given; `AssertDatabaseMissing` when none does.
- `AssertDatabaseCount(table, n)` counts every row of the table. The other post's two comments are still there.
- `gtest.AssertModelMissing(app, post)` looks the model up by its primary key. It is a function rather than a method because it needs the model's type.

The assertions query inside the test's transaction, so they see what the request wrote. When `AssertDatabaseHas` fails, its message lists up to ten rows of the table, which usually shows the difference.

## 6. Policies as unit tests

A policy method is a plain Go method: it needs a context, a user and a post, not a running application. Test the rules themselves in `tests/unit`, where nothing boots. Create `tests/unit/post_policy_test.go`:

<!-- tutorial-file tests/unit/post_policy_test.go -->
```go ignore
package unit

import (
	"context"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/database/strata"
	"github.com/samehelhawary/golara-framework/support/chrono"

	"example.com/blog/app/models"
	"example.com/blog/app/policies"
)

func TestOnlyTheAuthorMayChangeAPost(t *testing.T) {
	t.Parallel()
	author := &models.User{IDModel: strata.IDModel{ID: 1}}
	other := &models.User{IDModel: strata.IDModel{ID: 2}}
	post := &models.Post{UserID: author.ID}
	ctx := context.Background()

	tests := []struct {
		name string
		user *models.User
		want bool
	}{
		{"author", author, true},
		{"someone else", other, false},
	}
	for _, tt := range tests {
		if got := (policies.PostPolicy{}).Update(ctx, tt.user, post); got != tt.want {
			t.Errorf("Update by %s = %v, want %v", tt.name, got, tt.want)
		}
		if got := (policies.PostPolicy{}).Delete(ctx, tt.user, post); got != tt.want {
			t.Errorf("Delete by %s = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestCommentsCloseAfterTheWindow(t *testing.T) {
	t.Parallel()
	written := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	post := &models.Post{IDModel: strata.IDModel{CreatedAt: written}}
	reader := &models.User{IDModel: strata.IDModel{ID: 2}}

	clock := chrono.NewFake(written)
	ctx := chrono.WithClock(context.Background(), clock)
	policy := policies.PostPolicy{}

	clock.Travel(policies.CommentWindow - time.Second)
	if !policy.Comment(ctx, reader, post) {
		t.Error("comments closed before the window ended")
	}
	clock.Travel(time.Second)
	if policy.Comment(ctx, reader, post) {
		t.Error("comments still open when the window ended")
	}
}
```

<!-- tutorial-step -->
```sh
go test ./tests/unit
```

- The models are built in memory; the policy only reads their fields, so nothing is saved.
- `chrono.NewFake(written)` is a clock stopped at the time the post was written, and `chrono.WithClock` puts it in the context that `chrono.Now(ctx)` reads. `clock.Travel` moves it.
- These tests share nothing, so they call `t.Parallel()` (step 9).

The unit tests check the rule; the feature tests of the next step check that the rule is wired in: that the controller asks the policy, and that the view hides the form.

## 7. Time

The test application's clock starts at the current time and ticks. `app.FreezeSecond()` stops it at the start of the current second, and `app.Travel(d)` moves it. Everything that reads the time through the context follows: Strata's `created_at`, the policy, the digest command. Create `tests/feature/comment_window_test.go`:

<!-- tutorial-file tests/feature/comment_window_test.go -->
```go ignore
package feature

import (
	"fmt"
	"testing"
	"time"

	"example.com/blog/app/policies"
	"example.com/blog/database/factories"
)

func TestCommentsCloseAfterThirtyDays(t *testing.T) {
	app := newBlogApp(t)
	app.FreezeSecond()
	post := create(t, app, factories.PostFactory)
	user := create(t, app, factories.UserFactory)
	page := fmt.Sprintf("/posts/%d", post.ID)
	app.ActingAs(user)

	app.Travel(policies.CommentWindow - time.Second)
	app.Get(page).
		AssertSeeHTML("<button>Comment</button>").
		AssertDontSeeText("Comments are closed.")

	app.Travel(time.Second)
	app.Get(page).
		AssertDontSeeHTML("<button>Comment</button>").
		AssertSeeText("Comments are closed.")
	app.Post(page+"/comments", map[string]any{"body": "Too late"}).AssertForbidden()
	app.AssertDatabaseCount("comments", 0)
}
```

The post is written at the frozen time, and the test then stands one second before the end of the window, and at its end. The database keeps `created_at` to the second; `FreezeSecond`, unlike `FreezeTime`, stops the clock on a whole second, so the post's `created_at` is exactly the frozen time and "one second before the end" is exactly that.

After the window, the page says the comments are closed and the form is gone, and a comment sent anyway gets a 403 (`AssertForbidden`). No row was written.

## 8. Fakes

A comment sends a notification, and the digest sends mail. The tests above already sent both: the `array` mailer of `.env.testing` kept the mail in memory. To check what was sent, replace the service with a fake that records it.

### Notifications

Create `tests/feature/comment_notification_test.go`:

<!-- tutorial-file tests/feature/comment_notification_test.go -->
```go ignore
package feature

import (
	"fmt"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/database/strata/factory"
	"github.com/samehelhawary/golara-framework/notify"
	gtest "github.com/samehelhawary/golara-framework/testing"

	"example.com/blog/app/models"
	"example.com/blog/app/notifications"
	"example.com/blog/database/factories"
)

func TestTheAuthorIsToldAboutAComment(t *testing.T) {
	app := newBlogApp(t)
	sent := gtest.FakeNotifications(app)
	author := create(t, app, factories.UserFactory)
	post := create(t, app, factories.PostFactory.For(factory.Parent(models.PostRel.User, author)),
		map[string]any{"title": "Hello"})
	reader := create(t, app, factories.UserFactory, map[string]any{"name": "Ben"})

	app.ActingAs(reader).
		Post(fmt.Sprintf("/posts/%d/comments", post.ID), map[string]any{"body": "Nice post."}).
		AssertRedirect()

	notify.AssertSentTo(t, sent, author, func(n notifications.NewComment, channels []string) bool {
		return n.PostTitle == "Hello" && n.Commenter == "Ben" &&
			strings.HasSuffix(n.PostURL, fmt.Sprintf("/posts/%d", post.ID))
	})
	notify.AssertNothingSentTo(t, sent, reader)
	notify.AssertCount(t, sent, 1)
}

func TestAuthorsAreNotToldAboutTheirOwnComments(t *testing.T) {
	app := newBlogApp(t)
	sent := gtest.FakeNotifications(app)
	author := create(t, app, factories.UserFactory)
	post := create(t, app, factories.PostFactory.For(factory.Parent(models.PostRel.User, author)))

	app.ActingAs(author).
		Post(fmt.Sprintf("/posts/%d/comments", post.ID), map[string]any{"body": "Edit: typo."}).
		AssertRedirect()

	notify.AssertNothingSent(t, sent)
}
```

`gtest.FakeNotifications(app)` makes the application record notifications instead of sending them. Install it before the request. `notify.AssertSentTo` takes the type of the notification from its predicate's first parameter; the predicate checks the notification's fields and receives the channels from `Via`. A model notifiable matches by its type and key, so the `author` the test created matches the `post.User` the controller loaded. `AssertNothingSentTo`, `AssertCount` and `AssertNothingSent` check what was not sent.

### Mail and a console command

The digest is a console command that sends mail and depends on the date. Create `tests/feature/comment_digest_test.go`:

<!-- tutorial-file tests/feature/comment_digest_test.go -->
```go ignore
package feature

import (
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/database/strata/factory"
	"github.com/samehelhawary/golara-framework/mail"
	gtest "github.com/samehelhawary/golara-framework/testing"

	appmail "example.com/blog/app/mail"
	"example.com/blog/app/models"
	"example.com/blog/database/factories"
)

func TestTheDigestCountsThisWeeksComments(t *testing.T) {
	app := newBlogApp(t)
	mails := gtest.FakeMail(app)
	app.FreezeSecond()
	author := create(t, app, factories.UserFactory, map[string]any{"email": "ann@example.com"})
	post := create(t, app, factories.PostFactory.For(factory.Parent(models.PostRel.User, author)))
	comments := factories.CommentFactory.For(factory.Parent(models.CommentRel.Post, post))

	create(t, app, comments) // ten days ago: not in the digest
	app.Travel(9 * 24 * time.Hour)
	if _, err := comments.Count(2).Create(app.Context()); err != nil { // two days ago
		t.Fatal(err)
	}
	create(t, app, comments, func(c *models.Comment) { c.UserID = author.ID })
	app.Travel(2 * 24 * time.Hour)

	app.Command("comments:digest").
		ExpectsOutput("Digests sent: 1.").
		AssertSuccessful()

	mail.AssertSent(t, mails, func(m appmail.CommentDigest, sent *mail.Mail) bool {
		return m.Comments == 2 && sent.HasTo("ann@example.com")
	})
	mails.AssertSentCount(t, 1)
}

func TestNoDigestWithoutComments(t *testing.T) {
	app := newBlogApp(t)
	mails := gtest.FakeMail(app)
	create(t, app, factories.PostFactory)

	app.Command("comments:digest").
		ExpectsOutput("Digests sent: 0.").
		AssertSuccessful()

	mails.AssertNothingSent(t)
}
```

- The test writes one comment, moves nine days on and writes two more, plus one by the author. Two days later only the two comments by another user are less than a week old.
- `CreateOne` makes one model even on a factory with `Count`; `comments.Count(2).Create` makes two.
- `app.Command("comments:digest")` runs the command in-process, with the test's context: the same transaction, the same clock and the same fakes. `ExpectsOutput` matches a whole line of its output, and `AssertSuccessful` runs it and checks that it exited with 0 ([Console tests](../testing/console.md)).
- `gtest.FakeMail(app)` records the mailables. `mail.AssertSent` finds one of type `CommentDigest` (from its predicate) and passes it with the prepared message, whose `HasTo` checks the recipient. `AssertSentCount` and `AssertNothingSent` count every mailable.

Run the whole suite:

<!-- tutorial-step -->
```sh
go test ./tests/...
```

## 9. Running the tests

A few `go test` flags help while you work on the tests:

```sh
go test ./tests/feature -run TestUsersCanComment -v   # one test, with its log
go test ./tests/feature -run 'Comment'                # every test whose name matches
```

Tests that depend on the order they run in, or on something left behind by an earlier run, fail only now and then. `-shuffle=on` runs the tests of each package in a random order (and prints the seed, to repeat the order with `-shuffle=<seed>`), and `-count=3` runs everything three times without the test cache:

<!-- tutorial-step -->
```sh
go test -count=3 -shuffle=on ./...
```

### Parallel tests

`go test ./...` already runs the packages in parallel, each in its own process: `tests/feature`, `tests/feature/auth` and `tests/unit` never share anything. Inside one package, the tests run one after another unless they call `t.Parallel()`.

The policy tests call it: they use no application at all, and each builds its own clock. The feature tests could call it too. Each test application has its own container, clock, fakes and in-memory database, and Strata, the seeders and the `exists` and `unique` rules find that database through the context of the request or of `app.Context()`, so two tests that run at once never see each other's rows. They do not call it here because a package this small runs in well under a second either way; add it when a package grows slow.

Some fakes are process-wide by design, and a test that uses them must never run in parallel with another ([Parallel tests](../testing/getting-started.md#parallel-tests)):

- The package-level fakes, which work without a test application: `events.Fake(t, nil)`, `mail.Fake(t, nil)`, `notify.Fake(t, nil)`, `client.Fake(t, ...)`, `process.Fake(t, ...)` and `support.FakeSleep(t)`.
- `chrono.SetDefault(t, clock)`, which replaces the process's default clock, and `str.FreezeUUIDs`.
- `factory.SeedT(t)`, which seeds the fake data of every factory in the process: tests that run in parallel do not get reproducible data from it.

The fakes this page uses, `gtest.FakeMail`, `gtest.FakeNotifications` and the application's clock, belong to one test application. The policy tests use `chrono.WithClock`, which puts the clock in one context instead of replacing the default.

Finally, the whole suite once more:

<!-- tutorial-step -->
```sh
go test ./...
```

## Where next

- [Testing](../testing/getting-started.md): the test application and its options.
- [HTTP tests](../testing/http.md), [Database tests](../testing/database.md) and [Console tests](../testing/console.md): every assertion.
- [Mocking](../testing/mocking.md): the fakes for events, queues, storage, the HTTP client and processes.
- [Time](../testing/time.md): the fake clock and fixed identifiers.
- [Factories](../strata/factories.md): sequences, child relations and many-to-many relations.
- [Notifications](../deeper/notifications.md), [Mail](../deeper/mail.md) and [Task scheduling](../deeper/scheduling.md): the features the tests covered.

<!-- names:ignore notifications.NewComment -->
