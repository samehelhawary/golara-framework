package apitokens

import (
	stdhttp "net/http"
	"slices"

	"github.com/samehelhawary/golara-framework/auth"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
)

// MiddlewareAbilities and MiddlewareAbility are the aliases Provider
// registers for CheckAbilities and CheckForAnyAbility.
const (
	MiddlewareAbilities = "abilities"
	MiddlewareAbility   = "ability"
)

// MissingAbilityError is returned when the request's token lacks the
// abilities a route needs: the source framework's missing ability
// exception. It renders as 403.
type MissingAbilityError struct {
	// Abilities are the abilities the route asked for.
	Abilities []string
}

func (e *MissingAbilityError) Error() string { return "Invalid ability provided." }

// StatusCode returns 403.
func (e *MissingAbilityError) StatusCode() int { return stdhttp.StatusForbidden }

// ShouldntReport keeps the error out of the logs.
func (e *MissingAbilityError) ShouldntReport() {}

// CheckAbilities is the "abilities" middleware alias: the request's token
// must have every ability of its parameters ("abilities:posts:read,posts:write").
// A request without a user or a token fails with *auth.AuthenticationError
// (401), one whose token lacks an ability with *MissingAbilityError (403).
func CheckAbilities(am *auth.Manager) routing.MiddlewareFactory {
	return abilities(am, true)
}

// CheckForAnyAbility is the "ability" middleware alias: the request's
// token must have at least one ability of its parameters.
func CheckForAnyAbility(am *auth.Manager) routing.MiddlewareFactory {
	return abilities(am, false)
}

func abilities(am *auth.Manager, all bool) routing.MiddlewareFactory {
	return func(params []string) http.Middleware {
		need := slices.Clone(params)
		return func(next http.Handler) http.Handler {
			return func(c *http.Ctx) error {
				u, err := am.User(c)
				if err != nil {
					return err
				}
				tok, ok := currentToken(c, am)
				if u == nil || !ok {
					return &auth.AuthenticationError{Guards: []string{am.DefaultGuard(c)}}
				}
				if !allowed(tok, need, all) {
					return &MissingAbilityError{Abilities: need}
				}
				return next(c)
			}
		}
	}
}

func allowed(tok HasAbilities, need []string, all bool) bool {
	if len(need) == 0 {
		return true
	}
	for _, a := range need {
		if tok.Can(a) != all {
			return !all
		}
	}
	return all
}
