// Package config adjusts the application's configuration: the source
// framework's config/*.php files.
//
// Golara builds every configuration section (app, auth, cache, database,
// filesystems, mail, queue, session, …) from the environment (.env) with
// the source framework's defaults, so most applications only edit .env.
// Configure runs after that, before the services are built: set the
// values .env cannot express here.
package config

import (
	"github.com/samehelhawary/golara-framework/config"
)

// Configure sets application-specific configuration values.
func Configure(r *config.Repository) error {
	// config/auth.php: the "web" session guard signs in models.User
	// (registered in AppServiceProvider) through the "users" provider;
	// password reset tokens live in password_reset_tokens for 60
	// minutes, and a new one can be requested every 60 seconds.
	return r.Set("auth", map[string]any{
		"defaults": map[string]any{"guard": "web", "passwords": "users"},
		"guards": map[string]any{
			"web": map[string]any{"driver": "session", "provider": "users"},
		},
		"providers": map[string]any{
			"users": map[string]any{"driver": "strata", "model": "User"},
		},
		"passwords": map[string]any{
			"users": map[string]any{"provider": "users", "table": "password_reset_tokens", "expire": 60, "throttle": 60},
		},
		"password_timeout": 10800,
	})
}
