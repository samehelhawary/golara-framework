package strata

import (
	"os"
	"testing"

	"github.com/samehelhawary/golara-framework/database"
)

// Source: EloquentEagerLoadingLimitTest on PostgreSQL, MySQL 8 and
// MariaDB (window functions).
func TestIntegrationEagerLoadLimits(t *testing.T) {
	for _, driver := range []string{"pgsql", "mysql", "mariadb"} {
		t.Run(driver, func(t *testing.T) {
			var conn *database.Connection
			if driver == "mariadb" {
				conn = mariaDBManager(t)
			} else {
				conn = integrationManager(t, driver)
			}
			runEagerLimits(t, conn)
		})
	}
}

// mariaDBManager installs the docker compose MariaDB as the default
// connection.
func mariaDBManager(t *testing.T) *database.Connection {
	t.Helper()
	if os.Getenv("GOLARA_DB_INTEGRATION") == "" {
		t.Skip("set GOLARA_DB_INTEGRATION=1 to run against docker compose")
	}
	url := "mysql://root@127.0.0.1:3307/golara"
	if u := os.Getenv("GOLARA_DB_MARIADB_URL"); u != "" {
		url = u
	}
	cfg, err := database.ParseConnectionConfig("mariadb", map[string]any{"url": url, "driver": "mariadb", "timezone": "+00:00"})
	must(t, err)
	m := database.NewManager(database.Config{Default: "mariadb", Connections: map[string]database.ConnectionConfig{"mariadb": cfg}})
	prev := database.SetDefault(m)
	t.Cleanup(func() {
		database.SetDefault(prev)
		_ = m.Close()
	})
	conn, err := m.Connection()
	must(t, err)
	return conn
}
