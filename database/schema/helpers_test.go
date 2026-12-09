package schema

import (
	"context"
	"slices"
	"testing"

	"github.com/samehelhawary/golara-framework/database"
)

// noDBConn returns a connection that is never opened: enough to compile.
func noDBConn(driver, prefix string, options map[string]any) *database.Connection {
	if options == nil {
		options = map[string]any{}
	}
	return database.NewConnection(database.ConnectionConfig{Name: driver, Driver: driver, Prefix: prefix, Options: options}, nil, nil)
}

// pgSchema returns a Postgres builder without a database.
func pgSchema(prefix string, options map[string]any) *Builder {
	b := For(noDBConn("pgsql", prefix, options))
	b.SetServerVersion("17.0")
	return b
}

// sqlOf compiles a blueprint built by fn on b.
func sqlOf(t *testing.T, b *Builder, table string, fn func(*Blueprint)) []string {
	t.Helper()
	stmts, err := b.Blueprint(table, fn).ToSQL(context.Background())
	if err != nil {
		t.Fatalf("ToSQL: %v", err)
	}
	return stmts
}

// pgSQL compiles a Postgres blueprint without a prefix.
func pgSQL(t *testing.T, table string, fn func(*Blueprint)) []string {
	t.Helper()
	return sqlOf(t, pgSchema("", nil), table, fn)
}

func eq(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("statements differ\n got: %q\nwant: %q", got, want)
	}
}

// restoreDefaults resets the package defaults after a test.
func restoreDefaults(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		SetDefaultStringLength(255)
		SetDefaultTimePrecision(0)
		_ = SetDefaultMorphKeyType("int")
	})
}

type userModel struct{}

func (userModel) TableName() string { return "users" }

type ulidModel struct{}

func (ulidModel) TableName() string { return "model_using_ulids" }
func (ulidModel) KeyType() string   { return "ulid" }
