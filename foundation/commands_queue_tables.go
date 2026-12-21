package foundation

import (
	"context"
	"os"
	"path/filepath"

	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/database/migrate"
)

func queueTableCommands(a *App) []console.Command {
	return []console.Command{&makeQueueTableCommand{app: a}}
}

// queueTableStub is the source framework's jobs table migration stub, as a
// Go migration (queue.Columns builds the same table).
const queueTableStub = `package migrations

import (
	"context"

	"github.com/samehelhawary/golara-framework/database/migrate"
	"github.com/samehelhawary/golara-framework/database/schema"
)

func init() {
	migrate.Register("{{ migration }}",
		// Run the migrations.
		func(ctx context.Context, s *schema.Builder) error {
			return s.Create(ctx, "{{ table }}", func(t *schema.Blueprint) {
				t.BigIncrements("id")
				t.String("queue").Index()
				t.LongText("payload")
				t.UnsignedSmallInteger("attempts")
				t.UnsignedInteger("reserved_at").Nullable()
				t.UnsignedInteger("available_at")
				t.UnsignedInteger("created_at")
			})
		},
		// Reverse the migrations.
		func(ctx context.Context, s *schema.Builder) error {
			return s.DropIfExists(ctx, "{{ table }}")
		},
	)
}
`

// makeQueueTableCommand is the source framework's make:queue-table (alias
// queue:table): it writes the migration creating the jobs table of the
// database queue driver.
type makeQueueTableCommand struct{ app *App }

func (*makeQueueTableCommand) Signature() string { return "make:queue-table" }

func (*makeQueueTableCommand) Description() string {
	return "Create a migration for the queue jobs database table"
}

func (*makeQueueTableCommand) Aliases() []string { return []string{"queue:table"} }

func (c *makeQueueTableCommand) Handle(_ context.Context, io *console.IO) error {
	table, _ := c.app.Config().String("queue.connections.database.table")
	if table == "" {
		table = "jobs"
	}
	dir := c.app.DatabasePath("migrations")
	patterns := []string{filepath.Join(dir, "*_*_*_*_create_"+table+"_table.go")}
	if table == "jobs" {
		patterns = append(patterns, filepath.Join(dir, "0001_01_01_000002_create_jobs_table.go"))
	}
	for _, p := range patterns {
		if matches, _ := filepath.Glob(p); len(matches) > 0 {
			io.Components().Error("Migration already exists.")
			return console.Exit(1)
		}
	}
	stubs, err := os.MkdirTemp("", "golara-queue-stub")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stubs)
	if err := os.WriteFile(filepath.Join(stubs, "migration.create.stub"), []byte(queueTableStub), 0o600); err != nil {
		return err
	}
	creator := &migrate.Creator{CustomStubPath: stubs, Now: c.app.migrationNow}
	if _, err := creator.Create("create_"+table+"_table", dir, migrate.CreateOptions{Table: table, Create: true}); err != nil {
		return console.Fail("%s", err.Error())
	}
	io.Components().Info("Migration created successfully.")
	return nil
}
