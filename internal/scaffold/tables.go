package scaffold

import (
	"context"
	"os"
	"path/filepath"

	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/database/migrate"
)

// tableCommand is one of the make:*-table commands: it writes the
// migration of a table the framework's database drivers use.
type tableCommand struct {
	base
	spec tableSpec
}

// tableSpec describes a make:*-table command.
type tableSpec struct {
	command     string
	alias       string
	description string
	// table is the table's name in the default configuration.
	table string
	// option is the configuration value that renames the table; such a
	// command takes --table. "" is a table with a fixed name.
	option string
	// skeleton is the migration of a new application that already
	// creates the table under its default name.
	skeleton string
	stub     string
}

// The migrations of a new application that create the framework's tables.
const (
	skeletonCacheMigration = "0001_01_01_000001_create_cache_table.go"
	skeletonJobsMigration  = "0001_01_01_000002_create_jobs_table.go"
)

var tableSpecs = []tableSpec{
	{
		command: "make:cache-table", alias: "cache:table",
		description: "Create a migration for the cache database table",
		table:       "cache", skeleton: skeletonCacheMigration, stub: cacheTableStub,
	},
	{
		command: "make:features-table", alias: "features:table",
		description: "Create a migration for the features database table",
		table:       "features", option: "features.stores.database.table", stub: featuresTableStub,
	},
	{
		command: "make:notifications-table", alias: "notifications:table",
		description: "Create a migration for the notifications table",
		table:       "notifications", stub: notificationsTableStub,
	},
	{
		command: "make:queue-batches-table", alias: "queue:batches-table",
		description: "Create a migration for the batches database table",
		table:       "job_batches", option: "queue.batching.table", skeleton: skeletonJobsMigration, stub: batchesTableStub,
	},
	{
		command: "make:queue-failed-table", alias: "queue:failed-table",
		description: "Create a migration for the failed queue jobs database table",
		table:       "failed_jobs", option: "queue.failed.table", skeleton: skeletonJobsMigration, stub: failedJobsTableStub,
	},
	{
		command: "make:queue-table", alias: "queue:table",
		description: "Create a migration for the queue jobs database table",
		table:       "jobs", option: "queue.connections.database.table", skeleton: skeletonJobsMigration, stub: queueTableStub,
	},
	{
		command: "make:session-table", alias: "session:table",
		description: "Create a migration for the session database table",
		table:       "sessions", option: "session.table", stub: sessionTableStub,
	},
	{
		command: "make:workflow-tables", alias: "workflow:table",
		description: "Create a migration for the workflow database tables",
		table:       "workflow", option: "workflow.database.prefix", stub: workflowTablesStub,
	},
}

// TableCommands returns the make:*-table commands (make:cache-table,
// make:features-table, make:notifications-table, make:queue-table,
// make:queue-batches-table, make:queue-failed-table, make:session-table
// and make:workflow-tables) for a tool that runs
// without booting the application, the golara command. They write the
// migrations the application's own commands of the same names write.
//
// An application reads the names of the queue and session tables from its
// configuration; these commands cannot, so they use the names of the
// default configuration and take --table for a table the configuration
// renames. Do not register them in an application's console, which has
// its own.
func TableCommands(target func() Target) []console.Command {
	cmds := make([]console.Command, 0, len(tableSpecs))
	for _, s := range tableSpecs {
		cmds = append(cmds, &tableCommand{base: base{target: target}, spec: s})
	}
	return cmds
}

// TableStubs returns the migration stubs of the make:*-table commands by
// command name. The foundation package checks them against its own.
func TableStubs() map[string]string {
	out := make(map[string]string, len(tableSpecs))
	for _, s := range tableSpecs {
		out[s.command] = s.stub
	}
	return out
}

// Signature implements console.Command.
func (c *tableCommand) Signature() string {
	if c.spec.option == "" {
		return c.spec.command
	}
	return c.spec.command + `
		{--table= : The name of the table, when the configuration (` + c.spec.option + `) renames it}`
}

// Description implements console.Describer.
func (c *tableCommand) Description() string { return c.spec.description }

// Aliases implements console.Aliaser.
func (c *tableCommand) Aliases() []string { return []string{c.spec.alias} }

// Handle implements console.Command.
func (c *tableCommand) Handle(_ context.Context, io *console.IO) error {
	t := c.target()
	table := c.spec.table
	if c.spec.option != "" {
		if v := io.Option("table"); v != "" {
			table = v
		}
	}
	if !goIdentRe.MatchString(table) {
		return console.Fail(`The table name "%s" is not valid.`, table)
	}
	dir := t.DatabasePath("migrations")
	patterns := []string{filepath.Join(dir, "*_*_*_*_create_"+table+"_table.go")}
	if c.spec.skeleton != "" && table == c.spec.table {
		patterns = append(patterns, filepath.Join(dir, c.spec.skeleton))
	}
	for _, p := range patterns {
		if matches, _ := filepath.Glob(p); len(matches) > 0 {
			io.Components().Error("Migration already exists.")
			return console.Exit(1)
		}
	}
	// The creator reads its stub from a directory.
	stubs, err := os.MkdirTemp("", "golara-table-stub")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stubs)
	if err := os.WriteFile(filepath.Join(stubs, "migration.create.stub"), []byte(c.spec.stub), 0o600); err != nil {
		return err
	}
	creator := &migrate.Creator{CustomStubPath: stubs, Now: t.Now}
	if _, err := creator.Create("create_"+table+"_table", dir, migrate.CreateOptions{Table: table, Create: true}); err != nil {
		return console.Fail("%s", err.Error())
	}
	io.Components().Info("Migration created successfully.")
	return nil
}

// The stubs below are the ones the foundation package's commands of the
// same names use; a test there fails when they differ.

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

const failedJobsTableStub = `package migrations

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
				t.ID()
				t.String("uuid").Unique()
				t.String("connection")
				t.String("queue")
				t.LongText("payload")
				t.LongText("exception")
				t.Timestamp("failed_at").UseCurrent()

				t.Index([]string{"connection", "queue", "failed_at"})
			})
		},
		// Reverse the migrations.
		func(ctx context.Context, s *schema.Builder) error {
			return s.DropIfExists(ctx, "{{ table }}")
		},
	)
}
`

const batchesTableStub = `package migrations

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
				t.String("id").Primary()
				t.String("name")
				t.Integer("total_jobs")
				t.Integer("pending_jobs")
				t.Integer("failed_jobs")
				t.LongText("failed_job_ids")
				t.MediumText("options").Nullable()
				t.Integer("cancelled_at").Nullable()
				t.Integer("created_at")
				t.Integer("finished_at").Nullable()
			})
		},
		// Reverse the migrations.
		func(ctx context.Context, s *schema.Builder) error {
			return s.DropIfExists(ctx, "{{ table }}")
		},
	)
}
`

const cacheTableStub = `package migrations

import (
	"context"

	"github.com/samehelhawary/golara-framework/database/migrate"
	"github.com/samehelhawary/golara-framework/database/schema"
)

func init() {
	migrate.Register("{{ migration }}",
		// Run the migrations.
		func(ctx context.Context, s *schema.Builder) error {
			if err := s.Create(ctx, "cache", func(t *schema.Blueprint) {
				t.String("key").Primary()
				t.MediumText("value")
				t.BigInteger("expiration").Index()
			}); err != nil {
				return err
			}
			return s.Create(ctx, "cache_locks", func(t *schema.Blueprint) {
				t.String("key").Primary()
				t.String("owner")
				t.BigInteger("expiration").Index()
			})
		},
		// Reverse the migrations.
		func(ctx context.Context, s *schema.Builder) error {
			if err := s.DropIfExists(ctx, "cache"); err != nil {
				return err
			}
			return s.DropIfExists(ctx, "cache_locks")
		},
	)
}
`

const sessionTableStub = `package migrations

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
				t.String("id").Primary()
				t.ForeignID("user_id").Nullable().Index()
				t.String("ip_address", 45).Nullable()
				t.Text("user_agent").Nullable()
				t.LongText("payload")
				t.Integer("last_activity").Index()
			})
		},
		// Reverse the migrations.
		func(ctx context.Context, s *schema.Builder) error {
			return s.DropIfExists(ctx, "{{ table }}")
		},
	)
}
`

const notificationsTableStub = `package migrations

import (
	"context"

	"github.com/samehelhawary/golara-framework/database/migrate"
	"github.com/samehelhawary/golara-framework/database/schema"
)

func init() {
	migrate.Register("{{ migration }}",
		// Run the migrations.
		func(ctx context.Context, s *schema.Builder) error {
			return s.Create(ctx, "notifications", func(t *schema.Blueprint) {
				t.UUID("id").Primary()
				t.String("type")
				t.Morphs("notifiable")
				t.Text("data")
				t.Timestamp("read_at").Nullable()
				t.Timestamps()
			})
		},
		// Reverse the migrations.
		func(ctx context.Context, s *schema.Builder) error {
			return s.DropIfExists(ctx, "notifications")
		},
	)
}
`

// featuresTableStub is the migration of the features table of the
// database feature store.
const featuresTableStub = `package migrations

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
				t.ID()
				t.String("name")
				t.String("scope")
				t.Text("value")
				t.Timestamps()
				t.Unique([]string{"name", "scope"})
			})
		},
		// Reverse the migrations.
		func(ctx context.Context, s *schema.Builder) error {
			return s.DropIfExists(ctx, "{{ table }}")
		},
	)
}
`

// workflowTablesStub is the migration of the database workflow store's
// tables; {{ table }} is their prefix, without the underscore.
const workflowTablesStub = `package migrations

import (
	"context"

	"github.com/samehelhawary/golara-framework/database/migrate"
	"github.com/samehelhawary/golara-framework/database/schema"
	"github.com/samehelhawary/golara-framework/workflow"
)

func init() {
	migrate.Register("{{ migration }}",
		// Run the migrations.
		func(ctx context.Context, s *schema.Builder) error {
			return workflow.CreateTables(ctx, s, "{{ table }}_")
		},
		// Reverse the migrations.
		func(ctx context.Context, s *schema.Builder) error {
			return workflow.DropTables(ctx, s, "{{ table }}_")
		},
	)
}
`
