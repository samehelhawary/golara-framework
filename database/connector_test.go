package database

import (
	"context"
	"database/sql/driver"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func mustConfig(t *testing.T, raw map[string]any) ConnectionConfig {
	t.Helper()
	cfg, err := ParseConnectionConfig("test", raw)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestPgsqlDSNGolden(t *testing.T) {
	cfg := mustConfig(t, map[string]any{
		"driver": "pgsql", "port": 5432, "database": "golara", "username": "golara", "password": "it's \\ secret",
		"charset": "utf8", "application_name": "Golara App", "sslmode": "prefer", "sslrootcert": "/ca.pem",
		"server_options": map[string]any{"statement_timeout": 5000, "work_mem": "64 MB"},
	})
	got := pgsqlDSN(cfg, "db.local")
	want := `host='db.local' port='5432' dbname='golara' user='golara' password='it\'s \\ secret' client_encoding='utf8' application_name='Golara App' sslmode='prefer' sslrootcert='/ca.pem' options='-c statement_timeout=5000 -c work_mem=64\\ MB'`
	if got != want {
		t.Fatalf("dsn:\n got %s\nwant %s", got, want)
	}
	cfg = mustConfig(t, map[string]any{"driver": "pgsql", "database": "app", "port": 5432, "connect_via_database": "pool", "connect_via_port": 6432})
	if got := pgsqlDSN(cfg, ""); got != `port='6432' dbname='pool'` {
		t.Fatalf("connect_via dsn = %s", got)
	}
}

func TestPgsqlSessionGolden(t *testing.T) {
	cfg := mustConfig(t, map[string]any{
		"driver": "pgsql", "isolation_level": "read committed", "timezone": "UTC",
		"search_path": `public, "$user",tenant`, "synchronous_commit": "off",
	})
	want := []string{
		"set session characteristics as transaction isolation level read committed",
		"set time zone 'UTC'",
		`set search_path to "public", "$user", "tenant"`,
		"set synchronous_commit to 'off'",
	}
	if got := pgsqlSession(cfg); !reflect.DeepEqual(got, want) {
		t.Fatalf("session:\n got %q\nwant %q", got, want)
	}
	cfg = mustConfig(t, map[string]any{"driver": "pgsql", "schema": []any{"'a'", `"b"`}})
	if got := pgsqlSession(cfg); !reflect.DeepEqual(got, []string{`set search_path to "a", "b"`}) {
		t.Fatalf("schema list: %q", got)
	}
	if got := pgsqlSession(mustConfig(t, map[string]any{"driver": "pgsql"})); got != nil {
		t.Fatalf("empty session: %q", got)
	}
}

func TestPgsqlConnectorBuilds(t *testing.T) {
	cfg := mustConfig(t, map[string]any{"driver": "pgsql", "database": "x", "keepalives_idle": 30, "keepalives_interval": 5, "keepalives_count": 3, "connect_timeout": 2})
	ka, ok := pgsqlKeepAlive(cfg)
	if !ok || !ka.Enable || ka.Idle != 30*time.Second || ka.Interval != 5*time.Second || ka.Count != 3 {
		t.Fatalf("keepalive = %+v", ka)
	}
	if _, err := pgsqlConnector(cfg, "localhost"); err != nil {
		t.Fatal(err)
	}
	off := mustConfig(t, map[string]any{"driver": "pgsql", "keepalives": 0})
	if ka, _ := pgsqlKeepAlive(off); ka.Enable {
		t.Fatal("keepalives=0 not honoured")
	}
	if _, err := pgsqlConnector(off, ""); err != nil {
		t.Fatal(err)
	}
	if _, ok := pgsqlKeepAlive(mustConfig(t, map[string]any{"driver": "pgsql"})); ok {
		t.Fatal("keepalive without keys")
	}
	if _, err := pgsqlConnector(mustConfig(t, map[string]any{"driver": "pgsql", "sslmode": "bogus"}), "h"); err == nil {
		t.Fatal("bad sslmode accepted")
	}
}

func TestMySQLConfigGolden(t *testing.T) {
	cfg := mustConfig(t, map[string]any{
		"driver": "mysql", "port": 3307, "database": "golara", "username": "root", "password": "pw",
		"connect_timeout": 3, "multi_statements": true, "tls": "skip-verify",
	})
	mc, err := mysqlConfig(cfg, "db")
	if err != nil {
		t.Fatal(err)
	}
	want := "root:pw@tcp(db:3307)/golara?multiStatements=true&parseTime=true&timeout=3s&tls=skip-verify"
	if got := mc.FormatDSN(); got != want {
		t.Fatalf("dsn:\n got %s\nwant %s", got, want)
	}
	mc, _ = mysqlConfig(mustConfig(t, map[string]any{"driver": "mysql", "database": "d", "unix_socket": "/tmp/mysql.sock"}), "")
	if got := mc.FormatDSN(); got != "unix(/tmp/mysql.sock)/d?parseTime=true" {
		t.Fatalf("socket dsn = %s", got)
	}
	mc, _ = mysqlConfig(mustConfig(t, map[string]any{"driver": "mariadb"}), "")
	if mc.Addr != "127.0.0.1:3306" {
		t.Fatalf("default addr = %s", mc.Addr)
	}
}

func TestMySQLSessionGolden(t *testing.T) {
	cases := []struct {
		raw     map[string]any
		version string
		want    []string
	}{
		{map[string]any{"driver": "mysql", "charset": "utf8mb4", "collation": "utf8mb4_unicode_ci", "timezone": "+00:00", "strict": true, "isolation_level": "READ COMMITTED"}, "8.0.36",
			[]string{"SET SESSION TRANSACTION ISOLATION LEVEL READ COMMITTED;", "SET NAMES 'utf8mb4' COLLATE 'utf8mb4_unicode_ci', time_zone='+00:00', SESSION sql_mode='" + mysqlStrictModes + "';"}},
		{map[string]any{"driver": "mysql", "charset": "utf8mb4", "strict": true}, "5.7.40",
			[]string{"SET NAMES 'utf8mb4', SESSION sql_mode='" + mysqlStrictModesLegacy + "';"}},
		{map[string]any{"driver": "mariadb", "strict": true}, "",
			[]string{"SET SESSION sql_mode='" + mysqlStrictModes + "';"}},
		{map[string]any{"driver": "mysql", "strict": false}, "", []string{"SET SESSION sql_mode='NO_ENGINE_SUBSTITUTION';"}},
		{map[string]any{"driver": "mysql", "strict": true, "modes": []any{"ANSI_QUOTES", "NO_ZERO_DATE"}}, "", []string{"SET SESSION sql_mode='ANSI_QUOTES,NO_ZERO_DATE';"}},
		{map[string]any{"driver": "mysql"}, "", nil},
	}
	for i, tc := range cases {
		if got := mysqlSession(mustConfig(t, tc.raw), tc.version); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("case %d:\n got %q\nwant %q", i, got, tc.want)
		}
	}
	for v, want := range map[string]bool{"8.0.11": true, "8.0.10": false, "8.4.0-log": true, "11.4.2-MariaDB": true, "5.7": false, "x.y": false, "8.0": false} {
		if got := versionAtLeast(v, 8, 0, 11); got != want {
			t.Errorf("versionAtLeast(%s) = %v", v, got)
		}
	}
}

func TestMySQLConnectorBuilds(t *testing.T) {
	if _, err := mysqlConnector(mustConfig(t, map[string]any{"driver": "mysql", "database": "d"}), "h"); err != nil {
		t.Fatal(err)
	}
	if _, err := mysqlConnector(mustConfig(t, map[string]any{"driver": "mysql", "ssl_ca": "/does/not/exist"}), "h"); err == nil {
		t.Fatal("missing ssl_ca accepted")
	}
	dir := t.TempDir()
	ca := filepath.Join(dir, "ca.pem")
	if err := os.WriteFile(ca, []byte("not a pem"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := mysqlTLS(mustConfig(t, map[string]any{"driver": "mysql", "ssl_ca": ca})); err == nil {
		t.Fatal("bad pem accepted")
	}
	if _, err := mysqlTLS(mustConfig(t, map[string]any{"driver": "mysql", "ssl_cert": ca, "ssl_key": ca})); err == nil {
		t.Fatal("bad key pair accepted")
	}
	tc, err := mysqlTLS(mustConfig(t, map[string]any{"driver": "mysql", "ssl_verify_server_cert": false}))
	if err != nil || !tc.InsecureSkipVerify {
		t.Fatalf("verify off: %v", err)
	}
}

func TestSQLiteDSNAndSession(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "app.sqlite")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	dsn, err := sqliteDSN(mustConfig(t, map[string]any{"driver": "sqlite", "database": "app.sqlite", "base_path": dir, "transaction_mode": "IMMEDIATE"}))
	if err != nil || dsn != file+"?_time_format=sqlite&_dqs=0&_txlock=immediate" {
		t.Fatalf("dsn = %s, %v", dsn, err)
	}
	dsn, _ = sqliteDSN(mustConfig(t, map[string]any{"driver": "sqlite", "database": "file:memdb?mode=memory&cache=shared"}))
	if dsn != "file:memdb?mode=memory&cache=shared&_time_format=sqlite&_dqs=0" {
		t.Fatalf("uri dsn = %s", dsn)
	}
	_, err = sqliteDSN(mustConfig(t, map[string]any{"driver": "sqlite", "database": filepath.Join(dir, "missing.sqlite")}))
	var missing *SQLiteDatabaseDoesNotExistError
	if !errors.As(err, &missing) || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("missing file err = %v", err)
	}
	if _, err := sqliteDSN(mustConfig(t, map[string]any{"driver": "sqlite"})); err == nil {
		t.Fatal("empty path accepted")
	}
	got := sqliteSession(mustConfig(t, map[string]any{
		"driver": "sqlite", "pragmas": map[string]any{"cache_size": -2000, "auto_vacuum": "full"},
		"foreign_key_constraints": true, "busy_timeout": 5000, "journal_mode": "wal", "synchronous": "normal",
	}))
	want := []string{"pragma auto_vacuum = full", "pragma cache_size = -2000", "pragma foreign_keys = 1", "pragma busy_timeout = 5000", "pragma journal_mode = wal", "pragma synchronous = normal"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("session:\n got %q\nwant %q", got, want)
	}
	if got := sqliteSession(mustConfig(t, map[string]any{"driver": "sqlite", "foreign_key_constraints": false})); got[0] != "pragma foreign_keys = 0" {
		t.Fatalf("fk off = %q", got)
	}
	if !sqliteInMemory("file::memory:?cache=shared") || sqliteInMemory("/x.db") {
		t.Fatal("sqliteInMemory")
	}
	if _, err := sqliteConnector(mustConfig(t, map[string]any{"driver": "sqlite", "database": "file:x?vfs=a&vfs=b"}), ""); err == nil {
		t.Fatal("bad sqlite dsn accepted")
	}
}

// fakeConnector records Connect calls.
type fakeConnector struct {
	err   error
	calls int
	conn  driver.Conn
}

func (f *fakeConnector) Connect(context.Context) (driver.Conn, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	return f.conn, nil
}

func (f *fakeConnector) Driver() driver.Driver { return nil }

type fakeConn struct {
	execs  []string
	closed bool
	fail   error
}

func (c *fakeConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("no prepare") }
func (c *fakeConn) Close() error                        { c.closed = true; return nil }
func (c *fakeConn) Begin() (driver.Tx, error)           { return nil, errors.New("no tx") }
func (c *fakeConn) ExecContext(_ context.Context, q string, _ []driver.NamedValue) (driver.Result, error) {
	c.execs = append(c.execs, q)
	return driver.RowsAffected(0), c.fail
}

func TestFailoverAndSessionConnector(t *testing.T) {
	bad := &fakeConnector{err: errors.New("down")}
	conn := &fakeConn{}
	good := &fakeConnector{conn: conn}
	f := &failoverConnector{connectors: []driver.Connector{bad, good}}
	for range 5 {
		c, err := f.Connect(context.Background())
		if err != nil || c != conn {
			t.Fatalf("failover: %v", err)
		}
	}
	if good.calls != 5 {
		t.Fatalf("good calls = %d", good.calls)
	}
	if f.Driver() != nil {
		t.Fatal("driver")
	}
	all := &failoverConnector{connectors: []driver.Connector{bad, bad}}
	if _, err := all.Connect(context.Background()); err == nil {
		t.Fatal("all down but connected")
	}

	sc := SessionConnector(good, statementSetup([]string{"a", "b"}))
	if _, err := sc.Connect(context.Background()); err != nil || !reflect.DeepEqual(conn.execs, []string{"a", "b"}) {
		t.Fatalf("session execs = %q, %v", conn.execs, err)
	}
	if sc.Driver() != nil {
		t.Fatal("session driver")
	}
	conn.fail = errors.New("boom")
	if _, err := sc.Connect(context.Background()); err == nil || !conn.closed {
		t.Fatal("setup error must close the connection")
	}
	if _, err := SessionConnector(bad, statementSetup([]string{"a"})).Connect(context.Background()); err == nil {
		t.Fatal("base error lost")
	}
	if SessionConnector(good, nil) != good || statementSetup(nil) != nil {
		t.Fatal("nil setup must not wrap")
	}
	if _, err := queryDriverString(context.Background(), conn, "x"); err == nil {
		t.Fatal("queryDriverString without QueryerContext")
	}
	if err := ExecDriverConn(context.Background(), &prepOnlyConn{}, "x"); err == nil {
		t.Fatal("prepare error lost")
	}
}

type prepOnlyConn struct{ fakeConn }

func (c *prepOnlyConn) ExecContext(context.Context, string, []driver.NamedValue) (driver.Result, error) {
	return nil, driver.ErrSkip
}

func TestRegisterConnector(t *testing.T) {
	if _, err := connectorFor("nope"); err == nil {
		t.Fatal("unknown driver")
	}
	RegisterConnector("fake", func(ConnectionConfig, string) (driver.Connector, error) { return &fakeConnector{}, nil })
	defer func() {
		connectorsMu.Lock()
		delete(connectors, "fake")
		connectorsMu.Unlock()
	}()
	if !strings.Contains(strings.Join(AvailableDrivers(), ","), "fake") {
		t.Fatal("fake not listed")
	}
	if _, err := openPool([]ConnectionConfig{{Driver: "fake", Hosts: []string{"a", "b"}, Pool: PoolConfig{MaxOpen: 3, MaxIdle: 2, MaxLifetime: time.Minute, MaxIdleTime: time.Second}}}); err != nil {
		t.Fatal(err)
	}
	RegisterConnector("broken", func(ConnectionConfig, string) (driver.Connector, error) { return nil, errors.New("x") })
	if _, err := openPool([]ConnectionConfig{{Driver: "broken"}}); err == nil {
		t.Fatal("connector error lost")
	}
	if _, err := openPool([]ConnectionConfig{{Driver: "nope"}}); err == nil {
		t.Fatal("unknown driver in pool")
	}
}
