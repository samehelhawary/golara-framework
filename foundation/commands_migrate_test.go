package foundation

import (
	"context"
	stderrors "errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	gomysql "github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/samehelhawary/golara-framework/config"

	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/migrate"
	"github.com/samehelhawary/golara-framework/database/schema"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// testMigrations is a registry like the source framework's
// tests/Database/migrations fixtures.
func testMigrations() *migrate.Registry {
	r := migrate.NewRegistry()
	r.Register("2016_01_01_000000_create_users_table", func(ctx context.Context, s *schema.Builder) error {
		return s.Create(ctx, "users", func(t *schema.Blueprint) {
			t.Increments("id")
			t.String("email")
		})
	}, func(ctx context.Context, s *schema.Builder) error { return s.Drop(ctx, "users") })
	r.Register("2016_01_01_100000_create_flights_table", func(ctx context.Context, s *schema.Builder) error {
		return s.Create(ctx, "flights", func(t *schema.Blueprint) { t.Increments("id") })
	}, func(ctx context.Context, s *schema.Builder) error { return s.Drop(ctx, "flights") })
	return r
}

// migrateApp boots a testing application on a file SQLite database with
// reg as the migration registry and a recording db:seed command.
func migrateApp(t *testing.T, reg *migrate.Registry, env map[string]string, configure ...func(b *Builder)) (*App, *[]string) {
	t.Helper()
	prev := migrationRegistry
	migrationRegistry = func() *migrate.Registry { return reg }
	t.Cleanup(func() { migrationRegistry = prev })

	dir := t.TempDir()
	dbPath := filepath.Join(dir, "database.sqlite")
	if _, ok := env["DB_DATABASE"]; !ok {
		if err := os.WriteFile(dbPath, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	vars := map[string]string{"APP_ENV": "testing", "DB_DATABASE": dbPath}
	for k, v := range env {
		vars[k] = v
	}
	other := filepath.Join(dir, "other.sqlite")
	if err := os.WriteFile(other, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	var seeds []string
	b := Configure(UseBasePath(dir)).WithEnvLookup(lookupOf(vars)).inConsole().
		WithConfig(func(r *config.Repository) error {
			return r.Set("database.connections.other", map[string]any{"driver": "sqlite", "database": other})
		}).
		WithCommands(console.NewClosure("db:seed {--class=} {--database=} {--force}", func(_ context.Context, io *console.IO) error {
			seeds = append(seeds, "class="+io.Option("class")+" database="+io.Option("database"))
			io.Line("seeded")
			return nil
		}))
	for _, fn := range configure {
		fn(b)
	}
	a := mustCreate(t, b)
	// Close the database before the temporary directory is removed.
	t.Cleanup(func() { _ = a.Shutdown(context.Background()) })
	return a, &seeds
}

func tableExists(t *testing.T, a *App, table string, conn ...string) bool {
	t.Helper()
	c, err := a.DB().Connection(conn...)
	if err != nil {
		t.Fatal(err)
	}
	ok, err := schema.For(c).HasTable(context.Background(), table)
	if err != nil {
		t.Fatal(err)
	}
	return ok
}

func wantCode(t *testing.T, got, want int, out string) {
	t.Helper()
	if got != want {
		t.Fatalf("exit code %d, want %d; output:\n%s", got, want, out)
	}
}

func TestMigrateCommand(t *testing.T) {
	// Source: DatabaseMigrationMigrateCommandTest::testBasicMigrationsCallMigratorWithProperArguments,
	// testMigrationRepositoryCreatedWhenNecessary
	a, _ := migrateApp(t, testMigrations(), nil)
	out, code := call(t, a, "migrate")
	wantCode(t, code, 0, out)
	wantContains(t, out, "Preparing database.", "Creating migration table", "Running migrations.",
		"2016_01_01_000000_create_users_table", "2016_01_01_100000_create_flights_table", "DONE")
	if !tableExists(t, a, "users") || !tableExists(t, a, "flights") || !tableExists(t, a, "migrations") {
		t.Fatal("tables missing after migrate")
	}

	out, code = call(t, a, "migrate")
	wantCode(t, code, 0, out)
	wantContains(t, out, "Nothing to migrate")
	if strings.Contains(out, "Preparing database.") {
		t.Errorf("prepared again:\n%s", out)
	}
}

func TestMigrateCommandPretend(t *testing.T) {
	// Source: DatabaseMigrationMigrateCommandTest::testTheCommandMayBePretended
	a, _ := migrateApp(t, testMigrations(), nil)
	out, code := call(t, a, "migrate --pretend")
	wantCode(t, code, 0, out)
	wantContains(t, out, `create table "users"`, `create table "flights"`)
	if tableExists(t, a, "users") {
		t.Error("pretend created tables")
	}
}

func TestMigrateCommandDatabaseAndStep(t *testing.T) {
	// Source: DatabaseMigrationMigrateCommandTest::testTheDatabaseMayBeSet, testStepMayBeSet
	a, _ := migrateApp(t, testMigrations(), nil)
	out, code := call(t, a, "migrate --database=other --step")
	wantCode(t, code, 0, out)
	if tableExists(t, a, "users") || !tableExists(t, a, "users", "other") {
		t.Fatal("migrations did not run on the other connection")
	}
	out, code = call(t, a, "migrate:status --database=other")
	wantCode(t, code, 0, out)
	wantContains(t, out, "[1]", "[2]", "Ran")

	out, code = call(t, a, "migrate:rollback --database=other")
	wantCode(t, code, 0, out)
	wantContains(t, out, "Rolling back migrations.", "2016_01_01_100000_create_flights_table")
	if tableExists(t, a, "flights", "other") || !tableExists(t, a, "users", "other") {
		t.Error("rollback with --step batches went wrong")
	}
}

func TestMigrateCommandSchemaOnly(t *testing.T) {
	// Source: DatabaseMigrationMigrateCommandTest::testSchemaOnlySkipsMigrations
	a, _ := migrateApp(t, testMigrations(), nil)
	out, code := call(t, a, "migrate --schema-only")
	wantCode(t, code, 0, out)
	if tableExists(t, a, "users") || !tableExists(t, a, "migrations") {
		t.Errorf("schema-only ran migrations:\n%s", out)
	}
}

func TestMigrateCommandSeed(t *testing.T) {
	a, seeds := migrateApp(t, testMigrations(), nil)
	out, code := call(t, a, "migrate --seed --seeder=UserSeeder")
	wantCode(t, code, 0, out)
	wantContains(t, out, "seeded")
	if len(*seeds) != 1 || (*seeds)[0] != "class=UserSeeder database=" {
		t.Errorf("seed calls = %v", *seeds)
	}
	// --pretend never seeds.
	_, _ = call(t, a, "migrate --seed --pretend")
	if len(*seeds) != 1 {
		t.Errorf("seeded while pretending: %v", *seeds)
	}
}

func TestMigrateCommandGracefulAndFailure(t *testing.T) {
	reg := migrate.NewRegistry()
	reg.Register("2020_01_01_000000_broken", func(context.Context, *schema.Builder) error {
		return stderrors.New("Jack ruined this migration")
	}, nil)
	a, _ := migrateApp(t, reg, nil)
	out, code := call(t, a, "migrate")
	wantCode(t, code, 1, out)
	wantContains(t, out, "FAIL", "Jack ruined this migration")

	out, code = call(t, a, "migrate --graceful")
	wantCode(t, code, 0, out)
	wantContains(t, out, "Jack ruined this migration")
}

func TestMigrateCommandConfirmsInProduction(t *testing.T) {
	a, _ := migrateApp(t, testMigrations(), map[string]string{"APP_ENV": "production"})
	for _, cmd := range []string{"migrate", "migrate:rollback", "migrate:reset", "migrate:refresh", "migrate:fresh", "db:wipe"} {
		out, code := call(t, a, cmd)
		wantCode(t, code, 1, out)
		wantContains(t, out, "APPLICATION IN PRODUCTION", "Command cancelled.")
	}
	if tableExists(t, a, "users") {
		t.Error("migrated without confirmation")
	}
	out, code := call(t, a, "migrate --force")
	wantCode(t, code, 0, out)
}

func TestDestructiveCommandsCanBeProhibited(t *testing.T) {
	// Source: DatabaseMigrationRefreshCommandTest::testRefreshCommandExitsWhenProhibited
	a, _ := migrateApp(t, testMigrations(), nil)
	ProhibitDestructiveCommands()
	t.Cleanup(func() { ProhibitDestructiveCommands(false) })
	for _, cmd := range []string{"migrate:rollback", "migrate:reset", "migrate:refresh", "migrate:fresh", "db:wipe"} {
		out, code := call(t, a, cmd)
		wantCode(t, code, 1, out)
		wantContains(t, out, "This command is prohibited from running in this environment.")
	}
	out, code := call(t, a, "migrate")
	wantCode(t, code, 0, out)
}

func TestMigrateRollbackCommand(t *testing.T) {
	// Source: DatabaseMigrationRollbackCommandTest::testRollbackCommandCallsMigratorWithProperArguments,
	// testRollbackCommandCallsMigratorWithStepOption, testRollbackCommandCanBePretended,
	// testRollbackCommandCanBePretendedWithStepOption
	a, _ := migrateApp(t, testMigrations(), nil)
	_, _ = call(t, a, "migrate")

	out, code := call(t, a, "migrate:rollback --pretend --step=1")
	wantCode(t, code, 0, out)
	wantContains(t, out, `drop table "flights"`)
	if strings.Contains(out, `drop table "users"`) || !tableExists(t, a, "flights") {
		t.Errorf("pretend --step=1:\n%s", out)
	}

	out, code = call(t, a, "migrate:rollback --step=1")
	wantCode(t, code, 0, out)
	if tableExists(t, a, "flights") || !tableExists(t, a, "users") {
		t.Errorf("rollback --step=1:\n%s", out)
	}
	out, code = call(t, a, "migrate:rollback --batch=1")
	wantCode(t, code, 0, out)
	if tableExists(t, a, "users") {
		t.Errorf("rollback --batch=1:\n%s", out)
	}
	out, code = call(t, a, "migrate:rollback")
	wantCode(t, code, 0, out)
	wantContains(t, out, "Nothing to rollback.")
}

func TestMigrateResetCommand(t *testing.T) {
	// Source: DatabaseMigrationResetCommandTest::testResetCommandCallsMigratorWithProperArguments,
	// testResetCommandCanBePretended
	a, _ := migrateApp(t, testMigrations(), nil)
	out, code := call(t, a, "migrate:reset")
	wantCode(t, code, 0, out)
	wantContains(t, out, "Migration table not found.")

	_, _ = call(t, a, "migrate")
	out, code = call(t, a, "migrate:reset --pretend")
	wantCode(t, code, 0, out)
	wantContains(t, out, `drop table "flights"`, `drop table "users"`)
	out, code = call(t, a, "migrate:reset")
	wantCode(t, code, 0, out)
	if tableExists(t, a, "users") || tableExists(t, a, "flights") || !tableExists(t, a, "migrations") {
		t.Errorf("reset:\n%s", out)
	}
}

func TestMigrateRefreshCommand(t *testing.T) {
	// Source: DatabaseMigrationRefreshCommandTest::testRefreshCommandCallsCommandsWithProperArguments,
	// testRefreshCommandCallsCommandsWithStep
	a, seeds := migrateApp(t, testMigrations(), nil)
	_, _ = call(t, a, "migrate")
	out, code := call(t, a, "migrate:refresh --seed")
	wantCode(t, code, 0, out)
	wantContains(t, out, "Rolling back migrations.", "Running migrations.", "seeded")
	if !tableExists(t, a, "users") || len(*seeds) != 1 {
		t.Errorf("refresh:\n%s\nseeds %v", out, *seeds)
	}
	out, code = call(t, a, "migrate:refresh --step=1 --database=")
	wantCode(t, code, 0, out)
	wantContains(t, out, "2016_01_01_100000_create_flights_table")
	if strings.Contains(out, "2016_01_01_000000_create_users_table") {
		t.Errorf("refresh --step=1 touched users:\n%s", out)
	}
}

func TestMigrateFreshCommand(t *testing.T) {
	a, seeds := migrateApp(t, testMigrations(), nil)
	// Without a migrations table there is nothing to drop.
	out, code := call(t, a, "migrate:fresh")
	wantCode(t, code, 0, out)
	if strings.Contains(out, "Dropping all tables") || !tableExists(t, a, "users") {
		t.Errorf("first fresh:\n%s", out)
	}
	c, _ := a.DB().Connection()
	ctx := context.Background()
	if err := c.Statement(ctx, "create table leftover (id integer)"); err != nil {
		t.Fatal(err)
	}
	if err := c.Statement(ctx, "create view leftover_view as select * from leftover"); err != nil {
		t.Fatal(err)
	}
	out, code = call(t, a, "migrate:fresh --drop-views --seeder=Root --step")
	wantCode(t, code, 0, out)
	wantContains(t, out, "Dropping all tables", "Running migrations.", "seeded")
	if tableExists(t, a, "leftover") || !tableExists(t, a, "users") {
		t.Errorf("fresh:\n%s", out)
	}
	views, err := schema.For(c).GetViews(ctx)
	if err != nil || len(views) != 0 {
		t.Errorf("views = %v, %v", views, err)
	}
	if len(*seeds) != 1 || (*seeds)[0] != "class=Root database=" {
		t.Errorf("seeds = %v", *seeds)
	}
}

// A connection without a migrations table can still hold tables, such as
// those of migrations pinned to it while another connection was migrated:
// migrate:fresh drops them before migrating.
func TestMigrateFreshDropsTablesWithoutRepository(t *testing.T) {
	a, _ := migrateApp(t, testMigrations(), nil)
	c, _ := a.DB().Connection()
	ctx := context.Background()
	if err := c.Statement(ctx, "create table users (id integer)"); err != nil {
		t.Fatal(err)
	}
	out, code := call(t, a, "migrate:fresh")
	wantCode(t, code, 0, out)
	wantContains(t, out, "Dropping all tables", "Running migrations.")
	if !tableExists(t, a, "users") {
		t.Errorf("fresh:\n%s", out)
	}
}

func TestDBWipeCommand(t *testing.T) {
	a, _ := migrateApp(t, testMigrations(), nil)
	_, _ = call(t, a, "migrate")
	out, code := call(t, a, "db:wipe --drop-views --drop-types")
	// SQLite has no types; the source framework's SQLite builder rejects
	// dropping them.
	if code == 0 {
		wantContains(t, out, "Dropped all views successfully.", "Dropped all tables successfully.")
	}
	out, code = call(t, a, "db:wipe")
	wantCode(t, code, 0, out)
	wantContains(t, out, "Dropped all tables successfully.")
	if tableExists(t, a, "users") || tableExists(t, a, "migrations") {
		t.Error("db:wipe left tables")
	}
	out, code = call(t, a, "db:wipe --database=missing")
	wantCode(t, code, 1, out)
}

func TestMigrateStatusCommand(t *testing.T) {
	// Source: StatusCommandTest
	a, _ := migrateApp(t, testMigrations(), nil)
	out, code := call(t, a, "migrate:status")
	wantCode(t, code, 1, out)
	wantContains(t, out, "Migration table not found.")

	_, _ = call(t, a, "migrate:install")
	out, code = call(t, a, "migrate:status --pending=100")
	wantCode(t, code, 100, out)
	wantContains(t, out, "Migration name", "Batch / Status", "Pending", "2016_01_01_000000_create_users_table")

	_, _ = call(t, a, "migrate --path=2016_01_01_000000_create_users_table")
	out, code = call(t, a, "migrate:status")
	wantCode(t, code, 0, out)
	wantContains(t, out, "[1]", "Ran", "Pending")

	_, _ = call(t, a, "migrate")
	out, code = call(t, a, "migrate:status --pending")
	wantCode(t, code, 0, out)
	wantContains(t, out, "No pending migrations")

	empty, _ := migrateApp(t, migrate.NewRegistry(), nil)
	_, _ = call(t, empty, "migrate:install")
	out, code = call(t, empty, "migrate:status")
	wantCode(t, code, 0, out)
	wantContains(t, out, "No migrations found")
}

func TestMigrateInstallCommand(t *testing.T) {
	// Source: DatabaseMigrationInstallCommandTest::testFireCallsRepositoryToInstall,
	// testFireCallsRepositoryToInstallExists
	a, _ := migrateApp(t, testMigrations(), nil)
	for range 2 {
		out, code := call(t, a, "migrate:install --database=other")
		wantCode(t, code, 0, out)
		wantContains(t, out, "Migration table created successfully.")
	}
	if !tableExists(t, a, "migrations", "other") || tableExists(t, a, "migrations") {
		t.Error("install used the wrong connection")
	}
	out, code := call(t, a, "migrate:install --database=missing")
	wantCode(t, code, 1, out)
}

func TestMigrateCreatesMissingSQLiteDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "app.sqlite")
	a, _ := migrateApp(t, testMigrations(), map[string]string{"DB_DATABASE": path})
	// Non-interactive without --force: the error is reported.
	out, code := call(t, a, "migrate")
	wantCode(t, code, 1, out)
	wantContains(t, out, "does not exist")

	out, code = call(t, a, "migrate --force")
	wantCode(t, code, 0, out)
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("database not created: %v\n%s", err, out)
	}
	if !tableExists(t, a, "users") {
		t.Error("migrations did not run")
	}
}

func TestMigrateCreatesMissingSQLiteDatabaseInteractively(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.sqlite")
	a, _ := migrateApp(t, testMigrations(), map[string]string{"DB_DATABASE": path})
	a.Console().SetPrompter(console.NewFakePrompter().ExpectConfirmation("Would you like to create it?", false))
	out, code := call(t, a, "migrate")
	wantCode(t, code, 1, out)
	wantContains(t, out, "The SQLite database configured for this application does not exist", "Operation cancelled. No database was created.")

	a.Console().SetPrompter(console.NewFakePrompter().ExpectConfirmation("Would you like to create it?", true))
	out, code = call(t, a, "migrate")
	wantCode(t, code, 0, out)
	if !tableExists(t, a, "users") {
		t.Error("migrations did not run")
	}
}

func TestMigrateLoadsSchemaState(t *testing.T) {
	// Source: DatabaseMigrationMigrateCommandTest::testMigrationsCanBeRunWithStoredSchema
	a, _ := migrateApp(t, testMigrations(), nil)
	c, _ := a.DB().Connection()
	if _, err := schema.StateFor(c, schema.StateOptions{}); err != nil {
		t.Skipf("no sqlite schema state: %v", err)
	}
	dump := a.DatabasePath("schema", "sqlite-schema.sql")
	if err := os.MkdirAll(filepath.Dir(dump), 0o755); err != nil {
		t.Fatal(err)
	}
	sql := `CREATE TABLE IF NOT EXISTS "migrations" ("id" integer primary key autoincrement not null, "migration" varchar not null, "batch" integer not null);
CREATE TABLE "users" ("id" integer primary key autoincrement not null, "email" varchar not null);
INSERT INTO migrations VALUES(1,'2016_01_01_000000_create_users_table',1);
`
	if err := os.WriteFile(dump, []byte(sql), 0o644); err != nil {
		t.Fatal(err)
	}
	out, code := call(t, a, "migrate")
	wantCode(t, code, 0, out)
	wantContains(t, out, "Loading stored database schemas.", "2016_01_01_100000_create_flights_table")
	if strings.Contains(out, "2016_01_01_000000_create_users_table") {
		t.Errorf("ran a migration recorded in the dump:\n%s", out)
	}
	if !tableExists(t, a, "flights") {
		t.Error("pending migration did not run")
	}
}

func TestMigrateSchemaPathMissingIsIgnored(t *testing.T) {
	a, _ := migrateApp(t, testMigrations(), nil)
	out, code := call(t, a, "migrate --schema-path="+filepath.Join(t.TempDir(), "none.sql"))
	wantCode(t, code, 0, out)
	if strings.Contains(out, "Loading stored database schemas.") {
		t.Errorf("loaded a missing dump:\n%s", out)
	}
}

func TestMakeMigrationCommand(t *testing.T) {
	// Source: DatabaseMigrationMakeCommandTest
	a, _ := migrateApp(t, testMigrations(), nil)
	cases := []struct {
		line, file, contains string
	}{
		// testBasicCreateGivesCreatorProperArguments
		{"make:migration create_foo", "_create_foo.go", `s.Create(ctx, "foo"`},
		// testBasicCreateGivesCreatorProperArgumentsWhenNameIsStudlyCase
		{"make:migration CreateBar", "_create_bar.go", `s.Create(ctx, "bar"`},
		{"make:migration do_something", "_do_something.go", "return nil"},
		// testBasicCreateGivesCreatorProperArgumentsWhenTableIsSet
		{"make:migration create_baz --create=users", "_create_baz.go", `s.Create(ctx, "users"`},
		// testBasicCreateGivesCreatorProperArgumentsWhenCreateTablePatternIsFound
		{"make:migration create_users_table", "_create_users_table.go", `s.Create(ctx, "users"`},
		{"make:migration add_votes_to_posts_table", "_add_votes_to_posts_table.go", `s.Table(ctx, "posts"`},
		{"make:migration alter_things --table=things", "_alter_things.go", `s.Table(ctx, "things"`},
	}
	for _, tc := range cases {
		out, code := call(t, a, tc.line)
		wantCode(t, code, 0, out)
		wantContains(t, out, "created successfully")
		matches, _ := filepath.Glob(a.DatabasePath("migrations", "*"+tc.file))
		if len(matches) != 1 {
			t.Fatalf("%s: files %v", tc.line, matches)
		}
		b, _ := os.ReadFile(matches[0])
		if !strings.Contains(string(b), tc.contains) {
			t.Errorf("%s:\n%s", tc.line, b)
		}
	}
	// testCanSpecifyPathToCreateMigrationsIn
	out, code := call(t, a, "make:migration create_foo --path=other/migrations")
	wantCode(t, code, 0, out)
	if m, _ := filepath.Glob(a.BasePath("other", "migrations", "*_create_foo.go")); len(m) != 1 {
		t.Errorf("--path: %v", m)
	}
	realDir := t.TempDir()
	out, code = call(t, a, "make:migration create_foo --path="+filepath.ToSlash(realDir)+" --realpath")
	wantCode(t, code, 0, out)
	if m, _ := filepath.Glob(filepath.Join(realDir, "*_create_foo.go")); len(m) != 1 {
		t.Errorf("--realpath: %v", m)
	}
	// A duplicate name fails.
	out, code = call(t, a, "make:migration create_foo")
	wantCode(t, code, 1, out)
	wantContains(t, out, "A CreateFoo class already exists.")
}

func TestMigratorUsesConfiguredTable(t *testing.T) {
	a, _ := migrateApp(t, testMigrations(), nil, func(b *Builder) {
		b.WithConfig(func(r *config.Repository) error { return r.Set("database.migrations", "schema_versions") })
	})
	eq := a.Migrator().Repository().Table()
	if eq != "schema_versions" {
		t.Errorf("table = %q", eq)
	}
	out, code := call(t, a, "migrate")
	wantCode(t, code, 0, out)
	if !tableExists(t, a, "schema_versions") {
		t.Error("configured table not created")
	}
	b, _ := migrateApp(t, testMigrations(), nil, func(b *Builder) {
		b.WithConfig(func(r *config.Repository) error { return r.Set("database.migrations", 42) })
	})
	if got := b.Migrator().Repository().Table(); got != "migrations" {
		t.Errorf("fallback table = %q", got)
	}
}

func TestDatabaseIsMissing(t *testing.T) {
	mk := func(driver, db string) *database.Connection {
		cfg, err := database.ParseConnectionConfig("x", map[string]any{"driver": driver, "database": db, "host": "127.0.0.1"})
		if err != nil {
			t.Fatal(err)
		}
		return database.NewConnection(cfg, nil, nil)
	}
	my := mk("mysql", "shop")
	pg := mk("pgsql", "shop")
	if !databaseIsMissing(my, fmt.Errorf("wrapped: %w", &gomysql.MySQLError{Number: 1049})) ||
		databaseIsMissing(my, &gomysql.MySQLError{Number: 1045}) ||
		!databaseIsMissing(mk("mariadb", "shop"), &gomysql.MySQLError{Number: 1049}) {
		t.Error("mysql detection")
	}
	if !databaseIsMissing(pg, &pgconn.PgError{Code: "3D000", Message: `database "shop" does not exist`}) ||
		databaseIsMissing(pg, &pgconn.PgError{Code: "3D000", Message: `database "other" does not exist`}) ||
		databaseIsMissing(pg, stderrors.New("x")) {
		t.Error("pgsql detection")
	}
	if databaseIsMissing(mk("sqlite", ":memory:"), &gomysql.MySQLError{Number: 1049}) {
		t.Error("sqlite detection")
	}

	cfg := database.ConnectionConfig{Database: "a", Read: []database.ConnectionConfig{{Database: "a"}}, Write: []database.ConnectionConfig{{Database: "a"}}}
	setDatabase(&cfg, "b")
	if cfg.Database != "b" || cfg.Read[0].Database != "b" || cfg.Write[0].Database != "b" {
		t.Errorf("setDatabase = %+v", cfg)
	}
}

func TestMigrateCommandsAreListed(t *testing.T) {
	a, _ := migrateApp(t, testMigrations(), nil)
	out, code := call(t, a, "list")
	wantCode(t, code, 0, out)
	wantContains(t, out, "Run the database migrations", "Create the migration repository",
		"Rollback the last database migration", "Rollback all database migrations",
		"Reset and re-run all migrations", "Drop all tables and re-run all migrations",
		"Show the status of each migration", "Create a new migration file",
		"Drop all tables, views, and types")
	a.Console().SetPrompter(console.NewFakePrompter().ExpectQuestion("What should the migration be named?", "create_planes_table"))
	out, code = call(t, a, "make:migration")
	wantCode(t, code, 0, out)
	if m, _ := filepath.Glob(a.DatabasePath("migrations", "*_create_planes_table.go")); len(m) != 1 {
		t.Errorf("prompted name not used:\n%s", out)
	}
}

// New migrations are named in the application's timezone, whatever the
// machine's own zone is, so that migrations made on a laptop and in a
// container sort in the order they were made. The table commands too.
func TestMigrationsAreNamedInTheAppTimezone(t *testing.T) {
	clock := chrono.NewFake(time.Date(2026, 12, 21, 5, 21, 35, 0, time.UTC))
	a, _ := migrateApp(t, testMigrations(), map[string]string{"APP_TIMEZONE": "Pacific/Kiritimati"}, // UTC+14
		func(b *Builder) { b.WithClock(clock) })
	for _, line := range []string{"make:migration add_disk_to_attachments_table", "make:cache-table"} {
		out, code := call(t, a, line)
		wantCode(t, code, 0, out)
	}
	for _, name := range []string{"2026_12_21_192135_add_disk_to_attachments_table.go", "2026_12_21_192136_create_cache_table.go"} {
		if _, err := os.Stat(a.DatabasePath("migrations", name)); err != nil {
			m, _ := filepath.Glob(a.DatabasePath("migrations", "*"))
			t.Errorf("want %s, have %v", name, m)
		}
	}
}
