// Package passwords resets forgotten passwords: the source framework's
// Illuminate\Auth\Passwords.
//
// A Broker creates a reset token for a user, hands it to the user's
// notifier (the link it mails), and later checks the token and lets the
// application store the new password:
//
//	status, err := brokers.Broker().SendResetLink(ctx, auth.Credentials{"email": email}, nil)
//	status, err = brokers.Broker().Reset(ctx, creds, func(ctx context.Context, u passwords.CanResetPassword, pw string) error {
//		return users.UpdatePassword(ctx, u, pw)
//	})
//
// Tokens live in the password_reset_tokens table (DatabaseTokenRepository)
// or in the cache (CacheTokenRepository); the table stores the hashed
// token, as the source framework does, so rows written by either are
// interchangeable.
package passwords
