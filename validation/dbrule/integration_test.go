package dbrule

import (
	"context"
	"os"
	"testing"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
	"github.com/samehelhawary/golara-framework/database/schema"
	"github.com/samehelhawary/golara-framework/validation"

	"github.com/samehelhawary/golara-framework/internal/dbtest"
)

// TestIntegration runs the rules against the docker compose services with
// GOLARA_DB_INTEGRATION=1 (see the database package).
func TestIntegration(t *testing.T) {
	if os.Getenv("GOLARA_DB_INTEGRATION") == "" {
		t.Skip("set GOLARA_DB_INTEGRATION=1 to run against docker compose")
	}
	urls := map[string]string{
		"pgsql":   dbtest.URL("pgsql", "postgres://golara:secret@127.0.0.1:5432/golara?sslmode=disable"),
		"mysql":   dbtest.URL("mysql", "mysql://root@127.0.0.1:3306/golara"),
		"mariadb": dbtest.URL("mariadb", "mariadb://root@127.0.0.1:3307/golara"),
	}
	for driver, url := range urls {
		t.Run(driver, func(t *testing.T) {
			cfg, err := database.ParseConnectionConfig(driver, map[string]any{"url": url})
			if err != nil {
				t.Fatal(err)
			}
			m := database.NewManager(database.Config{Default: driver, Connections: map[string]database.ConnectionConfig{driver: cfg}})
			t.Cleanup(func() { _ = m.Close() })
			conn, err := m.Connection()
			if err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			s := schema.For(conn)
			_ = s.DropIfExists(ctx, "dbrule_users")
			if err := s.Create(ctx, "dbrule_users", func(b *schema.Blueprint) {
				b.Integer("id")
				b.String("type")
				b.Boolean("active")
			}); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = s.DropIfExists(context.Background(), "dbrule_users") })
			for i, ty := range []string{"foo", "bar", "baz"} {
				if err := query.Table(conn, "dbrule_users").Insert(ctx, map[string]any{"id": i + 1, "type": ty, "active": i != 1}); err != nil {
					t.Fatal(err)
				}
			}
			cases := []struct {
				rule any
				id   any
				want bool
			}{
				{"exists:dbrule_users,id", 1, true},
				{"exists:dbrule_users,id", 9, false},
				{"exists:dbrule_users,id", []any{1, 2, "2"}, true},
				{"exists:dbrule_users,id", []any{1, 9}, false},
				{"exists:dbrule_users,id,type,!foo", 1, false},
				{"exists:" + driver + ".dbrule_users,id,type,NOT_NULL", 3, true},
				{Exists("dbrule_users", "id").WhereIn("type", "foo", "bar").WhereNotIn("type", "bar"), 1, true},
				{Exists("dbrule_users", "id").WhereIn("type", "foo", "bar").WhereNotIn("type", "bar"), 2, false},
				{Exists("dbrule_users", "id").Where("active", true), 2, false},
				{Exists("dbrule_users", "id").Where("active", false), 2, true},
				{"unique:dbrule_users,id", 1, false},
				{"unique:dbrule_users,id,1", 1, true},
				{"unique:dbrule_users,type", "qux", true},
				{Unique("dbrule_users", "id").Ignore(2), 2, true},
				{Unique("dbrule_users", "id").WhereNot("active", true), 1, true},
			}
			for _, c := range cases {
				if got := passes(t, m, validation.Rules{"id": c.rule}, map[string]any{"id": c.id}); got != c.want {
					t.Errorf("%v on %v = %v", c.rule, c.id, got)
				}
			}
		})
	}
}
