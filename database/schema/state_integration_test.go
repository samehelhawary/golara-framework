package schema

import (
	"bytes"
	"context"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/database"
)

// The schema state integration tests dump a database with the real
// command-line tools and load the dump into an empty database. They need
// GOLARA_DB_INTEGRATION=1, the docker compose servers and the client tools
// (pg_dump/psql, mysqldump/mysql, mariadb-dump/mariadb, sqlite3); a test
// whose tool is missing skips. The tools are easiest to get in a container
// on the compose network:
//
//	docker run --rm --network golang-framework_default -v "$PWD:/src" -w /src \
//	  -e GOLARA_DB_INTEGRATION=1 \
//	  -e GOLARA_DB_PGSQL_URL='postgres://golara:secret@postgres:5432/golara?sslmode=disable' \
//	  -e GOLARA_DB_MYSQL_URL=mysql://root@mysql:3306 -e GOLARA_DB_MARIADB_URL=mariadb://root@mariadb:3306 \
//	  golang:1.27 sh -c 'apt-get update -qq && apt-get install -y -qq postgresql-client default-mysql-client sqlite3 >/dev/null &&
//	    go test -run StateIntegration ./database/schema/'

func stateIntegration(t *testing.T, tools ...string) {
	t.Helper()
	if os.Getenv("GOLARA_DB_INTEGRATION") == "" {
		t.Skip("set GOLARA_DB_INTEGRATION=1 to run against docker compose")
	}
	for _, tool := range tools {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
}

// stateOpen opens driver's server URL with its path replaced by db.
func stateOpen(t *testing.T, driver, rawURL, db string, extra map[string]any) *database.Connection {
	t.Helper()
	u, err := url.Parse(rawURL)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + db
	if user, ok := extra["username"].(string); ok {
		u.User = url.UserPassword(user, extra["password"].(string))
	}
	raw := map[string]any{"url": u.String()}
	for k, v := range extra {
		if k != "username" && k != "password" {
			raw[k] = v
		}
	}
	cfg, err := database.ParseConnectionConfig(driver, raw)
	if err != nil {
		t.Fatal(err)
	}
	c, err := database.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := c.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Disconnect() })
	return c
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// roundTrip fills src, dumps it, loads the dump into dst and checks dst.
func roundTrip(t *testing.T, src, dst *database.Connection) string {
	t.Helper()
	ctx := context.Background()
	sb := For(src)
	if err := sb.Create(ctx, "migrations", func(b *Blueprint) {
		b.Increments("id")
		b.String("migration")
		b.Integer("batch")
	}); err != nil {
		t.Fatal(err)
	}
	if err := sb.Create(ctx, "users", func(b *Blueprint) {
		b.ID()
		b.String("email").Unique()
		b.Timestamps()
	}); err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{"0001_01_01_000000_create_users_table", "2026_12_09_000000_it's"} {
		if err := src.Insert(ctx, "insert into migrations (migration, batch) values (?, ?)", m, 1); err != nil {
			t.Fatal(err)
		}
	}
	if err := src.Insert(ctx, "insert into users (email) values (?)", "a@example.com"); err != nil {
		t.Fatal(err)
	}

	var progress bytes.Buffer
	path := filepath.Join(t.TempDir(), "schema.sql")
	state, err := StateFor(src, StateOptions{Output: &progress})
	if err != nil {
		t.Fatal(err)
	}
	if err := state.Dump(ctx, src, path); err != nil {
		t.Fatalf("dump: %v\n%s", err, progress.String())
	}
	dump, _ := os.ReadFile(path)
	if !strings.Contains(string(dump), "2026_12_09_000000_it") || strings.Contains(string(dump), "a@example.com") {
		t.Errorf("dump has wrong data:\n%s", dump)
	}
	if strings.Contains(string(dump), "AUTO_INCREMENT=") {
		t.Errorf("dump keeps AUTO_INCREMENT counters")
	}

	state, _ = StateFor(dst, StateOptions{})
	if err := state.Load(ctx, dst, path); err != nil {
		t.Fatalf("load: %v", err)
	}
	db := For(dst)
	for _, table := range []string{"migrations", "users"} {
		if ok, err := db.HasTable(ctx, table); err != nil || !ok {
			t.Errorf("table %s after load: %v %v", table, ok, err)
		}
	}
	if ok, _ := db.HasIndex(ctx, "users", []string{"email"}, "unique"); !ok {
		t.Error("unique index lost")
	}
	n, err := dst.Scalar(ctx, "select count(*) from migrations")
	if err != nil || n != int64(2) {
		t.Errorf("migrations rows = %v, %v", n, err)
	}
	if n, _ := dst.Scalar(ctx, "select count(*) from users"); n != int64(0) {
		t.Errorf("users rows = %v", n)
	}
	return string(dump)
}

func TestPostgresStateIntegration(t *testing.T) {
	stateIntegration(t, "pg_dump", "psql")
	server := envOr("GOLARA_DB_PGSQL_URL", "postgres://golara:secret@127.0.0.1:5432/golara?sslmode=disable")
	admin := For(stateOpen(t, "pgsql", server, "golara", nil))
	ctx := context.Background()
	for _, db := range []string{"golara_state_src", "golara_state_dst"} {
		_ = admin.DropDatabaseIfExists(ctx, db)
		if err := admin.CreateDatabase(ctx, db); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = admin.DropDatabaseIfExists(context.Background(), db) })
	}
	src := stateOpen(t, "pgsql", server, "golara_state_src", nil)
	dst := stateOpen(t, "pgsql", server, "golara_state_dst", nil)
	dump := roundTrip(t, src, dst)
	if !strings.Contains(dump, "COPY public.migrations") {
		t.Errorf("no migration data in the dump:\n%s", dump)
	}
}

func TestMySQLStateIntegration(t *testing.T) {
	for _, tc := range []struct{ driver, env, def, dump, client string }{
		{"mysql", "GOLARA_DB_MYSQL_URL", "mysql://root@127.0.0.1:3306", "mysqldump", "mysql"},
		{"mariadb", "GOLARA_DB_MARIADB_URL", "mariadb://root@127.0.0.1:3307", "mariadb-dump", "mariadb"},
	} {
		t.Run(tc.driver, func(t *testing.T) {
			stateIntegration(t, tc.dump, tc.client)
			server := envOr(tc.env, tc.def)
			// The dump runs as a user whose password needs every option-file
			// escape. The MariaDB clients verify server certificates by
			// default, so verification is off.
			const password = `p"a\s#s w'rd`
			extra := map[string]any{"ssl_verify_server_cert": false, "username": "golara_state", "password": password}
			adminConn := stateOpen(t, tc.driver, server, "golara", nil)
			admin := For(adminConn)
			ctx := context.Background()
			for _, db := range []string{"golara_state_src", "golara_state_dst"} {
				_ = admin.DropDatabaseIfExists(ctx, db)
				if err := admin.CreateDatabase(ctx, db); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = admin.DropDatabaseIfExists(context.Background(), db) })
			}
			for _, q := range []string{
				"drop user if exists 'golara_state'@'%'",
				`create user 'golara_state'@'%' identified by 'p"a\\s#s w''rd'`,
				"grant all on `golara_state_src`.* to 'golara_state'@'%'",
				"grant all on `golara_state_dst`.* to 'golara_state'@'%'",
				// mysqldump --routines reads the routines of the database.
				"grant process on *.* to 'golara_state'@'%'",
			} {
				if err := adminConn.Unprepared(ctx, q); err != nil {
					t.Fatalf("%s: %v", q, err)
				}
			}
			t.Cleanup(func() { _ = adminConn.Unprepared(context.Background(), "drop user if exists 'golara_state'@'%'") })
			src := stateOpen(t, tc.driver, server, "golara_state_src", extra)
			dst := stateOpen(t, tc.driver, server, "golara_state_dst", extra)
			dump := roundTrip(t, src, dst)
			if !strings.Contains(dump, "INSERT INTO `migrations` (`id`, `migration`, `batch`) VALUES (1,'0001_01_01_000000_create_users_table',1);") {
				t.Errorf("migration rows not in the source's format:\n%s", dump)
			}
		})
	}
}

func TestSQLiteStateIntegration(t *testing.T) {
	stateIntegration(t, "sqlite3")
	src := liteStateConn(t, false)
	dst := liteStateConn(t, false)
	dump := roundTrip(t, src, dst)
	if !strings.Contains(dump, "INSERT INTO migrations VALUES(1,'0001_01_01_000000_create_users_table',1);") {
		t.Errorf("migration rows:\n%s", dump)
	}
}
