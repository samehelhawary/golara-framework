package queue

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
	"github.com/samehelhawary/golara-framework/database/schema"

	"github.com/samehelhawary/golara-framework/internal/dbtest"
)

// jobsDB returns a database manager with a fresh jobs table: SQLite in a
// temporary file (so that several connections share it), or url.
func jobsDB(t *testing.T, driver, url string) *database.Manager {
	t.Helper()
	raw := map[string]any{"url": url}
	if driver == "sqlite" {
		file := filepath.Join(t.TempDir(), "jobs.sqlite")
		if err := os.WriteFile(file, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		raw = map[string]any{"driver": "sqlite", "database": file, "busy_timeout": 5000, "journal_mode": "wal", "transaction_mode": "IMMEDIATE"}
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
	if err := s.DropIfExists(ctx, "jobs"); err != nil {
		t.Fatal(err)
	}
	if err := s.Create(ctx, "jobs", Columns); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.DropIfExists(context.Background(), "jobs") })
	return m
}

func dbEnv(t *testing.T, db *database.Manager) durableEnv {
	return newDurableEnv(t, map[string]any{"driver": "database", "table": "jobs", "retry_after": 90},
		func(m *Manager) { m.Extend("database", DatabaseDriverFactory(func() DBResolver { return db })) })
}

func TestDatabaseDriverSQLite(t *testing.T) {
	runDurableScenarios(t, func(t *testing.T) durableEnv { return dbEnv(t, jobsDB(t, "sqlite", "")) })
	t.Run("rows", func(t *testing.T) { databaseRows(t, jobsDB(t, "sqlite", "")) })
	t.Run("concurrent pops", func(t *testing.T) {
		db := jobsDB(t, "sqlite", "")
		concurrentPops(t, dbEnv(t, db).c, 50, 4)
	})
}

// The integration tests run against the docker compose services with
// GOLARA_DB_INTEGRATION=1 (see the database package).
func TestDatabaseDriverIntegration(t *testing.T) {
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
			runDurableScenarios(t, func(t *testing.T) durableEnv { return dbEnv(t, jobsDB(t, driver, url)) })
			t.Run("rows", func(t *testing.T) { databaseRows(t, jobsDB(t, driver, url)) })
			t.Run("concurrent pops", func(t *testing.T) {
				db := jobsDB(t, driver, url)
				e := dbEnv(t, db)
				conn, _ := db.Connection()
				if lock := e.c.driver.(*DatabaseDriver).lockForPopping(conn); lock != "FOR UPDATE SKIP LOCKED" {
					t.Errorf("lock = %v", lock)
				}
				concurrentPops(t, e.c, 200, 8)
			})
		})
	}
}

// The rows are the source framework's.
// Source: QueueDatabaseQueueUnitTest::testPushProperlyPushesJobOntoDatabase,
// testDelayedPushProperlyPushesJobOntoDatabase, testBuildDatabaseRecordWithPayloadAtTheEnd.
func databaseRows(t *testing.T, db *database.Manager) {
	ctx := context.Background()
	e := dbEnv(t, db)
	conn, _ := db.Connection()
	if _, err := e.c.Later(ctx, 30*time.Second, recordJob{Value: "row"}, "mail"); err != nil {
		t.Fatal(err)
	}
	rec, ok, err := query.Table(conn, "jobs").First(ctx)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	if rec.Value("queue") != "mail" || toInt64(rec.Value("attempts")) != 0 || rec.Value("reserved_at") != nil ||
		toInt64(rec.Value("available_at")) != 1700000030 || toInt64(rec.Value("created_at")) != 1700000000 {
		t.Errorf("row = %v", rec.Map())
	}
	p, err := DecodePayload(toBytes(rec.Value("payload")))
	if err != nil || p.DisplayName != "Tests.RecordJob" || p.ID != "" || p.Attempts != nil {
		t.Errorf("payload = %+v %v", p, err)
	}
	e.clk.Add(30 * time.Second)
	j := mustPop(t, e.c, "mail")
	rec, _, _ = query.Table(conn, "jobs").First(ctx)
	if toInt64(rec.Value("reserved_at")) != 1700000030 || toInt64(rec.Value("attempts")) != 1 {
		t.Errorf("reserved row = %v", rec.Map())
	}
	// Releasing inserts the job again with its attempts.
	old := j.ID()
	if err := j.raw.Release(ctx, 10*time.Second); err != nil {
		t.Fatal(err)
	}
	rows, err := query.Table(conn, "jobs").Get(ctx)
	if err != nil || len(rows) != 1 {
		t.Fatal(len(rows), err)
	}
	r := rows[0]
	if toString(r.Value("id")) == old || toInt64(r.Value("attempts")) != 1 || r.Value("reserved_at") != nil ||
		toInt64(r.Value("available_at")) != 1700000040 {
		t.Errorf("released row = %v", r.Map())
	}
	// Deleting a row that is gone is not an error.
	if err := j.raw.Delete(ctx); err != nil {
		t.Error(err)
	}
}

func toString(v any) string {
	if b, ok := v.([]byte); ok {
		return string(b)
	}
	return fmt.Sprint(v)
}

// Source: DatabaseQueue::getLockForPopping.
func TestPopLock(t *testing.T) {
	for _, c := range []struct {
		driver, version string
		want            any
	}{
		{"mysql", "8.4.3", "FOR UPDATE SKIP LOCKED"},
		{"mysql", "8.0.1", "FOR UPDATE SKIP LOCKED"},
		{"mysql", "8.0.0", true},
		{"mysql", "5.7.44-log", true},
		{"mysql", "5.5.5-10.11.2-MariaDB-1:10.11.2", "FOR UPDATE SKIP LOCKED"},
		{"mariadb", "11.8.2-MariaDB-ubu2404", "FOR UPDATE SKIP LOCKED"},
		{"mariadb", "10.5.9-MariaDB", true},
		{"pgsql", "17.2", "FOR UPDATE SKIP LOCKED"},
		{"pgsql", "9.4", true},
		{"mysql", "19.0.0-vitess", "FOR UPDATE SKIP LOCKED"},
		{"mysql", "8.0.23-PlanetScale", true},
		{"sqlsrv", "16.0.4135.4", "with(rowlock,updlock,readpast)"},
		{"sqlite", "3.46.0", true},
		{"mysql", "", true},
	} {
		if got := popLock(c.driver, c.version); got != c.want {
			t.Errorf("popLock(%s, %s) = %v, want %v", c.driver, c.version, got, c.want)
		}
	}
}

func TestDatabaseDriverFactory(t *testing.T) {
	m, _ := newTestManager(t)
	m.cfg.Connections["db"] = map[string]any{"driver": "database"}
	m.Extend("database", DatabaseDriverFactory(func() DBResolver { return nil }))
	if _, err := m.Connection("db"); err == nil {
		t.Error("a database connection without a database")
	}
	d := NewDatabaseDriver(nil, DatabaseOptions{})
	if d.opts.Table != "jobs" || d.opts.RetryAfter != time.Minute {
		t.Errorf("defaults = %+v", d.opts)
	}
	for _, v := range []any{int64(3), 3, int32(3), int16(3), uint64(3), uint32(3), float64(3), []byte("3"), "3"} {
		if toInt64(v) != 3 {
			t.Errorf("toInt64(%T)", v)
		}
	}
	if toInt64(nil) != 0 || toBytes(nil) != nil || string(toBytes("x")) != "x" {
		t.Error("conversions")
	}
}

// A pop cut short by its ctx finds no job instead of failing.
func TestDatabasePopCanceled(t *testing.T) {
	e := dbEnv(t, jobsDB(t, "sqlite", ""))
	push(t, e.c, recordJob{Value: "c"})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if j, err := e.c.Pop(ctx, ""); j != nil || err != nil {
		t.Errorf("pop = %v %v", j, err)
	}
}

type failingDB struct{}

func (failingDB) Connection(...string) (*database.Connection, error) { return nil, errDown }

// Every operation reports a connection that cannot be resolved.
func TestDatabaseDriverConnectionErrors(t *testing.T) {
	ctx := context.Background()
	d := NewDatabaseDriver(failingDB{}, DatabaseOptions{Connection: "jobs"})
	if _, err := d.Push(ctx, "q", nil, 0); err == nil {
		t.Error("push")
	}
	if _, err := d.Pop(ctx, "q"); err == nil {
		t.Error("pop")
	}
	for _, f := range []func(context.Context, string) (int64, error){d.Size, d.PendingSize, d.DelayedSize, d.ReservedSize, d.Clear} {
		if _, err := f(ctx, "q"); err == nil {
			t.Error("size or clear")
		}
	}
	if _, _, err := d.OldestPending(ctx, "q"); err == nil {
		t.Error("oldest")
	}
	j := &dbJob{d: d, id: 1}
	if j.Delete(ctx) == nil || j.Release(ctx, 0) == nil {
		t.Error("delete or release")
	}
}

// SQLite's pop lock is the same in every version, so the driver does not
// read the version. In tests on an in-memory database, the one connection
// is often inside the test's transaction: reading the version through
// the pool waited for it, 5 seconds, on the first pop.
func TestPopLockOnSQLiteReadsNoVersion(t *testing.T) {
	cfg, err := database.ParseConnectionConfig("sqlite", map[string]any{"driver": "sqlite", "database": ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	m := database.NewManager(database.Config{Default: "sqlite", Connections: map[string]database.ConnectionConfig{"sqlite": cfg}})
	t.Cleanup(func() { _ = m.Close() })
	conn, err := m.Connection()
	if err != nil {
		t.Fatal(err)
	}
	d := &DatabaseDriver{}
	err = conn.Transaction(context.Background(), func(context.Context) error {
		start := time.Now()
		if got := d.lockForPopping(conn); got != true {
			t.Errorf("lock %v, want true", got)
		}
		if took := time.Since(start); took > time.Second {
			t.Errorf("the lock took %s", took)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
