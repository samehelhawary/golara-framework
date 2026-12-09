// Package container is Golara's dependency-injection container: singleton,
// scoped and transient bindings, instances, aliases, extenders, tags,
// resolving callbacks and contextual binding, with a seal step that freezes
// the container and validates it at boot.
//
// It is the runtime half of ADR-0002. The other half, generated wiring from
// `golara gen di`, arrives in Phase 8 and builds the same graph as plain Go
// with no lookups at all.
//
// # Usage
//
//	c := container.New()
//
//	container.Singleton(c, func(r container.Resolver) (*RedisStore, error) {
//		cfg, err := container.Make[*config.Repository](r)
//		if err != nil {
//			return nil, err
//		}
//		return NewRedisStore(cfg)
//	})
//	container.Alias[cache.Store, *RedisStore](c)  // expose it under an interface
//	container.Scoped(c, newRequestLogger)          // one per request
//	container.Bind(c, newReportBuilder)            // new on every Make
//
//	if err := c.Seal(); err != nil { // builds the singletons, fails fast
//		log.Fatal(err)
//	}
//
//	store := container.MustMake[cache.Store](c)
//
//	// Per request:
//	scope := c.NewScope()
//	defer scope.Close()
//	ctx = container.WithScope(ctx, scope)
//	logger, err := container.Make[*RequestLogger](container.FromContext(ctx))
//
// # Differences from the source framework
//
//   - Services are keyed by Go type, not by a class-name string. Several
//     services of one type are told apart with the Named option and
//     MakeNamed. Keys are built without reflection, so there is no
//     autowiring: every service has an explicit factory. Struct-tag
//     injection comes with code generation in Phase 8.
//   - The API is made of generic functions (Bind, Singleton, Make, ...),
//     because Go methods cannot take type parameters.
//   - Factories return an error, and every failure is returned as a value
//     wrapping ErrNotBound, ErrCycle, ErrNoScope, ErrScopeClosed or the
//     factory's own error, with the resolution path in the message.
//   - when()->needs()->give() becomes When[Consumer, Need]. The consumer's
//     factory opts in by resolving through For[Consumer](r); see For.
//   - Seal freezes the container. After it, registering panics (wrapping
//     ErrSealed) and lookups are lock-free: resolving a built singleton
//     costs about 30 ns and allocates nothing. Seal also builds every
//     singleton not marked Lazy, so a broken dependency fails at boot.
//   - Scoped services live in a Scope, which is carried in the
//     context.Context rather than reset on the container. Scope.Close
//     closes the scoped instances that implement io.Closer. A singleton is
//     built outside any scope, so it cannot capture a scoped service.
//   - OnResolved[T] matches by Go type assignability, so a callback for an
//     interface runs for every implementation, as with the source
//     framework's resolving(Interface::class).
//   - Method injection (call), rebinding callbacks, parameter overrides
//     (makeWith), ArrayAccess, attributes and environment-based
//     BindWhen are not provided; see docs/parity/container.md.
//
// # Concurrency
//
// Resolution is safe for concurrent use. A singleton or scoped service is
// built exactly once, even when many goroutines request it at the same
// time. Cycles are detected along each resolution path. A factory must not
// hand its Resolver to another goroutine and wait for it to build a service
// that is itself waiting on the factory.
package container
