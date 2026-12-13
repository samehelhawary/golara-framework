package apitokens

import (
	"context"

	"github.com/samehelhawary/golara-framework/database/schema"
)

// MigrationName is the name to register the tokens table migration
// under when the application does not write its own file.
const MigrationName = "2026_01_01_000000_create_personal_access_tokens_table"

// Columns adds the columns of the tokens table to a blueprint: the source
// framework's personal access tokens migration.
func Columns(t *schema.Blueprint) {
	t.ID()
	t.Morphs("tokenable")
	t.Text("name")
	t.String("token", 64).Unique()
	t.Text("abilities").Nullable()
	t.Timestamp("last_used_at").Nullable()
	t.Timestamp("expires_at").Nullable().Index()
	t.Timestamps()
}

// CreateTable is the up step of the tokens table migration, creating
// DefaultTable:
//
//	migrate.Register(apitokens.MigrationName, apitokens.CreateTable, apitokens.DropTable)
func CreateTable(ctx context.Context, s *schema.Builder) error {
	return s.Create(ctx, DefaultTable, Columns)
}

// DropTable is the down step of the tokens table migration.
func DropTable(ctx context.Context, s *schema.Builder) error {
	return s.DropIfExists(ctx, DefaultTable)
}

// tableStub is the migration make:tokens-table writes, as a Go migration
// the application owns.
const tableStub = `package migrations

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
				t.Morphs("tokenable")
				t.Text("name")
				t.String("token", 64).Unique()
				t.Text("abilities").Nullable()
				t.Timestamp("last_used_at").Nullable()
				t.Timestamp("expires_at").Nullable().Index()
				t.Timestamps()
			})
		},
		// Reverse the migrations.
		func(ctx context.Context, s *schema.Builder) error {
			return s.DropIfExists(ctx, "{{ table }}")
		},
	)
}
`
