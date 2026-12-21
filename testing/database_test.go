package testing

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	stdtesting "testing"
	"time"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/migrate"
	"github.com/samehelhawary/golara-framework/database/query"
	"github.com/samehelhawary/golara-framework/database/schema"
	"github.com/samehelhawary/golara-framework/database/seed"
	"github.com/samehelhawary/golara-framework/database/strata"
	"github.com/samehelhawary/golara-framework/foundation"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/internal/dbtest"
	"github.com/samehelhawary/golara-framework/routing"
)

type dbPost struct {
	strata.Model
	ID        int64
	Title     string
	DeletedAt *time.Time
}

type dbTag struct {
	strata.Model
	ID int64
}

var registerDB = sync.OnceFunc(func() {
	migrate.Register("2026_01_01_000000_create_db_posts_table",
		func(ctx context.Context, s *schema.Builder) error {
			if err := s.Create(ctx, "db_posts", func(t *schema.Blueprint) {
				t.ID()
				t.String("title")
				t.SoftDeletes()
			}); err != nil {
				return err
			}
			return s.Create(ctx, "db_tags", func(t *schema.Blueprint) { t.ID() })
		},
		func(ctx context.Context, s *schema.Builder) error {
			if err := s.DropIfExists(ctx, "db_tags"); err != nil {
				return err
			}
			return s.DropIfExists(ctx, "db_posts")
		})
	seed.Register("DatabaseSeeder", seed.Func(func(ctx context.Context) error {
		c, err := database.Default().Connection()
		if err != nil {
			return err
		}
		return query.Table(c, "db_posts").Insert(ctx, map[string]any{"title": "seeded"})
	}))
	seed.Register("TagSeeder", seed.Func(func(ctx context.Context) error {
		c, err := database.Default().Connection()
		if err != nil {
			return err
		}
		return query.Table(c, "db_tags").Insert(ctx, map[string]any{"id": 7})
	}))
	strata.Register(&strata.Meta[*dbPost]{
		Name: "Post", Table: "db_posts", PrimaryKey: "id", KeyType: "int", Incrementing: true,
		SoftDelete: "deleted_at",
		Columns:    []string{"id", "title", "deleted_at"},
		Ptr:        func(m *dbPost, i int) any { return []any{&m.ID, &m.Title, &m.DeletedAt}[i] },
		Value:      func(m *dbPost, i int) any { return []any{m.ID, m.Title, m.DeletedAt}[i] },
		Model:      func(m *dbPost) *strata.Model { return &m.Model },
	})
	strata.Register(&strata.Meta[*dbTag]{
		Name: "Tag", Table: "db_tags", PrimaryKey: "id", KeyType: "int", Incrementing: true,
		Columns: []string{"id"},
		Ptr:     func(m *dbTag, i int) any { return &m.ID },
		Value:   func(m *dbTag, i int) any { return m.ID },
		Model:   func(m *dbTag) *strata.Model { return &m.Model },
	})
})

func dbRoutes(r *routing.Router) {
	r.Post("/posts", func(c *http.Ctx) error {
		conn, err := foundation.FromContext(c).DB().Connection()
		if err != nil {
			return err
		}
		err = conn.Transaction(c, func(ctx context.Context) error {
			return query.Table(conn, "db_posts").Insert(ctx, map[string]any{"title": c.InputString("title")})
		})
		if err != nil {
			return err
		}
		return c.NoContent(201)
	})
	// A health check pings the database (the health-check recipe).
	r.Get("/ping", func(c *http.Ctx) error {
		conn, err := foundation.FromContext(c).DB().Connection()
		if err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(c, time.Second)
		defer cancel()
		if err := conn.Ping(ctx); err != nil {
			return err
		}
		return c.NoContent(204)
	})
}

// dbApp boots an app whose default connection is the SQLite database at
// path (":memory:" for an in-memory one).
func dbApp(t *stdtesting.T, path string, opts ...Option) *App {
	t.Helper()
	registerDB()
	build := func() *foundation.Builder {
		return foundation.Configure(foundation.UseBasePath(t.TempDir())).WithEnvLookup(noEnv).WithRouting(dbRoutes)
	}
	base := []Option{Config("database.default", "sqlite"), Config("database.connections.sqlite.database", path)}
	return NewApp(t, build, append(base, opts...)...)
}

func TestRefreshDatabaseRollsBackEachTest(t *stdtesting.T) {
	path := filepath.Join(t.TempDir(), "refresh.sqlite")
	for i := range 2 {
		t.Run("run", func(t *stdtesting.T) {
			app := dbApp(t, path, RefreshDatabase())
			app.AssertDatabaseEmpty("db_posts")
			app.Post("/posts", map[string]any{"title": "Hi"}).AssertCreated()
			app.AssertDatabaseHas("db_posts", map[string]any{"title": "Hi", "deleted_at": nil}).
				AssertDatabaseCount("db_posts", 1).
				AssertDatabaseMissing("db_posts", map[string]any{"title": "Other"})
			_ = i
		})
	}
	// After both tests the committed database is empty.
	app := dbApp(t, path)
	app.AssertDatabaseEmpty("db_posts")
}

// A request that pings the database inside the test transaction gets an
// answer: on an in-memory database the transaction holds the only
// connection of the pool, and the ping used to wait for it.
func TestPingInsideRefreshDatabase(t *stdtesting.T) {
	app := dbApp(t, ":memory:", RefreshDatabase())
	app.Get("/ping").AssertNoContent()
	app.Post("/posts", map[string]any{"title": "After the ping"}).AssertCreated()
}

func TestRefreshDatabaseInMemoryAndSeed(t *stdtesting.T) {
	app := dbApp(t, ":memory:", RefreshDatabase(Seed()))
	app.AssertDatabaseHas("db_posts", map[string]any{"title": "seeded"})
	app.Seed("TagSeeder").AssertDatabaseCount("db_tags", 1)

	other := dbApp(t, ":memory:", RefreshDatabase(Seed("TagSeeder"), MigrateArgs("--drop-views")))
	other.AssertDatabaseEmpty("db_posts").AssertDatabaseCount("db_tags", 1)
}

func TestDatabaseTruncationAndMigrations(t *stdtesting.T) {
	path := filepath.Join(t.TempDir(), "trunc.sqlite")
	first := dbApp(t, path, DatabaseTruncation(Seed(), ExceptTables("db_tags")))
	first.AssertDatabaseCount("db_posts", 1)
	first.Seed("TagSeeder")

	second := dbApp(t, path, DatabaseTruncation(Seed(), ExceptTables("db_tags")))
	// Truncated, then seeded again; db_tags was kept.
	second.AssertDatabaseCount("db_posts", 1).AssertDatabaseCount("db_tags", 1)

	mpath := filepath.Join(t.TempDir(), "migrations.sqlite")
	t.Run("migrations", func(t *stdtesting.T) {
		app := dbApp(t, mpath, DatabaseMigrations())
		app.Post("/posts", map[string]any{"title": "x"}).AssertCreated()
		app.AssertDatabaseCount("db_posts", 1)
	})
	// Rolled back after the test: the table is gone.
	app := dbApp(t, mpath)
	c, _ := app.DB().Connection()
	if ok, _ := schema.For(c).HasTable(app.Context(), "db_posts"); ok {
		t.Errorf("DatabaseMigrations did not roll back")
	}
}

func TestDatabasePerTestSQLite(t *stdtesting.T) {
	a := dbApp(t, ":memory:", DatabasePerTest())
	b := dbApp(t, ":memory:", DatabasePerTest())
	a.Post("/posts", map[string]any{"title": "a"}).AssertCreated()
	a.AssertDatabaseCount("db_posts", 1)
	b.AssertDatabaseEmpty("db_posts")
	ca, _ := a.DB().Connection()
	if !strings.HasSuffix(ca.DatabaseName(), ".sqlite") {
		t.Errorf("per-test database = %s", ca.DatabaseName())
	}
}

func TestDatabasePerTestServers(t *stdtesting.T) {
	if os.Getenv("GOLARA_DB_INTEGRATION") == "" {
		t.Skip("set GOLARA_DB_INTEGRATION=1 to run against the docker compose servers")
	}
	urls := map[string]string{
		"pgsql":   dbtest.URL("pgsql", "postgres://golara:secret@127.0.0.1:5432/golara?sslmode=disable"),
		"mysql":   dbtest.URL("mysql", "mysql://root@127.0.0.1:3306/golara"),
		"mariadb": dbtest.URL("mariadb", "mariadb://root@127.0.0.1:3307/golara"),
	}
	for _, driver := range []string{"pgsql", "mysql", "mariadb"} {
		t.Run(driver, func(t *stdtesting.T) {
			url := urls[driver]
			registerDB()
			app := NewApp(t, func() *foundation.Builder {
				return foundation.Configure(foundation.UseBasePath(t.TempDir())).WithEnvLookup(noEnv).WithRouting(dbRoutes)
			}, Config("database.default", driver), Config("database.connections."+driver+".url", url),
				DatabasePerTest())
			c, _ := app.DB().Connection()
			if !strings.Contains(c.DatabaseName(), "_test_") {
				t.Errorf("database = %s", c.DatabaseName())
			}
			app.Post("/posts", map[string]any{"title": "a"}).AssertCreated()
			app.AssertDatabaseCount("db_posts", 1)
		})
	}
}

func TestModelAssertions(t *stdtesting.T) {
	app := dbApp(t, ":memory:", RefreshDatabase())
	f := record(t)
	app.t = f
	ctx := app.Context()
	c, _ := app.DB().Connection()
	now := time.Now()
	if err := query.Table(c, "db_posts").Insert(ctx,
		map[string]any{"id": 1, "title": "live", "deleted_at": nil}, map[string]any{"id": 2, "title": "gone", "deleted_at": now},
	); err != nil {
		t.Fatal(err)
	}
	live, gone, missing := &dbPost{ID: 1}, &dbPost{ID: 2}, &dbPost{ID: 3}

	f.expectPass(t, func() {
		AssertModelExists(app, live)
		AssertModelMissing(app, missing)
		AssertSoftDeleted(app, gone)
		AssertNotSoftDeleted(app, live)
		app.AssertSoftDeletedIn("db_posts", map[string]any{"id": 2}, "").
			AssertNotSoftDeletedIn("db_posts", map[string]any{"id": 1}, "")
	})
	f.expectFail(t, "matches the attributes", func() { AssertModelExists(app, missing) })
	f.expectFail(t, "does not match", func() { AssertModelMissing(app, live) })
	f.expectFail(t, "soft deleted row", func() { AssertSoftDeleted(app, live) })
	f.expectFail(t, "existing row", func() { AssertNotSoftDeleted(app, gone) })
	f.expectFail(t, "does not use soft deletes", func() { AssertSoftDeleted(app, &dbTag{ID: 1}) })
	f.expectFail(t, "does not use soft deletes", func() { AssertNotSoftDeleted(app, &dbTag{ID: 1}) })
	f.expectFail(t, "not a registered model", func() { AssertModelExists(app, &struct{ ID int }{}) })
	f.expectFail(t, "Entries found: 2", func() { app.AssertDatabaseCount("db_posts", 3) })
	f.expectFail(t, "is empty. Entries found: 2", func() { app.AssertDatabaseEmpty("db_posts") })
	f.expectFail(t, "Found: [", func() { app.AssertDatabaseHas("db_posts", map[string]any{"title": "nope"}) })
	f.expectFail(t, "The table is empty.", func() { app.AssertDatabaseHas("db_tags", map[string]any{"id": 1}) })
	f.expectFail(t, "query nope", func() { app.AssertDatabaseHas("nope", nil) })
	f.expectFail(t, "database connection", func() { app.AssertDatabaseCount("db_posts", 0, "missing") })
}

func TestExpectsDatabaseQueryCount(t *stdtesting.T) {
	app := dbApp(t, ":memory:", RefreshDatabase())
	app.ExpectsDatabaseQueryCount(1)
	app.Post("/posts", map[string]any{"title": "a"}).AssertCreated() // the insert; savepoints are not queries
	f := record(t)
	// Registered first, so it runs after the expectation's cleanup.
	t.Cleanup(func() {
		if got := f.take(); len(got) != 1 || !strings.Contains(got[0], "Expected 5 database queries") {
			t.Errorf("query count failure = %q", got)
		}
	})
	other := dbApp(t, ":memory:", RefreshDatabase())
	other.t = f
	other.ExpectsDatabaseQueryCount(5)
	other.AssertDatabaseCount("db_posts", 0)
	other.ExpectsDatabaseQueryCount(0, "missing")
	if got := f.take(); len(got) != 1 {
		t.Errorf("unknown connection: %q", got)
	}
}

// Every in-memory SQLite app has its own database, so DatabaseTruncation
// migrates each of them, not only the first of the process.
func TestDatabaseTruncationInMemory(t *stdtesting.T) {
	for range 2 {
		app := dbApp(t, ":memory:", DatabaseTruncation(Seed()))
		app.AssertDatabaseHas("db_posts", map[string]any{"title": "seeded"})
	}
}
