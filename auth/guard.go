package auth

import (
	"context"

	"github.com/samehelhawary/golara-framework/http"
)

// Guard authenticates the users of one request: the source framework's
// Illuminate\Contracts\Auth\Guard. A guard is built for a single request
// by Manager.Guard and caches the user it resolves, so the user is looked
// up at most once per request.
type Guard interface {
	// Name returns the guard's name from the configuration ("web").
	Name() string
	// User returns the authenticated user, or nil for a guest.
	User() (Authenticatable, error)
	// Check reports whether a user is authenticated. A lookup error counts
	// as a guest; User returns it.
	Check() bool
	// Guest reports whether no user is authenticated.
	Guest() bool
	// ID returns the authenticated user's identifier, or nil.
	ID() any
	// Authenticate returns the user, or an *AuthenticationError for a
	// guest.
	Authenticate() (Authenticatable, error)
	// Validate reports whether the credentials are valid, without
	// signing anyone in.
	Validate(credentials Credentials) (bool, error)
	// HasUser reports whether the guard already holds a user, without
	// resolving one.
	HasUser() bool
	// SetUser sets the authenticated user for the rest of the request.
	SetUser(user Authenticatable) error
	// ForgetUser drops the resolved user.
	ForgetUser()
	// Provider returns the guard's user provider; nil when it has none.
	Provider() UserProvider
	// SetProvider replaces the guard's user provider.
	SetProvider(p UserProvider)
}

// StatefulGuard is a guard that keeps users signed in across requests:
// the source framework's Illuminate\Contracts\Auth\StatefulGuard.
type StatefulGuard interface {
	Guard
	// Attempt signs in the user matching the credentials when the password
	// is right, and remembers them when remember is true.
	Attempt(credentials Credentials, remember bool) (bool, error)
	// Once authenticates the user for this request only.
	Once(credentials Credentials) (bool, error)
	// Login signs the user in.
	Login(user Authenticatable, remember bool) error
	// LoginUsingID signs in the user with the identifier; nil when there
	// is no such user.
	LoginUsingID(id any, remember bool) (Authenticatable, error)
	// OnceUsingID authenticates the user with the identifier for this
	// request only; nil when there is no such user.
	OnceUsingID(id any) (Authenticatable, error)
	// ViaRemember reports whether the user was authenticated with the
	// "remember me" cookie.
	ViaRemember() bool
	// Logout signs the user out.
	Logout() error
}

// SupportsBasicAuth is a guard that can authenticate with HTTP Basic
// credentials: the source framework's SupportsBasicAuth.
type SupportsBasicAuth interface {
	// Basic signs in with the request's Basic credentials, field naming
	// the column the user name is matched against ("email" when empty).
	// It returns a 401 error when they are missing or invalid.
	Basic(field string, extra Credentials) error
	// OnceBasic is Basic for this request only.
	OnceBasic(field string, extra Credentials) error
}

// GuardHelpers holds what every guard shares, the source framework's
// GuardHelpers trait. Embed it and implement User.
type GuardHelpers struct {
	name     string
	user     Authenticatable
	provider UserProvider
	resolved bool
}

// NewGuardHelpers returns helpers for a guard named name.
func NewGuardHelpers(name string, provider UserProvider) GuardHelpers {
	return GuardHelpers{name: name, provider: provider}
}

// Name returns the guard's name.
func (g *GuardHelpers) Name() string { return g.name }

// HasUser reports whether a user is held.
func (g *GuardHelpers) HasUser() bool { return g.user != nil }

// ForgetUser drops the held user.
func (g *GuardHelpers) ForgetUser() {
	g.user = nil
	g.resolved = false
}

// Provider returns the user provider.
func (g *GuardHelpers) Provider() UserProvider { return g.provider }

// SetProvider replaces the user provider.
func (g *GuardHelpers) SetProvider(p UserProvider) { g.provider = p }

// userGetter is the part of a guard the helpers below need.
type userGetter interface {
	Name() string
	User() (Authenticatable, error)
}

func check(g userGetter) bool {
	u, err := g.User()
	return err == nil && u != nil
}

func identifier(g userGetter) any {
	u, err := g.User()
	if err != nil || u == nil {
		return nil
	}
	return u.AuthIdentifier()
}

func authenticate(g userGetter) (Authenticatable, error) {
	u, err := g.User()
	if err != nil {
		return nil, err
	}
	if u == nil {
		return nil, &AuthenticationError{Guards: []string{g.Name()}}
	}
	return u, nil
}

// requestOf returns the request a guard was built for, as a context.
func requestOf(c *http.Ctx) context.Context {
	if c == nil {
		return context.Background()
	}
	return c
}
