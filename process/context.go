package process

import (
	"context"
	"sync/atomic"
)

type factoryKey struct{}

// contextFactories is set once any context carries a factory, so runs
// look in their context only after WithFactory was ever called.
var contextFactories atomic.Bool

// WithFactory returns a copy of ctx in which processes built on the
// default factory (the package functions, or Default()) run through f
// instead. Tests use it to fake processes for one application without
// touching the process-wide default, so parallel tests do not interfere.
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

// factoryFor returns the factory p runs with under ctx.
func (p *Pending) factoryFor(ctx context.Context) *Factory {
	f := p.factory
	def := Default()
	if f == nil {
		f = def
	}
	if contextFactories.Load() && f == def {
		if cf := FactoryFrom(ctx); cf != nil {
			return cf
		}
	}
	return f
}
