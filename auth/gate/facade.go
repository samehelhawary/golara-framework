package gate

import (
	"context"
	"sync/atomic"
)

type gateKey struct{}

var def atomic.Pointer[Gate]

func init() { def.Store(New()) }

// SetDefault makes g the default gate of the package functions; the application
// sets it at boot. It is process-wide: not for parallel tests.
func SetDefault(g *Gate) {
	if g == nil {
		g = New()
	}
	def.Store(g)
}

// Use is SetDefault.
//
// Deprecated: use SetDefault, as in log/slog. Use will be removed in 1.0.
func Use(g *Gate) { SetDefault(g) }

// Default returns the default gate.
func Default() *Gate { return def.Load() }

// WithGate returns ctx carrying g for the package functions.
func WithGate(ctx context.Context, g *Gate) context.Context {
	return context.WithValue(ctx, gateKey{}, g)
}

// From returns the gate in ctx, else the default one.
func From(ctx context.Context) *Gate {
	if g, ok := FromContext(ctx); ok {
		return g
	}
	return Default()
}

// FromContext returns the gate WithGate put in ctx.
func FromContext(ctx context.Context) (*Gate, bool) {
	if ctx == nil {
		return nil, false
	}
	g, ok := ctx.Value(gateKey{}).(*Gate)
	return g, ok && g != nil
}

// Define defines an ability on the default gate.
func Define(name string, fn Callback, opts ...Option) *Gate {
	return Default().Define(name, fn, opts...)
}

// Allows reports whether the current user has ability, on the gate of ctx.
func Allows(ctx context.Context, ability string, args ...any) bool {
	return From(ctx).Allows(ctx, ability, args...)
}

// Denies reports whether the current user lacks ability, on the gate of
// ctx.
func Denies(ctx context.Context, ability string, args ...any) bool {
	return From(ctx).Denies(ctx, ability, args...)
}

// Check reports whether the current user has every one of abilities, on
// the gate of ctx.
func Check(ctx context.Context, abilities []string, args ...any) bool {
	return From(ctx).Check(ctx, abilities, args...)
}

// Any reports whether the current user has any of abilities, on the gate
// of ctx.
func Any(ctx context.Context, abilities []string, args ...any) bool {
	return From(ctx).Any(ctx, abilities, args...)
}

// None reports whether the current user has none of abilities, on the
// gate of ctx.
func None(ctx context.Context, abilities []string, args ...any) bool {
	return From(ctx).None(ctx, abilities, args...)
}

// Inspect returns the response for ability, on the gate of ctx.
func Inspect(ctx context.Context, ability string, args ...any) (Response, error) {
	return From(ctx).Inspect(ctx, ability, args...)
}

// Authorize returns an *AuthorizationError when the current user lacks
// ability, on the gate of ctx. A handler returns it as is:
//
//	if err := gate.Authorize(c, "update", post); err != nil {
//		return err // 403, or the response's status
//	}
func Authorize(ctx context.Context, ability string, args ...any) error {
	return From(ctx).Authorize(ctx, ability, args...)
}
