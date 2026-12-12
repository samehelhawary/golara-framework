// Package foundation provides the application object, its builder, the boot
// sequence and service providers. It is Golara's equivalent of the source
// framework's Foundation\Application and Configuration\ApplicationBuilder.
//
// An application is configured once and then booted:
//
//	app, err := foundation.Configure(foundation.UseBasePath(dir)).
//		WithProviders(&billing.Provider{}, &search.Provider{}).
//		WithConfig(func(r *config.Repository) error {
//			return r.Set("billing.currency", "EUR")
//		}).
//		WithExceptions(func(h *errors.Handler) {
//			errors.DontReport[*billing.DeclinedError](h)
//		}).
//		Create()
//
// Create runs the bootstrappers in a fixed order:
//
//  1. Load environment variables (.env, or .env.{APP_ENV} when it exists).
//  2. Load configuration: the "app" section from the environment, then the
//     WithConfig hooks.
//  3. Handle exceptions: build the logger and the *errors.Handler.
//  4. Register providers: the base bindings, the WithBindings hooks, then the
//     application's providers in order.
//  5. Boot providers in order, between the Booting and Booted callbacks.
//  6. Freeze the configuration and seal the container. Sealing builds every
//     non-lazy singleton, so a missing binding fails here, at boot, rather
//     than on the first request.
//
// After Create the application is read-only and safe for concurrent use.
// Boot once, serve forever: nothing is rebuilt per request.
//
// # Differences from the source framework
//
//   - Providers are values that implement Provider (and optionally Booter).
//     There is no autowiring; providers register explicit factories.
//   - Deferred providers are not loaded on demand. A DeferredProvider is
//     registered with the others, and the services it lists must be
//     registered with container.Lazy() so they are only built when first made.
//   - Providers cannot be registered after boot, because the container is
//     sealed. Register returns ErrBooted.
//   - The logger is the log package's Manager built from the "logging"
//     config section (stderr when it is missing). Builder.WithLogger
//     replaces it with any *slog.Logger.
//   - Defer runs work on a bounded worker pool after the response or command,
//     instead of after the PHP process has flushed its output.
package foundation
