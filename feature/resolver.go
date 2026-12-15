package feature

import (
	"context"
	"errors"
	"math/rand/v2"
)

// Resolver decides a feature's value for a scope the first time it is
// checked; the value is then stored, so the scope keeps it. A value is
// active unless it is false or nil, and is stored as JSON: a bool, a
// string ("variant-b"), a number or a map.
//
// Func, Unscoped, Static and Lottery make resolvers.
type Resolver func(ctx context.Context, scope any) (any, error)

// errSkip is a resolver's answer for a scope it does not take: the
// feature is inactive for it, and nothing is stored.
var errSkip = errors.New("feature: the resolver does not take this scope")

// Func adapts a typed resolver:
//
//	m.Define("new-dashboard", feature.Func(func(ctx context.Context, u *models.User) bool {
//		return u.IsAdmin
//	}))
//
// It is called with the scope as an S. A scope of another type, and no
// scope at all (a guest), make the feature inactive without calling fn,
// and are not stored. A user the auth services wrap is matched by its
// model.
func Func[S, V any](fn func(ctx context.Context, scope S) V) Resolver {
	return FuncErr(func(ctx context.Context, s S) (V, error) { return fn(ctx, s), nil })
}

// FuncErr is Func for a resolver that can fail, such as one that reads
// the database. An error is not stored: the next check resolves again.
func FuncErr[S, V any](fn func(ctx context.Context, scope S) (V, error)) Resolver {
	return func(ctx context.Context, scope any) (any, error) {
		s, ok := asScope[S](scope)
		if !ok {
			return nil, errSkip
		}
		return fn(ctx, s)
	}
}

// Unscoped adapts a resolver that does not look at the scope; it is
// still called, and its value stored, once per scope, guests included:
//
//	m.Define("purchase-button", feature.Unscoped(func(ctx context.Context) string {
//		return []string{"blue", "green"}[rand.IntN(2)]
//	}))
func Unscoped[V any](fn func(ctx context.Context) V) Resolver {
	return func(ctx context.Context, _ any) (any, error) { return fn(ctx), nil }
}

// Static resolves every scope to v: a feature on (true) or off (false)
// for everyone until Activate or Deactivate changes a scope.
func Static(v any) Resolver {
	return func(context.Context, any) (any, error) { return v, nil }
}

// Lottery activates the feature for about odds in outOf scopes, a
// gradual rollout: Lottery(1, 10) is about 10% of users. Each scope
// keeps the outcome of its first draw.
func Lottery(odds, outOf int) Resolver {
	return func(context.Context, any) (any, error) {
		if outOf <= 0 {
			return false, nil
		}
		return rand.IntN(outOf) < odds, nil //nolint:gosec // a rollout draw, not a secret
	}
}

func asScope[S any](scope any) (S, bool) {
	var zero S
	if isNil(scope) {
		return zero, false
	}
	if s, ok := scope.(S); ok {
		return s, true
	}
	if w, ok := scope.(interface{ AuthModel() any }); ok {
		s, ok := w.AuthModel().(S)
		return s, ok
	}
	return zero, false
}
