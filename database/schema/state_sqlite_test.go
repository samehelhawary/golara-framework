package schema

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/database"
)

// liteStateConn opens a SQLite database: a file in a temp dir, or memory.
func liteStateConn(t *testing.T, memory bool) *database.Connection {
	t.Helper()
	path := ":memory:"
	if !memory {
		path = filepath.Join(t.TempDir(), "db.sqlite")
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := database.ParseConnectionConfig("sqlite", map[string]any{"driver": "sqlite", "database": path})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := database.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Disconnect() })
	return conn
}

func liteStatements(t *testing.T, conn *database.Connection, qs ...string) {
	t.Helper()
	for _, q := range qs {
		if err := conn.Statement(context.Background(), q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
}

var notFound = &ProcessError{Err: exec.ErrNotFound}

// Source: DatabaseSqliteSchemaStateTest::testLoadSchemaToDatabase
func TestSQLiteLoadSchemaToDatabase(t *testing.T) {
	conn := liteStateConn(t, false)
	r := &fakeRunner{}
	s := mustState(t, conn, StateOptions{Runner: r})
	if err := s.Load(context.Background(), conn, "database/schema/sqlite-schema.dump"); err != nil {
		t.Fatal(err)
	}
	want := "sqlite3 " + conn.DatabaseName() + " < database/schema/sqlite-schema.dump"
	if len(r.runs) != 1 || r.runs[0].String() != want {
		t.Errorf("runs = %v, want %s", r.runs, want)
	}
}

// Source: DatabaseSqliteSchemaStateTest::testLoadSchemaToInMemory
func TestSQLiteLoadSchemaToInMemory(t *testing.T) {
	conn := liteStateConn(t, true)
	path := filepath.Join(t.TempDir(), "schema.sql")
	_ = os.WriteFile(path, []byte(`CREATE TABLE IF NOT EXISTS "migrations" ("id" integer not null primary key autoincrement, "migration" varchar not null, "batch" integer not null);`), 0o644)
	r := &fakeRunner{}
	s := mustState(t, conn, StateOptions{Runner: r})
	if err := s.Load(context.Background(), conn, path); err != nil {
		t.Fatal(err)
	}
	if len(r.runs) != 0 {
		t.Errorf("ran the shell for an in-memory database: %v", r.runs)
	}
	if ok, err := For(conn).HasTable(context.Background(), "migrations"); err != nil || !ok {
		t.Errorf("table not loaded: %v %v", ok, err)
	}
	if err := s.Load(context.Background(), conn, filepath.Join(t.TempDir(), "missing.sql")); err == nil {
		t.Error("missing file loaded")
	}
}

func TestSQLiteLoadFallsBackWithoutTheShell(t *testing.T) {
	conn := liteStateConn(t, false)
	path := filepath.Join(t.TempDir(), "schema.sql")
	_ = os.WriteFile(path, []byte(`create table "a" ("id" integer); create table "b" ("id" integer);`), 0o644)
	s := mustState(t, conn, StateOptions{Runner: &fakeRunner{answer: func(Process) ([]byte, error) { return nil, notFound }}})
	if err := s.Load(context.Background(), conn, path); err != nil {
		t.Fatal(err)
	}
	if ok, _ := For(conn).HasTable(context.Background(), "b"); !ok {
		t.Error("fallback did not load the file")
	}
	boom := errors.New("sqlite3: syntax error")
	s = mustState(t, conn, StateOptions{Runner: &fakeRunner{answer: func(Process) ([]byte, error) { return nil, boom }}})
	if err := s.Load(context.Background(), conn, path); !errors.Is(err, boom) {
		t.Errorf("shell error = %v", err)
	}
}

const shadowSchema = `CREATE VIRTUAL TABLE posts using fts5(body)
/* posts(body) */;
CREATE TABLE IF NOT EXISTS 'posts_data'(id INTEGER PRIMARY KEY, block BLOB);
CREATE TABLE IF NOT EXISTS 'posts_idx'(
  segid,
  term,
  pgno,
  PRIMARY KEY(segid, term)
) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS "logs_data"("id" integer primary key);`

const shadowSchemaPlain = `CREATE VIRTUAL TABLE posts using fts5(body);
/* posts(body) */
CREATE TABLE 'posts_data'(id INTEGER PRIMARY KEY, block BLOB);
CREATE TABLE 'posts_idx'(
  segid,
  term,
  pgno,
  PRIMARY KEY(segid, term)
) WITHOUT ROWID;
CREATE TABLE "logs_data"("id" integer primary key);`

// Source: DatabaseSqliteSchemaStateTest::testDumpRemovesShadowTables and
// ::testDumpRemovesShadowTablesPrintedWithoutIfNotExists
func TestSQLiteDumpRemovesShadowTables(t *testing.T) {
	for name, tc := range map[string]struct{ in, want string }{
		"if not exists": {shadowSchema, "CREATE VIRTUAL TABLE posts using fts5(body)\n/* posts(body) */;\nCREATE TABLE IF NOT EXISTS \"logs_data\"(\"id\" integer primary key);\n"},
		"plain":         {shadowSchemaPlain, "CREATE VIRTUAL TABLE posts using fts5(body);\n/* posts(body) */\nCREATE TABLE \"logs_data\"(\"id\" integer primary key);\n"},
	} {
		t.Run(name, func(t *testing.T) {
			conn := liteStateConn(t, false)
			liteStatements(t, conn,
				`create virtual table posts using fts5(body)`,
				`create table "logs_data" ("id" integer primary key)`,
				`create virtual table temp.logs using fts5(message)`)
			r := &fakeRunner{answer: func(Process) ([]byte, error) { return []byte(tc.in), nil }}
			path := filepath.Join(t.TempDir(), "schema.sql")
			s := mustState(t, conn, StateOptions{WithoutMigrationData: true, Runner: r})
			if err := s.Dump(context.Background(), conn, path); err != nil {
				t.Fatal(err)
			}
			got, _ := os.ReadFile(path)
			if string(got) != tc.want {
				t.Errorf("dump =\n%s\nwant\n%s", got, tc.want)
			}
			if r.runs[0].String() != "sqlite3 "+conn.DatabaseName()+" .schema --indent" {
				t.Errorf("ran %s", r.runs[0])
			}
		})
	}
}

func TestSQLiteDumpWithTheShellAppendsMigrations(t *testing.T) {
	conn := liteStateConn(t, false)
	liteStatements(t, conn, `create table "migrations" ("id" integer primary key, "migration" varchar, "batch" integer)`)
	r := &fakeRunner{answer: func(p Process) ([]byte, error) {
		if strings.HasPrefix(p.Args[1], ".dump") {
			return []byte("PRAGMA foreign_keys=OFF;\nBEGIN TRANSACTION;\nCREATE TABLE migrations (id);\nINSERT INTO migrations VALUES(1,'a',1);\n-- comment\n\nCOMMIT;\n"), nil
		}
		return []byte("CREATE TABLE sqlite_sequence(name,seq);\nCREATE TABLE migrations (id);\n"), nil
	}}
	path := filepath.Join(t.TempDir(), "schema.sql")
	if err := mustState(t, conn, StateOptions{Runner: r}).Dump(context.Background(), conn, path); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	want := "CREATE TABLE migrations (id);\n\nINSERT INTO migrations VALUES(1,'a',1);\n-- comment\n"
	if string(got) != want {
		t.Errorf("dump = %q, want %q", got, want)
	}
	if r.runs[1].String() != "sqlite3 "+conn.DatabaseName()+" .dump 'migrations'" {
		t.Errorf("ran %s", r.runs[1])
	}
	r.answer = func(p Process) ([]byte, error) {
		if strings.HasPrefix(p.Args[1], ".dump") {
			return nil, errors.New("dump failed")
		}
		return nil, nil
	}
	if err := mustState(t, conn, StateOptions{Runner: r}).Dump(context.Background(), conn, path); err == nil {
		t.Error("migration dump error swallowed")
	}
	r.answer = func(Process) ([]byte, error) { return nil, errors.New("schema failed") }
	if err := mustState(t, conn, StateOptions{Runner: r}).Dump(context.Background(), conn, path); err == nil {
		t.Error("schema dump error swallowed")
	}
}

// The pure-Go fallback dumps a database the shell cannot see and loads it
// back into another one.
func TestSQLiteDumpAndLoadRoundTripWithoutTheShell(t *testing.T) {
	ctx := context.Background()
	for _, memory := range []bool{true, false} {
		src := liteStateConn(t, memory)
		liteStatements(t, src,
			`create table "pre_migrations" ("id" integer primary key autoincrement not null, "migration" varchar not null, "batch" integer not null)`,
			`create table "pre_users" ("id" integer primary key autoincrement not null, "email" varchar not null)`,
			`create unique index "pre_users_email_unique" on "pre_users" ("email")`,
			`create view "pre_emails" as select "email" from "pre_users"`,
			`insert into "pre_migrations" ("migration", "batch") values ('0001_create_users', 1), ('0002_it''s', 2)`,
			`insert into "pre_users" ("email") values ('a@example.com')`)
		src.SetTablePrefix("pre_")
		path := filepath.Join(t.TempDir(), "schema.sql")
		opts := StateOptions{Runner: &fakeRunner{answer: func(Process) ([]byte, error) { return nil, notFound }}}
		if err := mustState(t, src, opts).Dump(ctx, src, path); err != nil {
			t.Fatal(err)
		}
		dump, _ := os.ReadFile(path)
		for _, want := range []string{
			`CREATE TABLE "pre_users"`, `CREATE UNIQUE INDEX "pre_users_email_unique"`, `CREATE VIEW "pre_emails"`,
			"INSERT INTO pre_migrations VALUES(1,'0001_create_users',1);\nINSERT INTO pre_migrations VALUES(2,'0002_it''s',2);\n",
		} {
			if !strings.Contains(string(dump), want) {
				t.Errorf("memory=%v: dump misses %q:\n%s", memory, want, dump)
			}
		}
		if strings.Contains(string(dump), "sqlite_sequence") || strings.Contains(string(dump), "a@example.com") {
			t.Errorf("memory=%v: dump has internal tables or data:\n%s", memory, dump)
		}

		dst := liteStateConn(t, true)
		if err := mustState(t, dst, opts).Load(ctx, dst, path); err != nil {
			t.Fatalf("load: %v\n%s", err, dump)
		}
		n, err := dst.Scalar(ctx, `select count(*) from "pre_migrations"`)
		if err != nil || n != int64(2) {
			t.Errorf("memory=%v: migrations loaded = %v, %v", memory, n, err)
		}
	}
}

func TestSQLiteMigrationTableNeedingQuotes(t *testing.T) {
	conn := liteStateConn(t, true)
	liteStatements(t, conn, `create table "my migrations" ("id" integer, "migration" varchar)`, `insert into "my migrations" values (1, null)`)
	lines, err := SQLiteSchemaState{baseState{StateOptions{MigrationTable: "my migrations"}}}.migrationInserts(context.Background(), conn)
	if err != nil || len(lines) != 1 || lines[0] != `INSERT INTO "my migrations" VALUES(1,NULL);` {
		t.Errorf("lines = %q, %v", lines, err)
	}
	if isMemoryDatabase("file:x?mode=memory") != true || isMemoryDatabase("file:x?cache=shared&mode=memory") != true || isMemoryDatabase("db.sqlite") {
		t.Error("isMemoryDatabase")
	}
}
