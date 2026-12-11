package passwords

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/samehelhawary/golara-framework/auth"
	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/support/timebox"
)

// Status is the outcome of a broker operation: one of the source
// framework's PasswordBroker constants, which are also the keys of the
// translated messages (lang/en/passwords.php).
type Status string

// The broker statuses.
const (
	ResetLinkSent  Status = "passwords.sent"
	PasswordReset  Status = "passwords.reset"
	InvalidUser    Status = "passwords.user"
	InvalidToken   Status = "passwords.token"
	ResetThrottled Status = "passwords.throttled"
)

// ErrCannotReset is returned when the provider returns a user that does
// not implement CanResetPassword.
var ErrCannotReset = errors.New("User must implement CanResetPassword interface.") //nolint:revive,staticcheck // the source framework's message

// CanResetPassword is a user whose password can be reset: the source
// framework's CanResetPassword contract.
type CanResetPassword interface {
	auth.Authenticatable
	// EmailForPasswordReset returns the address the reset link goes to
	// and the token is stored under.
	EmailForPasswordReset() string
}

// ResetNotifier is implemented by users that send their own reset link,
// the source's sendPasswordResetNotification.
type ResetNotifier interface {
	SendPasswordResetNotification(ctx context.Context, token string) error
}

// Sender sends the reset link of a user that does not implement
// ResetNotifier.
type Sender func(ctx context.Context, user CanResetPassword, token string) error

var sender atomic.Pointer[Sender]

// SendUsing sets the sender of reset links for users that do not send
// their own; the application installs the ResetPassword notification
// (auth/notifications) at boot, and a provider may replace it. Without
// one nothing is sent. It is a package setting, not for parallel tests.
func SendUsing(fn Sender) {
	if fn == nil {
		sender.Store(nil)
		return
	}
	sender.Store(&fn)
}

// TokenRepository stores reset tokens: the source framework's
// TokenRepositoryInterface.
type TokenRepository interface {
	// Create makes a new token for the user, replacing any other.
	Create(ctx context.Context, user CanResetPassword) (string, error)
	// Exists reports whether the token is the user's and has not expired.
	Exists(ctx context.Context, user CanResetPassword, token string) (bool, error)
	// RecentlyCreatedToken reports whether the user's token was created
	// within the throttle window.
	RecentlyCreatedToken(ctx context.Context, user CanResetPassword) (bool, error)
	// Delete removes the user's token.
	Delete(ctx context.Context, user CanResetPassword) error
	// DeleteExpired removes the expired tokens.
	DeleteExpired(ctx context.Context) error
}

// Callback replaces sending the reset link: it receives the user and the
// new token, and returns the status to report (ResetLinkSent when "").
type Callback func(ctx context.Context, user CanResetPassword, token string) (Status, error)

// ResetFunc stores the user's new password.
type ResetFunc func(ctx context.Context, user CanResetPassword, password string) error

// Broker sends reset links and resets passwords: the source framework's
// PasswordBroker.
type Broker struct {
	tokens  TokenRepository
	users   auth.UserProvider
	events  *events.Dispatcher
	timebox time.Duration
}

// NewBroker returns a broker. Operations take at least timebox when they
// fail, so their duration does not reveal whether a user exists. d may be
// nil to dispatch on the context's dispatcher.
func NewBroker(tokens TokenRepository, users auth.UserProvider, d *events.Dispatcher, timebox time.Duration) *Broker {
	return &Broker{tokens: tokens, users: users, events: d, timebox: timebox}
}

// SendResetLink creates a token for the user the credentials match and
// sends the reset link: through callback when given, else the user's
// ResetNotifier, else the SendUsing sender. It dispatches
// PasswordResetLinkSent unless a callback handled it.
func (b *Broker) SendResetLink(ctx context.Context, credentials auth.Credentials, callback Callback) (Status, error) {
	return timebox.Call(ctx, b.timebox, func(*timebox.Timebox) (Status, error) {
		u, err := b.User(ctx, credentials)
		if err != nil {
			return "", err
		}
		if u == nil {
			return InvalidUser, nil
		}
		recent, err := b.tokens.RecentlyCreatedToken(ctx, u)
		if err != nil {
			return "", err
		}
		if recent {
			return ResetThrottled, nil
		}
		token, err := b.tokens.Create(ctx, u)
		if err != nil {
			return "", err
		}
		if callback != nil {
			st, err := callback(ctx, u, token)
			if st == "" {
				st = ResetLinkSent
			}
			return st, err
		}
		if err := send(ctx, u, token); err != nil {
			return "", err
		}
		if err := auth.Fire(ctx, b.events, auth.PasswordResetLinkSent{User: u}); err != nil {
			return "", err
		}
		return ResetLinkSent, nil
	})
}

func send(ctx context.Context, u CanResetPassword, token string) error {
	if n, ok := u.(ResetNotifier); ok {
		return n.SendPasswordResetNotification(ctx, token)
	}
	if fn := sender.Load(); fn != nil {
		return (*fn)(ctx, u, token)
	}
	return nil
}

// Reset checks the "token" credential of the user the other credentials
// match and, when it is valid, calls fn with the "password" credential
// and deletes the token.
func (b *Broker) Reset(ctx context.Context, credentials auth.Credentials, fn ResetFunc) (Status, error) {
	return timebox.Call(ctx, b.timebox, func(t *timebox.Timebox) (Status, error) {
		u, err := b.User(ctx, credentials)
		if err != nil {
			return "", err
		}
		if u == nil {
			return InvalidUser, nil
		}
		token, _ := credentials["token"].(string)
		ok, err := b.tokens.Exists(ctx, u, token)
		if err != nil {
			return "", err
		}
		if !ok {
			return InvalidToken, nil
		}
		password, _ := credentials.Password()
		if err := fn(ctx, u, password); err != nil {
			return "", err
		}
		if err := b.tokens.Delete(ctx, u); err != nil {
			return "", err
		}
		t.ReturnEarly()
		return PasswordReset, nil
	})
}

// User returns the user the credentials match, the "token" credential
// left out; nil when there is none.
func (b *Broker) User(ctx context.Context, credentials auth.Credentials) (CanResetPassword, error) {
	creds := make(auth.Credentials, len(credentials))
	for k, v := range credentials {
		if k != "token" {
			creds[k] = v
		}
	}
	u, err := b.users.RetrieveByCredentials(ctx, creds)
	if err != nil || u == nil {
		return nil, err
	}
	cr, ok := u.(CanResetPassword)
	if !ok {
		return nil, ErrCannotReset
	}
	return cr, nil
}

// CreateToken creates a token for the user.
func (b *Broker) CreateToken(ctx context.Context, user CanResetPassword) (string, error) {
	return b.tokens.Create(ctx, user)
}

// DeleteToken deletes the user's token.
func (b *Broker) DeleteToken(ctx context.Context, user CanResetPassword) error {
	return b.tokens.Delete(ctx, user)
}

// TokenExists reports whether the token is the user's and valid.
func (b *Broker) TokenExists(ctx context.Context, user CanResetPassword, token string) (bool, error) {
	return b.tokens.Exists(ctx, user, token)
}

// Repository returns the token repository.
func (b *Broker) Repository() TokenRepository { return b.tokens }
