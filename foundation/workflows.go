package foundation

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/config/env"
	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/database/migrate"
	"github.com/samehelhawary/golara-framework/workflow"
)

// Workflows returns the application's workflow manager, the package
// default of workflow.Start and workflow.Find.
func (a *App) Workflows() *workflow.Manager { return a.workflows }

// defaultWorkflowConfig is the configuration of durable workflows: the
// database store (its tables have the prefix, "workflow" by default, and
// make:workflow-tables writes their migration), or the memory store,
// the default when APP_ENV is testing.
func defaultWorkflowConfig(e *env.Env) map[string]any {
	store := "database"
	if e.String("APP_ENV", "production") == "testing" {
		store = "memory"
	}
	return map[string]any{
		"store": e.String("WORKFLOW_STORE", store),
		"database": map[string]any{
			"connection": e.String("DB_WORKFLOW_CONNECTION", ""),
			"prefix":     e.String("DB_WORKFLOW_PREFIX", "workflow"),
		},
		"queue": map[string]any{
			"connection": e.String("WORKFLOW_QUEUE_CONNECTION", ""),
			"queue":      e.String("WORKFLOW_QUEUE", ""),
		},
		// workflow:resume-stalled every minute, in applications with
		// workflows.
		"resume_stalled": e.Bool("WORKFLOW_RESUME_STALLED", true),
		// The route a resume URL (workflow.ResumeURL) posts to.
		"routes": map[string]any{
			"enabled": e.Bool("WORKFLOW_ROUTES", true),
			"prefix":  e.String("WORKFLOW_PATH", "_workflow"),
		},
	}
}

// registerWorkflows builds the workflow manager from the configuration
// and makes it the package default; errors it cannot return go to the
// exception handler. An application with workflows gets the resume
// route, outside the web group: its token is the credential.
func (a *App) registerWorkflows() error {
	var store workflow.Store
	switch name := config.Get(a.config, "workflow.store", "database"); name {
	case "memory":
		store = workflow.NewMemory()
	case "database":
		store = workflow.NewDatabase(a.db, workflow.DatabaseOptions{
			Connection: config.Get(a.config, "workflow.database.connection", ""),
			Prefix:     workflowPrefix(a) + "_",
		})
	default:
		return fmt.Errorf("foundation: workflow store %q: use database or memory", name)
	}
	m := workflow.New(store,
		workflow.WithQueue(config.Get(a.config, "workflow.queue.connection", ""), config.Get(a.config, "workflow.queue.queue", "")),
		workflow.ReportErrorsUsing(a.handler.Report),
		workflow.WithRouter(a.router),
		workflow.WithEvents(a.events),
	)
	// The route of resume URLs, for an application with workflows (they
	// register in init functions, before the application is built).
	if config.Get(a.config, "workflow.routes.enabled", true) && len(workflow.Names()) > 0 {
		workflow.Routes(a.router, config.Get(a.config, "workflow.routes.prefix", "_workflow"))
	}
	a.workflows = m
	container.Instance(a.container, m)
	workflow.SetDefault(m)
	return nil
}

// scheduleWorkflows schedules workflow:resume-stalled every minute in
// an application with workflows: it queues the runs whose advance was
// lost.
func (a *App) scheduleWorkflows() {
	if len(workflow.Names()) > 0 && config.Get(a.config, "workflow.resume_stalled", true) {
		a.Schedule().Command("workflow:resume-stalled").EveryMinute()
	}
}

func workflowPrefix(a *App) string {
	if p := config.Get(a.config, "workflow.database.prefix", "workflow"); p != "" {
		return p
	}
	return "workflow"
}

func workflowCommands(a *App) []console.Command {
	return append([]console.Command{&makeWorkflowTablesCommand{app: a}}, workflowOpsCommands(a)...)
}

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

// makeWorkflowTablesCommand writes the migration of the workflow
// tables (alias workflow:table), with the configured prefix.
type makeWorkflowTablesCommand struct{ app *App }

func (*makeWorkflowTablesCommand) Signature() string { return "make:workflow-tables" }

func (*makeWorkflowTablesCommand) Description() string {
	return "Create a migration for the workflow database tables"
}

func (*makeWorkflowTablesCommand) Aliases() []string { return []string{"workflow:table"} }

func (c *makeWorkflowTablesCommand) Handle(_ context.Context, io *console.IO) error {
	prefix := workflowPrefix(c.app)
	dir := c.app.DatabasePath("migrations")
	if matches, _ := filepath.Glob(filepath.Join(dir, "*_*_*_*_create_"+prefix+"_table.go")); len(matches) > 0 {
		io.Components().Error("Migration already exists.")
		return console.Exit(1)
	}
	stubs, err := os.MkdirTemp("", "golara-workflow-stub")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stubs)
	if err := os.WriteFile(filepath.Join(stubs, "migration.create.stub"), []byte(workflowTablesStub), 0o600); err != nil {
		return err
	}
	creator := &migrate.Creator{CustomStubPath: stubs, Now: c.app.migrationNow}
	if _, err := creator.Create("create_"+prefix+"_table", dir, migrate.CreateOptions{Table: prefix, Create: true}); err != nil {
		return console.Fail("%s", err.Error())
	}
	io.Components().Info("Migration created successfully.")
	return nil
}
