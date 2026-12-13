package apitokens

import (
	"context"

	"github.com/samehelhawary/golara-framework/auth"
	"github.com/samehelhawary/golara-framework/http"
)

// currentKey stores the request's token on its *http.Ctx.
type currentKey struct{}

// actingKey carries the token ActingAs gives a test's requests.
type actingKey struct{}

// CurrentToken returns the token that authenticated the request: a
// *Token for a bearer token, TransientToken for a stateful session
// request, or the token of ActingAs in tests. ok is false when the
// request was not authenticated by the token guard. When the guard has
// not run yet, CurrentToken resolves the user of the request's default
// guard first (the route's "auth:tokens" middleware makes it the
// default).
func CurrentToken(c *http.Ctx) (HasAbilities, bool) {
	return currentToken(c, auth.Default())
}

func currentToken(c *http.Ctx, am *auth.Manager) (HasAbilities, bool) {
	if c == nil {
		return nil, false
	}
	if t, ok := lookupToken(c); ok {
		return t, true
	}
	if am != nil {
		if u, err := am.User(c); err == nil && u != nil {
			return lookupToken(c)
		}
	}
	return nil, false
}

func lookupToken(c *http.Ctx) (HasAbilities, bool) {
	if v, ok := c.Get(currentKey{}); ok {
		if t, ok := v.(HasAbilities); ok && t != nil {
			return t, true
		}
	}
	if t, ok := c.Context().Value(actingKey{}).(HasAbilities); ok && t != nil {
		return t, true
	}
	return nil, false
}

// TokenCan reports whether the request's token has the ability; false
// when the request has no token.
func TokenCan(c *http.Ctx, ability string) bool {
	t, ok := CurrentToken(c)
	return ok && t.Can(ability)
}

// RevokeCurrentToken deletes the stored token that authenticated the
// request, as a "log out" endpoint does. A request authenticated without
// a stored token (stateful or ActingAs) has nothing to revoke: ok is
// false.
func RevokeCurrentToken(c *http.Ctx) (ok bool, err error) {
	t, found := CurrentToken(c)
	tok, stored := t.(*Token)
	if !found || !stored || tok.ID == 0 {
		return false, nil
	}
	return Revoke(c, tok.ID)
}

// ActingAs returns a request context decorator that authenticates each
// request as user on the "tokens" guard, with a token of the given
// abilities (none when empty; "*" for all): the source framework's
// actingAs of its token package. Give it to the test client:
//
//	app.WithContext(apitokens.ActingAs(user, "posts:read"))
//
// The token is not stored; CurrentToken returns it as a *Token with ID 0.
func ActingAs(user auth.Authenticatable, abilities ...string) func(ctx context.Context) context.Context {
	return ActingAsOn(GuardName, user, abilities...)
}

// ActingAsOn is ActingAs on the named guard.
func ActingAsOn(guard string, user auth.Authenticatable, abilities ...string) func(ctx context.Context) context.Context {
	tok := &Token{Name: "testing", Abilities: append([]string{}, abilities...)}
	return func(ctx context.Context) context.Context {
		ctx = auth.WithActingAs(ctx, user, guard)
		return context.WithValue(ctx, actingKey{}, HasAbilities(tok))
	}
}
