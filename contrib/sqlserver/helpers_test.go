package sqlserver

import (
	"context"
	"database/sql"
	"iter"
	"slices"
	"testing"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
)

var bg = context.Background()

// call is one statement the fake connection received.
type call struct {
	method   string
	sql      string
	bindings []any
	write    bool
}

// fakeConn records statements and returns canned results.
type fakeConn struct {
	prefix     string
	calls      []call
	records    []database.Record
	affected   int64
	modified   int
	pretending bool
	err        error
}

var _ query.Conn = (*fakeConn)(nil)

func (f *fakeConn) Name() string         { return "fake" }
func (f *fakeConn) DriverName() string   { return DriverName }
func (f *fakeConn) DatabaseName() string { return "database" }
func (f *fakeConn) TablePrefix() string  { return f.prefix }

func (f *fakeConn) record(method, q string, b []any, write bool) {
	f.calls = append(f.calls, call{method: method, sql: q, bindings: b, write: write})
}

func (f *fakeConn) Select(_ context.Context, q string, b ...any) ([]database.Record, error) {
	f.record("select", q, b, false)
	return f.records, f.err
}

func (f *fakeConn) SelectFromWriteConnection(_ context.Context, q string, b ...any) ([]database.Record, error) {
	f.record("select", q, b, true)
	return f.records, f.err
}

func (f *fakeConn) Cursor(_ context.Context, q string, b ...any) iter.Seq2[database.Record, error] {
	f.record("cursor", q, b, false)
	return func(yield func(database.Record, error) bool) {
		for _, r := range f.records {
			if !yield(r, nil) {
				return
			}
		}
	}
}

func (f *fakeConn) Exec(_ context.Context, q string, b ...any) (sql.Result, error) {
	f.record("exec", q, b, true)
	return nil, f.err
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

func (f *fakeConn) Pretending(context.Context) bool { return f.pretending }

func (f *fakeConn) last(t *testing.T) call {
	t.Helper()
	if len(f.calls) == 0 {
		t.Fatal("no statement was run")
	}
	return f.calls[len(f.calls)-1]
}

// ss returns a SQL Server builder on a fake connection, like the source's
// getSqlServerBuilder.
func ss() *query.Builder { return ssConn(&fakeConn{}) }

func ssConn(f *fakeConn) *query.Builder { return query.NewBuilder(f, Grammar{}, Processor{}) }

func fake(b *query.Builder) *fakeConn { return b.Connection().(*fakeConn) }

func rec(pairs ...any) database.Record {
	var cols []string
	var vals []any
	for i := 0; i < len(pairs); i += 2 {
		cols = append(cols, pairs[i].(string))
		vals = append(vals, pairs[i+1])
	}
	return database.NewRecord(cols, vals)
}

// eq asserts the SQL and bindings of a select.
func eq(t *testing.T, b *query.Builder, want string, bindings ...any) {
	t.Helper()
	got, err := b.ToSQL()
	if err != nil {
		t.Fatalf("ToSQL: %v", err)
	}
	if got != want {
		t.Errorf("sql\n got: %s\nwant: %s", got, want)
	}
	if bindings == nil {
		bindings = []any{}
	}
	if gb := b.Bindings(); !equalAny(gb, bindings) {
		t.Errorf("bindings = %#v, want %#v", gb, bindings)
	}
}

// eqSQL asserts the SQL only.
func eqSQL(t *testing.T, b *query.Builder, want string) {
	t.Helper()
	got, err := b.ToSQL()
	if err != nil {
		t.Fatalf("ToSQL: %v", err)
	}
	if got != want {
		t.Errorf("sql\n got: %s\nwant: %s", got, want)
	}
}

// eqCall asserts the statement and bindings a connection received.
func eqCall(t *testing.T, c call, want string, bindings ...any) {
	t.Helper()
	if c.sql != want {
		t.Errorf("sql\n got: %s\nwant: %s", c.sql, want)
	}
	if bindings == nil {
		bindings = []any{}
	}
	got := c.bindings
	if got == nil {
		got = []any{}
	}
	if !equalAny(got, bindings) {
		t.Errorf("bindings = %#v, want %#v", got, bindings)
	}
}

func equalAny(a, b []any) bool {
	return slices.EqualFunc(a, b, func(x, y any) bool { return x == y })
}
