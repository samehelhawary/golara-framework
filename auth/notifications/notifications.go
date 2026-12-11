// Package notifications holds the auth notices (the source framework's
// Illuminate\Auth\Notifications): ResetPassword, the password reset link,
// and VerifyEmail, the email verification link. The application sends
// them through package notify when a user asks for a reset link or
// registers, unless the user type sends its own.
package notifications

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/samehelhawary/golara-framework/auth"
	"github.com/samehelhawary/golara-framework/auth/passwords"
	"github.com/samehelhawary/golara-framework/notify"
	"github.com/samehelhawary/golara-framework/routing"
	"github.com/samehelhawary/golara-framework/translation"
)

// Settings are what the notices read from the application: its URL
// generator and the link lifetimes (the source framework's url(),
// config('auth.passwords.<default>.expire') and
// config('auth.verification.expire')).
type Settings struct {
	// URL returns the URL generator for ctx (the request's when ctx is
	// one).
	URL func(ctx context.Context) routing.URL
	// ResetExpire is the reset link lifetime in minutes.
	ResetExpire func() int
	// VerifyExpire is the verification link lifetime.
	VerifyExpire func() time.Duration
}

var settings atomic.Pointer[Settings]

// Configure sets the settings; the application calls it at boot. It is a
// package setting, not for parallel tests.
func Configure(s Settings) { settings.Store(&s) }

func current() Settings {
	if s := settings.Load(); s != nil {
		return *s
	}
	return Settings{}
}

// ResetURLFunc builds the reset link of a user (createUrlUsing).
type ResetURLFunc func(ctx context.Context, notifiable any, token string) (string, error)

// ResetMailFunc builds the reset mail of a user (toMailUsing).
type ResetMailFunc func(ctx context.Context, notifiable any, token string) (notify.MailContent, error)

var (
	resetURL  atomic.Pointer[ResetURLFunc]
	resetMail atomic.Pointer[ResetMailFunc]
)

// ResetCreateURLUsing replaces the reset link (the source framework's
// ResetPassword::createUrlUsing); nil restores the default.
func ResetCreateURLUsing(fn ResetURLFunc) { storeFunc(&resetURL, fn) }

// ResetToMailUsing replaces the reset mail (ResetPassword::toMailUsing);
// nil restores the default.
func ResetToMailUsing(fn ResetMailFunc) { storeFunc(&resetMail, fn) }

// storeFunc stores fn; a nil fn is stored too, and the loads skip it.
func storeFunc[F any](p *atomic.Pointer[F], fn F) { p.Store(&fn) }

// ResetPassword is the password reset link notice (the source
// framework's ResetPassword notification).
type ResetPassword struct {
	Token string
}

// Via is the mail channel.
func (ResetPassword) Via(context.Context, any) []string { return []string{notify.Mail} }

// DefaultMailRoute is the user's reset address, for users that do not
// route mail themselves.
func (ResetPassword) DefaultMailRoute(notifiable any) any {
	if u, ok := notifiable.(passwords.CanResetPassword); ok {
		return u.EmailForPasswordReset()
	}
	return nil
}

// ToMail builds the reset mail.
func (n ResetPassword) ToMail(ctx context.Context, notifiable any) (notify.MailContent, error) {
	if fn := resetMail.Load(); fn != nil && *fn != nil {
		return (*fn)(ctx, notifiable, n.Token)
	}
	url, err := n.ResetURL(ctx, notifiable)
	if err != nil {
		return nil, err
	}
	expire := 60
	if f := current().ResetExpire; f != nil {
		expire = f()
	}
	return notify.NewMail().
		WithSubject(translation.T(ctx, "Reset your password")).
		Line(translation.T(ctx, "You are receiving this email because we received a password reset request for your account.")).
		Action(translation.T(ctx, "Reset Password"), url).
		Line(translation.T(ctx, "This password reset link will expire in :count minutes.", translation.Args{"count": expire})).
		Line(translation.T(ctx, "If you did not request a password reset, no further action is required.")), nil
}

// ResetURL is the reset link: the ResetCreateURLUsing callback's, else
// the absolute URL of the password.reset route with the token and the
// user's email.
func (n ResetPassword) ResetURL(ctx context.Context, notifiable any) (string, error) {
	if fn := resetURL.Load(); fn != nil && *fn != nil {
		return (*fn)(ctx, notifiable, n.Token)
	}
	urls := current().URL
	if urls == nil {
		return "", errNoURL
	}
	email := ""
	if u, ok := notifiable.(passwords.CanResetPassword); ok {
		email = u.EmailForPasswordReset()
	}
	u := urls(ctx)
	path, err := u.RoutePath("password.reset", map[string]any{"token": n.Token, "email": email})
	if err != nil {
		return "", err
	}
	return u.To(path), nil
}

// VerifyURLFunc builds the verification link of a user (createUrlUsing).
type VerifyURLFunc func(ctx context.Context, notifiable any) (string, error)

// VerifyMailFunc builds the verification mail of a user from its link
// (toMailUsing).
type VerifyMailFunc func(ctx context.Context, notifiable any, url string) (notify.MailContent, error)

var (
	verifyURL  atomic.Pointer[VerifyURLFunc]
	verifyMail atomic.Pointer[VerifyMailFunc]
)

// VerifyCreateURLUsing replaces the verification link (the source
// framework's VerifyEmail::createUrlUsing); nil restores the default.
func VerifyCreateURLUsing(fn VerifyURLFunc) { storeFunc(&verifyURL, fn) }

// VerifyToMailUsing replaces the verification mail
// (VerifyEmail::toMailUsing); nil restores the default.
func VerifyToMailUsing(fn VerifyMailFunc) { storeFunc(&verifyMail, fn) }

// VerifyEmail is the email verification notice (the source framework's
// VerifyEmail notification).
type VerifyEmail struct{}

// Via is the mail channel.
func (VerifyEmail) Via(context.Context, any) []string { return []string{notify.Mail} }

// DefaultMailRoute is the address to verify, for users that do not route
// mail themselves.
func (VerifyEmail) DefaultMailRoute(notifiable any) any {
	if u, ok := notifiable.(auth.MustVerifyEmail); ok {
		return u.EmailForVerification()
	}
	return nil
}

// ToMail builds the verification mail.
func (n VerifyEmail) ToMail(ctx context.Context, notifiable any) (notify.MailContent, error) {
	url, err := n.VerificationURL(ctx, notifiable)
	if err != nil {
		return nil, err
	}
	if fn := verifyMail.Load(); fn != nil && *fn != nil {
		return (*fn)(ctx, notifiable, url)
	}
	return notify.NewMail().
		WithSubject(translation.T(ctx, "Verify your email address")).
		Line(translation.T(ctx, "Please click the button below to verify your email address.")).
		Action(translation.T(ctx, "Verify Email Address"), url).
		Line(translation.T(ctx, "If you did not create an account, no further action is required.")), nil
}

// VerificationURL is the verification link: the VerifyCreateURLUsing
// callback's, else the signed verification.verify route (auth.VerificationURL).
func (VerifyEmail) VerificationURL(ctx context.Context, notifiable any) (string, error) {
	if fn := verifyURL.Load(); fn != nil && *fn != nil {
		return (*fn)(ctx, notifiable)
	}
	s := current()
	if s.URL == nil {
		return "", errNoURL
	}
	u, ok := notifiable.(auth.MustVerifyEmail)
	if !ok {
		return "", errNotVerifiable
	}
	expire := 60 * time.Minute
	if s.VerifyExpire != nil {
		expire = s.VerifyExpire()
	}
	return auth.VerificationURL(ctx, s.URL(ctx), u, expire)
}
