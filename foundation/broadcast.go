package foundation

import (
	"github.com/samehelhawary/golara-framework/broadcast"
	"github.com/samehelhawary/golara-framework/config/env"
	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/database/strata"
)

// Broadcast returns the broadcast manager built from the "broadcasting"
// configuration. It is the broadcast package default, and the events
// dispatcher broadcasts ShouldBroadcast events through it.
func (a *App) Broadcast() *broadcast.Manager { return a.broadcast }

// defaultBroadcastingConfig is the source framework's
// config/broadcasting.php, plus a "redis" connection (the source's
// skeleton dropped it, its driver remains) and a "mercure" connection.
func defaultBroadcastingConfig(e *env.Env) map[string]any {
	scheme := func(key string) string { return e.String(key, "https") }
	pusherHost := e.String("PUSHER_HOST", "")
	if pusherHost == "" {
		pusherHost = "api-" + e.String("PUSHER_APP_CLUSTER", "mt1") + ".pusher.com"
	}
	return map[string]any{
		"default": e.String("BROADCAST_CONNECTION", "null"),
		"connections": map[string]any{
			"reverb": map[string]any{
				"driver": "reverb",
				"key":    e.String("REVERB_APP_KEY", ""),
				"secret": e.String("REVERB_APP_SECRET", ""),
				"app_id": e.String("REVERB_APP_ID", ""),
				"options": map[string]any{
					"host":   e.String("REVERB_HOST", ""),
					"port":   e.Int("REVERB_PORT", 443),
					"scheme": scheme("REVERB_SCHEME"),
					"useTLS": scheme("REVERB_SCHEME") == "https",
				},
				"client_options": map[string]any{},
			},
			"pusher": map[string]any{
				"driver": "pusher",
				"key":    e.String("PUSHER_APP_KEY", ""),
				"secret": e.String("PUSHER_APP_SECRET", ""),
				"app_id": e.String("PUSHER_APP_ID", ""),
				"options": map[string]any{
					"cluster":   e.String("PUSHER_APP_CLUSTER", ""),
					"host":      pusherHost,
					"port":      e.Int("PUSHER_PORT", 443),
					"scheme":    scheme("PUSHER_SCHEME"),
					"encrypted": true,
					"useTLS":    scheme("PUSHER_SCHEME") == "https",
				},
				"client_options": map[string]any{},
			},
			"ably": map[string]any{
				"driver": "ably",
				"key":    e.String("ABLY_KEY", ""),
			},
			// A Go addition: a Mercure hub (contrib/mercure).
			"mercure": map[string]any{
				"driver":                "mercure",
				"url":                   e.String("MERCURE_URL", ""),
				"public_url":            e.String("MERCURE_PUBLIC_URL", ""),
				"jwt":                   e.String("MERCURE_JWT", ""),
				"jwt_secret":            e.String("MERCURE_JWT_SECRET", ""),
				"subscriber_jwt_secret": e.String("MERCURE_SUBSCRIBER_JWT_SECRET", ""),
				"topic_prefix":          e.String("MERCURE_TOPIC_PREFIX", ""),
			},
			"redis": map[string]any{
				"driver":     "redis",
				"connection": e.String("BROADCAST_REDIS_CONNECTION", "default"),
			},
			"log":  map[string]any{"driver": "log"},
			"null": map[string]any{"driver": "null"},
		},
	}
}

// registerBroadcasting builds the broadcast manager: channel parameters
// bind through the router's bindings, users come from the auth guards,
// the events dispatcher hands ShouldBroadcast events to it, and Strata
// hands it the events of models that broadcast.
func (a *App) registerBroadcasting() {
	m := broadcast.NewManager(broadcast.ConfigFromRepository(a.config),
		broadcast.WithRedis(a.redis),
		broadcast.WithLogger(a.logger),
		broadcast.WithReporter(a.handler.Report),
	)
	m.Channels().SetBinder(a.router)
	a.broadcast = m
	container.Instance(a.container, m)
	broadcast.Install(a.events, m)
	// Models that implement strata.BroadcastsEvents broadcast through
	// the manager of their context; the function is the same for every
	// application, so installing it again changes nothing.
	strata.SetModelBroadcaster(broadcastModelEvent)
}

// WithBroadcasting registers the broadcasting authorization routes
// (GET and POST /broadcasting/auth, "web" middleware unless opts say
// otherwise) and the channel authorization callbacks, the source
// framework's withBroadcasting with its routes/channels.php:
//
//	foundation.Configure(...).WithBroadcasting(func(m *broadcast.Manager) {
//		m.Channel("orders.{order}", func(ctx context.Context, user any, p broadcast.Params) (any, error) {
//			...
//		})
//	})
func (b *Builder) WithBroadcasting(channels func(m *broadcast.Manager), opts ...broadcast.RouteOption) *Builder {
	return b.Booting(func(a *App) error {
		a.broadcast.Routes(a.router, opts...)
		if channels != nil {
			channels(a.broadcast)
		}
		return nil
	})
}
