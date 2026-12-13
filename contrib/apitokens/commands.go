package apitokens

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/database/migrate"
	"github.com/samehelhawary/golara-framework/foundation"
)

// Commands returns the console commands of the package, for
// foundation.Builder.WithCommands: tokens:prune-expired and
// make:tokens-table.
func Commands() []console.Command {
	return []console.Command{&pruneExpiredCommand{}, &makeTableCommand{}}
}

// pruneExpiredCommand is the source framework's prune-expired command.
type pruneExpiredCommand struct{}

func (*pruneExpiredCommand) Signature() string {
	return `tokens:prune-expired
		{--hours=24 : The number of hours to retain expired tokens}`
}

func (*pruneExpiredCommand) Description() string {
	return "Prune tokens expired for more than specified number of hours"
}

func (*pruneExpiredCommand) Handle(ctx context.Context, io *console.IO) error {
	m := Default()
	if m == nil {
		return console.Fail("%s", ErrNotInstalled.Error())
	}
	hours, err := strconv.Atoi(io.Option("hours"))
	if err != nil || hours < 0 {
		return console.Fail("The --hours option must be a whole number of hours.")
	}
	n, err := m.PruneExpired(ctx, time.Duration(hours)*time.Hour)
	if err != nil {
		return err
	}
	io.Components().Info("Tokens expired for more than [" + strconv.Itoa(hours) + " hours] pruned successfully (" + strconv.FormatInt(n, 10) + " deleted).")
	return nil
}

// makeTableCommand writes the migration of the tokens table into the
// application, as make:cache-table does for the cache table.
type makeTableCommand struct{}

func (*makeTableCommand) Signature() string { return "make:tokens-table" }

func (*makeTableCommand) Description() string {
	return "Create a migration for the personal access tokens database table"
}

func (*makeTableCommand) Aliases() []string { return []string{"tokens:table"} }

func (*makeTableCommand) Handle(ctx context.Context, io *console.IO) error {
	app := foundation.FromContext(ctx)
	if app == nil {
		return console.Fail("make:tokens-table needs the application")
	}
	table := DefaultTable
	if m := Default(); m != nil {
		table = m.cfg.table()
	}
	dir := app.DatabasePath("migrations")
	if matches, _ := filepath.Glob(filepath.Join(dir, "*_*_*_*_create_"+table+"_table.go")); len(matches) > 0 {
		io.Components().Error("Migration already exists.")
		return console.Exit(1)
	}
	stubs, err := os.MkdirTemp("", "golara-apitokens-stub")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stubs)
	if err := os.WriteFile(filepath.Join(stubs, "migration.create.stub"), []byte(tableStub), 0o600); err != nil {
		return err
	}
	creator := &migrate.Creator{CustomStubPath: stubs}
	if _, err := creator.Create("create_"+table+"_table", dir, migrate.CreateOptions{Table: table, Create: true}); err != nil {
		return console.Fail("%s", err.Error())
	}
	io.Components().Info("Migration created successfully.")
	return nil
}
