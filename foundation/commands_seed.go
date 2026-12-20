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
)

// seedCommands returns the seeding and schema state commands (db:seed,
// make:seeder, schema:dump).
func seedCommands(a *App) []console.Command {
	return []console.Command{
		&dbSeedCommand{app: a},
		&schemaDumpCommand{app: a},
	}
}

var (
	seedProhibited       atomic.Bool
	schemaDumpProhibited atomic.Bool
)

// ProhibitSeeding stops db:seed from running, the source framework's
// SeedCommand::prohibit(). Call it from a provider in production. With no
// argument it prohibits; ProhibitSeeding(false) allows seeding again.
func ProhibitSeeding(prohibit ...bool) { seedProhibited.Store(len(prohibit) == 0 || prohibit[0]) }

// ProhibitSchemaDump stops schema:dump from running, the source framework's
// DumpCommand::prohibit(). With no argument it prohibits;
// ProhibitSchemaDump(false) allows the dump again.
func ProhibitSchemaDump(prohibit ...bool) {
	schemaDumpProhibited.Store(len(prohibit) == 0 || prohibit[0])
}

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
	if err := replaceFile(path, func(tmp string) error { return state.Dump(ctx, conn, tmp) }); err != nil {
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

// replaceFile lets write fill a new file beside path, and moves it to path
// only when write succeeds: a failed dump leaves no empty or half-written
// schema file for "migrate" to load, and an older dump stays as it was.
func replaceFile(path string, write func(tmp string) error) error {
	tmp := path + ".partial"
	if err := write(tmp); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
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
