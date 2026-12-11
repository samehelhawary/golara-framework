package notifications

import (
	"context"
	"errors"

	"github.com/samehelhawary/golara-framework/auth"
	"github.com/samehelhawary/golara-framework/auth/passwords"
	"github.com/samehelhawary/golara-framework/notify"
)

var (
	errNoURL         = errors.New("notifications: no URL generator (see notifications.Configure)")
	errNotVerifiable = errors.New("notifications: the user does not implement auth.MustVerifyEmail")
)

// SendResetLink sends ResetPassword to user at once: the default reset
// link sender (the source framework's CanResetPassword
// sendPasswordResetNotification, $this->notify(new ResetPassword($token))).
// It is a passwords.Sender.
func SendResetLink(ctx context.Context, user passwords.CanResetPassword, token string) error {
	return notify.Send(ctx, user, ResetPassword{Token: token})
}

// SendVerification sends VerifyEmail to user: the default verification
// sender (MustVerifyEmail's sendEmailVerificationNotification). It is an
// auth.VerificationSender.
func SendVerification(ctx context.Context, user auth.MustVerifyEmail) error {
	return notify.Send(ctx, user, VerifyEmail{})
}

// Install makes SendResetLink and SendVerification the senders of reset
// links and verification notices (passwords.SendUsing and
// auth.SendVerificationUsing). The application calls it at boot.
func Install() {
	passwords.SendUsing(SendResetLink)
	auth.SendVerificationUsing(SendVerification)
}
