package cache

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
	"github.com/samehelhawary/golara-framework/database/schema"

	"github.com/samehelhawary/golara-framework/internal/dbtest"
)

func dbManager(t *testing.T, driver, url string) *database.Manager {
	t.Helper()
	raw := map[string]any{"url": url}
	if driver == "sqlite" {
		raw = map[string]any{"driver": "sqlite", "database": ":memory:"}
	}
	cfg, err := database.ParseConnectionConfig(driver, raw)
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
	for table, cols := range map[string]func(*schema.Blueprint){"cache": Columns, "cache_locks": LockColumns} {
		check(t, s.DropIfExists(ctx, table))
		check(t, s.Create(ctx, table, cols))
		t.Cleanup(func() { _ = s.DropIfExists(context.Background(), table) })
	}
	return m
}

func dbEnv(t *testing.T, m *database.Manager) env {
	return fakeEnv(t, NewDatabase(m, DatabaseOptions{Prefix: "golara-cache-", LockLottery: [2]int{0, 1}}))
}

func TestDatabaseSQLite(t *testing.T) {
	runScenarios(t, func(t *testing.T) env { return dbEnv(t, dbManager(t, "sqlite", "")) })
	t.Run("specific", func(t *testing.T) { databaseSpecific(t, dbManager(t, "sqlite", "")) })
}

// The integration tests run against the docker compose services with
// GOLARA_DB_INTEGRATION=1 (see the database package).
func TestDatabaseIntegration(t *testing.T) {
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
			runScenarios(t, func(t *testing.T) env { return dbEnv(t, dbManager(t, driver, url)) })
			t.Run("specific", func(t *testing.T) { databaseSpecific(t, dbManager(t, driver, url)) })
		})
	}
}

func databaseSpecific(t *testing.T, m *database.Manager) {
	e := dbEnv(t, m)
	s, ctx := e.store.(*Database), e.ctx
	conn, err := m.Connection()
	check(t, err)

	// Keys and lock names carry the prefix, in the source's tables.
	check(t, s.Put(ctx, "k", []byte("v"), time.Minute))
	l := s.Lock("job", time.Minute)
	want(t, yes(t)(l.Get(ctx)), true, "get")
	rec, ok, err := query.Table(conn, "cache_locks").First(ctx)
	check(t, err)
	if !ok || rec.Value("key") != "golara-cache-job" {
		t.Errorf("lock row = %v", rec.Value("key"))
	}
	if exp := toInt64(rec.Value("expiration")); exp != now(ctx)+60 {
		t.Errorf("expiration = %d, want now+60", exp)
	}
	rec, _, err = query.Table(conn, "cache").First(ctx)
	check(t, err)
	if rec.Value("key") != "golara-cache-k" {
		t.Errorf("cache row = %v", rec.Value("key"))
	}

	// Source: DatabaseLockTest::testLockCannotBeAcquiredWhileHeldInsideTransaction
	// and testExpiredLockCanBeAcquiredInsideTransaction.
	check(t, conn.Transaction(ctx, func(ctx context.Context) error {
		want(t, yes(t)(s.Lock("job", time.Minute).Get(ctx)), false, "get held lock in a transaction")
		return nil
	}))
	e.travel(2 * time.Minute)
	check(t, conn.Transaction(ctx, func(ctx context.Context) error {
		want(t, yes(t)(s.Lock("job", time.Minute).Get(ctx)), true, "get expired lock in a transaction")
		return nil
	}))

	// A lock without a ttl is held for the lock timeout (a day).
	forever := s.Lock("forever", 0)
	want(t, yes(t)(forever.Get(ctx)), true, "get forever")
	e.travel(23 * time.Hour)
	want(t, yes(t)(forever.IsLocked(ctx)), true, "held within a day")
	e.travel(2 * time.Hour)
	want(t, yes(t)(forever.IsLocked(ctx)), false, "held after a day")

	// The lottery prunes expired locks (DatabaseLock::pruneExpiredLocks).
	pruning := NewDatabase(m, DatabaseOptions{LockLottery: [2]int{1, 1}})
	want(t, yes(t)(pruning.Lock("other", time.Minute).Get(ctx)), true, "get with pruning")
	n, err := query.Table(conn, "cache_locks").Where("expiration", "<=", now(ctx)).Count(ctx)
	check(t, err)
	if n != 0 {
		t.Errorf("%d expired locks after pruning", n)
	}
	check(t, s.PruneExpiredLocks(ctx))

	// A separate lock table and connection name (DatabaseLockTest::testLockCanHaveASeparateConnection).
	sep := NewDatabase(m, DatabaseOptions{LockTable: "missing_locks", LockConnection: m.DefaultConnection()})
	if _, err := sep.Lock("x", time.Second).Get(ctx); err == nil {
		t.Error("lock on a missing table succeeded")
	}
	bad := NewDatabase(m, DatabaseOptions{Connection: "nope"})
	if _, _, err := bad.Get(ctx, "a"); err == nil {
		t.Error("unknown connection accepted")
	}
	for _, fn := range []func() error{
		func() error { return bad.Put(ctx, "a", nil, 0) },
		func() error { _, err := bad.Add(ctx, "a", nil, 0); return err },
		func() error { _, err := bad.Forget(ctx, "a"); return err },
		func() error { _, err := bad.Increment(ctx, "a", 1); return err },
		func() error { _, err := bad.Lock("a", 0).Get(ctx); return err },
		func() error { _, err := bad.Lock("a", 0).Release(ctx); return err },
		func() error { return bad.Lock("a", 0).ForceRelease(ctx) },
		func() error { _, err := bad.Lock("a", 0).IsLocked(ctx); return err },
		func() error { _, err := bad.Lock("a", 0).Refresh(ctx); return err },
		func() error { return bad.PruneExpiredLocks(ctx) },
	} {
		if fn() == nil {
			t.Error("unknown connection accepted")
		}
	}
}
