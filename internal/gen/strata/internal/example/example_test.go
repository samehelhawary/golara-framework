package example

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/samehelhawary/golara-framework/database/strata"
	gen "github.com/samehelhawary/golara-framework/internal/gen/strata"
)

func TestGeneratedIsCurrent(t *testing.T) {
	src, _, err := gen.Render(".", gen.DefaultOutput)
	if err != nil {
		t.Fatal(err)
	}
	have, err := os.ReadFile(gen.DefaultOutput)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(bytes.ReplaceAll(have, []byte("\r\n"), []byte("\n")), src) {
		t.Error("zz_generated_models.go is stale: run go generate")
	}
}

func TestRegisteredMeta(t *testing.T) {
	m, err := strata.MetaOf[*User]()
	if err != nil {
		t.Fatal(err)
	}
	if m.Name != "User" || m.Table != "users" || m.PrimaryKey != "id" || !m.Incrementing || !m.Timestamps || !m.Track ||
		len(m.Columns) != 18 || m.Columns[0] != UserCols.ID || m.Columns[6] != "is_admin" {
		t.Errorf("meta = %+v", m)
	}
	p, err := strata.MetaOf[*Post]()
	if err != nil || p.Table != "blog_posts" || p.Connection != "blog" || p.KeyType != "string" || p.Incrementing || p.Track || p.UpdatedAt != "" {
		t.Errorf("post meta = %+v, %v", p, err)
	}
	if _, err := strata.MetaOf[NotAModel](); err == nil {
		t.Error("NotAModel is registered")
	}
	var u User
	if m.State(&u) != u.StrataState() {
		t.Error("State does not return the embedded state")
	}
	if m.Ptr(&u, 99) != nil || m.Value(&u, 99) != nil {
		t.Error("out-of-range column")
	}
}

func openDB(t testing.TB) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// scanAll scans every row of query into a T through the generated Meta.
func scanAll[T any](t testing.TB, db *sql.DB, query string) []T {
	t.Helper()
	meta, err := strata.MetaOf[T]()
	if err != nil {
		t.Fatal(err)
	}
	rows, err := db.QueryContext(context.Background(), query)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	cols, _ := rows.Columns()
	idx := make([]int, len(cols))
	for i, c := range cols {
		idx[i] = -1
		for j, mc := range meta.Columns {
			if mc == c {
				idx[i] = j
			}
		}
	}
	var out []T
	dest := make([]any, len(cols))
	for rows.Next() {
		v := meta.New()
		for i, j := range idx {
			dest[i] = meta.Ptr(v, j)
		}
		if err := rows.Scan(dest...); err != nil {
			t.Fatal(err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestScanNullsAndValues(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `create table users (id integer, created_at datetime, updated_at text, name text, email text,
		bio text, is_admin integer, age integer, score real, small integer, count integer, meta blob, born datetime, seen datetime, role text,
		level text, status integer, tags blob)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `insert into users (id) values (1)`); err != nil {
		t.Fatal(err)
	}
	born := time.Date(1990, 5, 1, 0, 0, 0, 0, time.UTC)
	meta, _ := strata.MetaOf[*User]()
	bio := "hello"
	full := User{Name: "Taylor", Email: "t@example.com", Bio: &bio, Admin: true, Age: 40, Score: 9.5, Small: -3, Count: 7,
		Meta: []byte{1, 2}, Born: born, Seen: &born, Role: "admin", Level: "high", Status: 3, Tags: Tags("ab")}
	full.ID = 2
	full.CreatedAt = born
	args := make([]any, len(meta.Columns))
	for i := range meta.Columns {
		args[i] = meta.Value(&full, i)
	}
	if _, err := db.ExecContext(ctx, `insert into users values (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, args...); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `update users set updated_at = '2024-01-02 03:04:05' where id = 2`); err != nil {
		t.Fatal(err)
	}
	users := scanAll[*User](t, db, "select * from users order by id")
	if len(users) != 2 {
		t.Fatalf("rows = %d", len(users))
	}
	if z := users[0]; z.ID != 1 || z.Name != "" || z.Bio != nil || z.Admin || z.Age != 0 || z.Score != 0 || z.Meta != nil ||
		!z.Born.IsZero() || z.Seen != nil || z.Role != "" || z.Level != "" || z.Status != -1 || z.Tags != nil || !z.CreatedAt.IsZero() {
		t.Errorf("NULL row = %+v", z)
	}
	g := users[1]
	if g.Name != "Taylor" || g.Bio == nil || *g.Bio != "hello" || !g.Admin || g.Age != 40 || g.Score != 9.5 || g.Small != -3 ||
		g.Count != 7 || !bytes.Equal(g.Meta, []byte{1, 2}) || !g.Born.Equal(born) || g.Role != "admin" || g.Level != "high" ||
		g.Status != 3 || string(g.Tags) != "ab" ||
		!g.UpdatedAt.Equal(time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)) {
		t.Errorf("row = %+v", g)
	}
	// An out-of-range value is an error, not a silent truncation.
	if _, err := db.ExecContext(ctx, `update users set small = 300 where id = 2`); err != nil {
		t.Fatal(err)
	}
	rows, _ := db.QueryContext(ctx, "select small from users where id = 2")
	defer rows.Close()
	rows.Next()
	var u User
	if err := rows.Scan(meta.Ptr(&u, 9)); err == nil {
		t.Errorf("300 scanned into int8 = %d", u.Small)
	}
}

// TestAdapters drives every adapter through the driver value types the
// supported databases return (MySQL's text protocol returns []byte).
func TestAdapters(t *testing.T) {
	meta, _ := strata.MetaOf[*User]()
	type scanner interface{ Scan(any) error }
	var u User
	cases := []struct {
		col  int
		in   any
		ok   bool
		test func() bool
	}{
		{3, []byte("bytes"), true, func() bool { return u.Name == "bytes" }},
		{3, int64(5), true, func() bool { return u.Name == "5" }},
		{6, []byte("1"), true, func() bool { return u.Admin }},
		{6, false, true, func() bool { return !u.Admin }},
		{6, "true", true, func() bool { return u.Admin }},
		{6, []byte("x"), false, nil},
		{7, []byte("42"), true, func() bool { return u.Age == 42 }},
		{7, "43", true, func() bool { return u.Age == 43 }},
		{7, []byte("x"), false, nil},
		{8, []byte("1.5"), true, func() bool { return u.Score == 1.5 }},
		{8, int64(2), true, func() bool { return u.Score == 2 }},
		{8, "2.5", true, func() bool { return u.Score == 2.5 }},
		{8, nil, true, func() bool { return u.Score == 0 }},
		{9, []byte("-8"), true, func() bool { return u.Small == -8 }},
		{9, []byte("999"), false, nil},
		{10, []byte("9"), true, func() bool { return u.Count == 9 }},
		{10, int64(-1), false, nil},
		{10, "10", true, func() bool { return u.Count == 10 }},
		{10, nil, true, func() bool { return u.Count == 0 }},
		{0, []byte("12"), true, func() bool { return u.ID == 12 }},
		{0, "13", true, func() bool { return u.ID == 13 }},
		{12, []byte("2024-02-03"), true, func() bool { return u.Born.Equal(time.Date(2024, 2, 3, 0, 0, 0, 0, time.UTC)) }},
		{12, "2024-02-03T04:05:06Z", true, func() bool { return u.Born.Equal(time.Date(2024, 2, 3, 4, 5, 6, 0, time.UTC)) }},
		{12, "not a date", false, nil},
		{12, int64(1), false, nil},
		{12, nil, true, func() bool { return u.Born.IsZero() }},
		{6, nil, true, func() bool { return !u.Admin }},
		{3, nil, true, func() bool { return u.Name == "" }},
		{7, nil, true, func() bool { return u.Age == 0 }},
		{9, nil, true, func() bool { return u.Small == 0 }},
		{0, nil, true, func() bool { return u.ID == 0 }},
		{17, "xy", true, func() bool { return string(u.Tags) == "xy" }},
		{17, nil, true, func() bool { return u.Tags == nil }},
		{17, int64(3), true, func() bool { return string(u.Tags) == "3" }},
		{17, []byte{}, true, func() bool { return u.Tags != nil && len(u.Tags) == 0 }},
	}
	for i, c := range cases {
		err := meta.Ptr(&u, c.col).(scanner).Scan(c.in)
		if (err == nil) != c.ok {
			t.Errorf("case %d (%v): err = %v", i, c.in, err)
			continue
		}
		if c.ok && !c.test() {
			t.Errorf("case %d (%v): wrong value %+v", i, c.in, u)
		}
	}
}

// Scanned bytes are copied: the driver may reuse its buffer, and the
// field must not alias another value's data.
func TestBytesAreCopied(t *testing.T) {
	meta, _ := strata.MetaOf[*User]()
	var u User
	shared := []byte("abc")
	u.Tags = shared
	buf := []byte("xyz")
	if err := meta.Ptr(&u, 17).(interface{ Scan(any) error }).Scan(buf); err != nil {
		t.Fatal(err)
	}
	buf[0] = 'Q'
	if string(u.Tags) != "xyz" || string(shared) != "abc" {
		t.Errorf("tags = %q, shared = %q", u.Tags, shared)
	}
}

func BenchmarkPtr(b *testing.B) {
	meta, _ := strata.MetaOf[*User]()
	var u User
	b.ReportAllocs()
	for b.Loop() {
		for i := range len(meta.Columns) {
			_ = meta.Ptr(&u, i)
		}
	}
}

func BenchmarkScanAdapters(b *testing.B) {
	meta, _ := strata.MetaOf[*User]()
	var u User
	name, age, id := meta.Ptr(&u, 3).(interface{ Scan(any) error }), meta.Ptr(&u, 7).(interface{ Scan(any) error }), meta.Ptr(&u, 0).(interface{ Scan(any) error })
	b.ReportAllocs()
	for b.Loop() {
		_ = name.Scan("Taylor")
		_ = age.Scan(int64(40))
		_ = id.Scan(nil)
	}
}

func TestPtrDoesNotAllocate(t *testing.T) {
	meta, _ := strata.MetaOf[*User]()
	var u User
	allocs := testing.AllocsPerRun(100, func() {
		for i := range len(meta.Columns) {
			_ = meta.Ptr(&u, i)
		}
	})
	if allocs != 0 {
		t.Errorf("Ptr allocates %v times per row", allocs)
	}
}
