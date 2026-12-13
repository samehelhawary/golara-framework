# Tutorial: a JSON API

This tutorial builds a small JSON API for to-do tasks from an empty directory. A client gets a token with an email address and a password, then creates, lists, changes and deletes its own tasks. The API validates its input, shapes its output with an API resource, paginates the list, authorizes every action with a policy, limits how often it can be called, and has tests for all of it.

You need Go 1.27 and the `golara` CLI ([Installation](../getting-started/installation.md)). This page is replayed automatically from its own commands and listings every time it changes, so what it shows is what runs. The `curl` commands are written for a POSIX shell; on Windows use Git Bash.

## 1. Create the application

<!-- tutorial-step -->
```sh
golara new tasks --api --module=example.com/tasks
cd tasks
```

`--api` creates an application without the web stack: no sessions, no CSRF protection and no views. Its routes are in `routes/api.go`, served under `/api` with the `api` middleware group. The application uses SQLite by default (`database/database.sqlite`), and it comes with a `User` model, its factory and the users migration.

## 2. Generate the files

<!-- tutorial-step -->
```sh
golara make:model Task -mf --api --policy
golara make:request TaskRequest
golara make:resource TaskResource
golara make:migration add_api_token_to_users_table --table=users
```

The first command creates the model (`app/models/task.go`), a migration, a factory, an API resource controller (`app/http/controllers/task_controller.go`, without the `Create` and `Edit` actions that show forms) and a policy (`app/policies/task_policy.go`). The others create a form request, an API resource and a second migration. The next steps fill them in.

## 3. The migrations

A task belongs to a user and has a title and a flag that says whether it is done. Edit the `create_tasks_table` file in `database/migrations` (its name starts with today's date):

<!-- tutorial-patch database/migrations/*_create_tasks_table.go
<<<<
				t.ID()
				t.Timestamps()
====
				t.ID()
				t.ForeignID("user_id").Constrained().CascadeOnDelete()
				t.String("title")
				t.Boolean("done").Default(false)
				t.Timestamps()
>>>>
-->
```go ignore
			return s.Create(ctx, "tasks", func(t *schema.Blueprint) {
				t.ID()
				t.ForeignID("user_id").Constrained().CascadeOnDelete()
				t.String("title")
				t.Boolean("done").Default(false)
				t.Timestamps()
			})
```

The API authenticates with a token stored on the user (step 6), so the users table needs a column for it. Edit the two functions of the `add_api_token_to_users_table` file:

<!-- tutorial-patch database/migrations/*_add_api_token_to_users_table.go
<<<<
				//
			})
		},
		// Reverse the migrations.
====
				t.String("api_token", 64).Nullable().Unique()
			})
		},
		// Reverse the migrations.
>>>>
<<<<
				//
====
				t.DropColumn("api_token")
>>>>
-->
```go ignore
		// Run the migrations.
		func(ctx context.Context, s *schema.Builder) error {
			return s.Table(ctx, "users", func(t *schema.Blueprint) {
				t.String("api_token", 64).Nullable().Unique()
			})
		},
		// Reverse the migrations.
		func(ctx context.Context, s *schema.Builder) error {
			return s.Table(ctx, "users", func(t *schema.Blueprint) {
				t.DropColumn("api_token")
			})
		},
```

The column is 64 characters long because it holds a SHA-256 hash in hexadecimal, not the token itself.

## 4. The models

Replace `app/models/task.go`:

<!-- tutorial-file app/models/task.go -->
```go ignore
package models

import (
	"github.com/samehelhawary/golara-framework/database/strata"
)

// Task is something a user has to do.
//
// Its factory is TaskFactory in database/factories.
//
//golara:model
type Task struct {
	strata.IDModel
	UserID int64  `db:"user_id"`
	Title  string `db:"title" fillable:""`
	Done   bool   `db:"done" fillable:""`
	User   *User  `rel:"belongsTo"`
}
```

`UserID` is not fillable: the controller sets it from the authenticated user, never from the request. In `app/models/user.go`, add the `APIToken` field to the `User` struct. It is `hidden`, so it is never part of the user's JSON:

<!-- tutorial-patch app/models/user.go
<<<<
	Remember        *string    `db:"remember_token" hidden:""`
====
	Remember        *string    `db:"remember_token" hidden:""`
	APIToken        *string    `db:"api_token" hidden:""`
>>>>
-->
```go ignore
type User struct {
	strata.IDModel
	Name            string     `db:"name" fillable:""`
	Email           string     `db:"email" fillable:""`
	EmailVerifiedAt *time.Time `db:"email_verified_at"`
	Password        string     `db:"password" fillable:"" hidden:""`
	Remember        *string    `db:"remember_token" hidden:""`
	APIToken        *string    `db:"api_token" hidden:""`
}
```

Then generate the model code and run the migrations:

<!-- tutorial-step -->
```sh
golara gen models app/models
go run ./cmd/app migrate
```

Run `golara gen models` again whenever a model's fields change. It writes the column names (`models.TaskColUserID`), the relations (`models.TaskRel.User`) and the code that reads and writes rows.

## 5. The factory

The tests need tasks to work on. Replace `database/factories/task_factory.go`:

<!-- tutorial-file database/factories/task_factory.go -->
```go ignore
package factories

import (
	"github.com/samehelhawary/golara-framework/database/strata/factory"

	models "example.com/tasks/app/models"
)

// TaskFactory makes models.Task models that are not done. Each call
// creates a user to own its tasks unless For names another owner.
var TaskFactory = factory.New(func(f *factory.F) *models.Task {
	return &models.Task{
		Title: f.Sentence(),
	}
}).For(factory.Parent(models.TaskRel.User, UserFactory)).
	Define("done", func(m *models.Task) {
		m.Done = true
	})
```

`For` gives every task an owner: a new user by default, or the user a test names. `Define` adds a named state, so `Create(ctx, "done")` makes finished tasks. See [Factories](../strata/factories.md).

## 6. Token authentication

Golara has no personal access token feature: there is no table of tokens, and tokens have no names, abilities or expiry dates. What the `auth` package offers for APIs is the `token` guard, the source framework's guard of the same name. It reads a token from the request (an `Authorization: Bearer` header, or an `api_token` query or input value) and finds the user whose column holds it. That gives each user one token at a time, which is enough for this API. An application that needs several tokens for a user, or tokens with limited rights, has to store them in a table of its own and resolve the user itself, with a guard registered through the auth manager's `ViaRequest`. [Authentication](../security/authentication.md) describes guards and user providers.

In `config/config.go`, add an `api` guard and make it the default:

<!-- tutorial-patch config/config.go
<<<<
		"defaults": map[string]any{"guard": "web", "passwords": "users"},
		"guards": map[string]any{
			"web": map[string]any{"driver": "session", "provider": "users"},
		},
====
		"defaults": map[string]any{"guard": "api", "passwords": "users"},
		"guards": map[string]any{
			"web": map[string]any{"driver": "session", "provider": "users"},
			// The "api" guard finds the user whose api_token column holds
			// the SHA-256 hash of the request's bearer token.
			"api": map[string]any{"driver": "token", "provider": "users", "hash": true},
		},
>>>>
-->
```go ignore
		"defaults": map[string]any{"guard": "api", "passwords": "users"},
		"guards": map[string]any{
			"web": map[string]any{"driver": "session", "provider": "users"},
			// The "api" guard finds the user whose api_token column holds
			// the SHA-256 hash of the request's bearer token.
			"api": map[string]any{"driver": "token", "provider": "users", "hash": true},
		},
```

With `hash` set, the guard looks for the SHA-256 hash of the request's token, so a copy of the database does not give away tokens that work.

The guard only reads tokens. Giving one out is application code. Create `app/http/requests/token_request.go`:

<!-- tutorial-file app/http/requests/token_request.go -->
```go ignore
package requests

import (
	"github.com/samehelhawary/golara-framework/validation"
)

// TokenRequest validates the credentials sent to get an API token.
type TokenRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// Rules returns the validation rules that apply to the request.
func (r *TokenRequest) Rules() validation.Rules {
	return validation.Rules{
		"email":    "required|email",
		"password": "required|string",
	}
}
```

Create `app/http/controllers/token_controller.go`:

<!-- tutorial-file app/http/controllers/token_controller.go -->
```go ignore
package controllers

import (
	"crypto/sha256"
	"encoding/hex"

	"github.com/samehelhawary/golara-framework/auth"
	"github.com/samehelhawary/golara-framework/database/strata"
	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/foundation"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/support/str"
	"github.com/samehelhawary/golara-framework/validation"

	"example.com/tasks/app/http/requests"
	"example.com/tasks/app/models"
)

// TokenController issues and revokes the API token of a user.
type TokenController struct{ Controller }

// Store checks an email address and password and answers with a new
// token. The token replaces the user's previous one.
func (TokenController) Store(c *http.Ctx) error {
	req, err := validation.Validated[requests.TokenRequest](c)
	if err != nil {
		return err
	}
	user, found, err := strata.Query[*models.User](c).Where(models.UserColEmail, req.Email).First(c)
	if err != nil {
		return err
	}
	if !found || !foundation.FromContext(c).Hash().Check(req.Password, user.Password) {
		return validation.NewError(map[string][]string{
			"email": {"These credentials do not match our records."},
		})
	}

	token := str.Random(40)
	hashed := HashToken(token)
	user.APIToken = &hashed
	if err := strata.Save(c, user); err != nil {
		return err
	}
	return c.JSON(201, map[string]any{"token": token})
}

// Destroy revokes the token the request was made with.
func (TokenController) Destroy(c *http.Ctx) error {
	user, ok := auth.UserAs[*models.User](c)
	if !ok {
		return errors.Abort(401)
	}
	user.APIToken = nil
	if err := strata.Save(c, user); err != nil {
		return err
	}
	return c.NoContent(204)
}

// HashToken returns what the users table stores for a token: the
// hexadecimal SHA-256 hash the "api" guard of config/config.go looks up.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
```

- `Store` finds the user by email address and checks the password against its hash with the application's hasher ([Hashing](../security/hashing.md)). A wrong address and a wrong password get the same answer, a validation error on `email`.
- The token is 40 random characters. The client sees it once, in the response; the table keeps only its hash.
- `Destroy` clears the column, after which the token no longer authenticates.

## 7. Validation

A [form request](../basics/validation.md#form-requests) names the fields a request may carry and the rules they must pass. Replace `app/http/requests/task_request.go`:

<!-- tutorial-file app/http/requests/task_request.go -->
```go ignore
package requests

import (
	"github.com/samehelhawary/golara-framework/validation"
)

// TaskRequest validates the body of a request that creates or updates a
// task.
type TaskRequest struct {
	Title string `json:"title"`
	Done  bool   `json:"done"`
}

// Rules returns the validation rules that apply to the request.
func (r *TaskRequest) Rules() validation.Rules {
	return validation.Rules{
		"title": "required|string|max:255",
		"done":  "boolean",
	}
}
```

The generated file also has an `Authorize` method that refuses every request. It is removed here because the policy of step 9 does the authorization. The same request serves creating and updating a task.

## 8. The resource

An [API resource](../strata/resources.md) decides what a task looks like in a response, so the JSON does not change when a column is added to the table. Replace `app/http/resources/task_resource.go`:

<!-- tutorial-file app/http/resources/task_resource.go -->
```go ignore
package resources

import (
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/http/resource"

	"example.com/tasks/app/models"
)

// TaskResource is the JSON of a task.
var TaskResource = resource.Of(func(c *http.Ctx, t *models.Task) resource.Map {
	return resource.Map{
		{"id", t.ID},
		{"title", t.Title},
		{"done", t.Done},
		{"created_at", t.CreatedAt},
	}
})
```

The response has no `user_id` or `updated_at`: the resource lists the fields that are part of the API, and nothing else gets out.

## 9. The policy

A [policy](../security/authorization.md#policies) holds the rules for one model type. A user may read and change only their own tasks, and may delete a task only when it is done. Replace `app/policies/task_policy.go`:

<!-- tutorial-file app/policies/task_policy.go -->
```go ignore
package policies

import (
	"context"

	"github.com/samehelhawary/golara-framework/auth/gate"

	models "example.com/tasks/app/models"
)

// TaskPolicy authorizes actions on models.Task. Run
// "golara gen policies" after changing its methods.
type TaskPolicy struct{}

// View lets the owner read the task.
func (TaskPolicy) View(ctx context.Context, user *models.User, task *models.Task) bool {
	return user.ID == task.UserID
}

// Update lets the owner change the task.
func (TaskPolicy) Update(ctx context.Context, user *models.User, task *models.Task) bool {
	return user.ID == task.UserID
}

// Delete lets the owner delete the task, once it is done.
func (TaskPolicy) Delete(ctx context.Context, user *models.User, task *models.Task) gate.Response {
	if user.ID != task.UserID {
		return gate.Deny()
	}
	if !task.Done {
		return gate.Deny("Finish the task before deleting it.")
	}
	return gate.Allow()
}
```

A method returns a `bool`, or a `gate.Response` when the denial needs a message. Policies are dispatched by generated code, so run the generator after changing a policy's methods:

<!-- tutorial-step -->
```sh
golara gen policies app/policies
```

It writes `app/policies/zz_policies.go` with the `RegisterPolicies` function that step 11 calls.

## 10. The controller

Replace `app/http/controllers/task_controller.go`:

<!-- tutorial-file app/http/controllers/task_controller.go -->
```go ignore
package controllers

import (
	"github.com/samehelhawary/golara-framework/auth"
	"github.com/samehelhawary/golara-framework/auth/gate"
	"github.com/samehelhawary/golara-framework/database/strata"
	"github.com/samehelhawary/golara-framework/database/strata/routebind"
	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/validation"

	"example.com/tasks/app/http/requests"
	"example.com/tasks/app/http/resources"
	"example.com/tasks/app/models"
)

// TaskController is the API of a user's tasks.
type TaskController struct{ Controller }

// Index lists the user's tasks, newest first, ten to a page.
func (TaskController) Index(c *http.Ctx) error {
	user, ok := auth.UserAs[*models.User](c)
	if !ok {
		return errors.Abort(401)
	}
	page, err := strata.Query[*models.Task](c).
		Where(models.TaskColUserID, user.ID).
		OrderByDesc(models.TaskColID).
		Paginate(c, 10, 0)
	if err != nil {
		return err
	}
	return resources.TaskResource.Paginate(page).Respond(c)
}

// Store validates and saves a new task for the user.
func (TaskController) Store(c *http.Ctx) error {
	user, ok := auth.UserAs[*models.User](c)
	if !ok {
		return errors.Abort(401)
	}
	req, err := validation.Validated[requests.TaskRequest](c)
	if err != nil {
		return err
	}
	task := &models.Task{UserID: user.ID, Title: req.Title, Done: req.Done}
	if err := strata.Save(c, task); err != nil {
		return err
	}
	return resources.TaskResource.Make(task).Respond(c)
}

// Show returns one task.
func (TaskController) Show(c *http.Ctx) error {
	task, _ := routebind.Get[*models.Task](c, "task")
	if err := gate.Authorize(c, "view", task); err != nil {
		return err
	}
	return resources.TaskResource.Make(task).Respond(c)
}

// Update validates and saves the changes to a task.
func (TaskController) Update(c *http.Ctx) error {
	task, _ := routebind.Get[*models.Task](c, "task")
	if err := gate.Authorize(c, "update", task); err != nil {
		return err
	}
	req, err := validation.Validated[requests.TaskRequest](c)
	if err != nil {
		return err
	}
	task.Title, task.Done = req.Title, req.Done
	if err := strata.Save(c, task); err != nil {
		return err
	}
	return resources.TaskResource.Make(task).Respond(c)
}

// Destroy deletes a task.
func (TaskController) Destroy(c *http.Ctx) error {
	task, _ := routebind.Get[*models.Task](c, "task")
	if err := gate.Authorize(c, "delete", task); err != nil {
		return err
	}
	if err := strata.Delete(c, task); err != nil {
		return err
	}
	return c.NoContent(204)
}
```

- `auth.UserAs` returns the user the `api` guard found for the request's token.
- `Index` selects only the user's tasks. `Paginate(c, 10, 0)` reads the page number from the `page` query parameter, and the resource's `Paginate` adds `links` and `meta` to the response ([Pagination](../database/pagination.md)).
- `validation.Validated` answers 422 with the messages when the input fails the rules.
- `Respond` answers 201 for a model saved in this request and 200 otherwise.
- `routebind.Get` reads the task bound to the `{task}` route parameter (step 11); a task that does not exist is a 404 before the controller runs.
- `gate.Authorize` asks the policy and answers 403 unless it allows the action.

## 11. Routes, rate limiting and wiring

Replace `routes/api.go`:

<!-- tutorial-file routes/api.go -->
```go ignore
package routes

import (
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"

	"example.com/tasks/app/http/controllers"
)

// API registers the API routes: the source framework's routes/api.php.
// They are served under /api with the "api" middleware group (stateless:
// no sessions or CSRF).
func API(r *routing.Router) {
	r.Get("/ping", func(c *http.Ctx) error {
		return c.JSON(200, map[string]any{"pong": true})
	}).As("api.ping")

	// Five attempts a minute for an address: the endpoint checks passwords.
	r.Post("/tokens", controllers.TokenController{}.Store).
		Middleware("throttle:5,1").As("tokens.store")

	r.Group(func(r *routing.Router) {
		r.Delete("/tokens", controllers.TokenController{}.Destroy).As("tokens.destroy")
		r.APIResource("tasks", controllers.TaskController{})
	}, routing.Middleware("auth:api"))
}
```

`APIResource` registers the five routes of the controller: `GET` and `POST /api/tasks`, and `GET`, `PUT` or `PATCH`, and `DELETE /api/tasks/{task}`. The `auth:api` middleware refuses a request the `api` guard finds no user for. The route that gives out tokens is outside that group, and `throttle:5,1` allows a client five requests a minute to it, since it is where passwords can be guessed.

Replace `app/providers/app_service_provider.go`:

<!-- tutorial-file app/providers/app_service_provider.go -->
```go ignore
// Package providers holds the application's service providers.
package providers

import (
	"context"
	"fmt"

	"github.com/samehelhawary/golara-framework/auth"
	"github.com/samehelhawary/golara-framework/cache/ratelimit"
	"github.com/samehelhawary/golara-framework/database/strata/routebind"
	"github.com/samehelhawary/golara-framework/foundation"
	"github.com/samehelhawary/golara-framework/http"

	"example.com/tasks/app/models"
	"example.com/tasks/app/policies"
)

// AppServiceProvider registers and boots the application's services.
type AppServiceProvider struct{}

// Register registers services.
func (AppServiceProvider) Register(ctx context.Context, app *foundation.App) error {
	// The "users" provider of config/auth signs in models.User.
	foundation.AuthModel[*models.User](app, "User")
	return nil
}

// Boot bootstraps services.
func (AppServiceProvider) Boot(ctx context.Context, app *foundation.App) error {
	policies.RegisterPolicies(app.Gate())
	routebind.Model[*models.Task](app.Router(), "task")

	// The "api" limiter, which m.ThrottleAPI() in bootstrap/app.go applies
	// to every API route: 60 requests a minute for a user, or for an
	// address when the request has no valid token.
	app.RateLimiter().For("api", func(c *http.Ctx) []ratelimit.Limit {
		if id := auth.ID(c, "api"); id != nil {
			return []ratelimit.Limit{ratelimit.PerMinute(60).By(fmt.Sprint("user:", id))}
		}
		return []ratelimit.Limit{ratelimit.PerMinute(60).By(c.IP())}
	})
	return nil
}
```

`Boot` registers the policies, binds the `{task}` route parameter to the `Task` model ([route model binding](../basics/routing.md#route-model-binding)) and defines the `api` [rate limiter](../deeper/rate-limiting.md). A named limiter does nothing until a route uses it.

In `bootstrap/app.go`, apply the limiter to the whole `api` group:

<!-- tutorial-patch bootstrap/app.go
<<<<
		WithMiddleware(func(m *foundation.Middleware) {
			//
		}).
====
		WithMiddleware(func(m *foundation.Middleware) {
			m.ThrottleAPI()
		}).
>>>>
-->
```go ignore
		WithMiddleware(func(m *foundation.Middleware) {
			m.ThrottleAPI()
		}).
```

The same file already has a `WithExceptions` block, generated by `--api`, that calls `http.ShouldRenderJSONWhen` so that every error is rendered as JSON whatever the request's `Accept` header says. That is why a request without a valid token gets a 401 JSON response, and not a redirect to a login page this application does not have. See [Error handling](../basics/errors.md).

<!-- tutorial-step -->
```sh
go build ./...
go vet ./...
```

## 12. Try it

The starter's seeder creates a user with the address `test@example.com` and the password `password`. Seed the database and start the server:

<!-- tutorial-step -->
```sh
go run ./cmd/app db:seed
go run ./cmd/app
```

In another terminal, ask for the tasks without a token:

<!-- tutorial-step status=401 -->
```sh
curl -i http://localhost:8000/api/tasks
```

```text
HTTP/1.1 401 Unauthorized
Content-Type: application/json

{"message":"Unauthenticated."}
```

The request has no `Accept` header and the answer is JSON all the same. The responses on this page leave out some headers.

Get a token and keep it in a variable:

<!-- tutorial-step set=TOKEN=token -->
```sh
curl -X POST http://localhost:8000/api/tokens \
  -H 'Content-Type: application/json' \
  -d '{"email":"test@example.com","password":"password"}'
```

```json
{"token":"xPoebyauv0HNvPhrAD7WS0cxreqnXyIAbTjjqw3u"}
```

```sh
TOKEN=xPoebyauv0HNvPhrAD7WS0cxreqnXyIAbTjjqw3u
```

A request that breaks the rules gets a 422 with a message for each field:

<!-- tutorial-step status=422 -->
```sh
curl -i -X POST http://localhost:8000/api/tasks \
  -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"done":"maybe"}'
```

```text
HTTP/1.1 422 Unprocessable Entity
Content-Type: application/json
X-Ratelimit-Limit: 60
X-Ratelimit-Remaining: 59

{"message":"The done field must be true or false. (and 1 more error)","errors":{"done":["The done field must be true or false."],"title":["The title field is required."]}}
```

The `X-Ratelimit-*` headers come from the `api` limiter. Create a task:

<!-- tutorial-step status=201 -->
```sh
curl -i -X POST http://localhost:8000/api/tasks \
  -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"title":"Write the tutorial"}'
```

```text
HTTP/1.1 201 Created
Content-Type: application/json
X-Ratelimit-Limit: 60
X-Ratelimit-Remaining: 58

{"data":{"id":1,"title":"Write the tutorial","done":false,"created_at":"2026-12-13T09:45:14Z"}}
```

Create eleven more, so the list has a second page, and ask for it:

```sh
for i in $(seq 2 12); do
  curl -s -o /dev/null -X POST http://localhost:8000/api/tasks \
    -H "Authorization: Bearer $TOKEN" \
    -H 'Content-Type: application/json' \
    -d "{\"title\":\"Task $i\"}"
done
curl "http://localhost:8000/api/tasks?page=2" -H "Authorization: Bearer $TOKEN"
```

The response, formatted here:

```json
{
  "data": [
    {"id": 2, "title": "Task 2", "done": false, "created_at": "2026-12-13T09:45:15Z"},
    {"id": 1, "title": "Write the tutorial", "done": false, "created_at": "2026-12-13T09:45:14Z"}
  ],
  "links": {
    "first": "http://localhost:8000/api/tasks?page=1",
    "last": "http://localhost:8000/api/tasks?page=2",
    "prev": "http://localhost:8000/api/tasks?page=1",
    "next": null
  },
  "meta": {
    "current_page": 2,
    "from": 11,
    "last_page": 2,
    "links": [
      {"url": "http://localhost:8000/api/tasks?page=1", "label": "&laquo; Previous", "page": 1, "active": false},
      {"url": "http://localhost:8000/api/tasks?page=1", "label": "1", "page": 1, "active": false},
      {"url": "http://localhost:8000/api/tasks?page=2", "label": "2", "page": 2, "active": true},
      {"url": null, "label": "Next &raquo;", "page": null, "active": false}
    ],
    "path": "http://localhost:8000/api/tasks",
    "per_page": 10,
    "to": 12,
    "total": 12
  }
}
```

The policy refuses to delete a task that is not done:

<!-- tutorial-step status=403 -->
```sh
curl -i -X DELETE http://localhost:8000/api/tasks/1 -H "Authorization: Bearer $TOKEN"
```

```text
HTTP/1.1 403 Forbidden
Content-Type: application/json

{"exception":"*gate.AuthorizationError","message":"Finish the task before deleting it.","trace":[]}
```

The `exception` and `trace` keys are there because the new application's `.env` has `APP_DEBUG=true`; with `APP_DEBUG=false` the body is `{"message":"Finish the task before deleting it."}` only.

Finish it, then delete it:

<!-- tutorial-step status=200 -->
```sh
curl -X PUT http://localhost:8000/api/tasks/1 \
  -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"title":"Write the tutorial","done":true}'
```

```json
{"data":{"id":1,"title":"Write the tutorial","done":true,"created_at":"2026-12-13T09:45:14Z"}}
```

<!-- tutorial-step status=204 -->
```sh
curl -i -X DELETE http://localhost:8000/api/tasks/1 -H "Authorization: Bearer $TOKEN"
```

```text
HTTP/1.1 204 No Content
```

Last, the limit on the token route. The request for the token above was the first of the minute, so the fifth wrong password is refused:

```sh
for i in 1 2 3 4 5; do
  curl -s -o /dev/null -w "%{http_code}\n" -X POST http://localhost:8000/api/tokens \
    -H 'Content-Type: application/json' \
    -d '{"email":"test@example.com","password":"wrong"}'
done
```

```text
422
422
422
422
429
```

The 429 response says when to try again:

```text
HTTP/1.1 429 Too Many Requests
Content-Type: application/json
Retry-After: 52
X-Ratelimit-Limit: 5
X-Ratelimit-Remaining: 0
X-Ratelimit-Reset: 1797155174

{"exception":"*errors.HTTPError","message":"Too Many Attempts.","trace":[]}
```

If more than a minute passed since you asked for the token, the loop prints five times `422`; run it again. Stop the server with Ctrl+C.

## 13. Tests

Create `tests/feature/task_test.go`:

<!-- tutorial-file tests/feature/task_test.go -->
```go ignore
package feature

import (
	"fmt"
	"testing"

	"github.com/samehelhawary/golara-framework/database/strata/factory"
	gtest "github.com/samehelhawary/golara-framework/testing"

	"example.com/tasks/app/models"
	"example.com/tasks/bootstrap"
	"example.com/tasks/database/factories"
)

// newTaskApp boots the application on an empty database and creates a
// user.
func newTaskApp(t *testing.T) (*gtest.App, *models.User) {
	t.Helper()
	app := gtest.NewApp(t, bootstrap.App, gtest.RefreshDatabase())
	return app, createUser(t, app)
}

func createUser(t *testing.T, app *gtest.App) *models.User {
	t.Helper()
	u, err := factories.UserFactory.CreateOne(app.Context())
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	return u
}

// createTasks creates n tasks owned by user.
func createTasks(t *testing.T, app *gtest.App, user *models.User, n int, states ...any) []*models.Task {
	t.Helper()
	tasks, err := factories.TaskFactory.Count(n).
		For(factory.Parent(models.TaskRel.User, user)).
		Create(app.Context(), states...)
	if err != nil {
		t.Fatalf("create tasks: %v", err)
	}
	return tasks
}

func TestGuestsAreUnauthenticated(t *testing.T) {
	app, _ := newTaskApp(t)

	app.GetJSON("/api/tasks").AssertUnauthorized().AssertJSONPath("message", "Unauthenticated.")
	// The same without an Accept header: bootstrap/app.go answers JSON.
	app.Get("/api/tasks").AssertUnauthorized().AssertJSONPath("message", "Unauthenticated.")
	app.WithToken("not-a-token").GetJSON("/api/tasks").AssertUnauthorized()
}

func TestATokenIsIssuedForValidCredentials(t *testing.T) {
	app, user := newTaskApp(t)

	// The user factory's password is "password".
	res := app.PostJSON("/api/tokens", map[string]any{"email": user.Email, "password": "password"}).
		AssertCreated().
		AssertJSONStructure([]any{"token"})
	token, _ := res.JSON("token").(string)

	// The table holds the hash, not the token.
	app.AssertDatabaseMissing("users", map[string]any{"api_token": token})

	app.WithToken(token).GetJSON("/api/tasks").AssertOk()

	app.DeleteJSON("/api/tokens", nil).AssertNoContent()
	app.GetJSON("/api/tasks").AssertUnauthorized()
}

func TestATokenIsRefusedForAWrongPassword(t *testing.T) {
	app, user := newTaskApp(t)

	app.PostJSON("/api/tokens", map[string]any{"email": user.Email, "password": "wrong"}).
		AssertUnprocessable().
		AssertOnlyJSONValidationErrors([]string{"email"})
}

func TestTokenRequestsAreRateLimited(t *testing.T) {
	app, user := newTaskApp(t)
	body := map[string]any{"email": user.Email, "password": "wrong"}

	for range 5 {
		app.PostJSON("/api/tokens", body).AssertUnprocessable()
	}
	app.PostJSON("/api/tokens", body).AssertTooManyRequests().AssertHeader("Retry-After")
}

func TestUsersCreateTasks(t *testing.T) {
	app, user := newTaskApp(t)

	app.ActingAs(user, "api").
		PostJSON("/api/tasks", map[string]any{"title": "Buy milk"}).
		AssertCreated().
		AssertExactJSONStructure(map[string]any{"data": []any{"id", "title", "done", "created_at"}}).
		AssertJSONPath("data.title", "Buy milk").
		AssertJSONPath("data.done", false)

	app.AssertDatabaseHas("tasks", map[string]any{"title": "Buy milk", "user_id": user.ID, "done": false})
}

func TestTasksAreValidated(t *testing.T) {
	app, user := newTaskApp(t)

	app.ActingAs(user, "api").
		PostJSON("/api/tasks", map[string]any{"done": "maybe"}).
		AssertUnprocessable().
		AssertOnlyJSONValidationErrors([]string{"title", "done"})

	app.AssertDatabaseEmpty("tasks")
}

func TestUsersListTheirOwnTasksInPages(t *testing.T) {
	app, user := newTaskApp(t)
	createTasks(t, app, user, 12)
	createTasks(t, app, createUser(t, app), 3)

	app.ActingAs(user, "api")
	app.GetJSON("/api/tasks").
		AssertOk().
		AssertJSONCount(10, "data").
		AssertJSONPath("meta.total", 12).
		AssertJSONPath("meta.last_page", 2).
		AssertJSONPath("links.next", "http://localhost/api/tasks?page=2")
	app.GetJSON("/api/tasks?page=2").
		AssertOk().
		AssertJSONCount(2, "data").
		AssertJSONPath("links.next", nil)
}

func TestOnlyTheOwnerReadsAndChangesATask(t *testing.T) {
	app, owner := newTaskApp(t)
	task := createTasks(t, app, owner, 1)[0]
	uri := fmt.Sprintf("/api/tasks/%d", task.ID)
	change := map[string]any{"title": "Changed", "done": true}

	app.ActingAs(createUser(t, app), "api")
	app.GetJSON(uri).AssertForbidden()
	app.PutJSON(uri, change).AssertForbidden()
	app.DeleteJSON(uri, nil).AssertForbidden()
	app.AssertDatabaseHas("tasks", map[string]any{"id": task.ID, "title": task.Title})

	app.ActingAs(owner, "api")
	app.GetJSON(uri).AssertOk().AssertJSONPath("data.id", task.ID)
	app.PutJSON(uri, change).
		AssertOk().
		AssertJSONPath("data.title", "Changed").
		AssertJSONPath("data.done", true)
}

func TestOnlyFinishedTasksAreDeleted(t *testing.T) {
	app, user := newTaskApp(t)
	open := createTasks(t, app, user, 1)[0]
	done := createTasks(t, app, user, 1, "done")[0]

	app.ActingAs(user, "api")
	app.DeleteJSON(fmt.Sprintf("/api/tasks/%d", open.ID), nil).
		AssertForbidden().
		AssertJSONPath("message", "Finish the task before deleting it.")
	app.DeleteJSON(fmt.Sprintf("/api/tasks/%d", done.ID), nil).AssertNoContent()

	gtest.AssertModelExists(app, open)
	gtest.AssertModelMissing(app, done)
}

func TestAMissingTaskIsNotFound(t *testing.T) {
	app, user := newTaskApp(t)

	app.ActingAs(user, "api").GetJSON("/api/tasks/999").AssertNotFound()
}
```

<!-- tutorial-step -->
```sh
go test ./...
```

- `gtest.RefreshDatabase()` migrates an in-memory database for the test and rolls its changes back when the test ends ([Database tests](../testing/database.md)).
- `ActingAs(user, "api")` authenticates the later requests as the user on the `api` guard, without a token. `TestATokenIsIssuedForValidCredentials` goes the whole way instead: it asks for a token and sends it with `WithToken`.
- The `JSON` request methods send and accept JSON, and the `AssertJSON...` assertions read the response ([HTTP tests](../testing/http.md)). `AssertExactJSONStructure` fails when the resource starts to write a field the test does not name, such as `user_id`.
- The tests use the `array` cache store (`.env.testing`), so every test starts with empty rate limit counters.

## Where next

- [API resources](../strata/resources.md): conditional fields, nested relations and JSON:API documents.
- [Authentication](../security/authentication.md) and [Authorization](../security/authorization.md): guards, gates, and policies in depth.
- [Validation](../basics/validation.md): the rules, custom rules and messages.
- [Rate limiting](../deeper/rate-limiting.md): named limiters, several limits for one route, Redis.
- [Pagination](../database/pagination.md): simple and cursor pagination for large tables.
- [HTTP tests](../testing/http.md) and [Database tests](../testing/database.md): every assertion.
- [Deployment](../getting-started/deployment.md): building and running the application in production.
