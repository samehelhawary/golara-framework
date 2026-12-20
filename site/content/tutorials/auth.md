# Tutorial: authentication and roles

This tutorial has two parts. Part one creates an application with the authentication starter and reads what was generated, file by file, so you know which code answers each request. Part two extends it: a page for members with a verified email address, a `role` column, an admin area that only administrators can open, navigation links that follow the user's abilities, and tests for all of it.

You need Go 1.27 and the `golara` CLI ([Installation](../getting-started/installation.md)). This page is replayed automatically from its own commands and listings on every change, so what it shows is what runs. The short [blog tutorial](../tutorial.md) is a better first read if you have not used Golara before.

## Part one: what the starter generates

Steps 1 to 12 change nothing. They read the generated code in the order a request meets it.

## 1. Create the application

<!-- tutorial-step -->
```sh
golara new members --auth=plain --module=example.com/members
cd members
go run ./cmd/app migrate
go test ./...
```

`--auth=plain` adds registration, login, logout, password reset, email verification, password confirmation and a profile page to the plain web application. Everything it adds is application code in your module: there is no hidden authentication package to configure, and you change behaviour by editing these files.

| Path | Contents |
|---|---|
| `app/models/user.go` | The `User` model |
| `database/migrations/0001_01_01_000000_create_users_table.go` | The `users`, `password_reset_tokens` and `sessions` tables |
| `database/factories/user_factory.go` | The factory the tests and the seeder use |
| `config/config.go` | The `auth` configuration |
| `routes/web.go`, `routes/auth.go` | The routes |
| `app/http/controllers/auth/` | One controller per authentication feature |
| `app/http/controllers/profile_controller.go` | The profile page |
| `app/http/requests/` | The login and profile form requests |
| `resources/views/auth/`, `resources/views/profile/`, `resources/views/layouts/` | The Katana views |
| `tests/feature/auth/`, `tests/feature/profile_test.go` | The feature tests |

The application uses SQLite (`database/database.sqlite`) and keeps sessions in the database, so `migrate` is all the setup there is.

## 2. The user model

`app/models/user.go` is a Strata model with the columns of the `users` table:

```go ignore
//golara:model
type User struct {
	strata.IDModel
	Name            string     `db:"name" fillable:""`
	Email           string     `db:"email" fillable:""`
	EmailVerifiedAt *time.Time `db:"email_verified_at"`
	Password        string     `db:"password" fillable:"" hidden:""`
	Remember        *string    `db:"remember_token" hidden:""`
}
```

`fillable` marks the fields that mass assignment may set, and `hidden` keeps the password hash and the remember token out of JSON. The rest of the file is methods, and they are what makes the model a user:

- `AuthIdentifier`, `AuthPassword`, `RememberToken` and their companions implement `auth.Authenticatable`. The session guard stores `AuthIdentifier()` in the session and compares a login attempt with `AuthPassword()`.
- `HasVerifiedEmail`, `MarkEmailAsVerified` and `EmailForVerification` implement `auth.MustVerifyEmail`. A model with these three methods is sent a verification mail when it registers and is stopped by the `verified` middleware until it follows the link.
- `EmailForPasswordReset` lets the password broker mail a reset link, `RouteNotificationFor` sends mail notifications to the user's address, and `MailAddress` lets you write `mail.To(user)`.

The file ends with two compile-time assertions (`var _ auth.Authenticatable = (*User)(nil)` and the same for `auth.MustVerifyEmail`), so removing a method by accident fails the build instead of silently turning a feature off.

See [Authentication](../security/authentication.md) for the interfaces and [Email verification](../security/verification.md#the-user-model) for what opting out looks like.

## 3. The migration

`database/migrations/0001_01_01_000000_create_users_table.go` creates three tables. The first is the users table:

```go ignore
			if err := s.Create(ctx, "users", func(t *schema.Blueprint) {
				t.ID()
				t.String("name")
				t.String("email").Unique()
				t.Timestamp("email_verified_at").Nullable()
				t.String("password")
				t.RememberToken()
				t.Timestamps()
			}); err != nil {
```

`email_verified_at` is `NULL` until the address is verified, and `RememberToken()` adds the `remember_token` column behind the "Remember me" box. The same migration creates `password_reset_tokens` (one hashed token per address, see [Resetting passwords](../security/passwords.md#token-storage)) and `sessions`, which holds the session rows because `.env` sets `SESSION_DRIVER=database`.

## 4. Configuration and the provider

Two small pieces connect the model to the authentication services. `config/config.go` sets the `auth` configuration: a guard named `web` that keeps the user in the session, a user provider named `users` with the driver `strata` and the model name `User`, and a password broker that keeps reset tokens in `password_reset_tokens` for 60 minutes.

The model name is resolved by a registration in `app/providers/app_service_provider.go`:

```go ignore
func (AppServiceProvider) Register(ctx context.Context, app *foundation.App) error {
	// The "users" provider of config/auth signs in models.User.
	foundation.AuthModel[*models.User](app, "User")
	return nil
}
```

## 5. The routes

`routes/web.go` holds the pages of the application:

```go ignore
func Web(r *routing.Router) {
	r.Get("/", func(c *http.Ctx) error {
		return http.RenderView(c, 200, views.Welcome, views.WelcomeData{})
	}).As("home")

	r.Get("/dashboard", func(c *http.Ctx) error {
		return http.RenderView(c, 200, views.Dashboard, views.DashboardData{})
	}).Middleware("auth", "verified").As("dashboard")

	r.Group(func(r *routing.Router) {
		r.Get("/profile", controllers.ProfileController{}.Edit).As("profile.edit")
		r.Patch("/profile", controllers.ProfileController{}.Update).As("profile.update")
		r.Delete("/profile", controllers.ProfileController{}.Destroy).As("profile.destroy")
	}, routing.Middleware("auth"))

	Auth(r)
}
```

`routes/auth.go` holds the authentication routes, in two groups:

```go ignore
func Auth(r *routing.Router) {
	r.Group(func(r *routing.Router) {
		r.Get("/register", auth.RegisteredUserController{}.Create).As("register")
		r.Post("/register", auth.RegisteredUserController{}.Store)

		r.Get("/login", auth.AuthenticatedSessionController{}.Create).As("login")
		r.Post("/login", auth.AuthenticatedSessionController{}.Store)

		r.Get("/forgot-password", auth.PasswordResetLinkController{}.Create).As("password.request")
		r.Post("/forgot-password", auth.PasswordResetLinkController{}.Store).As("password.email")

		r.Get("/reset-password/{token}", auth.NewPasswordController{}.Create).As("password.reset")
		r.Post("/reset-password", auth.NewPasswordController{}.Store).As("password.store")
	}, routing.Middleware("guest"))

	r.Group(func(r *routing.Router) {
		r.Get("/verify-email", auth.EmailVerificationPromptController{}.Show).As("verification.notice")
		r.Get("/verify-email/{id}/{hash}", auth.VerifyEmailController{}.Verify).
			Middleware("signed", "throttle:6,1").As("verification.verify")
		r.Post("/email/verification-notification", auth.EmailVerificationNotificationController{}.Store).
			Middleware("throttle:6,1").As("verification.send")

		r.Get("/confirm-password", auth.ConfirmablePasswordController{}.Show).As("password.confirm")
		r.Post("/confirm-password", auth.ConfirmablePasswordController{}.Store)

		r.Put("/password", auth.PasswordController{}.Update).As("password.update")

		r.Post("/logout", auth.AuthenticatedSessionController{}.Destroy).As("logout")
	}, routing.Middleware("auth"))
}
```

The middleware names decide who reaches a handler ([Middleware](../basics/middleware.md#aliases) lists them all):

- `guest` redirects a signed-in user to the dashboard, so the login and registration forms are for visitors only.
- `auth` redirects a visitor to the route named `login` and remembers the URL they asked for.
- `verified` redirects a signed-in user whose address is not verified to the route named `verification.notice`.
- `signed` rejects a URL whose signature is missing, changed or expired, and `throttle:6,1` allows six requests a minute.

Every route here is registered inside the `web` group (`bootstrap/app.go`), which starts the [session](../basics/sessions.md) and checks the [CSRF](../basics/csrf.md) token of every `POST`, `PUT`, `PATCH` and `DELETE`. A form without `@csrf` is answered with 419.

The route names are part of the contract. The framework builds the verification link for `verification.verify`, the reset link for `password.reset`, and the middleware redirect to `login`, `verification.notice` and `password.confirm`. Change the paths freely, but keep the names.

## 6. Registration

`GET /register` renders `resources/views/auth/register.katana.html`. `POST /register` runs `RegisteredUserController.Store` in `app/http/controllers/auth/registered_user_controller.go`:

```go ignore
func (RegisteredUserController) Store(c *http.Ctx) error {
	data, err := validation.ValidateRequest(c, validation.Rules{
		"name":     "required|string|max:255",
		"email":    "required|string|lowercase|email|max:255|unique:users,email",
		"password": []any{"required", "confirmed", rule.PasswordDefault()},
	})
	if err != nil {
		return err
	}
	hash, err := app(c).Hash().Make(data["password"].(string))
	if err != nil {
		return err
	}
	u := &models.User{
		Name:     data["name"].(string),
		Email:    data["email"].(string),
		Password: hash,
	}
	if err := strata.Create(c, u); err != nil {
		return err
	}
	// Registered sends the email verification notice.
	if err := gauth.Fire(c, app(c).Events(), gauth.Registered{User: u}); err != nil {
		return err
	}
	guard, err := gauth.Stateful(c, "web")
	if err != nil {
		return err
	}
	if err := guard.Login(u, false); err != nil {
		return err
	}
	return routing.Redirect(c).To(dashboard(c)).Send()
}
```

The request passes through five steps:

1. `validation.ValidateRequest` checks the input. On failure it returns an error that redirects back to the form with the messages and the old input, which the view shows with `@error` and `old()`. `confirmed` requires a matching `password_confirmation` field and `unique:users,email` looks the address up in the table.
2. The password is hashed; only the hash is stored. See [Hashing](../security/hashing.md).
3. `strata.Create` inserts the row.
4. `auth.Registered` is dispatched. The framework listens for it and mails the verification link, because the model implements `auth.MustVerifyEmail`.
5. `guard.Login` puts the user in the session, and the response redirects to the dashboard. The dashboard has the `verified` middleware, so a new user lands on `/verify-email` first.

## 7. Login and logout

`POST /login` runs `AuthenticatedSessionController.Store`:

```go ignore
func (AuthenticatedSessionController) Store(c *http.Ctx) error {
	req, err := validation.Validated[requests.LoginRequest](c)
	if err != nil {
		return err
	}
	if err := req.Authenticate(c); err != nil {
		return err
	}
	if err := c.Session().Regenerate(); err != nil {
		return err
	}
	return routing.Redirect(c).Intended(dashboard(c)).Send()
}
```

`validation.Validated[requests.LoginRequest]` builds the [form request](../basics/validation.md#form-requests) in `app/http/requests/login_request.go` and applies its rules. Its `Authenticate` method does the sign-in:

```go ignore
	ok, err := auth.Attempt(c, auth.Credentials{"email": r.Email, "password": r.Password}, c.Boolean("remember"))
	if err != nil {
		return err
	}
	if !ok {
		if _, err := limiter.Hit(c, key, time.Minute); err != nil {
			return err
		}
		return validation.NewError(map[string][]string{"email": {translation.T(c, "auth.failed")}})
	}
	return limiter.Clear(c, key)
```

`auth.Attempt` finds the user by email, compares the password with the stored hash and, when they match, logs the user in on the session guard. Before the attempt, `Authenticate` asks the rate limiter whether this address and IP have failed five times in the last minute; each failure counts one hit and a success clears the counter. A failure is returned as a validation error on the `email` field, so the form shows "These credentials do not match our records." without saying which half was wrong.

Back in the controller, `c.Session().Regenerate()` gives the session a new ID, which stops session fixation, and `Redirect(c).Intended(...)` returns to the URL the `auth` middleware remembered, or to the dashboard.

Logging out is the reverse: `Destroy` calls `guard.Logout()`, invalidates the session, makes a new CSRF token and redirects to `/`. Logout is a `POST` with a CSRF token, so another site cannot sign your users out with a link.

## 8. Password reset

Four routes and two controllers handle a forgotten password:

1. `GET /forgot-password` shows a form asking for the address.
2. `POST /forgot-password` runs `PasswordResetLinkController.Store`, which calls `broker.SendResetLink`. The broker stores a hashed token in `password_reset_tokens` and mails a link to the route named `password.reset`.
3. `GET /reset-password/{token}` shows the form for the new password, with the token in a hidden field.
4. `POST /reset-password` runs `NewPasswordController.Store`. It validates the input and calls `broker.Reset` with a callback; the broker checks the token and its age, and calls the callback only when they are valid.

The callback is where the new password is hashed and saved. It also replaces the remember token, so that "remember me" cookies made before the reset stop working. [Resetting passwords](../security/passwords.md) covers the broker, the token lifetime and the mail.

## 9. Email verification

Three routes in the `auth` group handle verification, all in `app/http/controllers/auth/email_verification_controllers.go`:

- `GET /verify-email` (`verification.notice`) tells the user to check their mail. This is where the `verified` middleware sends unverified users.
- `GET /verify-email/{id}/{hash}` (`verification.verify`) is the link in the mail. The `signed` middleware has already checked the signature when the handler runs:

```go ignore
func (VerifyEmailController) Verify(c *http.Ctx) error {
	if err := gauth.VerifyEmail(c, app(c).Auth()); err != nil {
		return err
	}
	return routing.Redirect(c).Intended(dashboard(c) + "?verified=1").Send()
}
```

- `POST /email/verification-notification` (`verification.send`) mails the link again.

`auth.VerifyEmail` checks that the link belongs to the signed-in user, sets `email_verified_at` through the model's `MarkEmailAsVerified` and dispatches `auth.Verified`.

A new application has `MAIL_MAILER=log` in `.env`: mail is not sent but written to the application log, which appears in the terminal that runs the server. To verify an account during development, copy the link after "Verify Email Address:" from that output into the browser where you are signed in.

## 10. Password confirmation and the profile

`ConfirmablePasswordController` backs the `password.confirm` middleware. A route with that middleware sends the user to `/confirm-password` unless they typed their password recently; `Store` checks the password and records the time with `middleware.MarkPasswordConfirmed`. No generated route uses the middleware yet. Add it to a route that does something sensitive.

`PasswordController.Update` (`PUT /password`) changes the password of the signed-in user after checking the current one, and `ProfileController` in `app/http/controllers/profile_controller.go` shows the profile form, saves the name and address, and deletes the account. Changing the address makes it unverified again:

```go ignore
	if req.Email != u.Email {
		u.EmailVerifiedAt = nil
	}
	u.Name, u.Email = req.Name, req.Email
```

The profile page has three forms, so the last two validate into named error bags (`validation.WithErrorBag("updatePassword")`) and a wrong current password does not show up under the wrong form.

## 11. The views

The views are Katana templates under `resources/views`; `golara gen views resources/views` compiles each to a Go function in the same directory (`zz_*.katana.go`), which is why a controller can call `views.AuthLogin` with a typed data struct. `resources/views/auth/login.katana.html` shows the parts every form here has:

```html
@props(canResetPassword bool = true)
@extends("layouts.guest", {title: "Log in"})
@section("content")
@session("status")<div class="status">{{ value }}</div>@endsession
<form method="POST" action="{{ route("login") }}">
@csrf
<label for="email">Email</label>
<input id="email" type="email" name="email" value="{{ old("email", "") }}" required autofocus autocomplete="username">
@error("email")<p class="error">{{ message }}</p>@enderror

<label for="password">Password</label>
<input id="password" type="password" name="password" required autocomplete="current-password">
@error("password")<p class="error">{{ message }}</p>@enderror

<label class="inline" for="remember_me"><input id="remember_me" type="checkbox" name="remember"> Remember me</label>

<div class="actions">
@if(canResetPassword)
<a href="{{ route("password.request") }}">Forgot your password?</a>
@endif
<button type="submit">Log in</button>
</div>
</form>
@endsection
```

- `@props` declares the data the view takes; it becomes the fields of `views.AuthLoginData`.
- `@extends("layouts.guest", ...)` wraps the page in the layout for visitors. Signed-in pages extend `layouts.app`, which has the navigation bar and the logout form.
- `@csrf` writes the hidden token field. `route("login")` builds the URL from the route name.
- `old("email", "")` refills the field after a failed attempt, `@error` shows the validation message, and `@session("status")` shows a message flashed by a redirect.

[Views and Katana](../basics/views.md) describes the template language.

## 12. The generated tests

`tests/feature/auth` has a test file per feature. They share two helpers in `helpers_test.go`:

```go ignore
// newApp boots the application on a fresh in-memory database.
func newApp(t *testing.T) *gtest.App {
	t.Helper()
	return gtest.NewApp(t, bootstrap.App, gtest.RefreshDatabase())
}

// createUser creates a user with the factory; states adjust it
// ("unverified", or attributes).
func createUser(t *testing.T, app *gtest.App, states ...any) *models.User {
	t.Helper()
	u, err := factories.UserFactory.CreateOne(app.Context(), states...)
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	return u
}
```

`gtest.NewApp` boots the real application from `bootstrap.App` with the environment in `.env.testing`: an in-memory SQLite database, the `array` mailer and a low bcrypt cost. `gtest.RefreshDatabase()` migrates that database for the test. Requests run in-process against the application's handler, and the CSRF check is skipped in the `testing` environment.

A test reads like the request it makes. This one, from `authentication_test.go`, signs in through the form:

```go ignore
func TestUsersCanAuthenticateUsingTheLoginScreen(t *testing.T) {
	app := newApp(t)
	user := createUser(t, app)

	response := app.Post("/login", map[string]any{
		"email":    user.Email,
		"password": "password",
	})

	app.AssertAuthenticated()
	response.AssertRedirect("/dashboard")
}
```

Tests that need a signed-in user skip the form with `app.ActingAs(user)`, and `createUser(t, app, "unverified")` applies the factory state that leaves the address unverified.

Part two uses the same tools. [HTTP tests](../testing/http.md) and [Database tests](../testing/database.md) list the assertions.

## Part two: verified members, roles and an admin area

From here on you edit the application. New files are shown whole; for a changed file the listing is the part that changes.

## 13. Add a role column

The application will have two kinds of user, members and administrators. A string column is enough for that and leaves room for more roles later. Generate a migration; the `_to_users_table` ending makes it a change to the `users` table:

<!-- tutorial-step -->
```sh
golara make:migration add_role_to_users_table
```

Edit the new file in `database/migrations` (its name starts with today's date). The first function adds the column and the second removes it again:

<!-- tutorial-patch database/migrations/*_add_role_to_users_table.go
<<<<
		// Run the migrations.
		func(ctx context.Context, s *schema.Builder) error {
			return s.Table(ctx, "users", func(t *schema.Blueprint) {
				//
====
		// Run the migrations.
		func(ctx context.Context, s *schema.Builder) error {
			return s.Table(ctx, "users", func(t *schema.Blueprint) {
				t.String("role").Default("member")
>>>>
<<<<
		// Reverse the migrations.
		func(ctx context.Context, s *schema.Builder) error {
			return s.Table(ctx, "users", func(t *schema.Blueprint) {
				//
====
		// Reverse the migrations.
		func(ctx context.Context, s *schema.Builder) error {
			return s.Table(ctx, "users", func(t *schema.Blueprint) {
				t.DropColumn("role")
>>>>
-->
```go ignore
		// Run the migrations.
		func(ctx context.Context, s *schema.Builder) error {
			return s.Table(ctx, "users", func(t *schema.Blueprint) {
				t.String("role").Default("member")
			})
		},
		// Reverse the migrations.
		func(ctx context.Context, s *schema.Builder) error {
			return s.Table(ctx, "users", func(t *schema.Blueprint) {
				t.DropColumn("role")
			})
		},
	)
```

The default gives the rows that already exist the role `member`.

## 14. The model, the factory and registration

In `app/models/user.go`, add the field to the struct, and below it the role names and a method that reads better than a string comparison:

<!-- tutorial-patch app/models/user.go
<<<<
	Remember        *string    `db:"remember_token" hidden:""`
}
====
	Remember        *string    `db:"remember_token" hidden:""`
	Role            string     `db:"role"`
}

// The roles a user can have.
const (
	RoleMember = "member"
	RoleAdmin  = "admin"
)

// IsAdmin reports whether the user is an administrator.
func (u *User) IsAdmin() bool { return u.Role == RoleAdmin }
>>>>
-->
```go ignore
	Remember        *string    `db:"remember_token" hidden:""`
	Role            string     `db:"role"`
}

// The roles a user can have.
const (
	RoleMember = "member"
	RoleAdmin  = "admin"
)

// IsAdmin reports whether the user is an administrator.
func (u *User) IsAdmin() bool { return u.Role == RoleAdmin }
```

`Role` has no `fillable` tag on purpose. A fillable role could be set by any request that mass-assigns user input, and a visitor could make themselves an administrator. Code that changes a role assigns the field.

Regenerate the model code and run the migration:

<!-- tutorial-step -->
```sh
golara gen models app/models
go run ./cmd/app migrate
```

The column default applies only to rows inserted without a `role` value. Strata inserts every field of the model, and the zero value of `Role` is the empty string, so code that creates users must set the role. ([Column defaults](../strata/models.md#column-defaults) shows how to leave a column to the database instead.) There is one such place in the application. In `app/http/controllers/auth/registered_user_controller.go`, add the line to the model that `Store` creates:

<!-- tutorial-patch app/http/controllers/auth/registered_user_controller.go
<<<<
		Password: hash,
====
		Password: hash,
		Role:     models.RoleMember,
>>>>
-->
```go ignore
	u := &models.User{
		Name:     data["name"].(string),
		Email:    data["email"].(string),
		Password: hash,
		Role:     models.RoleMember,
	}
```

The factory creates users for the tests and the seeder. In `database/factories/user_factory.go`, set the role in the definition and add a named state for administrators next to the generated `unverified` state:

<!-- tutorial-patch database/factories/user_factory.go
<<<<
		Remember:        &token,
====
		Remember:        &token,
		Role:            models.RoleMember,
>>>>
<<<<
	m.EmailVerifiedAt = nil
})
====
	m.EmailVerifiedAt = nil
}).Define("admin", func(m *models.User) {
	// The model is an administrator.
	m.Role = models.RoleAdmin
})
>>>>
-->
```go ignore
	return &models.User{
		Name:            f.Name(),
		Email:           safeEmail(f),
		EmailVerifiedAt: &now,
		Password:        password,
		Remember:        &token,
		Role:            models.RoleMember,
	}
}).Define("unverified", func(m *models.User) {
	// The model's email address is not verified.
	m.EmailVerifiedAt = nil
}).Define("admin", func(m *models.User) {
	// The model is an administrator.
	m.Role = models.RoleAdmin
})
```

`UserFactory.CreateOne(ctx, "admin")` now makes an administrator, and states combine: `CreateOne(ctx, "admin", "unverified")`. See [named states](../strata/factories.md#named-states).

Nobody can become the first administrator through the site, so the seeder creates one. In `database/seeders/database_seeder.go`, replace the `Run` method:

<!-- tutorial-patch database/seeders/database_seeder.go
<<<<
	// _, err := factories.UserFactory.Count(10).Create(ctx)

	_, err := factories.UserFactory.CreateOne(ctx, map[string]any{
====
	if _, err := factories.UserFactory.CreateOne(ctx, "admin", map[string]any{
		"name":  "Admin User",
		"email": "admin@example.com",
	}); err != nil {
		return err
	}
	_, err := factories.UserFactory.CreateOne(ctx, map[string]any{
>>>>
-->
```go ignore
// Run seeds the database.
func (DatabaseSeeder) Run(ctx context.Context) error {
	if _, err := factories.UserFactory.CreateOne(ctx, "admin", map[string]any{
		"name":  "Admin User",
		"email": "admin@example.com",
	}); err != nil {
		return err
	}
	_, err := factories.UserFactory.CreateOne(ctx, map[string]any{
		"name":  "Test User",
		"email": "test@example.com",
	})
	return err
}
```

<!-- tutorial-step -->
```sh
go run ./cmd/app db:seed
```

Both accounts have the password `password`, and the factory marks them verified.

## 15. A page for verified members

The dashboard already requires a verified address. The same two middleware protect any other route. This step adds a members directory that lists the verified members.

<!-- tutorial-step -->
```sh
golara make:controller MemberController
```

Replace `app/http/controllers/member_controller.go`:

<!-- tutorial-file app/http/controllers/member_controller.go -->
```go ignore
package controllers

import (
	"github.com/samehelhawary/golara-framework/database/strata"
	"github.com/samehelhawary/golara-framework/http"

	"example.com/members/app/models"
	"example.com/members/resources/views"
)

// MemberController shows the members directory.
type MemberController struct{ Controller }

// Index lists the members whose email address is verified.
func (MemberController) Index(c *http.Ctx) error {
	members, err := strata.Query[*models.User](c).
		WhereNotNull("email_verified_at").
		OrderBy("name").
		Get(c)
	if err != nil {
		return err
	}
	return http.RenderView(c, 200, views.MembersIndex, views.MembersIndexData{Members: members})
}
```

Create `resources/views/members/index.katana.html`:

<!-- tutorial-file resources/views/members/index.katana.html -->
```html
@use("example.com/members/app/models")
@props(members []*models.User)
@extends("layouts.app", {title: "Members"})
@section("content")
<section class="panel">
@forelse(members as member)
<p>{{ member.Name }}</p>
@empty
<p>No verified members yet.</p>
@endforelse
</section>
@endsection
```

In `routes/web.go`, register the route before `Auth(r)`:

<!-- tutorial-patch routes/web.go
<<<<
	Auth(r)
====
	r.Get("/members", controllers.MemberController{}.Index).
		Middleware("auth", "verified").As("members.index")

	Auth(r)
>>>>
-->
```go ignore
	r.Get("/members", controllers.MemberController{}.Index).
		Middleware("auth", "verified").As("members.index")
```

The order of the two names matters. `auth` runs first and sends a visitor to the login page; `verified` then sends a signed-in user without a verified address to `/verify-email`. After verifying, `Redirect(c).Intended(...)` in the verification controller brings them back to `/members`.

## 16. An ability and a policy

Two rules protect the admin area, and they are different kinds of rule:

- "May open the admin area" depends only on the user. That is an ability, a named callback on the gate.
- "May promote this user" depends on the user and on the model acted on. That is a policy method.

Generate the policy:

<!-- tutorial-step -->
```sh
golara make:policy UserPolicy --model=User
```

The generated file has a method for each conventional action, each returning `false`. This application needs one rule of its own, so replace `app/policies/user_policy.go`:

<!-- tutorial-file app/policies/user_policy.go -->
```go ignore
package policies

import (
	"context"

	models "example.com/members/app/models"
)

// UserPolicy authorizes actions on models.User. Run
// "golara gen policies" after changing its methods.
type UserPolicy struct{}

// Promote lets an administrator make a verified member an administrator.
func (UserPolicy) Promote(ctx context.Context, user *models.User, model *models.User) bool {
	return user.IsAdmin() && !model.IsAdmin() && model.HasVerifiedEmail()
}
```

The first `*models.User` is the signed-in user and the second is the user being promoted. Policy methods are found by a generated function, not by reflection; write it now and after every change to a policy's methods:

<!-- tutorial-step -->
```sh
golara gen policies app/policies
```

In `app/providers/app_service_provider.go`, add three imports (`github.com/samehelhawary/golara-framework/auth/gate`, `github.com/samehelhawary/golara-framework/database/strata/routebind` and `example.com/members/app/policies`), then define the ability and register the policy in `Boot`:

<!-- tutorial-patch app/providers/app_service_provider.go
<<<<
	"github.com/samehelhawary/golara-framework/foundation"

	"example.com/members/app/models"
====
	"github.com/samehelhawary/golara-framework/auth/gate"
	"github.com/samehelhawary/golara-framework/database/strata/routebind"
	"github.com/samehelhawary/golara-framework/foundation"

	"example.com/members/app/models"
	"example.com/members/app/policies"
>>>>
<<<<
func (AppServiceProvider) Boot(ctx context.Context, app *foundation.App) error {
	return nil
====
func (AppServiceProvider) Boot(ctx context.Context, app *foundation.App) error {
	// Only administrators may enter the admin area.
	app.Gate().Define("access-admin", gate.Func(func(ctx context.Context, u *models.User) gate.Response {
		return gate.When(u.IsAdmin())
	}))
	policies.RegisterPolicies(app.Gate())
	routebind.Model[*models.User](app.Router(), "user")
	return nil
>>>>
-->
```go ignore
func (AppServiceProvider) Boot(ctx context.Context, app *foundation.App) error {
	// Only administrators may enter the admin area.
	app.Gate().Define("access-admin", gate.Func(func(ctx context.Context, u *models.User) gate.Response {
		return gate.When(u.IsAdmin())
	}))
	policies.RegisterPolicies(app.Gate())
	routebind.Model[*models.User](app.Router(), "user")
	return nil
}
```

`gate.Func` wraps a callback typed for the application's user. The callback is not called for a visitor, who is denied. `routebind.Model` makes a `{user}` route parameter load the `User` with that ID, or answer 404, before the handler runs; the next step uses it. [Authorization](../security/authorization.md) describes gates and policies in full.

## 17. The admin area

<!-- tutorial-step -->
```sh
golara make:controller Admin/UserController
```

Replace `app/http/controllers/admin/user_controller.go`:

<!-- tutorial-file app/http/controllers/admin/user_controller.go -->
```go ignore
package admin

import (
	"github.com/samehelhawary/golara-framework/auth/gate"
	"github.com/samehelhawary/golara-framework/database/strata"
	"github.com/samehelhawary/golara-framework/database/strata/routebind"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"

	"example.com/members/app/http/controllers"
	"example.com/members/app/models"
	"example.com/members/resources/views"
)

// UserController is the administrators' list of users.
type UserController struct{ controllers.Controller }

// Index lists every user.
func (UserController) Index(c *http.Ctx) error {
	users, err := strata.Query[*models.User](c).OrderBy("id").Get(c)
	if err != nil {
		return err
	}
	return http.RenderView(c, 200, views.AdminUsersIndex, views.AdminUsersIndexData{Users: users})
}

// Promote makes a member an administrator when the policy allows it.
func (UserController) Promote(c *http.Ctx) error {
	user, _ := routebind.Get[*models.User](c, "user")
	if err := gate.Authorize(c, "promote", user); err != nil {
		return err
	}
	user.Role = models.RoleAdmin
	if err := strata.Save(c, user); err != nil {
		return err
	}
	return routing.Redirect(c).Route("admin.users.index").With("status", user.Name+" is now an administrator.").Send()
}
```

`gate.Authorize(c, "promote", user)` asks the policy registered for the type of `user`, so it runs `UserPolicy.Promote`. A denial is returned as an error that the framework renders as 403.

In `routes/web.go`, import `example.com/members/app/http/controllers/admin` and add the group below the members route:

<!-- tutorial-patch routes/web.go
<<<<
	"example.com/members/app/http/controllers"
====
	"example.com/members/app/http/controllers"
	"example.com/members/app/http/controllers/admin"
>>>>
<<<<
	Auth(r)
====
	r.Group(func(r *routing.Router) {
		r.Get("/users", admin.UserController{}.Index).As("admin.users.index")
		r.Post("/users/{user}/promote", admin.UserController{}.Promote).As("admin.users.promote")
	}, routing.Prefix("admin"), routing.Middleware("auth", "verified", "can:access-admin"))

	Auth(r)
>>>>
-->
```go ignore
	r.Group(func(r *routing.Router) {
		r.Get("/users", admin.UserController{}.Index).As("admin.users.index")
		r.Post("/users/{user}/promote", admin.UserController{}.Promote).As("admin.users.promote")
	}, routing.Prefix("admin"), routing.Middleware("auth", "verified", "can:access-admin"))
```

Three middleware guard every route of the group, in order: `auth` (signed in), `verified` (address verified) and `can:access-admin` (the ability from step 16). The [`can` middleware](../security/authorization.md#the-can-middleware) answers 403 before the controller runs, so `Index` needs no check of its own. `Promote` has both checks: the middleware decides who may enter the area, the policy decides what may be done to a particular user.

Create `resources/views/admin/users/index.katana.html`:

<!-- tutorial-file resources/views/admin/users/index.katana.html -->
```html
@use("example.com/members/app/models")
@props(users []*models.User)
@extends("layouts.app", {title: "Users"})
@section("content")
<section class="panel">
@session("status")<div class="status">{{ value }}</div>@endsession
<table>
<tr><th>Name</th><th>Email</th><th>Role</th><th>Verified</th><th></th></tr>
@foreach(users as user)
<tr>
<td>{{ user.Name }}</td>
<td>{{ user.Email }}</td>
<td>{{ user.Role }}</td>
<td>
@if(user.HasVerifiedEmail())
yes
@else
no
@endif
</td>
<td>
@can("promote", user)
<form method="POST" action="{{ route("admin.users.promote", user.ID) }}">
@csrf
<button type="submit" class="link">Make admin</button>
</form>
@endcan
</td>
</tr>
@endforeach
</table>
</section>
@endsection
```

## 18. Links that follow the user's abilities

A link that leads to a 403 page should not be shown. Katana's `@can` directive asks the gate the same question the middleware and the controller ask, for the user of the request being rendered. The admin page above already uses it: `@can("promote", user)` passes the row's user to `UserPolicy.Promote`, so the "Make admin" button appears only in the rows where the action would be allowed.

An ability without arguments works the same way. In `resources/views/layouts/app.katana.html`, add the two links after the dashboard link:

<!-- tutorial-patch resources/views/layouts/app.katana.html
<<<<
<a href="{{ route("dashboard") }}" @class(["active" => routeIs(w, "dashboard")])>Dashboard</a>
====
<a href="{{ route("dashboard") }}" @class(["active" => routeIs(w, "dashboard")])>Dashboard</a>
<a href="{{ route("members.index") }}" @class(["active" => routeIs(w, "members.index")])>Members</a>
@can("access-admin")
<a href="{{ route("admin.users.index") }}" @class(["active" => routeIs(w, "admin.users.*")])>Users</a>
@endcan
>>>>
-->
```html
<nav class="topbar">
@auth
<a class="brand" href="{{ route("dashboard") }}">{{ config("app.name") }}</a>
<a href="{{ route("dashboard") }}" @class(["active" => routeIs(w, "dashboard")])>Dashboard</a>
<a href="{{ route("members.index") }}" @class(["active" => routeIs(w, "members.index")])>Members</a>
@can("access-admin")
<a href="{{ route("admin.users.index") }}" @class(["active" => routeIs(w, "admin.users.*")])>Users</a>
@endcan
<span class="spacer"></span>
```

The links are inside the layout's `@auth` block, which guests do not see: they get "Log in" and "Register" instead. Every signed-in user sees "Members"; only administrators see "Users". `@cannot` and `@canany` are the other forms; see [checks in views](../security/authorization.md#checks-in-views). Hiding the link is a convenience, not protection: the middleware and the policy still decide, and the tests below check them, not the link alone.

Compile the views and build:

<!-- tutorial-step -->
```sh
golara gen views resources/views
go build ./...
go vet ./...
```

## 19. Tests

Create `tests/feature/admin_test.go`. Each test names one rule from the steps above:

<!-- tutorial-file tests/feature/admin_test.go -->
```go ignore
package feature

import (
	"fmt"
	"testing"

	gtest "github.com/samehelhawary/golara-framework/testing"

	"example.com/members/app/models"
	"example.com/members/bootstrap"
	"example.com/members/database/factories"
)

// newRoleApp boots the application and creates a user with the factory
// states ("admin", "unverified").
func newRoleApp(t *testing.T, states ...any) (*gtest.App, *models.User) {
	t.Helper()
	app := gtest.NewApp(t, bootstrap.App, gtest.RefreshDatabase())
	u, err := factories.UserFactory.CreateOne(app.Context(), states...)
	if err != nil {
		t.Fatal(err)
	}
	return app, u
}

func TestGuestsAreRedirectedToTheLoginPage(t *testing.T) {
	app := gtest.NewApp(t, bootstrap.App, gtest.RefreshDatabase())

	app.Get("/members").AssertRedirect("/login")
	app.Get("/admin/users").AssertRedirect("/login")
}

func TestUnverifiedUsersAreSentToTheVerificationNotice(t *testing.T) {
	app, admin := newRoleApp(t, "admin", "unverified")

	app.ActingAs(admin).Get("/members").AssertRedirect("/verify-email")
	app.ActingAs(admin).Get("/admin/users").AssertRedirect("/verify-email")
}

func TestVerifiedMembersSeeTheMembersPage(t *testing.T) {
	app, user := newRoleApp(t)

	app.ActingAs(user).Get("/members").
		AssertOk().
		AssertSee(user.Name)
}

func TestMembersCannotOpenTheAdminArea(t *testing.T) {
	app, user := newRoleApp(t)

	app.ActingAs(user).Get("/admin/users").AssertForbidden()
}

func TestAdminsSeeTheUserList(t *testing.T) {
	app, admin := newRoleApp(t, "admin")
	member, err := factories.UserFactory.CreateOne(app.Context())
	if err != nil {
		t.Fatal(err)
	}

	app.ActingAs(admin).Get("/admin/users").
		AssertOk().
		AssertSee(member.Email)
}

func TestOnlyAdminsSeeTheUsersLink(t *testing.T) {
	app, admin := newRoleApp(t, "admin")
	member, err := factories.UserFactory.CreateOne(app.Context())
	if err != nil {
		t.Fatal(err)
	}

	app.ActingAs(admin).Get("/dashboard").AssertOk().AssertSee("/admin/users")
	app.ActingAs(member).Get("/dashboard").AssertOk().AssertDontSee("/admin/users")
}

func TestAdminsCanPromoteVerifiedMembersOnly(t *testing.T) {
	app, admin := newRoleApp(t, "admin")
	member, err := factories.UserFactory.CreateOne(app.Context())
	if err != nil {
		t.Fatal(err)
	}
	unverified, err := factories.UserFactory.CreateOne(app.Context(), "unverified")
	if err != nil {
		t.Fatal(err)
	}

	app.ActingAs(admin).Post(fmt.Sprintf("/admin/users/%d/promote", unverified.ID), nil).AssertForbidden()
	app.AssertDatabaseHas("users", map[string]any{"id": unverified.ID, "role": "member"})

	app.ActingAs(admin).Post(fmt.Sprintf("/admin/users/%d/promote", member.ID), nil).
		AssertRedirect("/admin/users")
	app.AssertDatabaseHas("users", map[string]any{"id": member.ID, "role": "admin"})
}

func TestMembersCannotPromoteAnyone(t *testing.T) {
	app, member := newRoleApp(t)

	app.ActingAs(member).Post(fmt.Sprintf("/admin/users/%d/promote", member.ID), nil).AssertForbidden()
	app.AssertDatabaseHas("users", map[string]any{"id": member.ID, "role": "member"})
}

func TestNewAccountsAreMembers(t *testing.T) {
	app := gtest.NewApp(t, bootstrap.App, gtest.RefreshDatabase())

	app.Post("/register", map[string]any{
		"name":                  "Test User",
		"email":                 "test@example.com",
		"password":              "password",
		"password_confirmation": "password",
	}).AssertRedirect("/dashboard")

	app.AssertDatabaseHas("users", map[string]any{"email": "test@example.com", "role": "member"})
}
```

<!-- tutorial-step -->
```sh
go test ./...
```

- A visitor gets a redirect to `/login` from both pages: the `auth` middleware answers before anything else.
- An unverified user gets a redirect to `/verify-email` from both pages, even as an administrator: `verified` runs before `can`.
- A verified member gets 403 from the admin area (`AssertForbidden`), and an administrator gets the page.
- The promotion tests cover the policy: an administrator may promote a verified member and nobody else, and a member cannot reach the action at all.
- `TestNewAccountsAreMembers` fails if the registration controller stops setting the role.

## 20. Try it

<!-- tutorial-step -->
```sh
go run ./cmd/app
```

Open http://localhost:8000 and check each rule in the browser:

| Signed in as | `/members` | `/admin/users` |
|---|---|---|
| Nobody | Redirect to `/login` | Redirect to `/login` |
| A newly registered account | Redirect to `/verify-email` | Redirect to `/verify-email` |
| `test@example.com` | The members list | 403 |
| `admin@example.com` | The members list | The user list, with a "Make admin" button next to `test@example.com` |

Register an account to see the second row, then follow the verification link from the server's output (step 9) and watch the first column change. Stop the server with Ctrl+C.

## Where next

- [Authentication](../security/authentication.md): guards, user providers and reading the current user.
- [Email verification](../security/verification.md) and [Resetting passwords](../security/passwords.md): the mails, the links and their lifetimes.
- [Authorization](../security/authorization.md): responses with messages, before hooks such as "administrators may do everything", and the conventional policy methods.
- [Middleware](../basics/middleware.md): writing your own, aliases and groups.
- [Views and Katana](../basics/views.md), [Sessions](../basics/sessions.md) and [CSRF protection](../basics/csrf.md).
- [HTTP tests](../testing/http.md), [Database tests](../testing/database.md) and [Factories](../strata/factories.md).
- The [blog tutorial](../tutorial.md) adds a model of your own with a resource controller and validation.
