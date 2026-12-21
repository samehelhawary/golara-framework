# Authentication

Golara ports Laravel's guards and user providers. The default `web` guard keeps the user in the session; the `auth` middleware protects routes.

## Setup

Register the Strata model that stores users, under the name the `auth` configuration uses (`User` by default):

```go gen=models group=auth
//golara:model
type User struct {
	strata.IDModel
	Name          string `db:"name" fillable:""`
	Email         string `db:"email" fillable:""`
	Password      string `db:"password" hidden:""`
	RememberToken string `db:"remember_token" hidden:""`
}

func App() *foundation.Builder {
	return foundation.Configure(foundation.UseBasePath(".")).
		Booted(func(app *foundation.App) error {
			foundation.AuthModel[*User](app, "User")
			return nil
		})
}
```

<!-- starter-layout -->
`golara new blog --auth` generates this, with the users migration, the login, registration and logout routes, and their views; see [Starter](#starter).

## Logging in

```go group=auth
func login(c *http.Ctx) error {
	ok, err := auth.Attempt(c, auth.Credentials{
		"email":    c.InputString("email"),
		"password": c.InputString("password"),
	}, c.Boolean("remember"))
	if err != nil {
		return err
	}
	if !ok {
		return routing.Redirect(c).Back().
			WithErrors(map[string][]string{"email": {"These credentials do not match our records."}}).
			WithInput().Send()
	}
	return routing.Redirect(c).Intended("/dashboard").Send()
}

func logout(c *http.Ctx) error {
	g, err := auth.GuardFor(c)
	if err != nil {
		return err
	}
	if sg, ok := g.(auth.StatefulGuard); ok {
		if err := sg.Logout(); err != nil {
			return err
		}
	}
	return routing.Redirect(c).To("/").Send()
}
```

`Attempt` looks the user up by the credentials other than `password`, checks the password hash, and logs the user in (regenerating the session ID). Hash passwords when creating users with `app.Hash().Make(plain)`.

## The current user

```go group=auth
func profile(c *http.Ctx) error {
	if !auth.Check(c) {
		return errors.Abort(401)
	}
	u, err := auth.User(c) // an auth.Authenticatable
	if err != nil {
		return err
	}
	user, _ := authprovider.ModelOf[*User](u) // the *User model
	return c.JSON(200, user)
}
```

## Protecting routes

```go group=auth
func Routes(r *routing.Router) {
	r.Get("/dashboard", profile).Middleware("auth")
	r.Get("/login", profile).Middleware("guest")
	r.Get("/api/user", profile).Middleware("auth:api")
}
```

A guest is redirected to the `login` route (or gets 401 for JSON requests). Change the target with `m.RedirectGuestsTo(...)` in the middleware configuration. A request without a session, such as one to an API route that does not ask for JSON, is redirected too, without the page it asked for being remembered for after the login. API clients should send `Accept: application/json`, or the application can render JSON for its API routes with `http.ShouldRenderJSONWhen` (see [Errors](../basics/errors.md)).

To authenticate API clients with personal access tokens (several per user, with abilities and expiry dates), use the `contrib/apitokens` module described in [API tokens](api-tokens.md).

## Registration

The framework has no registration endpoint of its own: creating a user is application code. A registration handler validates the input, hashes the password, creates the user, dispatches the `auth.Registered` event and logs the user in.

```go group=auth
func register(c *http.Ctx) error {
	app := foundation.FromContext(c)
	data, err := validation.ValidateRequest(c, validation.Rules{
		"name":     "required|string|max:255",
		"email":    "required|string|lowercase|email|max:255|unique:users,email",
		"password": []any{"required", "confirmed", rule.PasswordDefault()},
	})
	if err != nil {
		return err
	}
	hashed, err := app.Hash().Make(data["password"].(string))
	if err != nil {
		return err
	}
	u := &User{Name: data["name"].(string), Email: data["email"].(string), Password: hashed}
	if err := strata.Create(c, u); err != nil {
		return err
	}
	user := authprovider.Wrap(u) // u itself when the model implements auth.Authenticatable
	if err := auth.Fire(c, app.Events(), auth.Registered{User: user}); err != nil {
		return err
	}
	guard, err := auth.Stateful(c, "web")
	if err != nil {
		return err
	}
	if err := guard.Login(user, false); err != nil {
		return err
	}
	return routing.Redirect(c).To("/dashboard").Send()
}
```

- The password is stored as a hash made with `app.Hash().Make`; see [Hashing](hashing.md). The `confirmed` rule requires a matching `password_confirmation` field, and `rule.PasswordDefault()` applies the application's default password rule.
- `auth.Registered` is dispatched by your code, not by the framework. The application listens for it and sends the email verification notice to users that implement `auth.MustVerifyEmail`; see [Email verification](verification.md). `auth.Fire(ctx, dispatcher, event)` dispatches an auth event on the given dispatcher.
- `auth.Stateful(c, "web")` returns the session guard, and `Login(user, remember)` logs the user in without checking credentials. It fails for a guard that cannot keep a user logged in, such as a token guard.

Register the handler in the `guest` group, so that a logged-in user is redirected away from it: `r.Post("/register", register).Middleware("guest")`.

## Starter

`golara new <app> --auth` generates a working authentication flow as application code: controllers, routes, Katana views and feature tests that you own and can change. It needs the web stack, so it cannot be combined with `--api`. The views come in stacks, Tailwind (`katana`, the default) or plain CSS (`plain`); the `api` stack gives an API-only application the same flows as JSON endpoints with API tokens: see [Starter kits](starter-kits.md).

| Feature | Routes (names) | Controller in `app/http/controllers/auth` |
|---|---|---|
| Registration | `GET`, `POST /register` (`register`) | `RegisteredUserController` |
| Login and logout | `GET`, `POST /login` (`login`), `POST /logout` (`logout`) | `AuthenticatedSessionController` |
| [Password reset](passwords.md) | `GET`, `POST /forgot-password` (`password.request`, `password.email`), `GET /reset-password/{token}` (`password.reset`), `POST /reset-password` (`password.store`) | `PasswordResetLinkController`, `NewPasswordController` |
| [Email verification](verification.md) | `GET /verify-email` (`verification.notice`), `GET /verify-email/{id}/{hash}` (`verification.verify`), `POST /email/verification-notification` (`verification.send`) | the three controllers in `email_verification_controllers.go` |
| Password confirmation | `GET`, `POST /confirm-password` (`password.confirm`) | `ConfirmablePasswordController` |
| Changing the password | `PUT /password` (`password.update`) | `PasswordController` |

The routes are in `routes/auth.go`: registration, login and password reset are in a `guest` group, and verification, password confirmation, password change and logout in an `auth` group. `routes/web.go` adds a `/dashboard` page behind `auth` and `verified`, and profile pages (`GET`, `PATCH`, `DELETE /profile`) behind `auth`, handled by `ProfileController`.

The login form request, `app/http/requests/login_request.go`, limits failed logins to five per minute for an email address and IP with the application's rate limiter. The views are in `resources/views/auth`, with `layouts/guest` and `layouts/app` layouts, and the tests in `tests/feature/auth`.

The `User` model, its factory, the users migration (with the `password_reset_tokens` and `sessions` tables) and the `auth` configuration are part of every new application, with or without `--auth`.

### Adding it to an existing application

An application made without `--auth` gets the same files with `golara auth:install`, run in the application:

```sh
golara auth:install      # asks which stack; or: golara auth:install katana
go test ./...            # or: golara dock test
```

It writes the files `--auth` would have written with that stack, so the result is the same as `golara new --auth=<stack>`, and then compiles the views and, for the `katana` stack, builds the assets. It needs the web stack: an API-only application has no views, and the command refuses it.

- A file that already has the right contents is left alone, so running the command again changes nothing.
- `routes/web.go` is replaced when it is still the starter's own file. If you have changed it, the command lists it as a conflict and writes **nothing**; add the dashboard and profile routes and the `Auth(r)` call from the table above yourself, or run `golara auth:install --force` to overwrite every conflicting file.
- No migration is needed: the tables are already there.

API reference: [`auth`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/auth), [`database/strata/authprovider`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/database/strata/authprovider).
