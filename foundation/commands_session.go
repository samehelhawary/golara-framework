package foundation

import (
	"context"
	"os"
	"path/filepath"

	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/database/migrate"
)

// sessionTableStub is the source framework's session table migration
// stub, as a Go migration.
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

// makeSessionTableCommand is the source framework's make:session-table
// (alias session:table): it writes the migration creating the sessions
// table used by the database session driver.
type makeSessionTableCommand struct{ app *App }

func (*makeSessionTableCommand) Signature() string { return "make:session-table" }

func (*makeSessionTableCommand) Description() string {
	return "Create a migration for the session database table"
}

func (*makeSessionTableCommand) Aliases() []string { return []string{"session:table"} }

func (c *makeSessionTableCommand) Handle(_ context.Context, io *console.IO) error {
	table, _ := c.app.Config().String("session.table")
	if table == "" {
		table = "sessions"
	}
	dir := c.app.DatabasePath("migrations")
	if matches, _ := filepath.Glob(filepath.Join(dir, "*_*_*_*_create_"+table+"_table.go")); len(matches) > 0 {
		io.Components().Error("Migration already exists.")
		return console.Exit(1)
	}
	stubs, err := os.MkdirTemp("", "golara-session-stub")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stubs)
	if err := os.WriteFile(filepath.Join(stubs, "migration.create.stub"), []byte(sessionTableStub), 0o600); err != nil {
		return err
	}
	creator := &migrate.Creator{CustomStubPath: stubs, Now: c.app.migrationNow}
	if _, err := creator.Create("create_"+table+"_table", dir, migrate.CreateOptions{Table: table, Create: true}); err != nil {
		return console.Fail("%s", err.Error())
	}
	io.Components().Info("Migration created successfully.")
	return nil
}
