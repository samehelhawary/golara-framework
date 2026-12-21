package foundation

import (
	"fmt"

	"github.com/samehelhawary/golara-framework/config/env"
	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/strata"
	"github.com/samehelhawary/golara-framework/session/dbsession"
	"github.com/samehelhawary/golara-framework/validation"
	"github.com/samehelhawary/golara-framework/validation/dbrule"
)

// DB returns the database manager built from the "database" configuration.
// Connections open lazily on first use.
func (a *App) DB() *database.Manager { return a.db }

// defaultDatabaseConfig is the source framework's config/database.php.
func defaultDatabaseConfig(e *env.Env, a *App) map[string]any {
	server := func(driver, port, charset, collation string) map[string]any {
		return map[string]any{
			"driver":    driver,
			"url":       e.String("DB_URL", ""),
			"host":      e.String("DB_HOST", "127.0.0.1"),
			"port":      e.String("DB_PORT", port),
			"database":  e.String("DB_DATABASE", "golara"),
			"username":  e.String("DB_USERNAME", "root"),
			"password":  e.String("DB_PASSWORD", ""),
			"charset":   e.String("DB_CHARSET", charset),
			"collation": e.String("DB_COLLATION", collation),
			"prefix":    "",
			// Keep binding values out of query error messages (and logs).
			"redact_bindings": e.Bool("DB_REDACT_BINDINGS", false),
			// The connection pool; 0 is the default (database.DefaultMaxOpen).
			"max_open": e.Int("DB_MAX_OPEN", 0),
			"max_idle": e.Int("DB_MAX_IDLE", 0),
		}
	}
	mysql := server("mysql", "3306", "utf8mb4", "utf8mb4_unicode_ci")
	mysql["unix_socket"] = e.String("DB_SOCKET", "")
	mysql["prefix_indexes"] = true
	mysql["strict"] = true
	mysql["engine"] = nil
	mariadb := server("mariadb", "3306", "utf8mb4", "utf8mb4_unicode_ci")
	mariadb["unix_socket"] = e.String("DB_SOCKET", "")
	mariadb["prefix_indexes"] = true
	mariadb["strict"] = true
	mariadb["engine"] = nil
	pgsql := server("pgsql", "5432", "utf8", "")
	delete(pgsql, "collation")
	pgsql["username"] = e.String("DB_USERNAME", "root")
	pgsql["prefix_indexes"] = true
	pgsql["search_path"] = "public"
	pgsql["sslmode"] = e.String("DB_SSLMODE", "prefer")
	sqlsrv := server("sqlsrv", "1433", "utf8", "")
	delete(sqlsrv, "collation")
	sqlsrv["host"] = e.String("DB_HOST", "localhost")
	sqlsrv["prefix_indexes"] = true
	return map[string]any{
		"default": e.String("DB_CONNECTION", "sqlite"),
		"connections": map[string]any{
			"sqlite": map[string]any{
				"driver":                  "sqlite",
				"url":                     e.String("DB_URL", ""),
				"database":                e.String("DB_DATABASE", a.DatabasePath("database.sqlite")),
				"prefix":                  "",
				"foreign_key_constraints": e.Bool("DB_FOREIGN_KEYS", true),
				"busy_timeout":            nil,
				"journal_mode":            nil,
				"synchronous":             nil,
				"transaction_mode":        "DEFERRED",
				"redact_bindings":         e.Bool("DB_REDACT_BINDINGS", false),
				"max_open":                e.Int("DB_MAX_OPEN", 0),
				"max_idle":                e.Int("DB_MAX_IDLE", 0),
			},
			"mysql":   mysql,
			"mariadb": mariadb,
			"pgsql":   pgsql,
			"sqlsrv":  sqlsrv,
		},
		"migrations": map[string]any{
			"table":                  "migrations",
			"update_date_on_publish": true,
		},
		"redis": defaultRedisConfig(e),
	}
}

// registerDatabase builds the database manager from the configuration and
// installs it as the package default used by database.Conn. Connections
// open lazily, so a misconfigured connection fails when it is first used.
func (a *App) registerDatabase() error {
	cfg, err := database.ConfigFromRepository(a.config)
	if err != nil {
		return fmt.Errorf("foundation: database: %w", err)
	}
	a.db = database.NewManager(cfg)
	for _, c := range cfg.Connections {
		if c.Sticky {
			// Requests get a sticky scope only when a connection uses it,
			// so apps without read replicas pay nothing per request.
			a.stickyDB = true
		}
	}
	database.SetDefault(a.db)
	container.Instance(a.container, a.db)
	// The exists and unique validation rules count records through the
	// database, and SESSION_DRIVER=database stores sessions in it.
	validation.SetPresenceVerifier(dbrule.NewVerifier(a.db))
	if a.sessions != nil {
		dbsession.Register(a.sessions, a.db, dbsession.WithUserResolver(a.sessionUserID))
	}
	// Encrypted model casts use the application encrypter (the source
	// framework's Model::encryptUsing); without APP_KEY it is nil and they
	// return strata.ErrNoEncrypter.
	strata.SetEncrypter(a.encrypter)
	// Model timestamps and the times of loaded models are in the
	// application timezone (config app.timezone).
	strata.SetLocation(a.clock.Now().Location())
	return nil
}
