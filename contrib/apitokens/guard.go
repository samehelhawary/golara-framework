package apitokens

import (
	"context"
	"net/url"

	"github.com/samehelhawary/golara-framework/auth"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/support/str"
)

// Driver is the name of the auth guard driver Register adds.
const Driver = "tokens"

// GuardName is the guard Provider adds to the auth configuration when it
// has none of that name, as the source framework adds its own guard.
const GuardName = "tokens"

// GuardOptions configures a Guard.
type GuardOptions struct {
	// OwnerType is the tokenable_type the guard accepts: tokens of other
	// owner types do not authenticate (the source's check that the
	// token's owner is a model of the guard's provider). The manager's
	// OwnerType when empty.
	OwnerType string
	// Auth is the auth manager whose session guards (Config.Guards)
	// authenticate stateful requests; nil turns the stateful mode off.
	Auth *auth.Manager
}

// Guard authenticates a request with the personal access token of its
// "Authorization: Bearer" header, or, for a request from a stateful
// domain that has a session, with the session guards. Build it with the
// "tokens" driver, or NewGuard.
type Guard struct {
	name     string
	provider auth.UserProvider
	c        *http.Ctx
	tokens   *Manager
	opts     GuardOptions

	user     auth.Authenticatable
	token    HasAbilities
	resolved bool
}

var _ auth.Guard = (*Guard)(nil)

// NewGuard returns a token guard named name for the request c, which
// resolves token owners with provider.
func NewGuard(name string, provider auth.UserProvider, c *http.Ctx, tokens *Manager, opts GuardOptions) *Guard {
	if opts.OwnerType == "" {
		opts.OwnerType = tokens.cfg.ownerType()
	}
	return &Guard{name: name, provider: provider, c: c, tokens: tokens, opts: opts}
}

// Register adds the "tokens" guard driver to am, storing tokens with
// tokens. A guard of the driver takes the options "provider" (the user
// provider; the default guard's when empty) and "type" (GuardOptions
// OwnerType).
func Register(am *auth.Manager, tokens *Manager) {
	am.Extend(Driver, func(c *http.Ctx, name string, cfg map[string]any) (auth.Guard, error) {
		provider, _ := cfg["provider"].(string)
		if provider == "" {
			provider, _ = am.Config().Guards[am.Config().DefaultGuard]["provider"].(string)
		}
		p, err := am.CreateUserProvider(provider)
		if err != nil {
			return nil, err
		}
		typ, _ := cfg["type"].(string)
		return NewGuard(name, p, c, tokens, GuardOptions{OwnerType: typ, Auth: am}), nil
	})
}

// Name returns the guard's name.
func (g *Guard) Name() string { return g.name }

// User returns the authenticated user, resolved once per request: the
// user of a stateful session guard, else the owner of the request's
// valid bearer token.
func (g *Guard) User() (auth.Authenticatable, error) {
	if g.resolved {
		return g.user, nil
	}
	if g.c == nil {
		return nil, nil
	}
	if u, err := g.statefulUser(); err != nil || u != nil {
		if u != nil {
			g.set(u, TransientToken{})
		}
		return u, err
	}
	tok, err := g.tokens.Find(g.c, g.c.BearerToken())
	if err != nil {
		return nil, err
	}
	if tok == nil || !g.tokens.Valid(g.c, tok) || tok.TokenableType != g.opts.OwnerType || g.provider == nil {
		g.resolved = true
		return nil, nil
	}
	u, err := g.provider.RetrieveByID(g.c, tok.TokenableID)
	if err != nil {
		return nil, err
	}
	if u == nil {
		g.resolved = true
		return nil, nil
	}
	g.set(u, tok)
	if !g.tokens.cfg.SkipLastUsed {
		m := g.tokens
		g.c.AfterResponse(func(c *http.Ctx) {
			ctx := context.WithoutCancel(c)
			if err := m.TouchLastUsed(ctx, tok); err != nil {
				m.reportError(ctx, err)
			}
		})
	}
	return u, nil
}

func (g *Guard) set(u auth.Authenticatable, tok HasAbilities) {
	g.user, g.token, g.resolved = u, tok, true
	g.c.Set(currentKey{}, tok)
}

// statefulUser returns the user of the first stateful guard with one,
// for a request from a stateful domain that has a session.
func (g *Guard) statefulUser() (auth.Authenticatable, error) {
	if g.opts.Auth == nil || g.c.Session() == nil || !g.tokens.IsFrontendRequest(g.c) {
		return nil, nil
	}
	for _, name := range g.tokens.cfg.guards() {
		if name == g.name {
			continue
		}
		sg, err := g.opts.Auth.Guard(g.c, name)
		if err != nil {
			return nil, err
		}
		u, err := sg.User()
		if err != nil || u != nil {
			return u, err
		}
	}
	return nil, nil
}

// IsFrontendRequest reports whether the request comes from one of the
// stateful domains, by the host of its Referer or else Origin header: the
// source framework's fromFrontend.
func (m *Manager) IsFrontendRequest(c *http.Ctx) bool {
	if len(m.cfg.Stateful) == 0 {
		return false
	}
	ref := c.Header("Referer")
	if ref == "" {
		ref = c.Header("Origin")
	}
	if ref == "" {
		return false
	}
	u, err := url.Parse(ref)
	if err != nil || u.Host == "" {
		return false
	}
	return str.IsAny(u.Host, m.cfg.Stateful...)
}

// Token returns the token that authenticated the user, or nil.
func (g *Guard) Token() HasAbilities {
	if _, err := g.User(); err != nil {
		return nil
	}
	return g.token
}

// Check reports whether a user is authenticated.
func (g *Guard) Check() bool {
	u, err := g.User()
	return err == nil && u != nil
}

// Guest reports whether no user is authenticated.
func (g *Guard) Guest() bool { return !g.Check() }

// ID returns the user's identifier, or nil.
func (g *Guard) ID() any {
	u, err := g.User()
	if err != nil || u == nil {
		return nil
	}
	return u.AuthIdentifier()
}

// Authenticate returns the user, or an *auth.AuthenticationError.
func (g *Guard) Authenticate() (auth.Authenticatable, error) {
	u, err := g.User()
	if err != nil {
		return nil, err
	}
	if u == nil {
		return nil, &auth.AuthenticationError{Guards: []string{g.name}}
	}
	return u, nil
}

// Validate reports whether the "token" credential is a valid token of
// an existing user.
func (g *Guard) Validate(credentials auth.Credentials) (bool, error) {
	plain, _ := credentials["token"].(string)
	if plain == "" || g.provider == nil {
		return false, nil
	}
	ctx := context.Background()
	if g.c != nil {
		ctx = g.c
	}
	tok, err := g.tokens.Find(ctx, plain)
	if err != nil || tok == nil || !g.tokens.Valid(ctx, tok) || tok.TokenableType != g.opts.OwnerType {
		return false, err
	}
	u, err := g.provider.RetrieveByID(ctx, tok.TokenableID)
	return u != nil, err
}

// HasUser reports whether the guard holds a user, without resolving one.
func (g *Guard) HasUser() bool { return g.user != nil }

// SetUser sets the user for the rest of the request (as tests acting as
// a user do); the token stays the one already resolved, if any.
func (g *Guard) SetUser(u auth.Authenticatable) error {
	g.user, g.resolved = u, true
	return nil
}

// ForgetUser drops the resolved user and token.
func (g *Guard) ForgetUser() {
	g.user, g.token, g.resolved = nil, nil, false
}

// Provider returns the user provider.
func (g *Guard) Provider() auth.UserProvider { return g.provider }

// SetProvider replaces the user provider.
func (g *Guard) SetProvider(p auth.UserProvider) { g.provider = p }
