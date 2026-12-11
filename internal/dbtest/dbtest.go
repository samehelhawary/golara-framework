// Package dbtest holds helpers for the database integration tests.
package dbtest

import (
	"os"
	"strings"
)

// URL returns GOLARA_DB_<DRIVER>_URL when set, else def: the docker
// compose server's URL for driver ("pgsql", "mysql", "mariadb"), as the
// database package's integration tests read it. On the compose network
// the hosts are the service names, e.g.
// postgres://golara:secret@postgres:5432/golara?sslmode=disable.
func URL(driver, def string) string {
	if u := os.Getenv("GOLARA_DB_" + strings.ToUpper(driver) + "_URL"); u != "" {
		return u
	}
	return def
}
