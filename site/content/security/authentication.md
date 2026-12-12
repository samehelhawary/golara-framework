# Authentication

Golara ports the source framework's guards and user providers. The default `web` guard keeps the user in the session; the `auth` middleware protects routes.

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
`golara new blog --auth` generates this, with the users migration, the login, registration and logout routes, and their views.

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

A guest is redirected to the `login` route (or gets 401 for JSON requests). Change the target with `m.RedirectGuestsTo(...)` in the middleware configuration.
