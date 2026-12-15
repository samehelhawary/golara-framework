package social

import (
	"errors"
	"fmt"

	"golang.org/x/oauth2"
)

// User is an account at a service, as Callback returns it.
type User struct {
	// Provider is the name of the service, such as "github".
	Provider string
	// ID identifies the account at the service. It never changes,
	// unlike the email address: link accounts by Provider and ID.
	ID string
	// Nickname is the account's handle, where the service has one (the
	// GitHub login).
	Nickname string
	// Name is the person's name, possibly empty.
	Name string
	// Email is the account's email address, possibly empty.
	Email string
	// EmailVerified reports whether the service says it verified Email.
	// Only an address the service verified may sign in to an existing
	// account with the same address. Microsoft accounts never report a
	// verified address: the email claim of an Entra account is set by
	// its tenant's administrators.
	EmailVerified bool
	// Avatar is the URL of the account's picture, possibly empty.
	Avatar string
	// Token is the OAuth token, to call the service's API for the user.
	Token *oauth2.Token
	// Raw is the profile as the service returned it.
	Raw map[string]any
}

var (
	// ErrUnknownProvider is returned for a service that is not
	// configured (it has no client id) and not faked.
	ErrUnknownProvider = errors.New("social: unknown provider")
	// ErrInvalidState is returned by the callback when the request does
	// not continue a Redirect of this session: a forged or replayed
	// request, or a session that expired meanwhile.
	ErrInvalidState = errors.New("social: invalid state")
	// ErrDenied is matched (errors.Is) by the AuthError of a user who
	// declined to sign in at the service.
	ErrDenied = errors.New("social: access denied")
)

// AuthError is the error a service sent back to the callback instead of
// an authorization code.
type AuthError struct {
	Provider    string
	Code        string // such as "access_denied"
	Description string
}

func (e *AuthError) Error() string {
	if e.Description != "" {
		return fmt.Sprintf("social: %s: %s (%s)", e.Provider, e.Description, e.Code)
	}
	return fmt.Sprintf("social: %s: %s", e.Provider, e.Code)
}

// Is reports whether target is ErrDenied and the user declined.
func (e *AuthError) Is(target error) bool { return target == ErrDenied && e.Code == "access_denied" }
