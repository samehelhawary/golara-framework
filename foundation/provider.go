package foundation

import (
	"context"
	"fmt"

	"github.com/samehelhawary/golara-framework/container"
)

// Provider registers services into the application, the equivalent of the
// source framework's service provider. Register runs before any provider is
// booted, so it must only register bindings, not resolve them. ctx is the
// context the application is created with (Builder.CreateContext).
type Provider interface {
	Register(ctx context.Context, app *App) error
}

// Booter is implemented by providers that need a boot step. Boot runs after
// every provider has registered, in registration order, so it may resolve
// services registered by other providers.
type Booter interface {
	Boot(ctx context.Context, app *App) error
}

// DeferredProvider is implemented by providers whose services are only
// needed on demand. Provides lists the keys it registers (container.KeyOf).
//
// Unlike the source framework, a deferred provider is not loaded on first
// use: Register still runs at boot, which is cheap because registration only
// stores factories. What is deferred is construction: Create checks that
// every listed key is bound, and the provider should register its singletons
// with container.Lazy() so they are built on first Make rather than at Seal.
type DeferredProvider interface {
	Provider
	Provides() []container.Key
}

// ProviderFunc adapts a function to the Provider interface.
type ProviderFunc func(ctx context.Context, app *App) error

// Register calls f(ctx, app).
func (f ProviderFunc) Register(ctx context.Context, app *App) error { return f(ctx, app) }

// Register registers a provider and calls its Register method. A provider
// whose type is already registered is skipped, as in the source framework.
// Register is meant for providers that register other providers, passing on
// their ctx; it returns ErrBooted after Create has finished.
func (a *App) Register(ctx context.Context, p Provider) error {
	if a.isBooted.Load() {
		return ErrBooted
	}
	name := providerName(p)
	if a.registered[name] {
		return nil
	}
	a.registered[name] = true
	a.providers = append(a.providers, p)
	if err := p.Register(ctx, a); err != nil {
		return fmt.Errorf("foundation: register %s: %w", name, err)
	}
	return nil
}

// Providers returns the registered providers in registration order.
func (a *App) Providers() []Provider {
	return append([]Provider(nil), a.providers...)
}

// ProviderIsLoaded reports whether a provider of the same type as p is
// registered.
func (a *App) ProviderIsLoaded(p Provider) bool { return a.registered[providerName(p)] }

// providerName identifies a provider by its dynamic type. ProviderFunc
// values are all the same type, so each one is identified by its address.
func providerName(p Provider) string {
	if f, ok := p.(ProviderFunc); ok {
		return fmt.Sprintf("ProviderFunc@%p", f)
	}
	return fmt.Sprintf("%T", p)
}

// Booting registers a callback that runs before providers are booted. It is
// meant to be called from a provider's Register method, and returns
// ErrBooted once the application has booted, when fn could no longer run.
func (a *App) Booting(fn func(app *App) error) error {
	if a.isBooted.Load() {
		return ErrBooted
	}
	a.booting = append(a.booting, fn)
	return nil
}

// Booted registers a callback that runs after all providers are booted. When
// the application has already booted, fn runs immediately, as in the source
// framework.
func (a *App) Booted(fn func(app *App) error) error {
	if a.isBooted.Load() {
		return fn(a)
	}
	a.booted = append(a.booted, fn)
	return nil
}

func (a *App) boot(ctx context.Context) error {
	for _, fn := range a.booting {
		if err := fn(a); err != nil {
			return fmt.Errorf("foundation: booting callback: %w", err)
		}
	}
	// Providers registered during boot are appended to a.providers, so the
	// loop reads the length on every iteration.
	for i := 0; i < len(a.providers); i++ {
		p := a.providers[i]
		if b, ok := p.(Booter); ok {
			if err := b.Boot(ctx, a); err != nil {
				return fmt.Errorf("foundation: boot %s: %w", providerName(p), err)
			}
		}
	}
	return nil
}

func (a *App) runBooted() error {
	for _, fn := range a.booted {
		if err := fn(a); err != nil {
			return fmt.Errorf("foundation: booted callback: %w", err)
		}
	}
	a.booted = nil
	return nil
}

func (a *App) checkDeferred() error {
	for _, p := range a.providers {
		dp, ok := p.(DeferredProvider)
		if !ok {
			continue
		}
		for _, k := range dp.Provides() {
			if !a.container.Bound(k) {
				return fmt.Errorf("foundation: deferred provider %s lists %s but did not bind it: %w",
					providerName(p), k, container.ErrNotBound)
			}
		}
	}
	return nil
}
