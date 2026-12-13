# Resetting passwords

The `auth/passwords` package lets a user who forgot their password choose a new one. A broker creates a single-use token for the user, the user receives it in a mailed link, and the broker checks the token before your code stores the new password. It ports the source framework's password broker, with the same table, statuses and configuration keys.

The flow has two requests:

1. The user submits their email address. The broker stores a token and the user is sent the reset link.
2. The user follows the link and submits a new password with the token. The broker checks the token, calls your function to store the password, and deletes the token.

<!-- go:prelude
func forgotForm(c *http.Ctx) error { return nil }
func resetForm(c *http.Ctx) error  { return nil }
-->

## The user model

A user whose password can be reset implements `passwords.CanResetPassword`: `auth.Authenticatable` plus one method, the address the link goes to and the token is stored under.

```go gen=models group=reset
//golara:model
type User struct {
	strata.IDModel
	Name     string  `db:"name" fillable:""`
	Email    string  `db:"email" fillable:""`
	Password string  `db:"password" hidden:""`
	Remember *string `db:"remember_token" hidden:""`
}

func (u *User) AuthIdentifierName() string { return "id" }
func (u *User) AuthIdentifier() any        { return u.ID }
func (u *User) AuthPasswordName() string   { return "password" }
func (u *User) AuthPassword() string       { return u.Password }
func (u *User) RememberTokenName() string  { return "remember_token" }
func (u *User) SetRememberToken(t string)  { u.Remember = &t }
func (u *User) RememberToken() string {
	if u.Remember == nil {
		return ""
	}
	return *u.Remember
}

// EmailForPasswordReset is the address password reset links go to.
func (u *User) EmailForPasswordReset() string { return u.Email }

var _ passwords.CanResetPassword = (*User)(nil)
```

A model that leaves `auth.Authenticatable` to the provider's wrapper (see [Authentication](authentication.md)) can be reset too: the wrapper sends the link to the model's `email` column, or to the model's own `EmailForPasswordReset()` when it declares one. In the reset callback, `authprovider.ModelOf[*User](user)` returns the model behind the wrapper.

## Token storage

Tokens live in the `password_reset_tokens` table. A new application already has it: the starter creates it in its first migration, next to the users table. To add it to an application that lacks it, write a migration with the same three columns:

```go
func init() {
	migrate.Register("0001_01_01_000001_create_password_reset_tokens_table",
		func(ctx context.Context, s *schema.Builder) error {
			return s.Create(ctx, "password_reset_tokens", func(t *schema.Blueprint) {
				t.String("email").Primary()
				t.String("token")
				t.Timestamp("created_at").Nullable()
			})
		},
		func(ctx context.Context, s *schema.Builder) error {
			return s.DropIfExists(ctx, "password_reset_tokens")
		},
	)
}
```

There is one row per email address: a new token replaces the previous one. The table stores a hash of the token, made with the application's [hasher](hashing.md); the plain token exists only in the link that is mailed. Rows have the source framework's format, so the two can share the table.

## Sending the reset link

`app.Passwords()` returns the broker manager and `Broker()` its default broker. `SendResetLink` finds the user matching the credentials, creates the token and sends the link. It returns a status, not an error, for the outcomes a user can cause:

```go group=reset
func sendResetLink(c *http.Ctx) error {
	data, err := validation.ValidateRequest(c, validation.Rules{"email": "required|email"})
	if err != nil {
		return err
	}
	broker, err := foundation.FromContext(c).Passwords().Broker()
	if err != nil {
		return err
	}
	status, err := broker.SendResetLink(c, auth.Credentials{"email": data["email"]}, nil)
	if err != nil {
		return err
	}
	message := translation.T(c, string(status))
	if status == passwords.ResetLinkSent {
		return routing.Redirect(c).Back().With("status", message).Send()
	}
	return routing.Redirect(c).Back().
		WithInput(map[string]any{"email": data["email"]}).
		WithErrors(map[string][]string{"email": {message}}).
		Send()
}
```

A status is also the key of its translated message, so `translation.T(c, string(status))` gives the text to show:

| Status | Key | Default message |
|---|---|---|
| `passwords.ResetLinkSent` | `passwords.sent` | We have emailed your password reset link. |
| `passwords.PasswordReset` | `passwords.reset` | Your password has been reset. |
| `passwords.InvalidUser` | `passwords.user` | We can't find a user with that email address. |
| `passwords.InvalidToken` | `passwords.token` | This password reset token is invalid. |
| `passwords.ResetThrottled` | `passwords.throttled` | Please wait before retrying. |

`passwords.InvalidUser` tells the visitor whether an address has an account. To hide that, show the `passwords.sent` message for both statuses. The broker already makes a failed call take at least `auth.timebox_duration` (200 ms by default), so the response time does not reveal it either.

After the link is sent the broker dispatches the `auth.PasswordResetLinkSent` event.

### The mail

The application sends the link with the `notifications.ResetPassword` [notification](../deeper/notifications.md) (package `auth/notifications`), over the mail channel, to `EmailForPasswordReset()`. The user model does not need to route mail notifications itself. The mail has the subject "Reset your password", a "Reset Password" button and a line with the lifetime of the link; its texts go through the translator.

The button links to the route named `password.reset`, with the token as its `token` parameter and the address in the query: `/reset-password/{token}?email=ann@example.com`. Your routes must define a route with that name (see [Routes](#routes)), unless you replace the link.

Replace the link or the whole mail at boot, in a provider:

```go
func customizeResetMail() {
	// A link to a separate front end.
	notifications.ResetCreateURLUsing(func(ctx context.Context, notifiable any, token string) (string, error) {
		return "https://app.example.com/reset?token=" + url.QueryEscape(token), nil
	})

	// Another mail.
	notifications.ResetToMailUsing(func(ctx context.Context, notifiable any, token string) (notify.MailContent, error) {
		return notify.NewMail().
			WithSubject("Choose a new password").
			Line("Use the button below within the hour.").
			Action("New password", "https://app.example.com/reset?token="+url.QueryEscape(token)), nil
	})
}
```

Passing `nil` restores the default. Both are settings of the package, shared by the whole process.

### Sending it yourself

There are three ways to take over sending, from the narrowest to the widest:

- Pass a callback as the third argument of `SendResetLink`. It receives the user and the plain token and replaces sending for that call. The broker then does not dispatch `PasswordResetLinkSent`.
- Give the user model a `SendPasswordResetNotification(ctx context.Context, token string) error` method (`passwords.ResetNotifier`). The broker calls it instead of the default sender.
- Call `passwords.SendUsing(fn)` at boot to replace the default sender for every user type.

```go group=reset
func sendResetCode(c *http.Ctx, email string) (passwords.Status, error) {
	broker, err := foundation.FromContext(c).Passwords().Broker()
	if err != nil {
		return "", err
	}
	return broker.SendResetLink(c, auth.Credentials{"email": email},
		func(ctx context.Context, user passwords.CanResetPassword, token string) (passwords.Status, error) {
			log.Info(ctx, "reset token created", "email", user.EmailForPasswordReset())
			return passwords.ResetLinkSent, nil
		})
}
```

## Resetting the password

`Reset` takes the credentials with the `token` and the new `password`. It looks the user up by the other credentials, checks the token, and calls your function with the user and the password. Storing the password is your code: hash it, save the user, and replace the remember token so that "remember me" cookies stop working.

```go group=reset
func resetPassword(c *http.Ctx) error {
	app := foundation.FromContext(c)
	data, err := validation.ValidateRequest(c, validation.Rules{
		"token":    "required",
		"email":    "required|email",
		"password": []any{"required", "confirmed", rule.PasswordDefault()},
	})
	if err != nil {
		return err
	}
	broker, err := app.Passwords().Broker()
	if err != nil {
		return err
	}
	creds := auth.Credentials{"email": data["email"], "password": data["password"], "token": data["token"]}
	status, err := broker.Reset(c, creds, func(ctx context.Context, u passwords.CanResetPassword, password string) error {
		user := u.(*User)
		hashed, err := app.Hash().Make(password)
		if err != nil {
			return err
		}
		user.Password = hashed
		user.SetRememberToken(str.Random(60))
		if err := strata.Save(ctx, user); err != nil {
			return err
		}
		return auth.Fire(ctx, app.Events(), auth.PasswordReset{User: user})
	})
	if err != nil {
		return err
	}
	message := translation.T(c, string(status))
	if status == passwords.PasswordReset {
		return routing.Redirect(c).Route("login").With("status", message).Send()
	}
	return routing.Redirect(c).Back().
		WithInput(map[string]any{"email": data["email"]}).
		WithErrors(map[string][]string{"email": {message}}).
		Send()
}
```

When the function returns nil the broker deletes the token, so a link works once. When it returns an error, `Reset` returns that error and the token stays. The `auth.PasswordReset` event is dispatched by your code, as shown; the broker does not dispatch it. The user is not logged in by a reset: the example sends them to the login page.

## Routes

The reset mail needs the `password.reset` route; the other names are the source framework's and the ones the starter uses.

```go group=reset
func Routes(r *routing.Router) {
	r.Group(func(r *routing.Router) {
		r.Get("/forgot-password", forgotForm).As("password.request")
		r.Post("/forgot-password", sendResetLink).As("password.email")
		r.Get("/reset-password/{token}", resetForm).As("password.reset")
		r.Post("/reset-password", resetPassword).As("password.store")
	}, routing.Middleware("guest"))
}
```

The form behind `password.reset` reads the token with `c.Param("token")` and the address with `c.Query("email")`, and posts both back as hidden and prefilled fields with `password` and `password_confirmation`.

## Configuration

Brokers are configured under `auth.passwords`. The default configuration has one, `users`:

| Key | Default | Meaning |
|---|---|---|
| `auth.defaults.passwords` | `users` | the broker `Broker()` returns |
| `auth.passwords.users.provider` | `users` | the user provider that finds the user |
| `auth.passwords.users.table` | `password_reset_tokens` | the token table |
| `auth.passwords.users.connection` | the default connection | the database connection of the table |
| `auth.passwords.users.expire` | `60` | minutes a token is valid |
| `auth.passwords.users.throttle` | `60` | seconds before the same user can request another token; `0` disables it |
| `auth.passwords.users.driver` | (database) | `cache` keeps tokens in the cache instead of the table |
| `auth.passwords.users.store` | the default store | the cache store of a `cache` broker |
| `auth.timebox_duration` | `200000` | minimum duration of a failed broker call, in microseconds |

Set them in the application's `config.Configure`, which the starter generates with the whole `auth` section:

```go
func Configure(r *config.Repository) error {
	if err := r.Set("auth.passwords.users.expire", 30); err != nil {
		return err
	}
	return r.Set("auth.passwords.users.throttle", 120)
}
```

A request inside the throttle window returns `passwords.ResetThrottled` and creates no token. An expired token is rejected with `passwords.InvalidToken`.

### More than one broker

An application with two kinds of users gives each a broker and names it when asking for one. `Broker` returns an error for a name that is not configured.

```go
func adminBroker(app *foundation.App) (*passwords.Broker, error) {
	return app.Passwords().Broker("admins")
}

func configureAdmins(r *config.Repository) error {
	return r.Set("auth.passwords.admins", map[string]any{
		"provider": "admins", "driver": "cache", "expire": 15, "throttle": 60,
	})
}
```

The lifetime printed in the default mail is the default broker's `expire`.

### Clearing expired tokens

Expired rows stay in the table until the user asks for a new token. Remove them with the console command, which takes an optional broker name:

```
golara auth:clear-resets
golara auth:clear-resets admins
```

Run it from the [scheduler](../deeper/scheduling.md) if the table grows. Cache brokers need nothing: their entries expire by themselves.

## The starter

`golara new <app> --auth` generates this flow as application code you can change:

- `app/http/controllers/auth/password_reset_link_controller.go`: `PasswordResetLinkController` with `Create` (the form) and `Store` (sends the link).
- `app/http/controllers/auth/new_password_controller.go`: `NewPasswordController` with `Create` (the form) and `Store` (resets the password).
- `resources/views/auth/forgot-password.katana.html` and `reset-password.katana.html`.
- The four routes above in `routes/auth.go`, in the `guest` group.
- `tests/feature/auth/password_reset_test.go`.

The users migration with the `password_reset_tokens` table and the `auth` configuration are part of every new application, with or without `--auth`.

## Testing

Fake the notifications, request a link, and read the token from the recorded `ResetPassword` notification:

```go ignore
func TestPasswordCanBeReset(t *testing.T) {
	app := gtest.NewApp(t, bootstrap.App, gtest.RefreshDatabase())
	fake := gtest.FakeNotifications(app)
	user, err := factories.UserFactory.CreateOne(app.Context())
	if err != nil {
		t.Fatal(err)
	}

	app.Post("/forgot-password", map[string]any{"email": user.Email})

	sent := notify.Sent[notifications.ResetPassword](fake, nil)
	if len(sent) != 1 {
		t.Fatalf("sent %d reset notifications, want 1", len(sent))
	}
	token := sent[0].Notification.(notifications.ResetPassword).Token

	app.Post("/reset-password", map[string]any{
		"token":                 token,
		"email":                 user.Email,
		"password":              "new-password",
		"password_confirmation": "new-password",
	}).AssertSessionHasNoErrors().AssertRedirect("/login")
}
```

Expiry and throttling read the application clock, so `app.Travel(61 * time.Minute)` makes a token expire. See [Time](../testing/time.md).

## Related

- [Authentication](authentication.md): guards, logging in and registration
- [Email verification](verification.md): the other mailed link of the starter
- [Hashing](hashing.md): how the new password and the stored token are hashed
- [Rate limiting](../deeper/rate-limiting.md): the `throttle` middleware for the form itself

Packages: [auth/passwords](https://pkg.go.dev/github.com/samehelhawary/golara-framework/auth/passwords) and [auth/notifications](https://pkg.go.dev/github.com/samehelhawary/golara-framework/auth/notifications).
