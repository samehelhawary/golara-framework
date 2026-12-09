package migrate

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/schema"
)

// testDB returns a manager with an in-memory SQLite "sqlite" connection and
// a second file SQLite connection "other".
func testDB(t *testing.T) *database.Manager {
	t.Helper()
	path := filepath.Join(t.TempDir(), "other.db")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := database.Config{Default: "sqlite", Connections: map[string]database.ConnectionConfig{}}
	for name, raw := range map[string]map[string]any{
		"sqlite": {"driver": "sqlite", "database": ":memory:"},
		"other":  {"driver": "sqlite", "database": path},
	} {
		cc, err := database.ParseConnectionConfig(name, raw)
		if err != nil {
			t.Fatal(err)
		}
		cfg.Connections[name] = cc
	}
	m := database.NewManager(cfg)
	t.Cleanup(func() { _ = m.Close() })
	return m
}

// peopleRegistry registers Go ports of the source framework's
// tests/Integration/Migration/Fixtures migrations.
func peopleRegistry() *Registry {
	r := NewRegistry()
	r.Register("2014_10_12_000000_create_people_table", func(ctx context.Context, s *schema.Builder) error {
		return s.Create(ctx, "people", func(t *schema.Blueprint) {
			t.Increments("id")
			t.String("name")
			t.String("email").Unique()
			t.String("password")
			t.RememberToken()
			t.Timestamps()
		})
	}, func(ctx context.Context, s *schema.Builder) error {
		return s.DropIfExists(ctx, "people")
	})
	r.Register("2015_10_04_000000_modify_people_table", func(ctx context.Context, s *schema.Builder) error {
		return s.Table(ctx, "people", func(t *schema.Blueprint) { t.String("first_name").Nullable() })
	}, func(ctx context.Context, s *schema.Builder) error {
		return s.Table(ctx, "people", func(t *schema.Blueprint) { t.DropColumn("first_name") })
	})
	r.Register("2016_10_04_000000_modify_people_table", func(ctx context.Context, s *schema.Builder) error {
		return s.Table(ctx, "people", func(t *schema.Blueprint) { t.String("last_name").Nullable() })
	}, func(ctx context.Context, s *schema.Builder) error {
		return s.Table(ctx, "people", func(t *schema.Blueprint) { t.DropColumn("last_name") })
	})
	r.Register("2017_10_04_000000_add_age_to_people", func(ctx context.Context, s *schema.Builder) error {
		return s.Table(ctx, "people", func(t *schema.Blueprint) { t.UnsignedInteger("age").Nullable() })
	}, func(ctx context.Context, s *schema.Builder) error {
		return s.Table(ctx, "people", func(t *schema.Blueprint) { t.DropColumn("age") })
	}, ShouldRun(func(context.Context, *schema.Builder) bool { return false }))
	return r
}

// recorder is an Output that records what the migrator writes.
type recorder struct {
	lines   []string
	verbose bool
}

func (r *recorder) Info(m string) { r.lines = append(r.lines, "info: "+m) }

func (r *recorder) Task(d string, fn func() error) error {
	err := fn()
	status := "DONE"
	switch {
	case errors.Is(err, console.ErrSkipped):
		status, err = "SKIPPED", nil
	case err != nil:
		status = "FAIL"
	}
	r.lines = append(r.lines, "task: "+d+" "+status)
	return err
}

func (r *recorder) TwoColumnDetail(a, b string) { r.lines = append(r.lines, "detail: "+a+" | "+b) }

func (r *recorder) BulletList(items ...string) {
	for _, i := range items {
		r.lines = append(r.lines, "bullet: "+i)
	}
}

func (r *recorder) NewLine() {}

func (r *recorder) Verbose() bool { return r.verbose }

func (r *recorder) String() string { return strings.Join(r.lines, "\n") }

func newMigrator(t *testing.T, reg *Registry) (*Migrator, *database.Manager, *recorder) {
	t.Helper()
	db := testDB(t)
	m := New(reg, NewRepository(db, ""), db)
	out := &recorder{}
	m.SetOutput(out)
	ctx := context.Background()
	if err := m.Repository().CreateRepository(ctx); err != nil {
		t.Fatal(err)
	}
	return m, db, out
}

func schemaOf(t *testing.T, db *database.Manager, name ...string) *schema.Builder {
	t.Helper()
	c, err := db.Connection(name...)
	if err != nil {
		t.Fatal(err)
	}
	return schema.For(c)
}

func hasTable(t *testing.T, s *schema.Builder, table string) bool {
	t.Helper()
	ok, err := s.HasTable(context.Background(), table)
	if err != nil {
		t.Fatal(err)
	}
	return ok
}

func hasColumn(t *testing.T, s *schema.Builder, table, column string) bool {
	t.Helper()
	ok, err := s.HasColumn(context.Background(), table, column)
	if err != nil {
		t.Fatal(err)
	}
	return ok
}

func wantLines(t *testing.T, out *recorder, want ...string) {
	t.Helper()
	if got := out.String(); got != strings.Join(want, "\n") {
		t.Errorf("output:\n%s\nwant:\n%s", got, strings.Join(want, "\n"))
	}
}

func mustNil(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func eq[T comparable](t *testing.T, got, want T) {
	t.Helper()
	if got != want {
		t.Errorf("got %v, want %v", got, want)
	}
}

func eqSlice[T comparable](t *testing.T, got, want []T) {
	t.Helper()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
