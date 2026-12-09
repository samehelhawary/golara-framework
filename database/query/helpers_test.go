package query

import (
	"context"
	"database/sql"
	"iter"
	"reflect"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/database"
)

// call is one statement a fakeConn received.
type call struct {
	method   string
	sql      string
	bindings []any
	write    bool
}

// fakeConn records statements and returns canned results.
type fakeConn struct {
	prefix, db, driver string
	calls              []call
	selectFn           func(sql string, bindings []any) []database.Record
	affected           int64
	lastID             int64
	modified           int
	err                error
}

func newFake(prefix string) *fakeConn {
	return &fakeConn{prefix: prefix, db: "database", driver: "fake"}
}

func (f *fakeConn) Name() string         { return "fake" }
func (f *fakeConn) DriverName() string   { return f.driver }
func (f *fakeConn) DatabaseName() string { return f.db }
func (f *fakeConn) TablePrefix() string  { return f.prefix }

func (f *fakeConn) record(method, q string, b []any, write bool) {
	f.calls = append(f.calls, call{method: method, sql: q, bindings: b, write: write})
}

func (f *fakeConn) results(q string, b []any) []database.Record {
	if f.selectFn == nil {
		return nil
	}
	return f.selectFn(q, b)
}

func (f *fakeConn) Select(_ context.Context, q string, b ...any) ([]database.Record, error) {
	f.record("select", q, b, false)
	return f.results(q, b), f.err
}

func (f *fakeConn) SelectFromWriteConnection(_ context.Context, q string, b ...any) ([]database.Record, error) {
	f.record("select", q, b, true)
	return f.results(q, b), f.err
}

func (f *fakeConn) Cursor(_ context.Context, q string, b ...any) iter.Seq2[database.Record, error] {
	f.record("cursor", q, b, false)
	return func(yield func(database.Record, error) bool) {
		for _, r := range f.results(q, b) {
			if !yield(r, nil) {
				return
			}
		}
	}
}

type fakeResult struct{ id, n int64 }

func (r fakeResult) LastInsertId() (int64, error) { return r.id, nil }
func (r fakeResult) RowsAffected() (int64, error) { return r.n, nil }

func (f *fakeConn) Exec(_ context.Context, q string, b ...any) (sql.Result, error) {
	f.record("exec", q, b, true)
	return fakeResult{f.lastID, f.affected}, f.err
}

func (f *fakeConn) Insert(_ context.Context, q string, b ...any) error {
	f.record("insert", q, b, true)
	return f.err
}

func (f *fakeConn) Update(_ context.Context, q string, b ...any) (int64, error) {
	f.record("update", q, b, true)
	return f.affected, f.err
}

func (f *fakeConn) Delete(_ context.Context, q string, b ...any) (int64, error) {
	f.record("delete", q, b, true)
	return f.affected, f.err
}

func (f *fakeConn) Statement(_ context.Context, q string, b ...any) error {
	f.record("statement", q, b, true)
	return f.err
}

func (f *fakeConn) AffectingStatement(_ context.Context, q string, b ...any) (int64, error) {
	f.record("affectingStatement", q, b, true)
	return f.affected, f.err
}

func (f *fakeConn) RecordsHaveBeenModified(context.Context) { f.modified++ }

func (f *fakeConn) UseWriteConnectionWhenReading(ctx context.Context) context.Context { return ctx }

// last returns the last call.
func (f *fakeConn) last(t *testing.T) call {
	t.Helper()
	if len(f.calls) == 0 {
		t.Fatal("no statement was run")
	}
	return f.calls[len(f.calls)-1]
}

func optPrefix(p []string) string {
	if len(p) > 0 {
		return p[0]
	}
	return ""
}

// base returns a builder with the base grammar (the source tests'
// getBuilder).
func base(prefix ...string) *Builder {
	return NewBuilder(newFake(optPrefix(prefix)), BaseGrammar{}, BaseProcessor{})
}

// pg returns a builder with the Postgres grammar (getPostgresBuilder).
func pg(prefix ...string) *Builder {
	return NewBuilder(newFake(optPrefix(prefix)), PostgresGrammar{}, BaseProcessor{})
}

// pgProc returns a Postgres builder with the Postgres processor.
func pgProc() *Builder {
	return NewBuilder(newFake(""), PostgresGrammar{}, PostgresProcessor{})
}

func fake(b *Builder) *fakeConn { return b.conn.(*fakeConn) }

// eq asserts the compiled select and, when given, the bindings.
func eq(t *testing.T, b *Builder, want string, bindings ...any) {
	t.Helper()
	got, err := b.ToSQL()
	if err != nil {
		t.Fatalf("ToSQL: %v", err)
	}
	if got != want {
		t.Fatalf("sql\n got: %s\nwant: %s", got, want)
	}
	if bindings != nil {
		binds(t, b, bindings...)
	}
}

// binds asserts the bindings (pass none for "no bindings").
func binds(t *testing.T, b *Builder, want ...any) {
	t.Helper()
	got := b.Bindings()
	if want == nil {
		want = []any{}
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("bindings\n got: %#v\nwant: %#v", got, want)
	}
}

func eqNoBind(t *testing.T, b *Builder, want string) {
	t.Helper()
	eq(t, b, want)
	binds(t, b)
}

// sqlErr asserts that ToSQL fails with a message containing want.
func sqlErr(t *testing.T, b *Builder, want string) {
	t.Helper()
	_, err := b.ToSQL()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("ToSQL error = %v, want containing %q", err, want)
	}
}

// eqCall asserts a statement's SQL and bindings.
func eqCall(t *testing.T, c call, wantSQL string, want ...any) {
	t.Helper()
	if c.sql != wantSQL {
		t.Fatalf("sql\n got: %s\nwant: %s", c.sql, wantSQL)
	}
	if want == nil {
		want = []any{}
	}
	got := c.bindings
	if got == nil {
		got = []any{}
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("bindings\n got: %#v\nwant: %#v", got, want)
	}
}

func rec(kv ...any) database.Record {
	cols := make([]string, 0, len(kv)/2)
	vals := make([]any, 0, len(kv)/2)
	for i := 0; i+1 < len(kv); i += 2 {
		cols = append(cols, kv[i].(string))
		vals = append(vals, kv[i+1])
	}
	return database.NewRecord(cols, vals)
}

var bg = context.Background()
