package foundation

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
)

func TestDatabaseWiring(t *testing.T) {
	app := mustCreate(t, newBuilder(t).WithEnvLookup(lookupOf(map[string]string{"DB_DATABASE": ":memory:"})))
	if app.DB() == nil || database.Default() != app.DB() {
		t.Fatal("database manager not installed")
	}
	if m, err := container.Make[*database.Manager](app.Container()); err != nil || m != app.DB() {
		t.Fatalf("container = %v, %v", m, err)
	}
	if got := app.Config().Get("database.default"); got != "sqlite" {
		t.Errorf("default connection = %v", got)
	}
	if got := app.Config().Get("database.migrations.table"); got != "migrations" {
		t.Errorf("migrations table = %v", got)
	}
	ctx := context.Background()
	v, err := database.Conn().Scalar(ctx, "select 1 + 1")
	if err != nil || v != int64(2) {
		t.Fatalf("select = %v, %v", v, err)
	}
	if err := app.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestDatabaseConfigFromEnv(t *testing.T) {
	app := mustCreate(t, newBuilder(t).WithEnvLookup(lookupOf(map[string]string{
		"DB_CONNECTION": "pgsql", "DB_HOST": "db", "DB_DATABASE": "shop",
	})))
	cfg := app.Config()
	if cfg.Get("database.default") != "pgsql" || cfg.Get("database.connections.pgsql.host") != "db" ||
		cfg.Get("database.connections.pgsql.database") != "shop" || cfg.Get("database.connections.pgsql.port") != "5432" {
		t.Errorf("pgsql config = %v", cfg.Get("database.connections.pgsql"))
	}
	if got := cfg.Get("database.connections.sqlite.database"); got != "shop" {
		t.Errorf("sqlite database = %v", got)
	}
}

func TestDatabaseBadConfig(t *testing.T) {
	_, err := newBuilder(t).WithConfig(func(r *config.Repository) error {
		return r.Set("database.connections.broken", 42)
	}).Create()
	if err == nil {
		t.Fatal("expected an error for a malformed connection")
	}
}

// TestStickyWritesThroughKernel uses two SQLite files as the write and
// read pools: after a write in a request, reads in that request see it.
func TestStickyWritesThroughKernel(t *testing.T) {
	dir := t.TempDir()
	writer, reader := filepath.Join(dir, "w.db"), filepath.Join(dir, "r.db")
	for _, p := range []string{writer, reader} {
		if err := os.WriteFile(p, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	count := func(ctx context.Context) string {
		v, err := database.Conn().Scalar(ctx, "select count(*) from posts")
		if err != nil {
			return err.Error()
		}
		return fmt.Sprint(v)
	}
	app := mustCreate(t, Configure(UseBasePath(dir)).WithEnvLookup(noEnv).
		WithConfig(func(r *config.Repository) error {
			return r.Set("database.connections.sqlite", map[string]any{
				"driver": "sqlite", "sticky": true,
				"read":  map[string]any{"database": reader},
				"write": map[string]any{"database": writer},
			})
		}).
		WithRouting(func(r *routing.Router) {
			r.Get("/write", func(c *http.Ctx) error {
				if err := database.Conn().Insert(c, "insert into posts (id) values (1)"); err != nil {
					return err
				}
				return c.String(200, count(c))
			})
			r.Get("/read", func(c *http.Ctx) error { return c.String(200, count(c)) })
		}))
	ctx := context.Background()
	t.Cleanup(func() { _ = app.Shutdown(ctx) })
	w, _ := app.DB().Connection("sqlite::write")
	r, _ := app.DB().Connection("sqlite::read")
	for _, c := range []*database.Connection{w, r} {
		if err := c.Statement(ctx, "create table posts (id integer)"); err != nil {
			t.Fatal(err)
		}
	}
	if got := do(app, "GET", "/write").Body.String(); got != "1" {
		t.Errorf("read after write in the same request = %q, want 1 (from the writer)", got)
	}
	if got := do(app, "GET", "/read").Body.String(); got != "0" {
		t.Errorf("read in a new request = %q, want 0 (from the reader)", got)
	}
}

func TestDatabasePoolFromEnv(t *testing.T) {
	pool := func(env map[string]string) database.PoolConfig {
		t.Helper()
		app := mustCreate(t, newBuilder(t).WithEnvLookup(lookupOf(env)))
		cfg, err := database.ConfigFromRepository(app.Config())
		if err != nil {
			t.Fatal(err)
		}
		return cfg.Connections["pgsql"].Pool
	}
	if got := pool(map[string]string{}); got != (database.PoolConfig{}) {
		t.Errorf("default pool = %+v, want the zero value (the package defaults)", got)
	}
	if got := pool(map[string]string{"DB_MAX_OPEN": "40", "DB_MAX_IDLE": "10"}); got.MaxOpen != 40 || got.MaxIdle != 10 {
		t.Errorf("pool = %+v, want max_open 40 and max_idle 10", got)
	}
}
