package foundation

import (
	"context"
	stderrors "errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"

	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/database/schema"
	"github.com/samehelhawary/golara-framework/database/seed"
	"github.com/samehelhawary/golara-framework/support/str"
)

// seedCommands returns the seeding and schema state commands (db:seed,
// make:seeder, schema:dump).
func seedCommands(a *App) []console.Command {
	return []console.Command{
		&dbSeedCommand{app: a},
		&makeSeederCommand{app: a},
		&schemaDumpCommand{app: a},
	}
}

var (
	seedProhibited       atomic.Bool
	schemaDumpProhibited atomic.Bool
)

// ProhibitSeeding stops db:seed from running, the source framework's
// SeedCommand::prohibit(). Call it from a provider in production.
func ProhibitSeeding(prohibit bool) { seedProhibited.Store(prohibit) }

// ProhibitSchemaDump stops schema:dump from running, the source framework's
// DumpCommand::prohibit().
func ProhibitSchemaDump(prohibit bool) { schemaDumpProhibited.Store(prohibit) }

// prohibited prints the source framework's Prohibitable warning and returns
// the failure exit.
func prohibited(io *console.IO) error {
	io.Components().Warn("This command is prohibited from running in this environment.")
	return console.Exit(1)
}

type dbSeedCommand struct{ app *App }

func (*dbSeedCommand) Signature() string {
	return `db:seed
		{class? : The class name of the root seeder}
		{--class=Database\Seeders\DatabaseSeeder : The class name of the root seeder}
		{--database= : The database connection to seed}
		{--force : Force the operation to run when in production}`
}

func (*dbSeedCommand) Description() string { return "Seed the database with records" }

func (c *dbSeedCommand) Handle(ctx context.Context, io *console.IO) error {
	if seedProhibited.Load() {
		return prohibited(io)
	}
	if ok, err := confirmToProceed(c.app, io); err != nil || !ok {
		if err != nil {
			return err
		}
		return console.Exit(1)
	}
	requested := io.Argument("class")
	if requested == "" {
		requested = io.Option("class")
	}
	lookup := requested
	if !strings.Contains(lookup, `\`) {
		lookup = seed.Namespace + lookup
	}
	name, seeder, ok := seed.Lookup(lookup)
	if !ok {
		return console.Fail("Target class [%s] does not exist.", lookup)
	}

	io.Components().Info("Seeding database.")
	db := c.app.DB()
	previous := db.DefaultConnection()
	database := io.Option("database")
	if database == "" {
		database = config.Get[string](c.app.config, "database.default")
	}
	db.SetDefaultConnection(database)
	defer func() {
		if previous != "" {
			db.SetDefaultConnection(previous)
		}
	}()

	report := requested != seed.Namespace+seed.DefaultSeeder && requested != seed.DefaultSeeder
	runner := seed.NewRunner(seed.WithOutput(io), seed.WithContainer(c.app.Container()), seed.WithDatabase(db))
	if report {
		return runner.Call(ctx, seed.As(name, seeder))
	}
	return runner.CallSilent(ctx, seeder)
}

type makeSeederCommand struct{ app *App }

func (*makeSeederCommand) Signature() string {
	return `make:seeder {name : The name of the seeder}`
}

func (*makeSeederCommand) Description() string { return "Create a new seeder class" }

var goIdentRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// goKeywords are the names make:seeder refuses, the source framework's
// reserved PHP names.
var goKeywords = map[string]bool{
	"break": true, "case": true, "chan": true, "const": true, "continue": true, "default": true,
	"defer": true, "else": true, "fallthrough": true, "for": true, "func": true, "go": true, "goto": true,
	"if": true, "import": true, "interface": true, "map": true, "package": true, "range": true,
	"return": true, "select": true, "struct": true, "switch": true, "type": true, "var": true,
}

// seederStub is the file make:seeder writes. A stubs/seeder.go.stub file
// in the base path replaces it; {{ package }}, {{ class }} and {{ name }}
// are substituted.
const seederStub = `package {{ package }}

import (
	"context"

	"github.com/samehelhawary/golara-framework/database/seed"
)

func init() { seed.Register("{{ name }}", {{ class }}{}) }

// {{ class }} seeds the database.
type {{ class }} struct{}

// Run seeds the database.
func ({{ class }}) Run(ctx context.Context) error {
	return nil
}
`

func (c *makeSeederCommand) Handle(_ context.Context, io *console.IO) error {
	name := strings.TrimSpace(io.Argument("name"))
	name = strings.TrimSuffix(strings.TrimSuffix(name, ".go"), ".php")
	name = strings.TrimPrefix(name, seed.Namespace)
	if goKeywords[name] {
		return console.Fail(`The name "%s" is reserved by Go.`, name)
	}
	if !goIdentRe.MatchString(name) {
		return console.Fail(`The name "%s" is not a valid Go type name.`, name)
	}
	dir := c.app.DatabasePath("seeders")
	if info, err := os.Stat(c.app.DatabasePath("seeds")); err == nil && info.IsDir() {
		dir = c.app.DatabasePath("seeds")
	}
	path := filepath.Join(dir, str.Snake(name)+".go")
	if _, err := os.Stat(path); err == nil {
		return console.Fail("Seeder already exists.")
	}
	stub := seederStub
	if custom, err := os.ReadFile(c.app.BasePath("stubs", "seeder.go.stub")); err == nil {
		stub = string(custom)
	}
	content := strings.NewReplacer(
		"{{ package }}", filepath.Base(dir), "{{ class }}", name, "{{ name }}", name,
	).Replace(stub)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return err
	}
	io.Components().Info("Seeder [" + path + "] created successfully.")
	return nil
}

type schemaDumpCommand struct{ app *App }

func (*schemaDumpCommand) Signature() string {
	return `schema:dump
		{--database= : The database connection to use}
		{--path= : The path where the schema dump file should be stored}
		{--prune : Delete all existing migration files}
		{--without-migration-data : Dump the schema without the migration data}`
}

func (*schemaDumpCommand) Description() string { return "Dump the given database schema" }

// migrationFileRe matches the files schema:dump --prune deletes: migration
// files named "YYYY_MM_DD_HHMMSS_name" (Go, or SQL up/down files).
var migrationFileRe = regexp.MustCompile(`^\d{4}_\d{2}_\d{2}_\d{6}_[A-Za-z0-9_]+(\.up|\.down)?\.(go|sql)$`)

func (c *schemaDumpCommand) Handle(ctx context.Context, io *console.IO) error {
	if schemaDumpProhibited.Load() {
		return prohibited(io)
	}
	conn, err := c.app.DB().Connection(io.Option("database"))
	if err != nil {
		return err
	}
	state, err := schema.StateFor(conn, schema.StateOptions{
		MigrationTable:       migrationTable(c.app.config),
		WithoutMigrationData: io.OptionBool("without-migration-data"),
		Output:               io.Output().Writer(),
	})
	if err != nil {
		return err
	}
	path := io.Option("path")
	if path == "" {
		path = c.app.DatabasePath("schema", conn.Name()+"-schema.sql")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := state.Dump(ctx, conn, path); err != nil {
		return err
	}
	info := "Database schema dumped"
	if io.OptionBool("prune") {
		if err := pruneMigrations(c.app.DatabasePath("migrations")); err != nil {
			return err
		}
		info += " and pruned"
	}
	io.Components().Info(info + " successfully.")
	return nil
}

// migrationTable reads database.migrations: a table name, or a map with a
// "table" key.
func migrationTable(r *config.Repository) string {
	switch v := r.Get("database.migrations").(type) {
	case string:
		if v != "" {
			return v
		}
	case map[string]any:
		if t, ok := v["table"].(string); ok && t != "" {
			return t
		}
	}
	return "migrations"
}

// pruneMigrations deletes the migration files of dir. The source framework
// deletes the whole directory; Go migrations live in a package that may hold
// other files, so only files named like migrations are removed, and the
// directory only when nothing else is left in it.
func pruneMigrations(dir string) error {
	entries, err := os.ReadDir(dir)
	if stderrors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	left := 0
	for _, e := range entries {
		if e.IsDir() || !migrationFileRe.MatchString(e.Name()) {
			left++
			continue
		}
		if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
			return err
		}
	}
	if left == 0 {
		return os.Remove(dir)
	}
	return nil
}
