package sqlserver

import (
	"errors"
	"strings"
	"testing"

	"github.com/microsoft/go-mssqldb/msdsn"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
)

func config(t *testing.T, raw map[string]any) database.ConnectionConfig {
	t.Helper()
	raw["driver"] = DriverName
	cfg, err := database.ParseConnectionConfig("sqlsrv", raw)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func dsn(t *testing.T, raw map[string]any) (string, msdsn.Config) {
	t.Helper()
	cfg := config(t, raw)
	host := ""
	if len(cfg.Hosts) > 0 {
		host = cfg.Hosts[0]
	}
	s, err := DSN(cfg, host)
	if err != nil {
		t.Fatal(err)
	}
	p, err := msdsn.Parse(s)
	if err != nil {
		t.Fatalf("go-mssqldb rejects %q: %v", s, err)
	}
	return s, p
}

// Source: DatabaseConnectorTest::testSqlServerConnectCallsCreateConnectionWithProperArguments
func TestDSNBasic(t *testing.T) {
	s, p := dsn(t, map[string]any{"host": "foo", "database": "bar", "port": 111, "username": "sa", "password": "p@ss;word"})
	if s != "sqlserver://sa:p%40ss;word@foo:111?database=bar" {
		t.Errorf("dsn = %s", s)
	}
	if p.Host != "foo" || p.Port != 111 || p.Database != "bar" || p.User != "sa" || p.Password != "p@ss;word" {
		t.Errorf("parsed = %+v", p)
	}
}

// Source: DatabaseConnectorTest::testSqlServerConnectDoesNotSetApplicationIntentForFalseReadonly,
// testSqlServerConnectCallsCreateConnectionWithOptionalArguments
func TestDSNReadonlyAndAppName(t *testing.T) {
	s, _ := dsn(t, map[string]any{"host": "foo", "database": "bar", "port": 111, "readonly": false})
	if strings.Contains(s, "applicationintent") {
		t.Errorf("readonly=false set the intent: %s", s)
	}
	s, p := dsn(t, map[string]any{"host": "foo", "database": "bar", "port": 111, "readonly": true, "charset": "utf-8", "pooling": false, "appname": "baz"})
	if !strings.Contains(s, "applicationintent=ReadOnly") || p.AppName != "baz" || !p.ReadOnlyIntent {
		t.Errorf("dsn = %s parsed = %+v", s, p)
	}
}

// Source: DatabaseConnectorTest::testSqlServerConnectBuildsDsnWithAdditionalOptions
func TestDSNAdditionalOptions(t *testing.T) {
	s, p := dsn(t, map[string]any{
		"host": "127.0.0.1", "port": 1433, "database": "example_database",
		"appname": "Laravel;Worker}", "column_encryption": "Enabled", "encrypt": "true",
		"login_timeout": "30", "trust_server_certificate": "true", "multi_subnet_failover": "1",
	})
	want := "sqlserver://127.0.0.1:1433?TrustServerCertificate=true&app+name=Laravel%3BWorker%7D&columnencryption=true&connection+timeout=30&database=example_database&encrypt=true&multisubnetfailover=1"
	if s != want {
		t.Errorf("dsn\n got: %s\nwant: %s", s, want)
	}
	if p.AppName != "Laravel;Worker}" || p.Database != "example_database" || p.ColumnEncryption != true || p.ConnTimeout.Seconds() != 30 {
		t.Errorf("parsed = %+v", p)
	}
}

func TestDSNDefaultsInstanceAndParameters(t *testing.T) {
	s, _ := dsn(t, map[string]any{})
	if s != "sqlserver://localhost:1433" {
		t.Errorf("default dsn = %s", s)
	}
	s, p := dsn(t, map[string]any{"host": `db\SQLEXPRESS`, "column_encryption": "Disabled", "parameters": map[string]any{"packet size": 8192, "dial timeout": 5}})
	if !strings.HasPrefix(s, "sqlserver://db/SQLEXPRESS?") || p.Instance != "SQLEXPRESS" || p.PacketSize != 8192 || !strings.Contains(s, "columnencryption=false") {
		t.Errorf("dsn = %s parsed = %+v", s, p)
	}
	s, _ = dsn(t, map[string]any{"host": `db\SQLEXPRESS`, "port": 1500})
	if !strings.HasPrefix(s, "sqlserver://db:1500/SQLEXPRESS") {
		t.Errorf("instance with port = %s", s)
	}
}

func TestSessionStatements(t *testing.T) {
	if got := sessionStatements(config(t, map[string]any{})); got != nil {
		t.Errorf("no isolation = %v", got)
	}
	if got := sessionStatements(config(t, map[string]any{"isolation_level": "READ UNCOMMITTED"})); len(got) != 1 || got[0] != "SET TRANSACTION ISOLATION LEVEL READ UNCOMMITTED" {
		t.Errorf("isolation_level = %v", got)
	}
	if got := sessionStatements(config(t, map[string]any{"transaction_isolation": "READ_COMMITTED"})); len(got) != 1 || got[0] != "SET TRANSACTION ISOLATION LEVEL READ COMMITTED" {
		t.Errorf("transaction_isolation = %v", got)
	}
}

func TestConnector(t *testing.T) {
	c, err := Connector(config(t, map[string]any{"host": "db"}), "db")
	if err != nil || c == nil {
		t.Fatalf("Connector = %v %v", c, err)
	}
	c, err = Connector(config(t, map[string]any{"host": "db", "isolation_level": "SNAPSHOT"}), "db")
	if err != nil || c == nil {
		t.Fatalf("Connector with session = %v %v", c, err)
	}
	if _, err := Connector(config(t, map[string]any{"host": "db", "encrypt": "bogus"}), "db"); err == nil {
		t.Fatal("an invalid encrypt value was accepted")
	}
}

func TestToBool(t *testing.T) {
	cases := []struct {
		in   any
		want bool
		ok   bool
	}{
		{true, true, true}, {1, true, true}, {int64(0), false, true}, {0.0, false, true},
		{"true", true, true}, {"0", false, true}, {"yes", true, true}, {"", false, true}, {nil, false, false},
	}
	for _, tc := range cases {
		if got, ok := toBool(tc.in); got != tc.want || ok != tc.ok {
			t.Errorf("toBool(%#v) = %v %v", tc.in, got, ok)
		}
	}
}

func TestPlaceholders(t *testing.T) {
	cases := map[string]string{
		"select 1": "select 1",
		"select * from [users] where [a] = ? and [b] in (?, ?)":     "select * from [users] where [a] = @p1 and [b] in (@p2, @p3)",
		"select '?', 'it''s ?', [col?], [a]]?], \"q?\" where x = ?": "select '?', 'it''s ?', [col?], [a]]?], \"q?\" where x = @p1",
		"select ?? -- comment ?\n, ? /* block ? */ , ?":             "select ? -- comment ?\n, @p1 /* block ? */ , @p2",
		"select 'unterminated ?":                                    "select 'unterminated ?",
		"select ? -- trailing ?":                                    "select @p1 -- trailing ?",
		"select ? /* open ?":                                        "select @p1 /* open ?",
		"select a - ?, b / ?":                                       "select a - @p1, b / @p2",
	}
	for in, want := range cases {
		if got := Placeholders(in); got != want {
			t.Errorf("Placeholders(%q)\n got: %q\nwant: %q", in, got, want)
		}
	}
}

func TestRegister(t *testing.T) {
	Register()
	d, ok := query.GrammarFor(DriverName)
	if !ok {
		t.Fatal("grammar not registered")
	}
	if _, ok := d.Grammar.(Grammar); !ok {
		t.Fatalf("grammar = %T", d.Grammar)
	}
	if _, ok := d.Processor.(Processor); !ok {
		t.Fatalf("processor = %T", d.Processor)
	}
	// The connector is registered: opening builds the go-mssqldb connector
	// without dialing.
	conn, err := database.Open(config(t, map[string]any{"host": "127.0.0.1", "port": 1}))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = conn.Disconnect() }()
	if conn.DriverName() != DriverName {
		t.Fatalf("driver = %s", conn.DriverName())
	}
	if b := query.New(conn); b.Err() != nil {
		t.Fatalf("query.New: %v", b.Err())
	}
}

func TestProcessInsertGetID(t *testing.T) {
	f := &fakeConn{}
	f.records = append(f.records, rec("insertid", "42"))
	id, err := Processor{}.ProcessInsertGetID(bg, ssConn(f), "insert x", nil, "")
	if err != nil || id != int64(42) {
		t.Fatalf("id = %#v %v", id, err)
	}
	f.records = nil
	if _, err := (Processor{}).ProcessInsertGetID(bg, ssConn(f), "insert x", nil, ""); !errors.Is(err, ErrNoInsertID) {
		t.Fatalf("no row err = %v", err)
	}
	f.pretending = true
	if id, err := (Processor{}).ProcessInsertGetID(bg, ssConn(f), "insert x", nil, ""); err != nil || id != int64(0) {
		t.Fatalf("pretending = %#v %v", id, err)
	}
	f.pretending = false
	f.records = append(f.records, rec("insertid", nil))
	if _, err := (Processor{}).ProcessInsertGetID(bg, ssConn(f), "insert x", nil, ""); !errors.Is(err, ErrNoInsertID) {
		t.Fatalf("null id err = %v", err)
	}
	f.records, f.err = nil, errors.New("boom")
	if _, err := (Processor{}).ProcessInsertGetID(bg, ssConn(f), "insert x", nil, ""); err == nil || err.Error() != "boom" {
		t.Fatalf("query err = %v", err)
	}
	if _, err := (Processor{}).ProcessInsertGetID(bg, query.NewBuilder(nil, Grammar{}, nil), "insert x", nil, ""); err == nil {
		t.Fatal("nil connection accepted")
	}
	for _, v := range []any{int64(1), 1, int32(1), 1.0, []byte("1"), "1"} {
		if numericID(v) != int64(1) {
			t.Errorf("numericID(%#v) = %#v", v, numericID(v))
		}
	}
	if numericID("abc") != "abc" || numericID(true) != true {
		t.Error("non-numeric ids must pass through")
	}
}

func TestProcessColumns(t *testing.T) {
	cols := []string{"name", "type_name", "length", "precision", "places", "collation", "nullable", "default", "autoincrement", "comment", "expression", "persisted"}
	r := func(vals ...any) database.Record { return database.NewRecord(cols, vals) }
	got := Processor{}.ProcessColumns([]database.Record{
		r("a", "nvarchar", int64(-1), nil, nil, "SQL_Latin1", int64(1), nil, int64(0), nil, nil, nil),
		r("b", "varchar", int64(20), nil, nil, nil, int64(0), "('x')", int64(0), "note", nil, nil),
		r("c", "decimal", nil, int64(8), int64(2), nil, int64(0), nil, int64(0), nil, nil, nil),
		r("d", "datetime2", nil, int64(7), nil, nil, int64(0), nil, int64(0), nil, nil, nil),
		r("e", "int", nil, nil, nil, nil, int64(0), nil, int64(1), nil, nil, nil),
		r("f", "int", nil, nil, nil, nil, true, nil, false, nil, "([e]*(2))", int64(1)),
		r("g", "int", nil, nil, nil, nil, "0", nil, []byte("0"), nil, "([e]+(1))", false),
	})
	want := []struct {
		typ      string
		nullable bool
		auto     bool
		gen      string
	}{
		{"nvarchar(max)", true, false, ""}, {"varchar(20)", false, false, ""}, {"decimal(8,2)", false, false, ""},
		{"datetime2(7)", false, false, ""}, {"int", false, true, ""}, {"int", true, false, "stored"}, {"int", false, false, "virtual"},
	}
	for i, w := range want {
		c := got[i]
		gen := ""
		if c.Generation != nil {
			gen = c.Generation.Type
		}
		if c.Type != w.typ || c.Nullable != w.nullable || c.AutoIncrement != w.auto || gen != w.gen {
			t.Errorf("column %d = %+v (gen %q)", i, c, gen)
		}
	}
	if got[0].Collation == nil || *got[0].Collation != "SQL_Latin1" || got[1].Default == nil || *got[1].Default != "('x')" || got[1].Comment == nil {
		t.Errorf("pointers = %+v %+v", got[0], got[1])
	}
}

func TestProcessIndexesAndForeignKeys(t *testing.T) {
	idx := Processor{}.ProcessIndexes([]database.Record{
		database.NewRecord([]string{"name", "columns", "type", "unique", "primary"}, []any{"PK_Users", "id,team", "CLUSTERED", int64(1), int64(1)}),
		database.NewRecord([]string{"name", "columns", "type", "unique", "primary"}, []any{"IX", nil, "NONCLUSTERED", int64(0), int64(0)}),
	})
	if idx[0].Name != "pk_users" || idx[0].Type != "clustered" || len(idx[0].Columns) != 2 || !idx[0].Unique || !idx[0].Primary {
		t.Errorf("index = %+v", idx[0])
	}
	if len(idx[1].Columns) != 0 || idx[1].Unique {
		t.Errorf("index = %+v", idx[1])
	}
	fks := Processor{}.ProcessForeignKeys([]database.Record{
		database.NewRecord(
			[]string{"name", "columns", "foreign_schema", "foreign_table", "foreign_columns", "on_update", "on_delete"},
			[]any{"fk", "user_id", "dbo", "users", "id", "NO_ACTION", "SET_NULL"},
		),
	})
	if fks[0].OnUpdate != "no action" || fks[0].OnDelete != "set null" || fks[0].ForeignTable != "users" || fks[0].Columns[0] != "user_id" {
		t.Errorf("fk = %+v", fks[0])
	}
}
