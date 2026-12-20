package foundation

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/database/seed"
)

// seedApp boots a console app in the testing environment whose default
// sqlite connection is a file in the base path, plus an "other" in-memory
// connection.
func seedApp(t *testing.T, vars ...map[string]string) (*App, string) {
	t.Helper()
	base := t.TempDir()
	dbPath := filepath.Join(base, "database.sqlite")
	if err := os.WriteFile(dbPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"APP_ENV": "testing", "DB_DATABASE": dbPath}
	for _, v := range vars {
		for k, val := range v {
			env[k] = val
		}
	}
	b := Configure(UseBasePath(base)).WithEnvLookup(lookupOf(env)).inConsole().
		WithConfig(func(r *config.Repository) error {
			return r.Set("database.connections.other", map[string]any{"driver": "sqlite", "database": ":memory:"})
		})
	app := mustCreate(t, b)
	t.Cleanup(func() { _ = app.Shutdown(context.Background()) })
	return app, base
}

func registerSeeder(t *testing.T, name string, s seed.Seeder) {
	t.Helper()
	seed.Register(name, s)
	t.Cleanup(func() { seed.Forget(name) })
}

var dots = regexp.MustCompile(`\s*\.{2,}\s*`)

// Source: SeedCommandTest::testHandle
func TestDBSeedRunsTheDatabaseSeederOnTheGivenConnection(t *testing.T) {
	app, _ := seedApp(t)
	var during string
	registerSeeder(t, "DatabaseSeeder", seed.Func(func(ctx context.Context) error {
		during = seed.DB(ctx).DefaultConnection()
		return seed.Call(ctx, "UserSeeder")
	}))
	registerSeeder(t, "UserSeeder", seed.Func(func(context.Context) error { return nil }))

	out, code := call(t, app, "db:seed --database=other")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	if during != "other" {
		t.Errorf("default connection while seeding = %q", during)
	}
	if got := app.DB().DefaultConnection(); got != "sqlite" {
		t.Errorf("default connection after = %q", got)
	}
	flat := dots.ReplaceAllString(out, " ")
	wantContains(t, flat, "INFO  Seeding database.", "UserSeeder RUNNING", "ms DONE")
	if strings.Contains(flat, "DatabaseSeeder RUNNING") {
		t.Errorf("the default seeder reported progress:\n%s", out)
	}
}

func TestDBSeedReportsProgressForANamedSeeder(t *testing.T) {
	app, _ := seedApp(t)
	ran := 0
	registerSeeder(t, "UserSeeder", seed.Func(func(context.Context) error { ran++; return nil }))
	for _, line := range []string{"db:seed UserSeeder", `db:seed --class=Database\\Seeders\\UserSeeder`} {
		out, code := call(t, app, line)
		if code != 0 {
			t.Fatalf("%s: exit %d: %s", line, code, out)
		}
		wantContains(t, dots.ReplaceAllString(out, " "), "UserSeeder RUNNING", "ms DONE")
	}
	if ran != 2 {
		t.Errorf("ran %d times", ran)
	}
}

// Source: SeedCommandTest::testFailedSeederRestoresPreviousDefaultConnection
func TestDBSeedFailureRestoresTheDefaultConnection(t *testing.T) {
	app, _ := seedApp(t)
	registerSeeder(t, "DatabaseSeeder", seed.Func(func(context.Context) error { return errors.New("seeding failed") }))
	out, code := call(t, app, "db:seed --database=other")
	if code == 0 {
		t.Fatalf("exit 0: %s", out)
	}
	if got := app.DB().DefaultConnection(); got != "sqlite" {
		t.Errorf("default connection after a failure = %q", got)
	}
}

func TestDBSeedMissingSeeder(t *testing.T) {
	app, _ := seedApp(t)
	out, code := call(t, app, "db:seed Missing")
	if code != 1 {
		t.Fatalf("exit %d", code)
	}
	wantContains(t, out, `Target class [Database\Seeders\Missing] does not exist.`)
}

// Source: SeedCommandTest::testProhibitable
func TestDBSeedProhibited(t *testing.T) {
	app, _ := seedApp(t)
	ProhibitSeeding(true)
	t.Cleanup(func() { ProhibitSeeding(false) })
	out, code := call(t, app, "db:seed")
	if code != 1 {
		t.Fatalf("exit %d", code)
	}
	wantContains(t, out, "This command is prohibited from running in this environment.")
}

func TestDBSeedInProductionNeedsForce(t *testing.T) {
	app, _ := seedApp(t, map[string]string{"APP_ENV": "production"})
	ran := false
	registerSeeder(t, "DatabaseSeeder", seed.Func(func(context.Context) error { ran = true; return nil }))
	out, code := call(t, app, "db:seed")
	if code != 1 || ran {
		t.Fatalf("exit %d, ran %v: %s", code, ran, out)
	}
	wantContains(t, out, "Command cancelled.")
	if _, code := call(t, app, "db:seed --force"); code != 0 || !ran {
		t.Errorf("--force: exit %d, ran %v", code, ran)
	}
}

const wantSeederFile = `package seeders

import (
	"context"

	"github.com/samehelhawary/golara-framework/database/seed"
)

func init() { seed.Register("UserSeeder", UserSeeder{}) }

// UserSeeder seeds the database.
type UserSeeder struct{}

// Run seeds the database.
func (UserSeeder) Run(ctx context.Context) error {
	return nil
}
`

func TestMakeSeeder(t *testing.T) {
	app, base := seedApp(t)
	out, code := call(t, app, "make:seeder UserSeeder")
	path := filepath.Join(base, "database", "seeders", "user_seeder.go")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	wantContains(t, out, "Seeder ["+filepath.Join("database", "seeders", "user_seeder.go")+"] created successfully.")
	got, err := os.ReadFile(path)
	if err != nil || string(got) != wantSeederFile {
		t.Fatalf("file = %q, %v", got, err)
	}

	out, code = call(t, app, "make:seeder UserSeeder.go")
	if code != 0 {
		t.Errorf("existing: exit %d", code)
	}
	wantContains(t, out, "Seeder already exists.")

	for line, want := range map[string]string{
		"make:seeder func":       `The name "func" is reserved by Go.`,
		"make:seeder Admin/User": `The name "Admin/User" is not a valid Go type name.`,
	} {
		out, code := call(t, app, line)
		if code != 1 {
			t.Errorf("%s: exit %d", line, code)
		}
		wantContains(t, out, want)
	}
}

func TestMakeSeederUsesSeedsDirectoryAndCustomStub(t *testing.T) {
	app, base := seedApp(t)
	if err := os.MkdirAll(filepath.Join(base, "database", "seeds"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(base, "stubs", "seeder.go.stub"), "package {{ package }} // {{ class }} as {{ name }}\n")
	if out, code := call(t, app, `make:seeder Database\\Seeders\\PostSeeder.php`); code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	got, err := os.ReadFile(filepath.Join(base, "database", "seeds", "post_seeder.go"))
	if err != nil || string(got) != "package seeds // PostSeeder as PostSeeder\n" {
		t.Fatalf("file = %q, %v", got, err)
	}
}

func prepareSchema(t *testing.T, app *App) {
	t.Helper()
	conn, err := app.DB().Connection()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, q := range []string{
		`create table "migrations" ("id" integer primary key autoincrement not null, "migration" varchar not null, "batch" integer not null)`,
		`create table "users" ("id" integer primary key autoincrement not null, "name" varchar not null)`,
		`insert into "migrations" ("migration", "batch") values ('0001_01_01_000000_create_users_table', 1), ('2026_01_01_000000_it''s', 2)`,
	} {
		if err := conn.Statement(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSchemaDump(t *testing.T) {
	app, base := seedApp(t)
	prepareSchema(t, app)
	out, code := call(t, app, "schema:dump")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	wantContains(t, out, "Database schema dumped successfully.")
	path := filepath.Join(base, "database", "schema", "sqlite-schema.sql")
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	dump := string(got)
	// Newer sqlite3 shells write CREATE TABLE IF NOT EXISTS.
	dump = strings.ReplaceAll(dump, "CREATE TABLE IF NOT EXISTS ", "CREATE TABLE ")
	wantContains(t, dump, `CREATE TABLE "users"`, `CREATE TABLE "migrations"`,
		`INSERT INTO migrations VALUES(1,'0001_01_01_000000_create_users_table',1);`,
		`INSERT INTO migrations VALUES(2,'2026_01_01_000000_it''s',2);`)
	if strings.Contains(dump, "sqlite_sequence") {
		t.Errorf("internal table dumped:\n%s", dump)
	}

	custom := filepath.Join(base, "out", "schema.sql")
	if _, code := call(t, app, "schema:dump --without-migration-data --path="+filepath.ToSlash(custom)); code != 0 {
		t.Fatal("dump with --path failed")
	}
	got, _ = os.ReadFile(custom)
	got = []byte(strings.ReplaceAll(string(got), "CREATE TABLE IF NOT EXISTS ", "CREATE TABLE "))
	if strings.Contains(string(got), "INSERT") || !strings.Contains(string(got), `CREATE TABLE "users"`) {
		t.Errorf("--without-migration-data dump:\n%s", got)
	}
}

func TestSchemaDumpPrune(t *testing.T) {
	app, base := seedApp(t)
	prepareSchema(t, app)
	dir := filepath.Join(base, "database", "migrations")
	for _, f := range []string{"2026_01_01_000000_create_users_table.go", "2026_01_02_000000_add_votes.up.sql", "2026_01_02_000000_add_votes.down.sql", "doc.go"} {
		writeFile(t, filepath.Join(dir, f), "x")
	}
	out, code := call(t, app, "schema:dump --prune")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	wantContains(t, out, "Database schema dumped and pruned successfully.")
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || entries[0].Name() != "doc.go" {
		t.Errorf("left %v", entries)
	}
	_ = os.Remove(filepath.Join(dir, "doc.go"))
	writeFile(t, filepath.Join(dir, "2026_01_03_000000_x.go"), "x")
	if _, code := call(t, app, "schema:dump --prune"); code != 0 {
		t.Fatal("second prune failed")
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("empty migrations directory kept: %v", err)
	}
	if _, code := call(t, app, "schema:dump --prune"); code != 0 {
		t.Error("prune without a migrations directory failed")
	}
}

func TestSchemaDumpErrors(t *testing.T) {
	app, _ := seedApp(t)
	ProhibitSchemaDump(true)
	out, code := call(t, app, "schema:dump")
	ProhibitSchemaDump(false)
	if code != 1 {
		t.Errorf("prohibited: exit %d", code)
	}
	wantContains(t, out, "This command is prohibited from running in this environment.")
	if _, code := call(t, app, "schema:dump --database=missing"); code != 1 {
		t.Errorf("missing connection: exit %d", code)
	}
}

func TestAFailedDumpLeavesTheOldFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pgsql-schema.sql")
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	failed := errors.New("pg_dump: error: aborting because of server version mismatch")
	err := replaceFile(path, func(tmp string) error {
		_ = os.WriteFile(tmp, []byte("half"), 0o644)
		return failed
	})
	if !errors.Is(err, failed) {
		t.Fatalf("err = %v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != "old" {
		t.Errorf("the old dump became %q", got)
	}
	if _, err := os.Stat(path + ".partial"); !os.IsNotExist(err) {
		t.Errorf("the partial file is left: %v", err)
	}

	if err := replaceFile(path, func(tmp string) error { return os.WriteFile(tmp, []byte("new"), 0o644) }); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != "new" {
		t.Errorf("the dump is %q, want new", got)
	}

	// No file at all when there was none and the dump fails.
	fresh := filepath.Join(t.TempDir(), "sqlite-schema.sql")
	_ = replaceFile(fresh, func(tmp string) error { _ = os.WriteFile(tmp, nil, 0o644); return failed })
	if _, err := os.Stat(fresh); !os.IsNotExist(err) {
		t.Errorf("a failed dump left %s: %v", fresh, err)
	}
}

func TestMigrationTableConfig(t *testing.T) {
	r := config.New(map[string]any{})
	if migrationTable(r) != "migrations" {
		t.Error("default")
	}
	_ = r.Set("database.migrations", "custom")
	if migrationTable(r) != "custom" {
		t.Error("string form")
	}
	_ = r.Set("database.migrations", map[string]any{"table": "other"})
	if migrationTable(r) != "other" {
		t.Error("map form")
	}
}

func TestSeedCommandsAreListed(t *testing.T) {
	app, _ := seedApp(t)
	out, code := call(t, app, "list")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	wantContains(t, out, "Seed the database with records", "Create a new seeder class", "Dump the given database schema")
}

func TestProhibitDefaultsToTrue(t *testing.T) {
	t.Cleanup(func() { ProhibitSeeding(false); ProhibitSchemaDump(false) })
	ProhibitSeeding()
	ProhibitSchemaDump()
	if !seedProhibited.Load() || !schemaDumpProhibited.Load() {
		t.Error("ProhibitSeeding() and ProhibitSchemaDump() should prohibit")
	}
}
