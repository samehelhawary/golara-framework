package auth

import (
	"context"
	"crypto/sha1" //nolint:gosec // the source framework's verification hash is sha1 of the email
	"encoding/hex"
	stdhttp "net/http"
	"sync/atomic"
	"time"

	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// MustVerifyEmail is a user who must verify their email address: the
// source framework's Illuminate\Contracts\Auth\MustVerifyEmail. Users that
// do not implement it pass the "verified" middleware.
type MustVerifyEmail interface {
	Authenticatable
	// HasVerifiedEmail reports whether the address is verified
	// (email_verified_at is set).
	HasVerifiedEmail() bool
	// MarkEmailAsVerified sets email_verified_at and saves the user.
	MarkEmailAsVerified(ctx context.Context) error
	// EmailForVerification returns the address to verify.
	EmailForVerification() string
}

// VerificationNotifier is implemented by users that send their own
// verification notice, the source's sendEmailVerificationNotification.
type VerificationNotifier interface {
	SendEmailVerificationNotification(ctx context.Context) error
}

// VerificationSender sends the email verification notice of a user that
// does not implement VerificationNotifier.
type VerificationSender func(ctx context.Context, user MustVerifyEmail) error

var verificationSender atomic.Pointer[VerificationSender]

// SendVerificationUsing sets the sender of verification notices for users
// that do not send their own; the application installs the VerifyEmail
// notification (auth/notifications) at boot, and a provider may replace
// it. Without one nothing is sent. It is a package setting, not for
// parallel tests.
func SendVerificationUsing(fn VerificationSender) {
	if fn == nil {
		verificationSender.Store(nil)
		return
	}
	verificationSender.Store(&fn)
}

// SendEmailVerification sends the verification notice to user: through
// the user's own method, else the SendVerificationUsing sender, else not
// at all.
func SendEmailVerification(ctx context.Context, user MustVerifyEmail) error {
	if n, ok := user.(VerificationNotifier); ok {
		return n.SendEmailVerificationNotification(ctx)
	}
	if fn := verificationSender.Load(); fn != nil {
		return (*fn)(ctx, user)
	}
	return nil
}

// SendEmailVerificationNotification is the listener for Registered that
// sends the verification notice to users who must verify their email and
// have not: the source framework's SendEmailVerificationNotification.
func SendEmailVerificationNotification(ctx context.Context, e Registered) error {
	u, ok := e.User.(MustVerifyEmail)
	if !ok || u.HasVerifiedEmail() {
		return nil
	}
	return SendEmailVerification(ctx, u)
}

// EmailHash returns the "hash" parameter of a verification link: the
// sha1 (hex) of the email address.
func EmailHash(email string) string {
	sum := sha1.Sum([]byte(email)) //nolint:gosec // the source framework's format
	return hex.EncodeToString(sum[:])
}

// VerificationURL returns the signed link to the "verification.verify"
// route ({id}/{hash}) that expires after expire, as the source
// framework's VerifyEmail notification builds it.
func VerificationURL(ctx context.Context, u routing.URL, user MustVerifyEmail, expire time.Duration) (string, error) {
	return u.TemporarySignedRoute("verification.verify", chrono.Now(ctx).Add(expire), map[string]any{
		"id":   stringAttr(user.AuthIdentifier()),
		"hash": EmailHash(user.EmailForVerification()),
	})
}

// VerifyEmail fulfills an email verification request, the source
// framework's EmailVerificationRequest: the authenticated user must match
// the route's {id} and {hash} parameters (403 otherwise). It marks the
// address verified and dispatches Verified unless it already was. The
// route needs the "auth" and "signed" middleware.
func VerifyEmail(c *http.Ctx, m *Manager) error {
	if m == nil {
		m = Default()
	}
	if m == nil {
		return ErrNoManager
	}
	u, err := m.User(c)
	if err != nil {
		return err
	}
	mv, ok := u.(MustVerifyEmail)
	if !ok || !constEq(stringAttr(u.AuthIdentifier()), c.Param("id")) ||
		!constEq(EmailHash(mv.EmailForVerification()), c.Param("hash")) {
		return errors.HTTP(stdhttp.StatusForbidden, "This action is unauthorized.")
	}
	if mv.HasVerifiedEmail() {
		return nil
	}
	if err := mv.MarkEmailAsVerified(c); err != nil {
		return err
	}
	return Fire(c, m.events, Verified{User: u})
}
