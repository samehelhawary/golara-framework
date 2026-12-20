// Package models holds the application's Strata models. Run
// "golara gen models app/models" after changing a model's fields.
package models

import (
	"context"
	"time"

	"github.com/samehelhawary/golara-framework/auth"
	"github.com/samehelhawary/golara-framework/database/strata"
	"github.com/samehelhawary/golara-framework/mail"
	"github.com/samehelhawary/golara-framework/notify"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// User is an application user: the source framework's App\Models\User.
// It signs in (auth.Authenticatable), verifies its email address
// (auth.MustVerifyEmail), resets its password
// (passwords.CanResetPassword) and receives notifications by mail.
//
//golara:model
type User struct {
	strata.IDModel
	Name            string     `db:"name" fillable:""`
	Email           string     `db:"email" fillable:""`
	EmailVerifiedAt *time.Time `db:"email_verified_at"`
	Password        string     `db:"password" fillable:"" hidden:""`
	Remember        *string    `db:"remember_token" hidden:""`
}

// AuthIdentifierName is the column that identifies a user.
func (u *User) AuthIdentifierName() string { return "id" }

// AuthIdentifier is the user's id.
func (u *User) AuthIdentifier() any { return u.ID }

// AuthPasswordName is the password column.
func (u *User) AuthPasswordName() string { return "password" }

// AuthPassword is the password hash.
func (u *User) AuthPassword() string { return u.Password }

// RememberToken is the "remember me" token.
func (u *User) RememberToken() string {
	if u.Remember == nil {
		return ""
	}
	return *u.Remember
}

// SetRememberToken sets the "remember me" token.
func (u *User) SetRememberToken(token string) { u.Remember = &token }

// RememberTokenName is the remember token column.
func (u *User) RememberTokenName() string { return "remember_token" }

// HasVerifiedEmail reports whether the email address is verified.
func (u *User) HasVerifiedEmail() bool { return u.EmailVerifiedAt != nil }

// MarkEmailAsVerified marks the email address verified and saves the
// user.
func (u *User) MarkEmailAsVerified(ctx context.Context) error {
	now := chrono.Now(ctx)
	u.EmailVerifiedAt = &now
	return strata.Save(ctx, u)
}

// EmailForVerification is the address to verify.
func (u *User) EmailForVerification() string { return u.Email }

// EmailForPasswordReset is the address password reset links go to.
func (u *User) EmailForPasswordReset() string { return u.Email }

// MailAddress is where mail.To(user) sends mail.
func (u *User) MailAddress() mail.Address { return mail.Addr(u.Email, u.Name) }

// RouteNotificationFor routes notifications: mail goes to the user's
// email address.
func (u *User) RouteNotificationFor(_ context.Context, channel string, _ notify.Notification) any {
	if channel == notify.Mail {
		return u.Email
	}
	return nil
}

var (
	_ auth.Authenticatable = (*User)(nil)
	_ auth.MustVerifyEmail = (*User)(nil)
	_ mail.Recipient       = (*User)(nil)
)
