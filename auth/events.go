package auth

import (
	"context"

	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/http"
)

// The authentication events, the source framework's Illuminate\Auth\Events.
// Listen with events.Listen:
//
//	events.Listen(d, func(ctx context.Context, e auth.Login) error { ... })

// Attempting is dispatched before credentials are checked.
type Attempting struct {
	Guard       string
	Credentials Credentials
	Remember    bool
}

// Validated is dispatched when credentials were valid, before the user is
// signed in.
type Validated struct {
	Guard string
	User  Authenticatable
}

// Authenticated is dispatched whenever a guard sets its user.
type Authenticated struct {
	Guard string
	User  Authenticatable
}

// Login is dispatched when a user signs in, also through the "remember
// me" cookie (Remember is then true).
type Login struct {
	Guard    string
	User     Authenticatable
	Remember bool
}

// Failed is dispatched when credentials are invalid. User is the user the
// credentials matched, if any.
type Failed struct {
	Guard       string
	User        Authenticatable
	Credentials Credentials
}

// Logout is dispatched when a user signs out.
type Logout struct {
	Guard string
	User  Authenticatable
}

// CurrentDeviceLogout is dispatched by LogoutCurrentDevice.
type CurrentDeviceLogout struct {
	Guard string
	User  Authenticatable
}

// OtherDeviceLogout is dispatched by LogoutOtherDevices.
type OtherDeviceLogout struct {
	Guard string
	User  Authenticatable
}

// Lockout is dispatched by applications that throttle logins, when a
// client is locked out.
type Lockout struct {
	Request *http.Ctx
}

// Registered is dispatched by applications when a user registers. The
// SendEmailVerificationNotification listener sends the verification
// notice.
type Registered struct {
	User Authenticatable
}

// Verified is dispatched when a user verifies their email address.
type Verified struct {
	User Authenticatable
}

// PasswordReset is dispatched by applications after a password reset.
type PasswordReset struct {
	User Authenticatable
}

// PasswordResetLinkSent is dispatched when a password reset link was sent.
type PasswordResetLinkSent struct {
	User Authenticatable
}

// Fire dispatches e on d, or on the dispatcher of ctx (events.From) when d
// is nil.
func Fire[E any](ctx context.Context, d *events.Dispatcher, e E) error {
	if d == nil {
		d = events.From(ctx)
	}
	return events.DispatchTo(ctx, d, e)
}
