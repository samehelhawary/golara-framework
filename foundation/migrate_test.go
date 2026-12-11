package foundation

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/schema"
)

// TestMigrateIntegration runs the migration commands against the docker
// compose Postgres, MySQL and MariaDB services:
//
//	GOLARA_DB_INTEGRATION=1 go test -run Integration ./foundation/
func TestMigrateIntegration(t *testing.T) {
	if os.Getenv("GOLARA_DB_INTEGRATION") == "" {
		t.Skip("set GOLARA_DB_INTEGRATION=1 to run against docker compose")
	}
	servers := map[string]map[string]string{
		"pgsql":   serverEnv(t, "pgsql", "postgres://golara:secret@127.0.0.1:5432/golara"),
		"mysql":   serverEnv(t, "mysql", "mysql://root@127.0.0.1:3306/golara"),
		"mariadb": serverEnv(t, "mariadb", "mariadb://root@127.0.0.1:3307/golara"),
	}
	for driver, env := range servers {
		t.Run(driver, func(t *testing.T) {
			// A database that does not exist yet: migrate --force creates it.
			name := fmt.Sprintf("golara_migrate_%d", time.Now().UnixNano())
			env["DB_DATABASE"] = name
			a, _ := migrateApp(t, testMigrations(), env)
			t.Cleanup(func() { dropServerDatabase(t, env, driver, name) })

			out, code := call(t, a, "migrate")
			wantCode(t, code, 1, out) // non-interactive without --force

			out, code = call(t, a, "migrate --force")
			wantCode(t, code, 0, out)
			wantContains(t, out, "Creating migration table", "2016_01_01_100000_create_flights_table")
			if !tableExists(t, a, "users") || !tableExists(t, a, "flights") {
				t.Fatalf("tables missing:\n%s", out)
			}

			out, code = call(t, a, "migrate:status")
			wantCode(t, code, 0, out)
			wantContains(t, out, "[1]", "Ran")

			out, code = call(t, a, "migrate:rollback --step=1")
			wantCode(t, code, 0, out)
			if tableExists(t, a, "flights") || !tableExists(t, a, "users") {
				t.Fatalf("rollback:\n%s", out)
			}

			out, code = call(t, a, "migrate:fresh")
			wantCode(t, code, 0, out)
			wantContains(t, out, "Dropping all tables", "Running migrations.")
			if !tableExists(t, a, "flights") {
				t.Fatalf("fresh:\n%s", out)
			}

			out, code = call(t, a, "migrate:reset")
			wantCode(t, code, 0, out)
			if tableExists(t, a, "users") {
				t.Fatalf("reset:\n%s", out)
			}
		})
	}
}

// TestMigrationTransactionIntegration checks that a failing migration
// rolls back its transaction on Postgres, which has transactional DDL.
func TestMigrationTransactionIntegration(t *testing.T) {
	if os.Getenv("GOLARA_DB_INTEGRATION") == "" {
		t.Skip("set GOLARA_DB_INTEGRATION=1 to run against docker compose")
	}
	reg := testMigrations()
	reg.Register("2016_01_01_200000_half_done", func(ctx context.Context, s *schema.Builder) error {
		if err := s.Create(ctx, "half_done", func(t *schema.Blueprint) { t.ID() }); err != nil {
			return err
		}
		return errors.New("Jack ruined this migration")
	}, nil)
	env := serverEnv(t, "pgsql", "postgres://golara:secret@127.0.0.1:5432/golara")
	env["DB_DATABASE"] = fmt.Sprintf("golara_migrate_tx_%d", time.Now().UnixNano())
	a, _ := migrateApp(t, reg, env)
	t.Cleanup(func() { dropServerDatabase(t, env, "pgsql", env["DB_DATABASE"]) })
	// Create the private database and run the first migration.
	out, code := call(t, a, "migrate --force --path=2016_01_01_000000_create_users_table")
	wantCode(t, code, 0, out)
	out, code = call(t, a, "migrate")
	wantCode(t, code, 1, out)
	wantContains(t, out, "Jack ruined this migration")
	if tableExists(t, a, "half_done") {
		t.Error("the failed migration's table was not rolled back")
	}
	if !tableExists(t, a, "flights") {
		t.Error("earlier migrations were lost")
	}
}

// serverEnv returns the DB_* variables of the driver's docker compose
// server: GOLARA_DB_<DRIVER>_URL when set (as the database package's
// integration tests read it, e.g. postgres://golara:secret@postgres:5432/golara
// on the compose network), else def.
func serverEnv(t *testing.T, driver, def string) map[string]string {
	t.Helper()
	raw := os.Getenv("GOLARA_DB_" + strings.ToUpper(driver) + "_URL")
	if raw == "" {
		raw = def
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("GOLARA_DB_%s_URL: %v", strings.ToUpper(driver), err)
	}
	pass, _ := u.User.Password()
	return map[string]string{
		"DB_CONNECTION": driver, "DB_HOST": u.Hostname(), "DB_PORT": u.Port(),
		"DB_USERNAME": u.User.Username(), "DB_PASSWORD": pass,
	}
}

func dropServerDatabase(t *testing.T, env map[string]string, driver, name string) {
	t.Helper()
	raw := map[string]any{"driver": driver, "host": env["DB_HOST"], "port": env["DB_PORT"], "username": env["DB_USERNAME"], "password": env["DB_PASSWORD"]}
	stmt := "DROP DATABASE IF EXISTS `" + name + "`"
	if driver == "pgsql" {
		raw["database"] = "postgres"
		raw["sslmode"] = "disable"
		stmt = `DROP DATABASE IF EXISTS "` + name + `" WITH (FORCE)`
	}
	cfg, err := database.ParseConnectionConfig("drop", raw)
	if err != nil {
		t.Error(err)
		return
	}
	c, err := database.Open(cfg)
	if err != nil {
		t.Error(err)
		return
	}
	defer func() { _ = c.Disconnect() }()
	if err := c.Unprepared(context.Background(), stmt); err != nil && !strings.Contains(err.Error(), "does not exist") {
		t.Error(err)
	}
}
