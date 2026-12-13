# Email verification

Email verification makes a new user prove that the address they registered with is theirs. The application mails a signed link that expires; following it sets the user's `email_verified_at` column, and the `verified` middleware keeps unverified users away from the routes you choose. It ports the source framework's email verification, with the same route names and link format.

Three things make it work: a user model that implements `auth.MustVerifyEmail`, three routes, and the `verified` middleware on the routes to protect.

<!-- go:prelude
func dashboard(c *http.Ctx) error { return nil }
func billing(c *http.Ctx) error   { return nil }
-->

## The user model

`auth.MustVerifyEmail` is `auth.Authenticatable` plus three methods. The users table needs a nullable `email_verified_at` timestamp column, which the starter's users migration has.

```go gen=models group=verify
//golara:model
type User struct {
	strata.IDModel
	Name            string     `db:"name" fillable:""`
	Email           string     `db:"email" fillable:""`
	EmailVerifiedAt *time.Time `db:"email_verified_at"`
	Password        string     `db:"password" hidden:""`
	Remember        *string    `db:"remember_token" hidden:""`
}

// HasVerifiedEmail reports whether the email address is verified.
func (u *User) HasVerifiedEmail() bool { return u.EmailVerifiedAt != nil }

// MarkEmailAsVerified marks the email address verified and saves the user.
func (u *User) MarkEmailAsVerified(ctx context.Context) error {
	now := chrono.Now(ctx)
	u.EmailVerifiedAt = &now
	return strata.Save(ctx, u)
}

// EmailForVerification is the address to verify.
func (u *User) EmailForVerification() string { return u.Email }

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

var _ auth.MustVerifyEmail = (*User)(nil)
```

Verification is opt-in per user type. A user that does not implement `auth.MustVerifyEmail` is never sent a notice and passes the `verified` middleware. That includes a model that leaves `auth.Authenticatable` to the provider's wrapper (see [Authentication](authentication.md)): the model must implement the interface itself.

## Routes

The flow uses three routes, with the source framework's names. The names matter: the mailed link is built for the route named `verification.verify`, and the `verified` middleware redirects to the route named `verification.notice`.

```go group=verify
// verifyNotice tells the user to check their mail.
func verifyNotice(c *http.Ctx) error {
	if u, ok := auth.UserAs[*User](c); ok && u.HasVerifiedEmail() {
		return routing.Redirect(c).Intended("/dashboard").Send()
	}
	return c.String(200, "Please follow the link we emailed to you.")
}

// verifyEmail handles the signed link.
func verifyEmail(c *http.Ctx) error {
	if err := auth.VerifyEmail(c, nil); err != nil {
		return err
	}
	return routing.Redirect(c).Intended("/dashboard?verified=1").Send()
}

// resendVerification sends the notice again.
func resendVerification(c *http.Ctx) error {
	u, ok := auth.UserAs[*User](c)
	if !ok {
		return errors.Abort(401)
	}
	if u.HasVerifiedEmail() {
		return routing.Redirect(c).Intended("/dashboard").Send()
	}
	if err := auth.SendEmailVerification(c, u); err != nil {
		return err
	}
	return routing.Redirect(c).Back().With("status", "verification-link-sent").Send()
}

func Routes(r *routing.Router) {
	r.Group(func(r *routing.Router) {
		r.Get("/verify-email", verifyNotice).As("verification.notice")
		r.Get("/verify-email/{id}/{hash}", verifyEmail).
			Middleware("signed", "throttle:6,1").As("verification.verify")
		r.Post("/email/verification-notification", resendVerification).
			Middleware("throttle:6,1").As("verification.send")
	}, routing.Middleware("auth"))
}
```

All three need the `auth` middleware: the user verifies their address while logged in. A user who opens the link in a browser where they are not logged in is sent to the login page first and returns to the link afterwards.

## Sending the notice

The notice is sent when a user registers. The application listens for the `auth.Registered` event and, when its user implements `auth.MustVerifyEmail` and is not verified yet, sends the notice. Your registration code only dispatches the event:

```go group=verify
func afterRegistration(c *http.Ctx, u *User) error {
	return auth.Fire(c, foundation.FromContext(c).Events(), auth.Registered{User: u})
}
```

The listener is `auth.SendEmailVerificationNotification`; the application registers it at boot, so there is nothing to add to a provider. To send the notice at another time, for example after the user changes their address, call `auth.SendEmailVerification(ctx, user)` as `resendVerification` does above.

### The mail

The notice is the `notifications.VerifyEmail` [notification](../deeper/notifications.md) (package `auth/notifications`), sent over the mail channel to `EmailForVerification()`. The user model does not need to route mail notifications itself. The mail has the subject "Verify your email address" and a "Verify Email Address" button; its texts go through the translator.

Replace the link or the mail at boot, in a provider. Passing `nil` restores the default.

```go
func customizeVerifyMail() {
	notifications.VerifyToMailUsing(func(ctx context.Context, notifiable any, url string) (notify.MailContent, error) {
		return notify.NewMail().
			WithSubject("Confirm your address").
			Line("One more step before you can use your account.").
			Action("Confirm", url), nil
	})
}
```

`notifications.VerifyCreateURLUsing` replaces the link the same way; its function receives the user and returns the URL.

To send something else entirely, give the user model a `SendEmailVerificationNotification(ctx context.Context) error` method (`auth.VerificationNotifier`), which is called instead of the default sender, or replace the default sender for every user type with `auth.SendVerificationUsing(fn)`.

## The signed link

The link points to `verification.verify` with two route parameters and a signature:

```
https://example.com/verify-email/7/2c9a...e1?expires=1767225600&signature=5f1d...
```

- `{id}` is the user's identifier.
- `{hash}` is `auth.EmailHash(email)`, the SHA-1 of the address in hex. A link mailed to an old address stops working when the address changes.
- `expires` and `signature` come from the URL generator's temporary signed route; see [URLs](../basics/urls.md). The `signed` middleware rejects a changed or expired link with 403.

The link is valid for `auth.verification.expire` minutes, 60 by default. Change it in the application's `config.Configure`:

```go
func Configure(r *config.Repository) error {
	return r.Set("auth.verification.expire", 120)
}
```

`auth.VerificationURL` builds the same link, when you need it outside the notification:

```go group=verify
func verificationLink(c *http.Ctx, u *User) (string, error) {
	return auth.VerificationURL(c, routing.URLFor(c), u, time.Hour)
}
```

### Fulfilling the request

`auth.VerifyEmail(c, m)` does the work of the verify route. It checks that the logged-in user is the one the link was made for: the `{id}` parameter must be their identifier and `{hash}` the hash of their current address. Otherwise it returns a 403 error. Then it calls `MarkEmailAsVerified` and dispatches `auth.Verified`. For a user who is already verified it does nothing and returns nil, so following the link twice is harmless.

The second argument is the auth manager; `nil` uses the application's.

`auth.VerifyEmail` does not check the signature. The route must have the `signed` middleware.

## Protecting routes

The `verified` middleware lets a request through when its user has a verified address, or does not implement `auth.MustVerifyEmail`. Put it after `auth`:

```go group=verify
func AppRoutes(r *routing.Router) {
	r.Get("/dashboard", dashboard).Middleware("auth", "verified").As("dashboard")
	r.Get("/billing", billing).Middleware("auth", "verified:billing.verify")
}
```

An unverified user, or a guest, is redirected to the `verification.notice` route, and the URL they asked for is remembered so that `Redirect(c).Intended(...)` returns to it after verification. A request that expects JSON gets a 403 response with the message "Your email address is not verified." instead.

The middleware takes one optional parameter, the name of the route to redirect to in place of `verification.notice`.

## Listening for verification

Listen for `auth.Verified` to act when a user verifies their address:

```go
func listenForVerified(app *foundation.App) {
	events.Listen(app.Events(), func(ctx context.Context, e auth.Verified) error {
		log.Info(ctx, "email verified", "user", e.User.AuthIdentifier())
		return nil
	})
}
```

See [Events](../deeper/events.md).

## The starter

`golara new <app> --auth` wires the whole flow:

- `app/models/user.go` implements `auth.MustVerifyEmail` (this file is part of every new application).
- `app/http/controllers/auth/email_verification_controllers.go` has `EmailVerificationPromptController.Show`, `VerifyEmailController.Verify` and `EmailVerificationNotificationController.Store`, the three handlers above.
- `routes/auth.go` registers the three routes in the `auth` group, and `routes/web.go` puts `auth` and `verified` on `/dashboard`.
- `resources/views/auth/verify-email.katana.html` is the notice, with a button that posts to `verification.send` and shows a confirmation when the session's `status` is `verification-link-sent`.
- The registration controller dispatches `auth.Registered`, which sends the first notice.
- `tests/feature/auth/email_verification_test.go` tests it.

To turn verification off in a starter application, remove the `verified` middleware from the routes. To stop the mail as well, remove the three methods from the user model.

## Testing

Build the signed link with the test application's URL generator and follow it as the user. `gtest.FakeEvents` records the `auth.Verified` event:

```go ignore
func TestEmailCanBeVerified(t *testing.T) {
	app := gtest.NewApp(t, bootstrap.App, gtest.RefreshDatabase())
	user, err := factories.UserFactory.CreateOne(app.Context(), "unverified")
	if err != nil {
		t.Fatal(err)
	}
	fake := gtest.FakeEvents(app)

	link, err := app.URL().For(nil).TemporarySignedRoute("verification.verify", time.Now().Add(time.Hour),
		map[string]any{"id": user.ID, "hash": auth.EmailHash(user.Email)})
	if err != nil {
		t.Fatal(err)
	}
	app.ActingAs(user).Get(link).AssertRedirect("/dashboard?verified=1")

	events.AssertDispatched[auth.Verified](t, fake)
}
```

To assert that registration sends the notice, use `gtest.FakeNotifications(app)` and `notify.Sent[notifications.VerifyEmail](fake, nil)`.

## Related

- [Authentication](authentication.md): guards, logging in and registration
- [Resetting passwords](passwords.md): the other mailed link of the starter
- [URLs](../basics/urls.md): signed URLs
- [Middleware](../basics/middleware.md): route middleware and aliases

Packages: [auth](https://pkg.go.dev/github.com/samehelhawary/golara-framework/auth) and [auth/notifications](https://pkg.go.dev/github.com/samehelhawary/golara-framework/auth/notifications).
