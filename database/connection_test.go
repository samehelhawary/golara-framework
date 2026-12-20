package database

import (
	"context"
	"database/sql/driver"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func memoryConn(t testing.TB) *Connection {
	t.Helper()
	cfg, err := ParseConnectionConfig("sqlite", map[string]any{"driver": "sqlite", "database": ":memory:", "foreign_key_constraints": true})
	if err != nil {
		t.Fatal(err)
	}
	c, err := Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Disconnect() })
	ctx := context.Background()
	if err := c.Statement(ctx, "create table users (id integer primary key autoincrement, name text not null unique, votes integer default 0, born datetime)"); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestConnectionCRUD(t *testing.T) {
	c := memoryConn(t)
	ctx := context.Background()
	if c.Name() != "sqlite" || c.DriverName() != "sqlite" || c.DatabaseName() != ":memory:" || c.Config().Driver != "sqlite" {
		t.Fatal("accessors")
	}
	born := time.Date(1990, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := c.Insert(ctx, "insert into users (name, votes, born) values (?, ?, ?)", "ada", 3, born); err != nil {
		t.Fatal(err)
	}
	res, err := c.Exec(ctx, "insert into users (name) values (?)", "bob")
	if err != nil {
		t.Fatal(err)
	}
	if id, _ := res.LastInsertId(); id != 2 {
		t.Fatalf("last id = %d", id)
	}
	recs, err := c.Select(ctx, "select id, name, votes from users order by id")
	if err != nil || len(recs) != 2 {
		t.Fatalf("select: %v %v", recs, err)
	}
	if recs[0].Value("name") != "ada" || recs[1].Value("votes") != int64(0) || recs[0].Len() != 3 {
		t.Fatalf("records = %+v", recs)
	}
	if _, ok := recs[0].Get("nope"); ok || recs[0].Value("nope") != nil {
		t.Fatal("missing column")
	}
	if strings.Join(recs[0].Columns(), ",") != "id,name,votes" || len(recs[0].Values()) != 3 {
		t.Fatal("columns")
	}
	maps, err := c.SelectMaps(ctx, "select name from users where votes > ?", 1)
	if err != nil || len(maps) != 1 || maps[0]["name"] != "ada" {
		t.Fatalf("maps = %v %v", maps, err)
	}
	rec, ok, err := c.SelectOne(ctx, "select born from users where name = ?", "ada")
	if err != nil || !ok {
		t.Fatal(err)
	}
	if got, _ := rec.Value("born").(time.Time); !got.Equal(born) {
		t.Fatalf("born = %#v", rec.Value("born"))
	}
	if _, ok, err := c.SelectOne(ctx, "select * from users where id = 99"); ok || err != nil {
		t.Fatal("selectOne of nothing")
	}
	n, err := c.Scalar(ctx, "select count(*) from users")
	if err != nil || n != int64(2) {
		t.Fatalf("scalar = %v %v", n, err)
	}
	if v, err := c.Scalar(ctx, "select id from users where id = 99"); v != nil || err != nil {
		t.Fatal("scalar of nothing")
	}
	if _, err := c.Scalar(ctx, "select id, name from users"); !errors.Is(err, ErrMultipleColumnsSelected) {
		t.Fatalf("scalar multi = %v", err)
	}
	if n, err := c.Update(ctx, "update users set votes = votes + 1"); err != nil || n != 2 {
		t.Fatalf("update = %d %v", n, err)
	}
	if n, err := c.Delete(ctx, "delete from users where name = ?", "bob"); err != nil || n != 1 {
		t.Fatalf("delete = %d %v", n, err)
	}
	if err := c.Unprepared(ctx, "insert into users (name) values ('c'); insert into users (name) values ('d')"); err != nil {
		t.Fatal(err)
	}
	if recs, _ := c.SelectFromWriteConnection(ctx, "select * from users"); len(recs) != 3 {
		t.Fatalf("after unprepared: %d", len(recs))
	}
	rows, err := c.Query(ctx, "select name from users order by id")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for rows.Next() {
		var s string
		_ = rows.Scan(&s)
		names = append(names, s)
	}
	_ = rows.Close()
	if strings.Join(names, ",") != "ada,c,d" {
		t.Fatalf("names = %v", names)
	}
	if c.Raw("now()").SQL != "now()" || Raw("x").String() != "x" {
		t.Fatal("raw")
	}
	c.SetTablePrefix("p_")
	if c.TablePrefix() != "p_" {
		t.Fatal("prefix")
	}
}

func TestCursor(t *testing.T) {
	c := memoryConn(t)
	ctx := context.Background()
	for _, n := range []string{"a", "b", "c"} {
		if err := c.Insert(ctx, "insert into users (name) values (?)", n); err != nil {
			t.Fatal(err)
		}
	}
	var got []string
	for rec, err := range c.Cursor(ctx, "select name from users order by name") {
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, rec.Value("name").(string))
		if len(got) == 2 {
			break
		}
	}
	if strings.Join(got, "") != "ab" {
		t.Fatalf("cursor = %v", got)
	}
	for _, err := range c.Cursor(ctx, "select nope from users") {
		if err == nil {
			t.Fatal("cursor error lost")
		}
	}
	// The early break released the connection.
	if _, err := c.Scalar(ctx, "select count(*) from users"); err != nil {
		t.Fatal(err)
	}
}

func TestQueryErrors(t *testing.T) {
	c := memoryConn(t)
	ctx := context.Background()
	if err := c.Insert(ctx, "insert into users (name) values (?)", "ada"); err != nil {
		t.Fatal(err)
	}
	err := c.Insert(ctx, "insert into users (name) values (?)", "ada")
	var uq *UniqueConstraintViolationError
	if !errors.As(err, &uq) || !IsUniqueConstraintViolation(err) {
		t.Fatalf("unique violation not detected: %v", err)
	}
	if strings.Join(uq.Columns, ",") != "name" {
		t.Fatalf("columns = %v", uq.Columns)
	}
	var qe *QueryError
	if !errors.As(err, &qe) || qe.Connection != "sqlite" || qe.RawSQL() != "insert into users (name) values (ada)" {
		t.Fatalf("query error = %#v", qe)
	}
	if !strings.Contains(err.Error(), "(Connection: sqlite, Database: :memory:, SQL: insert into users (name) values (ada))") {
		t.Fatalf("message = %s", err)
	}
	_, err = c.Select(ctx, "select * from nope")
	if !errors.As(err, &qe) || IsUniqueConstraintViolation(err) || errors.Unwrap(err) == nil {
		t.Fatalf("select error = %v", err)
	}
	if _, err := c.Query(ctx, "select * from nope"); err == nil {
		t.Fatal("query error lost")
	}
	if _, err := c.Update(ctx, "update nope set x = 1"); err == nil {
		t.Fatal("update error lost")
	}
	if err := c.Unprepared(ctx, "bogus"); err == nil {
		t.Fatal("unprepared error lost")
	}
}

func TestPretendLogAndListeners(t *testing.T) {
	c := memoryConn(t)
	ctx := context.Background()
	var before, after atomic.Int32
	var last QueryExecuted
	c.BeforeExecuting(func(context.Context, string, []any, *Connection) { before.Add(1) })
	c.Listen(func(_ context.Context, e QueryExecuted) { after.Add(1); last = e })

	queries, err := c.Pretend(ctx, func(ctx context.Context) error {
		if !c.Pretending(ctx) {
			t.Error("not pretending")
		}
		if err := c.Insert(ctx, "insert into users (name) values (?)", "ghost"); err != nil {
			return err
		}
		if recs, err := c.Select(ctx, "select * from users"); err != nil || len(recs) != 0 {
			t.Errorf("pretend select = %v %v", recs, err)
		}
		for _, err := range c.Cursor(ctx, "select * from users") {
			t.Errorf("pretend cursor yielded (%v)", err)
		}
		if _, err := c.Query(ctx, "select 1"); err == nil {
			t.Error("Query while pretending")
		}
		tctx, err := c.Begin(ctx)
		if err != nil {
			return err
		}
		if _, err := c.Begin(tctx); err != nil {
			return err
		}
		if err := c.Rollback(tctx); err != nil {
			return err
		}
		return c.Commit(tctx)
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(queries) != 3 || queries[0].SQL != "insert into users (name) values (?)" || queries[0].Bindings[0] != "ghost" {
		t.Fatalf("pretended = %+v", queries)
	}
	if n, _ := c.Scalar(ctx, "select count(*) from users"); n != int64(0) {
		t.Fatal("pretend wrote")
	}
	if before.Load() != after.Load() || after.Load() < 4 || last.ConnectionName != "sqlite" || last.Connection != c || last.ReadWrite != "write" {
		t.Fatalf("hooks before=%d after=%d last=%+v", before.Load(), after.Load(), last)
	}
	if last.RawSQL() != "select count(*) from users" {
		t.Fatalf("raw = %s", last.RawSQL())
	}

	c.EnableQueryLog()
	if !c.LoggingQueries() {
		t.Fatal("logging")
	}
	_, _ = c.Select(ctx, "select * from users where id = ?", 1)
	log := c.QueryLog()
	if len(log) != 1 || log[0].Bindings[0] != 1 {
		t.Fatalf("log = %+v", log)
	}
	c.FlushQueryLog()
	c.DisableQueryLog()
	_, _ = c.Select(ctx, "select 1")
	if len(c.QueryLog()) != 0 {
		t.Fatal("log after disable")
	}
}

func TestQueryDurationHandlers(t *testing.T) {
	c := memoryConn(t)
	ctx := context.Background()
	var fired atomic.Int32
	// Windows clocks can report 0 for a fast query, so use a negative
	// threshold to fire on the first query.
	c.WhenQueryingForLongerThan(-time.Nanosecond, func(context.Context, *Connection, QueryExecuted) { fired.Add(1) })
	c.WhenQueryingForLongerThan(time.Hour, func(context.Context, *Connection, QueryExecuted) { t.Error("hour handler fired") })
	for range 3 {
		_, _ = c.Select(ctx, "select 1")
	}
	if fired.Load() != 1 {
		t.Fatalf("fired = %d", fired.Load())
	}
	if c.TotalQueryDuration() < 0 {
		t.Fatal("total duration")
	}
	c.AllowQueryDurationHandlersToRunAgain()
	_, _ = c.Select(ctx, "select 1")
	if fired.Load() != 2 {
		t.Fatalf("fired after rearm = %d", fired.Load())
	}
	c.ResetTotalQueryDuration()
	if c.TotalQueryDuration() != 0 {
		t.Fatal("reset")
	}
}

func sqliteFile(t testing.TB, dir, name string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestReadWriteSplitAndSticky(t *testing.T) {
	dir := t.TempDir()
	w, r := sqliteFile(t, dir, "write.db"), sqliteFile(t, dir, "read.db")
	cfg, err := ParseConnectionConfig("rw", map[string]any{
		"driver": "sqlite", "sticky": true,
		"write": map[string]any{"database": w},
		"read":  []any{map[string]any{"database": r}},
	})
	if err != nil {
		t.Fatal(err)
	}
	c, err := Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Disconnect() }()
	ctx := context.Background()
	reader, _ := c.Reader()
	writer, _ := c.Writer()
	if _, err := writer.Exec("create table t (who text); insert into t values ('writer')"); err != nil {
		t.Fatal(err)
	}
	if _, err := reader.Exec("create table t (who text); insert into t values ('reader')"); err != nil {
		t.Fatal(err)
	}
	var rw string
	c.Listen(func(_ context.Context, e QueryExecuted) { rw = e.ReadWrite })
	who := func(ctx context.Context) any {
		v, err := c.Scalar(ctx, "select who from t")
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if who(ctx) != "reader" || rw != "read" {
		t.Fatal("select must use the read pool")
	}
	if who(c.UseWriteConnectionWhenReading(ctx)) != "writer" {
		t.Fatal("UseWriteConnectionWhenReading")
	}
	sctx := WithStickyScope(ctx)
	if who(sctx) != "reader" {
		t.Fatal("sticky before write")
	}
	if n, _ := c.Update(sctx, "update t set who = 'writer'"); n != 1 || !c.HasModifiedRecords(sctx) {
		t.Fatal("write not recorded")
	}
	if who(sctx) != "writer" {
		t.Fatal("sticky read after write")
	}
	if who(ctx) != "reader" {
		t.Fatal("sticky leaked outside scope")
	}
	c.ForgetRecordModificationState(sctx)
	if who(sctx) != "reader" {
		t.Fatal("forget modification state")
	}
	if c.HasModifiedRecords(ctx) {
		t.Fatal("modified without scope")
	}
	c.RecordsHaveBeenModified(ctx)
	c.ForgetRecordModificationState(ctx)

	// Inside a transaction, reads use the transaction.
	_ = c.Transaction(ctx, func(ctx context.Context) error {
		if who(ctx) != "writer" {
			t.Error("transaction read")
		}
		return nil
	})

	if err := c.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if err := c.Reconnect(ctx); err != nil {
		t.Fatal(err)
	}
	if who(ctx) != "reader" {
		t.Fatal("after reconnect")
	}
}

func TestOpenErrors(t *testing.T) {
	if _, err := Open(ConnectionConfig{Name: "x", Driver: "nope"}); err == nil {
		t.Fatal("unknown driver")
	}
	c, err := Open(ConnectionConfig{Name: "x", Driver: "sqlite", Database: filepath.Join(t.TempDir(), "missing.db")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Select(context.Background(), "select 1"); err == nil {
		t.Fatal("missing database not reported")
	}
	if err := c.Ping(context.Background()); err == nil {
		t.Fatal("ping")
	}
	if _, err := c.Begin(context.Background()); err == nil {
		t.Fatal("begin on missing database")
	}
	dir := t.TempDir()
	c, _ = Open(ConnectionConfig{Name: "x", Driver: "sqlite", Database: sqliteFile(t, dir, "ok.db"),
		Read: []ConnectionConfig{{Driver: "sqlite", Database: filepath.Join(dir, "missing.db")}}})
	if _, err := c.Writer(); err == nil {
		t.Fatal("bad read config not reported")
	}
}

func TestNewConnection(t *testing.T) {
	base := memoryConn(t)
	db, _ := base.Writer()
	c := NewConnection(ConnectionConfig{Name: "wrapped", Driver: "sqlite"}, db, nil)
	if v, err := c.Scalar(context.Background(), "select 1"); err != nil || v != int64(1) {
		t.Fatalf("wrapped = %v %v", v, err)
	}
	if err := c.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Select(context.Background(), "select 1"); err == nil {
		t.Fatal("reconnect of NewConnection")
	}
}

func TestBindingString(t *testing.T) {
	got := substituteBindings("a ? b ? c ? d ?", []any{nil, []byte("x"), Raw("now()"), 4.5})
	if got != "a null b x c now() d 4.5" {
		t.Fatalf("got %s", got)
	}
	if substituteBindings("a ? ?", []any{1}) != "a 1 ?" {
		t.Fatal("fewer bindings")
	}
	if bindingString(valuer{}) != "v" || bindingString(valuer{err: errors.New("x")}) != "?" {
		t.Fatal("valuer")
	}
	// A nil pointer to a value-receiver Valuer is NULL, as database/sql
	// binds it, not a panic.
	if bindingString((*valuer)(nil)) != "null" {
		t.Fatal("nil valuer pointer")
	}
}

type valuer struct{ err error }

func (v valuer) Value() (driver.Value, error) { return "v", v.err }

// With redact_bindings on, a query error's message shows the placeholders,
// not the values; the error still carries them.
func TestQueryErrorRedactsBindings(t *testing.T) {
	cfg, err := ParseConnectionConfig("sqlite", map[string]any{"driver": "sqlite", "database": ":memory:", "redact_bindings": true})
	if err != nil {
		t.Fatal(err)
	}
	c, err := Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Disconnect() })
	_, err = c.Select(context.Background(), "select * from sessions where id = ?", "s3cret-session")
	var qe *QueryError
	if !errors.As(err, &qe) || !qe.Redacted || len(qe.Bindings) != 1 {
		t.Fatalf("err = %#v", err)
	}
	if strings.Contains(err.Error(), "s3cret") || !strings.Contains(err.Error(), "SQL: select * from sessions where id = ?)") {
		t.Fatalf("message = %s", err)
	}
}

type bindingStage string

// A query error's message shows a time binding as the database sees it,
// without Go's monotonic clock reading, and a pointer binding as the value
// it points to, a nil pointer as null.
func TestQueryErrorFormatsTimeAndPointerBindings(t *testing.T) {
	c := memoryConn(t)
	at := time.Date(2026, 12, 20, 21, 3, 11, 123000000, time.UTC)
	now := time.Now() // carries a monotonic clock reading
	name, votes, stage := "ann", 3, bindingStage("new")
	var missing *string
	_, err := c.Select(context.Background(), "select * from missing where a = ? and b = ? and c = ? and d = ? and e = ? and f = ? and g = ?",
		at, &name, &votes, &stage, missing, &at, now)
	var qe *QueryError
	if !errors.As(err, &qe) {
		t.Fatalf("err = %#v", err)
	}
	want := "SQL: select * from missing where a = 2026-12-20 21:03:11 and b = ann and c = 3 and d = new and e = null and f = 2026-12-20 21:03:11 and g = " + now.Format("2006-01-02 15:04:05") + ")"
	if !strings.HasSuffix(err.Error(), want) {
		t.Fatalf("message = %s\nwant suffix %s", err, want)
	}
	if strings.Contains(err.Error(), "m=+") || strings.Contains(err.Error(), "0x") {
		t.Fatalf("message = %s", err)
	}
}

// A misspelled double-quoted column is an error, not a string literal
// compared as text, unless the connection asks for SQLite's old reading.
func TestSQLiteDoubleQuotedNames(t *testing.T) {
	ctx := context.Background()
	open := func(extra map[string]any) *Connection {
		raw := map[string]any{"driver": "sqlite", "database": ":memory:"}
		for k, v := range extra {
			raw[k] = v
		}
		cfg, err := ParseConnectionConfig("sqlite", raw)
		if err != nil {
			t.Fatal(err)
		}
		c, err := Open(cfg)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Disconnect() })
		if err := c.Statement(ctx, `create table "users" ("email" text)`); err != nil {
			t.Fatal(err)
		}
		if err := c.Insert(ctx, `insert into "users" ("email") values (?), (?)`, "a@example.com", "b@example.com"); err != nil {
			t.Fatal(err)
		}
		return c
	}
	typo := `select count(*) as n from "users" where "emial" = ?`

	_, _, err := open(nil).SelectOne(ctx, typo, "emial")
	if err == nil || !strings.Contains(err.Error(), "no such column") {
		t.Fatalf("a misspelled column = %v, want no such column", err)
	}

	row, _, err := open(map[string]any{"double_quoted_strings": true}).SelectOne(ctx, typo, "emial")
	if err != nil {
		t.Fatalf("with double_quoted_strings: %v", err)
	}
	if n, _ := row.Get("n"); n != int64(2) {
		t.Errorf("with double_quoted_strings the name compares as text: n = %v, want 2", n)
	}
}
