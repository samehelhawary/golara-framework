package foundation

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/samehelhawary/golara-framework/database/schema"
	"github.com/samehelhawary/golara-framework/queue"
)

// The application's "database" and "redis" queue connections use its
// database and Redis connections.
func TestQueueDurableDrivers(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "app.sqlite")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"DB_CONNECTION": "sqlite", "DB_DATABASE": file, "REDIS_URL": os.Getenv("GOLARA_REDIS_URL"), "REDIS_PREFIX": "golara-test-app-queue:"}
	app := mustCreate(t, Configure(UseBasePath(dir)).
		WithEnvLookup(func(k string) (string, bool) { v, ok := env[k]; return v, ok && v != "" }))
	ctx := context.Background()
	t.Cleanup(func() { _ = app.Shutdown(ctx) })

	conn, err := app.DB().Connection()
	if err != nil {
		t.Fatal(err)
	}
	if err := schema.For(conn).Create(ctx, "jobs", queue.Columns); err != nil {
		t.Fatal(err)
	}
	c, err := app.Queue().Connection("database")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := c.Driver().(*queue.DatabaseDriver); !ok {
		t.Fatalf("database driver = %T", c.Driver())
	}
	if _, err := c.Push(ctx, appJob{Text: "db"}, ""); err != nil {
		t.Fatal(err)
	}
	if j, err := c.Pop(ctx, ""); err != nil || j == nil || j.Attempts() != 1 {
		t.Fatalf("pop = %v %v", j, err)
	}

	rc, err := app.Queue().Connection("redis")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := rc.Driver().(*queue.RedisDriver); !ok {
		t.Fatalf("redis driver = %T", rc.Driver())
	}
	if len(app.Redis().Connections()) != 0 {
		t.Error("the redis queue connected before use")
	}
	if env["REDIS_URL"] == "" {
		t.Log("set GOLARA_REDIS_URL to push onto redis")
		return
	}
	if _, err := rc.Push(ctx, appJob{Text: "redis"}, "app-test"); err != nil {
		t.Fatal(err)
	}
	j, err := rc.Pop(ctx, "app-test")
	if err != nil || j == nil {
		t.Fatalf("redis pop = %v %v", j, err)
	}
	if err := j.Delete(ctx); err != nil {
		t.Fatal(err)
	}
}
