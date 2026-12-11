package auth

import (
	"crypto/sha256"
	"encoding/hex"

	"github.com/samehelhawary/golara-framework/http"
)

// TokenGuardOptions configures a TokenGuard.
type TokenGuardOptions struct {
	// InputKey is the query or input key carrying the token ("api_token"
	// when empty).
	InputKey string
	// StorageKey is the column holding the token ("api_token" when empty).
	StorageKey string
	// Hash stores and looks up the SHA-256 (hex) of the token instead of
	// the token itself.
	Hash bool
}

// TokenGuard authenticates with an API token from the query string, the
// request input, the bearer token or the Basic password: the source
// framework's TokenGuard (the "token" driver).
type TokenGuard struct {
	GuardHelpers
	c    *http.Ctx
	opts TokenGuardOptions
}

var _ Guard = (*TokenGuard)(nil)

// NewTokenGuard returns a token guard named name for the request c.
func NewTokenGuard(name string, provider UserProvider, c *http.Ctx, opts TokenGuardOptions) *TokenGuard {
	if opts.InputKey == "" {
		opts.InputKey = "api_token"
	}
	if opts.StorageKey == "" {
		opts.StorageKey = "api_token"
	}
	return &TokenGuard{GuardHelpers: NewGuardHelpers(name, provider), c: c, opts: opts}
}

// User returns the user whose stored token matches the request's.
func (g *TokenGuard) User() (Authenticatable, error) {
	if g.user != nil || g.resolved {
		return g.user, nil
	}
	if token := g.TokenForRequest(); token != "" && g.provider != nil {
		u, err := g.provider.RetrieveByCredentials(requestOf(g.c), Credentials{g.opts.StorageKey: g.stored(token)})
		if err != nil {
			return nil, err
		}
		g.user = u
	}
	g.resolved = true
	return g.user, nil
}

func (g *TokenGuard) stored(token string) string {
	if !g.opts.Hash {
		return token
	}
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// TokenForRequest returns the request's token: the query value, then the
// input value of the input key, then the bearer token, then the Basic
// password.
func (g *TokenGuard) TokenForRequest() string {
	if g.c == nil {
		return ""
	}
	if t := g.c.Query(g.opts.InputKey); t != "" {
		return t
	}
	if t, ok := g.c.Input(g.opts.InputKey).(string); ok && t != "" {
		return t
	}
	if t := g.c.BearerToken(); t != "" {
		return t
	}
	_, pass, _ := g.c.R.BasicAuth()
	return pass
}

// Validate reports whether a user has the token given under the input
// key.
func (g *TokenGuard) Validate(credentials Credentials) (bool, error) {
	token, ok := credentials[g.opts.InputKey].(string)
	if !ok || token == "" || g.provider == nil {
		return false, nil
	}
	u, err := g.provider.RetrieveByCredentials(requestOf(g.c), Credentials{g.opts.StorageKey: g.stored(token)})
	return u != nil, err
}

// Check reports whether a user is authenticated.
func (g *TokenGuard) Check() bool { return check(g) }

// Guest reports whether no user is authenticated.
func (g *TokenGuard) Guest() bool { return !g.Check() }

// ID returns the user's identifier.
func (g *TokenGuard) ID() any { return identifier(g) }

// Authenticate returns the user or an *AuthenticationError.
func (g *TokenGuard) Authenticate() (Authenticatable, error) { return authenticate(g) }

// SetUser sets the user.
func (g *TokenGuard) SetUser(u Authenticatable) error {
	g.user = u
	return nil
}

// RequestGuardFunc resolves the user of a request for a RequestGuard; it
// returns nil for a guest. provider is the guard's user provider, nil
// when none is configured.
type RequestGuardFunc func(c *http.Ctx, provider UserProvider) (Authenticatable, error)

// RequestGuard authenticates with a callback, the source framework's
// RequestGuard (Auth::viaRequest).
type RequestGuard struct {
	GuardHelpers
	c  *http.Ctx
	fn RequestGuardFunc
}

var _ Guard = (*RequestGuard)(nil)

// NewRequestGuard returns a guard named name that resolves the user of c
// with fn.
func NewRequestGuard(name string, fn RequestGuardFunc, c *http.Ctx, provider UserProvider) *RequestGuard {
	return &RequestGuard{GuardHelpers: NewGuardHelpers(name, provider), c: c, fn: fn}
}

// User returns the user the callback resolves.
func (g *RequestGuard) User() (Authenticatable, error) {
	if g.user != nil || g.resolved {
		return g.user, nil
	}
	u, err := g.fn(g.c, g.provider)
	if err != nil {
		return nil, err
	}
	g.user, g.resolved = u, true
	return u, nil
}

// Validate reports whether the callback resolves a user for the request
// given under the "request" credential (a *http.Ctx).
func (g *RequestGuard) Validate(credentials Credentials) (bool, error) {
	c, ok := credentials["request"].(*http.Ctx)
	if !ok {
		return false, nil
	}
	u, err := NewRequestGuard(g.name, g.fn, c, g.provider).User()
	return u != nil, err
}

// Check reports whether a user is authenticated.
func (g *RequestGuard) Check() bool { return check(g) }

// Guest reports whether no user is authenticated.
func (g *RequestGuard) Guest() bool { return !g.Check() }

// ID returns the user's identifier.
func (g *RequestGuard) ID() any { return identifier(g) }

// Authenticate returns the user or an *AuthenticationError.
func (g *RequestGuard) Authenticate() (Authenticatable, error) { return authenticate(g) }

// SetUser sets the user.
func (g *RequestGuard) SetUser(u Authenticatable) error {
	g.user = u
	return nil
}
