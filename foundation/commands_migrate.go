package foundation

import (
	"context"
	stderrors "errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"

	gomysql "github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/migrate"
	"github.com/samehelhawary/golara-framework/database/schema"
)

// migrationRegistry returns the registry the application's migrator runs;
// tests swap it.
var migrationRegistry = func() *migrate.Registry { return migrate.Default }

// prohibitDestructive is set by ProhibitDestructiveCommands.
var prohibitDestructive atomic.Bool

// ProhibitDestructiveCommands prohibits (or allows again, with false) the
// destructive database commands: db:wipe, migrate:fresh, migrate:refresh,
// migrate:reset and migrate:rollback. It is the source framework's
// DB::prohibitDestructiveCommands, typically called in production from a
// provider's Boot method. It is process-wide.
func ProhibitDestructiveCommands(prohibit ...bool) {
	prohibitDestructive.Store(len(prohibit) == 0 || prohibit[0])
}

// isProhibited is the source framework's Prohibitable trait.
func isProhibited(io *console.IO) bool {
	if !prohibitDestructive.Load() {
		return false
	}
	io.Components().Warn("This command is prohibited from running in this environment.")
	return true
}

// Migrator returns a migrator for the application: it runs the migrations
// registered with migrate.Register (the migrate.Default registry) on the
// application's database, recording them in the table configured at
// database.migrations.table. Each call returns a new migrator.
func (a *App) Migrator() *migrate.Migrator {
	return migrate.New(migrationRegistry(), migrate.NewRepository(a.DB(), a.migrationTable()), a.DB())
}

// migrationTable reads database.migrations.table, or the older string form
// database.migrations.
func (a *App) migrationTable() string {
	switch v := a.config.Get("database.migrations").(type) {
	case string:
		return v
	case map[string]any:
		if t, ok := v["table"].(string); ok && t != "" {
			return t
		}
	}
	return migrate.DefaultTable
}

// migrateCommands returns the migration commands (migrate, migrate:*,
// make:migration) and db:wipe, which migrate:fresh uses.
func migrateCommands(a *App) []console.Command {
	return []console.Command{
		&migrateCommand{app: a},
		&migrateInstallCommand{app: a},
		&migrateRollbackCommand{app: a},
		&migrateResetCommand{app: a},
		&migrateRefreshCommand{app: a},
		&migrateFreshCommand{app: a},
		&migrateStatusCommand{app: a},
		&makeMigrationCommand{app: a},
		&dbWipeCommand{app: a},
	}
}

// migrationPaths returns the --path values. The source framework resolves
// them against the base path unless --realpath is given; registered
// migrations match a relative path as a suffix of their file path, so the
// values are used as given (see migrate.Migration.MatchesPath).
func migrationPaths(io *console.IO) []string {
	var out []string
	for _, p := range io.OptionArray("path") {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// seederArgs returns the db:seed arguments for --seed and --seeder.
func seederArgs(io *console.IO, database string) []string {
	args := []string{"--force"}
	if s := io.Option("seeder"); s != "" {
		args = append(args, "--class="+s)
	}
	if database != "" {
		args = append(args, "--database="+database)
	}
	return args
}

func callChecked(ctx context.Context, io *console.IO, name string, args ...string) error {
	code, err := io.Call(ctx, name, args...)
	if err != nil {
		return err
	}
	return console.Exit(code)
}

// --- migrate ---------------------------------------------------------------

type migrateCommand struct{ app *App }

func (*migrateCommand) Signature() string {
	return `migrate
		{--database= : The database connection to use}
		{--force : Force the operation to run when in production}
		{--path=* : The path(s) to the migrations files to be executed}
		{--realpath : Indicate any provided migration file paths are pre-resolved absolute paths}
		{--schema-path= : The path to a schema dump file}
		{--schema-only : Only load the schema dump without running any migrations}
		{--pretend : Dump the SQL queries that would be run}
		{--seed : Indicates if the seed task should be re-run}
		{--seeder= : The class name of the root seeder}
		{--step : Force the migrations to be run so they can be rolled back individually}
		{--graceful : Return a successful exit code even if an error occurs}`
}

func (*migrateCommand) Description() string { return "Run the database migrations" }

// Isolation makes migrate accept --isolated, like the source framework's
// Isolatable migrate command.
func (*migrateCommand) Isolation() console.Isolation { return console.Isolation{} }

func (c *migrateCommand) Handle(ctx context.Context, io *console.IO) error {
	ok, err := confirmToProceed(c.app, io)
	if err != nil || !ok {
		if err == nil {
			err = console.Exit(1)
		}
		return err
	}
	if err := c.runMigrations(ctx, io); err != nil {
		if io.OptionBool("graceful") {
			io.Components().Warn(err.Error())
			return nil
		}
		return err
	}
	return nil
}

func (c *migrateCommand) runMigrations(ctx context.Context, io *console.IO) error {
	m := c.app.Migrator()
	db := io.Option("database")
	return m.UsingConnection(db, func() error {
		if err := c.prepareDatabase(ctx, io, m); err != nil {
			return err
		}
		if !io.OptionBool("schema-only") {
			_, err := m.SetOutput(migrate.ConsoleOutput(io)).Run(ctx, migrate.RunOptions{
				Paths:   migrationPaths(io),
				Pretend: io.OptionBool("pretend"),
				Step:    io.OptionBool("step"),
			})
			if err != nil {
				return err
			}
		}
		if io.OptionBool("seed") && !io.OptionBool("pretend") {
			return callChecked(ctx, io, "db:seed", seederArgs(io, "")...)
		}
		return nil
	})
}

func (c *migrateCommand) prepareDatabase(ctx context.Context, io *console.IO, m *migrate.Migrator) error {
	exists, err := c.repositoryExists(ctx, io, m)
	if err != nil {
		return err
	}
	if !exists {
		io.Components().Info("Preparing database.")
		err := io.Components().Task("Creating migration table", func() error {
			args := []string{}
			if db := io.Option("database"); db != "" {
				args = append(args, "--database="+db)
			}
			code, err := io.CallSilently(ctx, "migrate:install", args...)
			if err != nil {
				return err
			}
			return console.Exit(code)
		})
		if err != nil {
			return err
		}
		io.NewLine()
	}
	ran, err := m.HasRunAnyMigrations(ctx)
	if err != nil {
		return err
	}
	if !ran && !io.OptionBool("pretend") {
		return c.loadSchemaState(ctx, io, m)
	}
	return nil
}

// repositoryExists checks the migrations table, offering to create a
// missing database once, like the source framework.
func (c *migrateCommand) repositoryExists(ctx context.Context, io *console.IO, m *migrate.Migrator) (bool, error) {
	exists, err := m.RepositoryExists(ctx)
	if err == nil {
		return exists, nil
	}
	created, herr := c.handleMissingDatabase(ctx, io, m, err)
	if herr != nil {
		return false, herr
	}
	if !created {
		return false, err
	}
	return m.RepositoryExists(ctx)
}

func (c *migrateCommand) handleMissingDatabase(ctx context.Context, io *console.IO, m *migrate.Migrator, cause error) (bool, error) {
	var missing *database.SQLiteDatabaseDoesNotExistError
	if stderrors.As(cause, &missing) {
		return c.createMissingSQLiteDatabase(io, m, missing.Path)
	}
	conn, err := m.ResolveConnection("")
	if err != nil {
		return false, nil //nolint:nilerr // report the original error
	}
	if !databaseIsMissing(conn, cause) {
		return false, nil
	}
	return c.createMissingServerDatabase(ctx, io, m, conn)
}

// databaseIsMissing reports whether cause is MySQL's unknown database
// (1049) or Postgres's invalid catalog name (3D000) for conn's database.
func databaseIsMissing(conn *database.Connection, cause error) bool {
	switch conn.DriverName() {
	case "mysql", "mariadb":
		var me *gomysql.MySQLError
		return stderrors.As(cause, &me) && me.Number == 1049
	case "pgsql":
		var pe *pgconn.PgError
		return stderrors.As(cause, &pe) && pe.Code == "3D000" && strings.Contains(pe.Message, `"`+conn.DatabaseName()+`"`)
	}
	return false
}

func (c *migrateCommand) createMissingSQLiteDatabase(io *console.IO, m *migrate.Migrator, path string) (bool, error) {
	if !io.OptionBool("force") {
		if !io.Interactive() {
			return false, nil
		}
		io.Components().Warn("The SQLite database configured for this application does not exist: " + path)
		ok, err := io.Confirm("Would you like to create it?", true)
		if err != nil {
			return false, err
		}
		if !ok {
			io.Components().Info("Operation cancelled. No database was created.")
			return false, stderrors.New("Database was not created. Aborting migration.") //nolint:revive,staticcheck // the source framework's message
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return false, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return false, err
	}
	if err := f.Close(); err != nil {
		return false, err
	}
	return true, c.app.DB().Purge(m.Connection())
}

func (c *migrateCommand) createMissingServerDatabase(ctx context.Context, io *console.IO, m *migrate.Migrator, conn *database.Connection) (bool, error) {
	if !io.OptionBool("force") {
		if !io.Interactive() {
			return false, nil
		}
		io.Components().Warn(fmt.Sprintf("The database '%s' does not exist on the '%s' connection.", conn.DatabaseName(), conn.Name()))
		ok, err := io.Confirm("Would you like to create it?", true)
		if err != nil {
			return false, err
		}
		if !ok {
			io.Components().Info("Operation cancelled. No database was created.")
			return false, stderrors.New("Database was not created. Aborting migration.") //nolint:revive,staticcheck // the source framework's message
		}
	}
	cfg := conn.Config()
	name := cfg.Database
	var stmt string
	switch conn.DriverName() {
	case "pgsql":
		stmt = `CREATE DATABASE "` + strings.ReplaceAll(name, `"`, `""`) + `"`
		setDatabase(&cfg, "postgres")
	default:
		stmt = "CREATE DATABASE IF NOT EXISTS `" + strings.ReplaceAll(name, "`", "``") + "`"
		setDatabase(&cfg, "")
	}
	server, err := database.Open(cfg)
	if err != nil {
		return false, err
	}
	err = server.Unprepared(ctx, stmt)
	if cerr := server.Disconnect(); err == nil {
		err = cerr
	}
	if err != nil {
		return false, err
	}
	return true, c.app.DB().Purge(m.Connection())
}

// setDatabase points cfg and its read/write entries at another database.
func setDatabase(cfg *database.ConnectionConfig, name string) {
	cfg.Database = name
	for i := range cfg.Read {
		cfg.Read[i].Database = name
	}
	for i := range cfg.Write {
		cfg.Write[i].Database = name
	}
}

// loadSchemaState loads database/schema/{connection}-schema.sql (or .dump,
// or --schema-path) into a database that has run no migrations.
func (c *migrateCommand) loadSchemaState(ctx context.Context, io *console.IO, m *migrate.Migrator) error {
	conn, err := m.ResolveConnection("")
	if err != nil {
		return err
	}
	if conn.DriverName() == "sqlsrv" {
		return nil
	}
	path := schemaPath(c.app, io, conn)
	if fi, err := os.Stat(path); err != nil || fi.IsDir() {
		return nil
	}
	io.Components().Info("Loading stored database schemas.")
	err = io.Components().Task(path, func() error {
		if err := m.DeleteRepository(ctx); err != nil {
			return err
		}
		state, err := schema.StateFor(conn, schema.StateOptions{MigrationTable: m.Repository().Table()})
		if err != nil {
			return err
		}
		return state.Load(ctx, conn, path)
	})
	if err != nil {
		return err
	}
	io.NewLine()
	return nil
}

// schemaPath is --schema-path, database/schema/{name}-schema.dump when it
// exists, or database/schema/{name}-schema.sql.
func schemaPath(a *App, io *console.IO, conn *database.Connection) string {
	if p := io.Option("schema-path"); p != "" {
		return p
	}
	if p := a.DatabasePath("schema", conn.Name()+"-schema.dump"); fileExists(p) {
		return p
	}
	return a.DatabasePath("schema", conn.Name()+"-schema.sql")
}

func fileExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && !fi.IsDir()
}

// --- migrate:install -------------------------------------------------------

type migrateInstallCommand struct{ app *App }

func (*migrateInstallCommand) Signature() string {
	return `migrate:install {--database= : The database connection to use}`
}

func (*migrateInstallCommand) Description() string { return "Create the migration repository" }

func (c *migrateInstallCommand) Handle(ctx context.Context, io *console.IO) error {
	repo := c.app.Migrator().Repository()
	repo.SetSource(io.Option("database"))
	exists, err := repo.RepositoryExists(ctx)
	if err != nil {
		return err
	}
	if !exists {
		if err := repo.CreateRepository(ctx); err != nil {
			return err
		}
	}
	io.Components().Info("Migration table created successfully.")
	return nil
}

// --- migrate:rollback ------------------------------------------------------

type migrateRollbackCommand struct{ app *App }

func (*migrateRollbackCommand) Signature() string {
	return `migrate:rollback
		{--database= : The database connection to use}
		{--force : Force the operation to run when in production}
		{--path=* : The path(s) to the migrations files to be executed}
		{--realpath : Indicate any provided migration file paths are pre-resolved absolute paths}
		{--pretend : Dump the SQL queries that would be run}
		{--step= : The number of migrations to be reverted}
		{--batch= : The batch of migrations (identified by their batch number) to be reverted}`
}

func (*migrateRollbackCommand) Description() string { return "Rollback the last database migration" }

// guard is the Prohibitable and ConfirmableTrait checks of the destructive
// commands.
func guard(a *App, io *console.IO) error {
	if isProhibited(io) {
		return console.Exit(1)
	}
	ok, err := confirmToProceed(a, io)
	if err != nil {
		return err
	}
	if !ok {
		return console.Exit(1)
	}
	return nil
}

func (c *migrateRollbackCommand) Handle(ctx context.Context, io *console.IO) error {
	if err := guard(c.app, io); err != nil {
		return err
	}
	m := c.app.Migrator()
	return m.UsingConnection(io.Option("database"), func() error {
		_, err := m.SetOutput(migrate.ConsoleOutput(io)).Rollback(ctx, migrate.RollbackOptions{
			Paths:   migrationPaths(io),
			Pretend: io.OptionBool("pretend"),
			Step:    intOption(io, "step"),
			Batch:   intOption(io, "batch"),
		})
		return err
	})
}

// intOption is PHP's (int) cast of an option: 0 when it is not a number.
func intOption(io *console.IO, name string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(io.Option(name)))
	return n
}

// --- migrate:reset ---------------------------------------------------------

type migrateResetCommand struct{ app *App }

func (*migrateResetCommand) Signature() string {
	return `migrate:reset
		{--database= : The database connection to use}
		{--force : Force the operation to run when in production}
		{--path=* : The path(s) to the migrations files to be executed}
		{--realpath : Indicate any provided migration file paths are pre-resolved absolute paths}
		{--pretend : Dump the SQL queries that would be run}`
}

func (*migrateResetCommand) Description() string { return "Rollback all database migrations" }

func (c *migrateResetCommand) Handle(ctx context.Context, io *console.IO) error {
	if err := guard(c.app, io); err != nil {
		return err
	}
	m := c.app.Migrator()
	return m.UsingConnection(io.Option("database"), func() error {
		exists, err := m.RepositoryExists(ctx)
		if err != nil {
			return err
		}
		if !exists {
			io.Components().Warn("Migration table not found.")
			return nil
		}
		_, err = m.SetOutput(migrate.ConsoleOutput(io)).Reset(ctx, migrationPaths(io), io.OptionBool("pretend"))
		return err
	})
}

// --- migrate:refresh -------------------------------------------------------

type migrateRefreshCommand struct{ app *App }

func (*migrateRefreshCommand) Signature() string {
	return `migrate:refresh
		{--database= : The database connection to use}
		{--force : Force the operation to run when in production}
		{--path=* : The path(s) to the migrations files to be executed}
		{--realpath : Indicate any provided migration file paths are pre-resolved absolute paths}
		{--seed : Indicates if the seed task should be re-run}
		{--seeder= : The class name of the root seeder}
		{--step= : The number of migrations to be reverted & re-run}`
}

func (*migrateRefreshCommand) Description() string { return "Reset and re-run all migrations" }

// pathArgs repeats --path and --database for the commands a command calls.
func pathArgs(io *console.IO, database string) []string {
	var args []string
	if database != "" {
		args = append(args, "--database="+database)
	}
	for _, p := range migrationPaths(io) {
		args = append(args, "--path="+p)
	}
	if io.OptionBool("realpath") {
		args = append(args, "--realpath")
	}
	return args
}

func (c *migrateRefreshCommand) Handle(ctx context.Context, io *console.IO) error {
	if err := guard(c.app, io); err != nil {
		return err
	}
	db := io.Option("database")
	if step := intOption(io, "step"); step > 0 {
		args := append(pathArgs(io, db), "--step="+strconv.Itoa(step), "--force")
		if err := callChecked(ctx, io, "migrate:rollback", args...); err != nil {
			return err
		}
	} else if err := callChecked(ctx, io, "migrate:reset", append(pathArgs(io, db), "--force")...); err != nil {
		return err
	}
	if err := callChecked(ctx, io, "migrate", append(pathArgs(io, db), "--force")...); err != nil {
		return err
	}
	if io.OptionBool("seed") || io.Option("seeder") != "" {
		return callChecked(ctx, io, "db:seed", seederArgs(io, db)...)
	}
	return nil
}

// --- migrate:fresh ---------------------------------------------------------

type migrateFreshCommand struct{ app *App }

func (*migrateFreshCommand) Signature() string {
	return `migrate:fresh
		{--database= : The database connection to use}
		{--drop-views : Drop all tables and views}
		{--drop-types : Drop all tables and types (Postgres only)}
		{--force : Force the operation to run when in production}
		{--path=* : The path(s) to the migrations files to be executed}
		{--realpath : Indicate any provided migration file paths are pre-resolved absolute paths}
		{--schema-path= : The path to a schema dump file}
		{--schema-only : Only load the schema dump without running any migrations}
		{--seed : Indicates if the seed task should be re-run}
		{--seeder= : The class name of the root seeder}
		{--step : Force the migrations to be run so they can be rolled back individually}`
}

func (*migrateFreshCommand) Description() string {
	return "Drop all tables and re-run all migrations"
}

func (c *migrateFreshCommand) Handle(ctx context.Context, io *console.IO) error {
	if err := guard(c.app, io); err != nil {
		return err
	}
	db := io.Option("database")
	m := c.app.Migrator()
	err := m.UsingConnection(db, func() error {
		exists, err := m.RepositoryExists(ctx)
		if err != nil || !exists {
			return nil //nolint:nilerr // like the source, a failing check means nothing to drop
		}
		io.NewLine()
		return io.Components().Task("Dropping all tables", func() error {
			args := []string{"--force"}
			if db != "" {
				args = append(args, "--database="+db)
			}
			if io.OptionBool("drop-views") {
				args = append(args, "--drop-views")
			}
			if io.OptionBool("drop-types") {
				args = append(args, "--drop-types")
			}
			code, err := io.CallSilently(ctx, "db:wipe", args...)
			if err != nil {
				return err
			}
			return console.Exit(code)
		})
	})
	if err != nil {
		return err
	}
	io.NewLine()
	args := append(pathArgs(io, db), "--force")
	if p := io.Option("schema-path"); p != "" {
		args = append(args, "--schema-path="+p)
	}
	if io.OptionBool("schema-only") {
		args = append(args, "--schema-only")
	}
	if io.OptionBool("step") {
		args = append(args, "--step")
	}
	if err := callChecked(ctx, io, "migrate", args...); err != nil {
		return err
	}
	if io.OptionBool("seed") || io.Option("seeder") != "" {
		return callChecked(ctx, io, "db:seed", seederArgs(io, db)...)
	}
	return nil
}

// --- migrate:status --------------------------------------------------------

type migrateStatusCommand struct{ app *App }

func (*migrateStatusCommand) Signature() string {
	return `migrate:status
		{--database= : The database connection to use}
		{--pending= : Only list pending migrations}
		{--path=* : The path(s) to the migrations files to use}
		{--realpath : Indicate any provided migration file paths are pre-resolved absolute paths}`
}

func (*migrateStatusCommand) Description() string { return "Show the status of each migration" }

func (c *migrateStatusCommand) Handle(ctx context.Context, io *console.IO) error {
	m := c.app.Migrator()
	pendingOnly := io.Input().OptionGiven("pending")
	return m.UsingConnection(io.Option("database"), func() error {
		exists, err := m.RepositoryExists(ctx)
		if err != nil {
			return err
		}
		if !exists {
			io.Components().Error("Migration table not found.")
			return console.Exit(1)
		}
		all, err := m.Status(ctx, migrationPaths(io)...)
		if err != nil {
			return err
		}
		rows := all[:0:0]
		for _, st := range all {
			if !pendingOnly || st.Pending {
				rows = append(rows, st)
			}
		}
		switch {
		case len(rows) > 0:
			io.NewLine()
			io.Components().TwoColumnDetail("<fg=gray>Migration name</>", "<fg=gray>Batch / Status</>")
			for _, st := range rows {
				io.Components().TwoColumnDetail(st.Name, statusLabel(st))
			}
			io.NewLine()
		case pendingOnly:
			io.Components().Info("No pending migrations")
		default:
			io.Components().Info("No migrations found")
		}
		if pendingOnly && len(rows) > 0 {
			// The source framework exits with the --pending value.
			return console.Exit(intOption(io, "pending"))
		}
		return nil
	})
}

func statusLabel(st migrate.MigrationStatus) string {
	switch {
	case st.Ran:
		return "[" + strconv.Itoa(st.Batch) + "] <fg=green;options=bold>Ran</>"
	case st.Skipped:
		return "<fg=gray;options=bold>Skipped</>"
	}
	return "<fg=yellow;options=bold>Pending</>"
}

// --- make:migration --------------------------------------------------------

type makeMigrationCommand struct{ app *App }

func (*makeMigrationCommand) Signature() string {
	return `make:migration
		{name : The name of the migration}
		{--create= : The table to be created}
		{--table= : The table to migrate}
		{--path= : The location where the migration file should be created}
		{--realpath : Indicate any provided migration file paths are pre-resolved absolute paths}`
}

func (*makeMigrationCommand) Description() string { return "Create a new migration file" }

func (*makeMigrationCommand) MissingArgumentQuestions() map[string]string {
	return map[string]string{"name": "What should the migration be named?"}
}

func (c *makeMigrationCommand) Handle(_ context.Context, io *console.IO) error {
	name := migrate.SnakeName(io.Argument("name"))
	table := io.Option("table")
	create := io.Option("create") != ""
	// --create=table is a shortcut for --table=table with the create stub.
	if table == "" && create {
		table = io.Option("create")
	}
	// Otherwise guess the table from names like create_users_table.
	if table == "" {
		table, create, _ = migrate.GuessTable(name)
	}
	creator := &migrate.Creator{CustomStubPath: c.app.BasePath("stubs")}
	file, err := creator.Create(name, c.migrationPath(io), table, create)
	if err != nil {
		return console.Fail("%s", err.Error())
	}
	io.Components().Info(fmt.Sprintf("Migration [%s] created successfully.", file))
	return nil
}

// migrationPath is --path (relative to the base path unless --realpath)
// or database/migrations.
func (c *makeMigrationCommand) migrationPath(io *console.IO) string {
	if p := io.Option("path"); p != "" {
		if io.OptionBool("realpath") || filepath.IsAbs(p) {
			return p
		}
		return c.app.BasePath(p)
	}
	return c.app.DatabasePath("migrations")
}

// --- db:wipe ---------------------------------------------------------------

type dbWipeCommand struct{ app *App }

func (*dbWipeCommand) Signature() string {
	return `db:wipe
		{--database= : The database connection to use}
		{--drop-views : Drop all tables and views}
		{--drop-types : Drop all tables and types (Postgres only)}
		{--force : Force the operation to run when in production}`
}

func (*dbWipeCommand) Description() string { return "Drop all tables, views, and types" }

func (c *dbWipeCommand) Handle(ctx context.Context, io *console.IO) error {
	if err := guard(c.app, io); err != nil {
		return err
	}
	db := io.Option("database")
	var names []string
	if db != "" {
		names = []string{db}
	}
	conn, err := c.app.DB().Connection(names...)
	if err != nil {
		return err
	}
	s := schema.For(conn)
	if io.OptionBool("drop-views") {
		if err := s.DropAllViews(ctx); err != nil {
			return err
		}
		io.Components().Info("Dropped all views successfully.")
	}
	if err := s.DropAllTables(ctx); err != nil {
		return err
	}
	io.Components().Info("Dropped all tables successfully.")
	if io.OptionBool("drop-types") {
		if err := s.DropAllTypes(ctx); err != nil {
			return err
		}
		io.Components().Info("Dropped all types successfully.")
	}
	return conn.Disconnect()
}
