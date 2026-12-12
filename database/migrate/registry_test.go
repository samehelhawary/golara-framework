package migrate

import (
	"context"
	"strings"
	"testing"
	"testing/fstest"
)

func TestRegistry(t *testing.T) {
	r := NewRegistry()
	r.Register("2020_01_02_000000_b", nil, nil)
	r.Register("2020_01_01_000000_a", nil, nil, WithinTransaction(false), Connection("other"))
	all := r.Migrations()
	eq(t, len(all), 2)
	eq(t, all[0].Name, "2020_01_01_000000_a")
	eq(t, all[0].WithinTransaction, false)
	eq(t, all[0].Connection, "other")
	eq(t, all[1].WithinTransaction, true)
	// Register records the calling file.
	if !strings.HasSuffix(all[0].Path, "registry_test.go") {
		t.Errorf("path = %q", all[0].Path)
	}
	m, ok := r.Get("2020_01_02_000000_b")
	eq(t, ok, true)
	eq(t, m.Name, "2020_01_02_000000_b")
	r.Remove("2020_01_02_000000_b")
	_, ok = r.Get("2020_01_02_000000_b")
	eq(t, ok, false)

	r.Add(&Migration{Name: "2020_01_03_000000_c"})
	eq(t, len(r.Migrations()), 2)

	assertPanics(t, func() { r.Register("2020_01_01_000000_a", nil, nil) })
	assertPanics(t, func() { r.Register("", nil, nil) })
}

func assertPanics(t *testing.T, fn func()) {
	t.Helper()
	defer func() {
		if recover() == nil {
			t.Error("expected a panic")
		}
	}()
	fn()
}

func TestMatchesPath(t *testing.T) {
	m := &Migration{Name: "2020_01_01_000000_create_users_table", Path: "/home/app/database/migrations/2020_01_01_000000_create_users_table.go"}
	for p, want := range map[string]bool{
		"database/migrations":           true,
		"database/migrations/":          true,
		"/home/app/database/migrations": true,
		"/other/database/migrations":    false,
		"migrations":                    true,
		"database":                      false,
		"database/migrations/2020_01_01_000000_create_users_table.php": true,
		"2020_01_01_000000_create_users_table":                         true,
		"database/migrations/2020_01_01_000000_create_users_table.go":  true,
		"database/migrations/legacy":                                   false,
		"":                                                             false,
		".":                                                            false,
	} {
		if got := m.MatchesPath(p); got != want {
			t.Errorf("MatchesPath(%q) = %v, want %v", p, got, want)
		}
	}
	noPath := &Migration{Name: "x"}
	eq(t, noPath.MatchesPath("database/migrations"), false)
	eq(t, noPath.MatchesPath("x.sql"), true)
}

func TestName(t *testing.T) {
	for in, want := range map[string]string{
		"database/migrations/2014_10_12_000000_create_users_table.php": "2014_10_12_000000_create_users_table",
		"2014_10_12_000000_x.go":         "2014_10_12_000000_x",
		"sql/2014_10_12_000000_x.up.sql": "2014_10_12_000000_x",
		"2014_10_12_000000_x.down.sql":   "2014_10_12_000000_x",
		"2014_10_12_000000_x.sql":        "2014_10_12_000000_x",
		"plain":                          "plain",
	} {
		eq(t, Name(in), want)
	}
}

func TestSelect(t *testing.T) {
	r := addFlights(usersRegistry())
	eq(t, len(r.Select()), 3)
	sel := r.Select("migrations/two")
	eq(t, len(sel), 1)
	eq(t, sel[0].Name, "2016_01_01_200000_create_flights_table")
	eq(t, len(r.Select("2016_01_01_000000_create_users_table", "migrations/two")), 2)
	eq(t, len(r.Select("nothing")), 0)
}

func TestSQLMigrationsFromFS(t *testing.T) {
	fsys := fstest.MapFS{
		"sql/2020_01_01_000000_create_items.up.sql":   {Data: []byte("create table items (id integer primary key, name text);\ninsert into items (name) values ('a');")},
		"sql/2020_01_01_000000_create_items.down.sql": {Data: []byte("drop table items;")},
		"sql/2020_01_02_000000_noop.up.sql":           {Data: []byte("  ")},
		"sql/README.md":                               {Data: []byte("ignored")},
		"sql/nested/x.up.sql":                         {Data: []byte("bad")},
	}
	r := NewRegistry()
	mustNil(t, r.FS(fsys, "sql"))
	all := r.Migrations()
	eq(t, len(all), 2)
	eq(t, all[0].Path, "sql/2020_01_01_000000_create_items.up.sql")
	eq(t, all[1].Up == nil, true)
	eq(t, all[1].Down == nil, true)

	m, db, _ := newMigrator(t, r)
	ctx := context.Background()
	_, err := m.Run(ctx, RunOptions{Paths: []string{"sql"}})
	mustNil(t, err)
	conn, _ := db.Connection()
	v, err := conn.Scalar(ctx, "select count(*) from items")
	mustNil(t, err)
	eq(t, toInt(v), 1)
	_, err = m.Reset(ctx, ResetOptions{})
	mustNil(t, err)
	eq(t, hasTable(t, schemaOf(t, db), "items"), false)

	// Pretend shows the SQL.
	out := &recorder{}
	m.SetOutput(out)
	_, err = m.Run(ctx, RunOptions{Pretend: true})
	mustNil(t, err)
	if !strings.Contains(out.String(), "bullet: create table items") {
		t.Errorf("pretend output: %s", out)
	}
}

func TestSQLMigrationsFSErrors(t *testing.T) {
	r := NewRegistry()
	if err := r.FS(fstest.MapFS{}, "missing"); err == nil {
		t.Error("missing directory accepted")
	}
	err := r.FS(fstest.MapFS{"d/2020_x.down.sql": {Data: []byte("x")}}, "d")
	if err == nil || !strings.Contains(err.Error(), "no 2020_x.up.sql") {
		t.Errorf("down without up: %v", err)
	}
	r.Register("2020_y", nil, nil)
	if err := r.FS(fstest.MapFS{"d/2020_y.up.sql": {Data: []byte("x")}}, "d"); err == nil {
		t.Error("duplicate accepted")
	}
}

func TestRegisterSQLAndDefault(t *testing.T) {
	r := NewRegistry()
	r.RegisterSQL("2020_01_01_000000_t", "create table t (id integer)", "drop table t", Path("custom/path.sql"))
	m, _ := r.Get("2020_01_01_000000_t")
	eq(t, m.Path, "custom/path.sql")
	eq(t, m.Up != nil && m.Down != nil, true)

	// The package functions use Default.
	Register("1999_01_01_000000_default_go", nil, nil)
	RegisterSQL("1999_01_01_000001_default_sql", "select 1", "")
	mustNil(t, FS(fstest.MapFS{"x/1999_01_01_000002_default_fs.up.sql": {Data: []byte("select 1")}}, "x"))
	t.Cleanup(func() {
		Default().Remove("1999_01_01_000000_default_go")
		Default().Remove("1999_01_01_000001_default_sql")
		Default().Remove("1999_01_01_000002_default_fs")
	})
	for _, n := range []string{"1999_01_01_000000_default_go", "1999_01_01_000001_default_sql", "1999_01_01_000002_default_fs"} {
		if _, ok := Default().Get(n); !ok {
			t.Errorf("%s not in Default", n)
		}
	}
	d, _ := Default().Get("1999_01_01_000001_default_sql")
	eq(t, d.Down == nil, true)
}
