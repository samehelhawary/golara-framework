package testing

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
	"github.com/samehelhawary/golara-framework/database/schema"
	"github.com/samehelhawary/golara-framework/database/strata"
)

// DBOption configures the database options (RefreshDatabase and the
// others).
type DBOption func(d *dbSetup)

type dbSetup struct {
	connections []string
	seed        bool
	seeder      string
	migrateArgs []string
	except      []string // tables DatabaseTruncation keeps
}

// Connections names the connections the option prepares; the default is
// the default connection (the source framework's $connectionsToTransact).
func Connections(names ...string) DBOption {
	return func(d *dbSetup) { d.connections = append(d.connections, names...) }
}

// Seed runs the database seeder after migrating (the source framework's
// $seed property), or the named seeder when given ($seeder). Under
// DatabaseTransactions, which does not migrate, the seeder runs inside
// the test transaction.
func Seed(seeder ...string) DBOption {
	return func(d *dbSetup) {
		d.seed = true
		if len(seeder) > 0 {
			d.seeder = seeder[0]
		}
	}
}

// MigrateArgs adds arguments to the migrate:fresh call, such as
// "--path=database/migrations/testing" or "--drop-views".
func MigrateArgs(args ...string) DBOption {
	return func(d *dbSetup) { d.migrateArgs = append(d.migrateArgs, args...) }
}

// ExceptTables names tables DatabaseTruncation leaves alone; the
// migrations table is always kept.
func ExceptTables(tables ...string) DBOption {
	return func(d *dbSetup) { d.except = append(d.except, tables...) }
}

func newDBSetup(opts []DBOption) *dbSetup {
	d := &dbSetup{}
	for _, o := range opts {
		o(d)
	}
	return d
}

// migrated remembers the databases RefreshDatabase and DatabaseTruncation
// migrated in this test process, as the source framework's
// RefreshDatabaseState does. Each key has its own lock, so parallel tests
// on one database wait for the first to migrate it.
var migrated sync.Map // key → *migrateOnce

type migrateOnce struct {
	mu   sync.Mutex
	done bool
}

// RefreshDatabase migrates the database once per test process with
// migrate:fresh, then wraps each test in a transaction that is rolled
// back when the test ends. Requests the client sends, App.Context and
// console commands run with App.Context share that transaction. An
// in-memory SQLite database is migrated for every test, since each app
// has its own.
//
// Code that opens its own connections outside the test's context (a
// goroutine started with context.Background, another process) does not
// see the transaction; use DatabasePerTest or DatabaseTruncation then.
func RefreshDatabase(opts ...DBOption) Option {
	d := newDBSetup(opts)
	return Then(func(a *App) {
		a.t.Helper()
		for _, c := range a.dbConnections(d) {
			if inMemory(c) {
				a.migrateFresh(c, d)
				continue
			}
			once := onceFor(c)
			once.mu.Lock()
			if !once.done {
				a.migrateFresh(c, d)
				once.done = true
			}
			once.mu.Unlock()
		}
		a.beginTestTransactions(d)
	})
}

// DatabaseTransactions wraps each test in a transaction that is rolled
// back when the test ends, without migrating. With Seed the seeder runs
// inside that transaction, on each connection, so the seeded rows are
// rolled back with the test. MigrateArgs and ExceptTables have no effect
// on it: it neither migrates nor truncates.
func DatabaseTransactions(opts ...DBOption) Option {
	d := newDBSetup(opts)
	return Then(func(a *App) {
		a.t.Helper()
		a.beginTestTransactions(d)
		if d.seed {
			for _, c := range a.dbConnections(d) {
				a.seed(c, d)
			}
		}
	})
}

// DatabaseMigrations runs migrate:fresh before each test and
// migrate:rollback after it, as the source framework's trait does.
func DatabaseMigrations(opts ...DBOption) Option {
	d := newDBSetup(opts)
	return Then(func(a *App) {
		a.t.Helper()
		for _, c := range a.dbConnections(d) {
			a.migrateFresh(c, d)
			name := c.Name()
			a.t.Cleanup(func() {
				_, _ = a.runCommand(context.Background(), "migrate:rollback", "--database="+name, "--force")
			})
		}
	})
}

// DatabaseTruncation migrates the database once per test process, then
// empties every table except the migrations table (and ExceptTables)
// before each test. Unlike RefreshDatabase, the test's writes are
// committed, so code on other connections or goroutines sees them. An
// in-memory SQLite database is migrated for every test, since each app
// has its own.
func DatabaseTruncation(opts ...DBOption) Option {
	d := newDBSetup(opts)
	return Then(func(a *App) {
		a.t.Helper()
		for _, c := range a.dbConnections(d) {
			if inMemory(c) {
				a.migrateFresh(c, d)
				continue
			}
			once := onceFor(c)
			once.mu.Lock()
			fresh := !once.done
			if fresh {
				a.migrateFresh(c, d)
				once.done = true
			}
			once.mu.Unlock()
			if !fresh {
				a.truncate(c, d)
				if d.seed {
					a.seed(c, d)
				}
			}
		}
	})
}

var perTestSeq atomic.Int64

// DatabasePerTest gives the test its own database on the default (or
// named) connection and migrates it: a new SQLite file in a temporary
// directory, or a new database named after the configured one with a
// _test_<random> suffix on PostgreSQL, MySQL, MariaDB and SQL Server,
// dropped when the test ends (the source framework's parallel testing
// databases). Writes are committed, so goroutines and other connections
// see them.
func DatabasePerTest(opts ...DBOption) Option {
	d := newDBSetup(opts)
	return func(s *setup) {
		s.b.WithConfig(func(r *config.Repository) error {
			names := d.connections
			if len(names) == 0 {
				names = []string{config.Get[string](r, "database.default")}
			}
			for _, name := range names {
				drop, err := perTestDatabase(r, name, s.t)
				if err != nil {
					return err
				}
				if drop != nil {
					// Registered while the app boots, before NewApp
					// registers Shutdown: cleanups run last-in first-out,
					// so the database is dropped after the app closed
					// its connections to it.
					s.t.Cleanup(drop)
				}
			}
			return nil
		})
		s.after = append(s.after, func(a *App) {
			a.t.Helper()
			for _, c := range a.dbConnections(d) {
				a.migrateFresh(c, d)
			}
		})
	}
}

// perTestDatabase points connection name at a new database and returns
// the function that drops it.
func perTestDatabase(r *config.Repository, name string, t TB) (func(), error) {
	prefix := "database.connections." + name
	driver := config.Get[string](r, prefix+".driver")
	if driver == "" {
		return nil, fmt.Errorf("testing: database connection [%s] is not configured", name)
	}
	if driver == "sqlite" {
		path := filepath.Join(tempDir(t), fmt.Sprintf("test_%d.sqlite", perTestSeq.Add(1)))
		if err := r.Set(prefix+".url", ""); err != nil {
			return nil, err
		}
		return nil, r.Set(prefix+".database", path)
	}
	var b [4]byte
	_, _ = rand.Read(b[:])
	base := config.Get[string](r, prefix+".database")
	if raw := config.Get[string](r, prefix+".url"); raw != "" {
		if u, err := url.Parse(raw); err == nil && strings.Trim(u.Path, "/") != "" {
			base = strings.Trim(u.Path, "/")
		}
	}
	dbName := fmt.Sprintf("%s_test_%s", base, hex.EncodeToString(b[:]))

	cfg, err := database.ConfigFromRepository(r)
	if err != nil {
		return nil, err
	}
	admin := database.NewManager(cfg)
	conn, err := admin.Connection(name)
	if err != nil {
		_ = admin.Close()
		return nil, err
	}
	sb := schema.For(conn)
	ctx := context.Background()
	if err := sb.CreateDatabase(ctx, dbName); err != nil {
		_ = admin.Close()
		return nil, fmt.Errorf("testing: create database %s: %w", dbName, err)
	}
	if raw := config.Get[string](r, prefix+".url"); raw != "" {
		// Keep the server from the URL; only the database changes.
		u, err := url.Parse(raw)
		if err != nil {
			return nil, fmt.Errorf("testing: parse the %s URL: %w", name, err)
		}
		u.Path = "/" + dbName
		if err := r.Set(prefix+".url", u.String()); err != nil {
			return nil, err
		}
	}
	if err := r.Set(prefix+".database", dbName); err != nil {
		return nil, err
	}
	return func() {
		defer admin.Close()
		if err := sb.DropDatabaseIfExists(context.Background(), dbName); err != nil {
			t.Errorf("testing: drop database %s: %v", dbName, err)
		}
	}, nil
}

func onceFor(c *database.Connection) *migrateOnce {
	cfg := c.Config()
	key := strings.Join([]string{cfg.Driver, strings.Join(cfg.Hosts, ","), fmt.Sprint(cfg.Port), cfg.Database, cfg.Prefix}, "|")
	v, _ := migrated.LoadOrStore(key, &migrateOnce{})
	return v.(*migrateOnce)
}

func inMemory(c *database.Connection) bool {
	db := c.Config().Database
	return c.DriverName() == "sqlite" && (db == ":memory:" || strings.Contains(db, "mode=memory") || strings.HasPrefix(db, "file::memory:"))
}

// dbConnections resolves the connections an option prepares.
func (a *App) dbConnections(d *dbSetup) []*database.Connection {
	a.t.Helper()
	names := d.connections
	if len(names) == 0 {
		names = []string{""}
	}
	out := make([]*database.Connection, 0, len(names))
	for _, n := range names {
		var (
			c   *database.Connection
			err error
		)
		if n == "" {
			c, err = a.DB().Connection()
		} else {
			c, err = a.DB().Connection(n)
		}
		if err != nil {
			a.t.Fatalf("testing: database connection %q: %v", n, err)
			return nil
		}
		out = append(out, c)
	}
	return out
}

// runCommand runs a console command of the app and returns its output.
func (a *App) runCommand(ctx context.Context, args ...string) (string, int) {
	var out bytes.Buffer
	code := a.RunWith(ctx, args, strings.NewReader(""), &out, &out)
	return out.String(), code
}

func (a *App) migrateFresh(c *database.Connection, d *dbSetup) {
	a.t.Helper()
	args := []string{"migrate:fresh", "--database=" + c.Name(), "--force"}
	if d.seed {
		args = append(args, "--seed")
		if d.seeder != "" {
			args = append(args, "--seeder="+d.seeder)
		}
	}
	args = append(args, d.migrateArgs...)
	if out, code := a.runCommand(context.Background(), args...); code != 0 {
		a.t.Fatalf("testing: %s failed (exit %d):\n%s", strings.Join(args, " "), code, out)
	}
}

func (a *App) seed(c *database.Connection, d *dbSetup) {
	a.t.Helper()
	args := []string{"db:seed", "--database=" + c.Name(), "--force"}
	if d.seeder != "" {
		args = append(args, "--class="+d.seeder)
	}
	if out, code := a.runCommand(a.Context(), args...); code != 0 {
		a.t.Fatalf("testing: %s failed (exit %d):\n%s", strings.Join(args, " "), code, out)
	}
}

// Seed runs the database seeder, or the named seeders, inside the test's
// context (and so inside its transaction under RefreshDatabase).
func (a *App) Seed(seeders ...string) *App {
	a.t.Helper()
	if len(seeders) == 0 {
		seeders = []string{""}
	}
	for _, s := range seeders {
		args := []string{"db:seed", "--force"}
		if s != "" {
			args = append(args, "--class="+s)
		}
		if out, code := a.runCommand(a.Context(), args...); code != 0 {
			a.t.Fatalf("testing: %s failed (exit %d):\n%s", strings.Join(args, " "), code, out)
		}
	}
	return a
}

func (a *App) truncate(c *database.Connection, d *dbSetup) {
	a.t.Helper()
	ctx := context.Background()
	sb := schema.For(c)
	tables, err := sb.GetTableListing(ctx, false)
	if err != nil {
		a.t.Fatalf("testing: list tables: %v", err)
		return
	}
	keep := append([]string{a.migrationTableName()}, d.except...)
	if err := sb.WithoutForeignKeyConstraints(ctx, func(ctx context.Context) error {
		for _, t := range tables {
			if slices.Contains(keep, t) || slices.Contains(keep, strings.TrimPrefix(t, c.TablePrefix())) {
				continue
			}
			if err := query.Table(c, strings.TrimPrefix(t, c.TablePrefix())).Truncate(ctx); err != nil {
				return fmt.Errorf("truncate %s: %w", t, err)
			}
		}
		return nil
	}); err != nil {
		a.t.Fatalf("testing: %v", err)
	}
}

func (a *App) migrationTableName() string {
	switch v := a.Config().Get("database.migrations").(type) {
	case string:
		return v
	case map[string]any:
		if t, ok := v["table"].(string); ok && t != "" {
			return t
		}
	}
	return "migrations"
}

// beginTestTransactions opens the test transaction on each connection and
// makes requests and App.Context share it.
func (a *App) beginTestTransactions(d *dbSetup) {
	a.t.Helper()
	ctx := context.Background()
	if a.dbCtx != nil {
		ctx = a.dbCtx
	}
	conns := a.dbConnections(d)
	for _, c := range conns {
		var err error
		if ctx, err = c.BeginTestTransaction(ctx); err != nil {
			a.t.Fatalf("testing: begin the test transaction on %s: %v", c.Name(), err)
			return
		}
	}
	first := a.dbCtx == nil
	a.dbCtx = ctx
	if first {
		a.WithContext(func(rctx context.Context) context.Context {
			return database.ShareTransactions(rctx, a.dbCtx)
		})
	}
	a.t.Cleanup(func() {
		for _, c := range slices.Backward(conns) {
			if err := c.Rollback(ctx, 0); err != nil {
				a.t.Errorf("testing: roll back the test transaction on %s: %v", c.Name(), err)
			}
		}
	})
}

// conn returns the named connection, or the default one.
func (a *App) conn(connection []string) (*database.Connection, bool) {
	a.t.Helper()
	var (
		c   *database.Connection
		err error
	)
	if len(connection) > 0 && connection[0] != "" {
		c, err = a.DB().Connection(connection[0])
	} else {
		c, err = a.DB().Connection()
	}
	if err != nil {
		a.t.Errorf("testing: database connection: %v", err)
		return nil, false
	}
	return c, true
}

func whereAll(b *query.Builder, data map[string]any) *query.Builder {
	for _, k := range sortedAnyKeys(data) {
		if data[k] == nil {
			b.WhereNull(k)
		} else {
			b.Where(k, data[k])
		}
	}
	return b
}

func (a *App) countWhere(table string, data map[string]any, connection []string, extra func(b *query.Builder)) (int64, *database.Connection, bool) {
	a.t.Helper()
	c, ok := a.conn(connection)
	if !ok {
		return 0, nil, false
	}
	b := whereAll(query.Table(c, table), data)
	if extra != nil {
		extra(b)
	}
	n, err := b.Count(a.Context())
	if err != nil {
		a.t.Errorf("testing: query %s: %v", table, err)
		return 0, c, false
	}
	return n, c, true
}

// sample describes up to ten rows of table for failure messages, as the
// source framework shows "Found similar results".
func (a *App) sample(c *database.Connection, table string) string {
	rows, err := query.Table(c, table).Limit(10).Get(a.Context())
	if err != nil || len(rows) == 0 {
		return "The table is empty."
	}
	b, _ := json.MarshalIndent(rows, "", "    ")
	return "Found: " + string(b)
}

func describe(data map[string]any) string {
	b, _ := json.MarshalIndent(data, "", "    ")
	return string(b)
}

// AssertDatabaseHas asserts a row of table matches data (a nil value
// matches NULL).
func (a *App) AssertDatabaseHas(table string, data map[string]any, connection ...string) *App {
	a.t.Helper()
	n, c, ok := a.countWhere(table, data, connection, nil)
	if ok && n == 0 {
		a.t.Errorf("Failed asserting that a row in the table [%s] matches the attributes %s.\n\n%s", table, describe(data), a.sample(c, table))
	}
	return a
}

// AssertDatabaseMissing asserts no row of table matches data.
func (a *App) AssertDatabaseMissing(table string, data map[string]any, connection ...string) *App {
	a.t.Helper()
	n, c, ok := a.countWhere(table, data, connection, nil)
	if ok && n > 0 {
		a.t.Errorf("Failed asserting that a row in the table [%s] does not match the attributes %s.\n\n%s", table, describe(data), a.sample(c, table))
	}
	return a
}

// AssertDatabaseCount asserts table has count rows.
func (a *App) AssertDatabaseCount(table string, count int, connection ...string) *App {
	a.t.Helper()
	n, _, ok := a.countWhere(table, nil, connection, nil)
	if ok && n != int64(count) {
		a.t.Errorf("Failed asserting that table [%s] matches expected entries count of %d. Entries found: %d.", table, count, n)
	}
	return a
}

// AssertDatabaseEmpty asserts table has no rows.
func (a *App) AssertDatabaseEmpty(table string, connection ...string) *App {
	a.t.Helper()
	n, _, ok := a.countWhere(table, nil, connection, nil)
	if ok && n != 0 {
		a.t.Errorf("Failed asserting that table [%s] is empty. Entries found: %d.", table, n)
	}
	return a
}

// AssertSoftDeletedIn asserts a row of table matches data and has a
// non-null deletedAt column ("deleted_at" when empty).
func (a *App) AssertSoftDeletedIn(table string, data map[string]any, deletedAt string, connection ...string) *App {
	a.t.Helper()
	if deletedAt == "" {
		deletedAt = "deleted_at"
	}
	n, c, ok := a.countWhere(table, data, connection, func(b *query.Builder) { b.WhereNotNull(deletedAt) })
	if ok && n == 0 {
		a.t.Errorf("Failed asserting that any soft deleted row in the table [%s] matches the attributes %s.\n\n%s", table, describe(data), a.sample(c, table))
	}
	return a
}

// AssertNotSoftDeletedIn asserts a row of table matches data and has a
// null deletedAt column.
func (a *App) AssertNotSoftDeletedIn(table string, data map[string]any, deletedAt string, connection ...string) *App {
	a.t.Helper()
	if deletedAt == "" {
		deletedAt = "deleted_at"
	}
	n, c, ok := a.countWhere(table, data, connection, func(b *query.Builder) { b.WhereNull(deletedAt) })
	if ok && n == 0 {
		a.t.Errorf("Failed asserting that any existing row in the table [%s] matches the attributes %s.\n\n%s", table, describe(data), a.sample(c, table))
	}
	return a
}

// modelWhere returns the table, key condition and connection of model m.
func modelWhere[T any](a *App, m T) (*strata.Meta[T], map[string]any, []string, bool) {
	a.t.Helper()
	meta, err := strata.MetaOf[T]()
	if err != nil {
		a.t.Errorf("testing: %v", err)
		return nil, nil, nil, false
	}
	return meta, map[string]any{meta.PrimaryKey: strata.Key(m)}, []string{meta.Connection}, true
}

// AssertModelExists asserts the row of model m exists.
func AssertModelExists[T any](a *App, m T) {
	a.t.Helper()
	if meta, where, conn, ok := modelWhere(a, m); ok {
		a.AssertDatabaseHas(meta.Table, where, conn...)
	}
}

// AssertModelMissing asserts the row of model m does not exist.
func AssertModelMissing[T any](a *App, m T) {
	a.t.Helper()
	if meta, where, conn, ok := modelWhere(a, m); ok {
		a.AssertDatabaseMissing(meta.Table, where, conn...)
	}
}

// AssertSoftDeleted asserts the row of model m is soft deleted.
func AssertSoftDeleted[T any](a *App, m T) {
	a.t.Helper()
	meta, where, conn, ok := modelWhere(a, m)
	if !ok {
		return
	}
	if meta.SoftDelete == "" {
		a.t.Errorf("testing: %T does not use soft deletes", m)
		return
	}
	a.AssertSoftDeletedIn(meta.Table, where, meta.SoftDelete, conn...)
}

// AssertNotSoftDeleted asserts the row of model m exists and is not soft
// deleted.
func AssertNotSoftDeleted[T any](a *App, m T) {
	a.t.Helper()
	meta, where, conn, ok := modelWhere(a, m)
	if !ok {
		return
	}
	if meta.SoftDelete == "" {
		a.t.Errorf("testing: %T does not use soft deletes", m)
		return
	}
	a.AssertNotSoftDeletedIn(meta.Table, where, meta.SoftDelete, conn...)
}

// ExpectsDatabaseQueryCount asserts the connection runs exactly count
// queries from now until the test ends.
func (a *App) ExpectsDatabaseQueryCount(count int, connection ...string) *App {
	a.t.Helper()
	c, ok := a.conn(connection)
	if !ok {
		return a
	}
	var n atomic.Int64
	var active atomic.Bool
	active.Store(true)
	c.Listen(func(context.Context, database.QueryExecuted) {
		if active.Load() {
			n.Add(1)
		}
	})
	a.t.Cleanup(func() {
		active.Store(false)
		if got := n.Load(); got != int64(count) {
			a.t.Errorf("Expected %d database queries on the [%s] connection. %d occurred.", count, c.Name(), got)
		}
	})
	return a
}
