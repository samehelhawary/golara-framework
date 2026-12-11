package client

import (
	"context"
	"sync/atomic"
)

type factoryKey struct{}

// contextFactories is set once any context carries a factory, so requests
// look in their context only after WithFactory was ever called.
var contextFactories atomic.Bool

// WithFactory returns a copy of ctx in which requests made through the
// default factory (the package functions, or Default()) use f instead.
// Tests use it to fake the HTTP client for one application without
// touching the process-wide default, so parallel tests do not interfere.
// Requests built on another factory are not affected.
func WithFactory(ctx context.Context, f *Factory) context.Context {
	contextFactories.Store(true)
	return context.WithValue(ctx, factoryKey{}, f)
}

// FactoryFrom returns the factory WithFactory put in ctx, or nil.
func FactoryFrom(ctx context.Context) *Factory {
	f, _ := ctx.Value(factoryKey{}).(*Factory)
	return f
}

// FakeContext returns a faking factory (see Factory.Fake) and a copy of ctx
// that uses it, for one test.
func FakeContext(ctx context.Context, rules ...any) (context.Context, *Factory) {
	f := NewFactory().Fake(rules...)
	return WithFactory(ctx, f), f
}

// factoryFor returns the factory p sends with under ctx.
func (p *PendingRequest) factoryFor(ctx context.Context) *Factory {
	if contextFactories.Load() && p.f == Default() {
		if f := FactoryFrom(ctx); f != nil {
			return f
		}
	}
	return p.f
}
