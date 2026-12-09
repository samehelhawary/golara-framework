package foundation

import (
	"context"
	"testing"

	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/database"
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
