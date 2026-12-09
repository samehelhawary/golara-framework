package schema

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/samehelhawary/golara-framework/database"
)

// liteGrammar compiles DDL as Postgres does but answers the inspection
// queries from SQLite's catalog, so the builder runs against an in-memory
// database.
type liteGrammar struct {
	PostgresGrammar
	tableExists bool
}

func (g liteGrammar) CompileTableExists(_ *Compiler, _, table string) string {
	if !g.tableExists {
		return ""
	}
	return "select exists (select 1 from sqlite_master where type = 'table' and name = " + QuoteString(table) + ")"
}

func (liteGrammar) CompileSchemas(*Compiler) string {
	return `select 'main' as name, 1 as "default"`
}

func (liteGrammar) CompileTables(_ *Compiler, schemas []string) string {
	return "select name, 'main' as schema from sqlite_master where type = 'table' and name not like 'sqlite_%' and 'main' in (" +
		QuoteStrings(append([]string{"main"}, schemas...)) + ") order by name"
}

func (liteGrammar) CompileViews(*Compiler, []string) string {
	return "select name, 'main' as schema, sql as definition from sqlite_master where type = 'view' order by name"
}

func (liteGrammar) CompileTypes(*Compiler, []string) string {
	return "select 'mood' as name, 'main' as schema, 'e' as type, 'E' as category, 0 as implicit " +
		"union all select 'posint', 'main', 'domain', 'N', 0 " +
		"union all select '_mood', 'main', 'b', 'A', 1"
}

func (liteGrammar) CompileColumns(_ *Compiler, _, table string) string {
	return "select name, lower(type) as type_name, lower(type) as type, not \"notnull\" as nullable from pragma_table_info(" + QuoteString(table) + ") order by cid"
}

func (liteGrammar) CompileIndexes(_ *Compiler, _, table string) string {
	return "select il.name as name, group_concat(ii.name, ',') as columns, 'btree' as type, il.\"unique\" as \"unique\", il.origin = 'pk' as \"primary\" " +
		"from pragma_index_list(" + QuoteString(table) + ") il, pragma_index_info(il.name) ii group by il.name order by il.name"
}

func (liteGrammar) CompileForeignKeys(_ *Compiler, _, table string) string {
	return "select 'fk_' || id as name, group_concat(\"from\", ',') as columns, \"table\" as foreign_table, group_concat(\"to\", ',') as foreign_columns, on_update, on_delete " +
		"from pragma_foreign_key_list(" + QuoteString(table) + ") group by id"
}

func (liteGrammar) CompileEnableForeignKeyConstraints(*Compiler) string {
	return "PRAGMA foreign_keys = ON"
}

func (liteGrammar) CompileDisableForeignKeyConstraints(*Compiler) string {
	return "PRAGMA foreign_keys = OFF"
}

// liteConn opens an in-memory SQLite connection.
func liteConn(t *testing.T, options map[string]any) *database.Connection {
	t.Helper()
	cfg, err := database.ParseConnectionConfig("lite", map[string]any{"driver": "sqlite", "database": ":memory:", "foreign_key_constraints": true})
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range options {
		cfg.Options[k] = v
	}
	if p, ok := options["prefix"].(string); ok {
		cfg.Prefix = p
	}
	c, err := database.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Disconnect() })
	return c
}

func liteSchema(t *testing.T, g liteGrammar, d Dialect, options map[string]any) *Builder {
	t.Helper()
	b := New(liteConn(t, options), g, d, nil)
	b.SetServerVersion("17.0")
	return b
}

func usersTable(t *testing.T, b *Builder) {
	t.Helper()
	ctx := context.Background()
	if err := b.Create(ctx, "users", func(t *Blueprint) {
		t.Increments("id")
		t.String("email")
		t.String("name").Nullable()
		t.Index("name")
	}); err != nil {
		t.Fatal(err)
	}
	if err := b.Connection().Statement(ctx, `create table "posts" ("id" integer, "user_id" integer references "users" ("id") on delete cascade)`); err != nil {
		t.Fatal(err)
	}
}

// Source: DatabaseSchemaBuilderTest::testHasTableCorrectlyCallsGrammar,
// DatabasePostgresSchemaBuilderTest::testHasTable (both paths: a direct
// query and the table listing).
func TestBuilderHasTable(t *testing.T) {
	ctx := context.Background()
	for _, direct := range []bool{true, false} {
		b := liteSchema(t, liteGrammar{tableExists: direct}, PostgresDialect{}, nil)
		usersTable(t, b)
		for table, want := range map[string]bool{"users": true, "USERS": !direct, "public.users": true, "missing": false} {
			got, err := b.HasTable(ctx, table)
			if err != nil || got != want {
				t.Errorf("direct=%v HasTable(%q) = %v, %v", direct, table, got, err)
			}
		}
		if _, err := b.HasTable(ctx, "a.b.c"); err == nil {
			t.Error("three-part reference accepted")
		}
	}
}

// Source: DatabaseSchemaBuilderTest::testTableHasColumns,
// testGetColumnTypeAddsPrefix, DatabasePostgresSchemaBuilderTest::testGetColumnListing.
func TestBuilderColumns(t *testing.T) {
	ctx := context.Background()
	b := liteSchema(t, liteGrammar{}, nil, map[string]any{"prefix": "p_"})
	if err := b.Create(ctx, "users", func(t *Blueprint) {
		t.Integer("id")
		t.String("email")
	}); err != nil {
		t.Fatal(err)
	}
	if ok, _ := b.HasTable(ctx, "users"); !ok {
		t.Error("prefixed table not found")
	}
	listing, err := b.GetColumnListing(ctx, "users")
	if err != nil || !slices.Equal(listing, []string{"id", "email"}) {
		t.Errorf("listing = %v, %v", listing, err)
	}
	if ok, _ := b.HasColumns(ctx, "users", "ID", "Email"); !ok {
		t.Error("HasColumns")
	}
	if ok, _ := b.HasColumns(ctx, "users", "id", "missing"); ok {
		t.Error("HasColumns missing")
	}
	if ok, _ := b.HasColumn(ctx, "users", "email"); !ok {
		t.Error("HasColumn")
	}
	if typ, err := b.GetColumnType(ctx, "users", "email"); err != nil || typ != "varchar(255)" {
		t.Errorf("type = %q, %v", typ, err)
	}
	if typ, _ := b.GetColumnType(ctx, "users", "email", true); typ != "varchar(255)" {
		t.Errorf("full type = %q", typ)
	}
	if _, err := b.GetColumnType(ctx, "users", "nope"); err == nil {
		t.Error("missing column has a type")
	}
	if _, err := b.GetColumns(ctx, "a.b.c"); err == nil {
		t.Error("three-part reference")
	}

	// WhenTable(Doesnt)HaveColumn alter only when the condition holds.
	if err := b.WhenTableHasColumn(ctx, "users", "email", func(t *Blueprint) { t.String("a").Nullable() }); err != nil {
		t.Fatal(err)
	}
	if err := b.WhenTableHasColumn(ctx, "users", "missing", func(t *Blueprint) { t.String("b").Nullable() }); err != nil {
		t.Fatal(err)
	}
	if err := b.WhenTableDoesntHaveColumn(ctx, "users", "c", func(t *Blueprint) { t.String("c").Nullable() }); err != nil {
		t.Fatal(err)
	}
	if err := b.DropColumns(ctx, "users", "c"); err != nil {
		t.Fatal(err)
	}
	listing, _ = b.GetColumnListing(ctx, "users")
	if !slices.Equal(listing, []string{"id", "email", "a"}) {
		t.Errorf("listing = %v", listing)
	}
	if err := b.WhenTableHasColumn(ctx, "missing_table", "x", nil); err != nil {
		t.Fatal(err)
	}
}

func TestBuilderIndexesAndForeignKeys(t *testing.T) {
	ctx := context.Background()
	b := liteSchema(t, liteGrammar{}, nil, nil)
	usersTable(t, b)
	names, err := b.GetIndexListing(ctx, "users")
	if err != nil || !slices.Contains(names, "users_name_index") {
		t.Fatalf("indexes = %v, %v", names, err)
	}
	for _, tc := range []struct {
		index any
		typ   []string
		want  bool
	}{
		{"users_name_index", nil, true},
		{"USERS_NAME_INDEX", nil, true},
		{[]string{"name"}, nil, true},
		{[]string{"name"}, []string{"btree"}, true},
		{[]string{"name"}, []string{"unique"}, false},
		{[]string{"name"}, []string{"primary"}, false},
		{[]string{"email"}, nil, false},
		{42, nil, false},
	} {
		if got, err := b.HasIndex(ctx, "users", tc.index, tc.typ...); err != nil || got != tc.want {
			t.Errorf("HasIndex(%v, %v) = %v, %v", tc.index, tc.typ, got, err)
		}
	}
	ran := 0
	if err := b.WhenTableHasIndex(ctx, "users", []string{"name"}, func(*Blueprint) { ran++ }); err != nil {
		t.Fatal(err)
	}
	if err := b.WhenTableDoesntHaveIndex(ctx, "users", []string{"name"}, func(*Blueprint) { ran += 10 }); err != nil {
		t.Fatal(err)
	}
	if ran != 1 {
		t.Errorf("ran = %d", ran)
	}
	keys, err := b.GetForeignKeys(ctx, "posts")
	if err != nil || len(keys) != 1 || keys[0].ForeignTable != "users" || keys[0].OnDelete != "cascade" {
		t.Fatalf("keys = %+v, %v", keys, err)
	}
	if ok, _ := b.HasForeignKey(ctx, "posts", []string{"user_id"}); !ok {
		t.Error("HasForeignKey by columns")
	}
	if ok, _ := b.HasForeignKey(ctx, "posts", "fk_0"); !ok {
		t.Error("HasForeignKey by name")
	}
	if ok, _ := b.HasForeignKey(ctx, "posts", "nope"); ok {
		t.Error("HasForeignKey nope")
	}
	for _, f := range []func() error{
		func() error { _, err := b.GetIndexes(ctx, "a.b.c"); return err },
		func() error { _, err := b.GetForeignKeys(ctx, "a.b.c"); return err },
		func() error { _, err := b.HasIndex(ctx, "a.b.c", "x"); return err },
		func() error { _, err := b.HasForeignKey(ctx, "a.b.c", "x"); return err },
		func() error { _, err := b.HasView(ctx, "a.b.c"); return err },
		func() error { _, err := b.GetIndexListing(ctx, "a.b.c"); return err },
		func() error { return b.WhenTableHasIndex(ctx, "a.b.c", "x", nil) },
		func() error { _, err := b.HasColumns(ctx, "a.b.c", "x"); return err },
		func() error { _, _, err := b.GetColumn(ctx, "a.b.c", "x"); return err },
		func() error { _, err := b.GetColumnType(ctx, "a.b.c", "x"); return err },
	} {
		if f() == nil {
			t.Error("three-part reference accepted")
		}
	}
}

func TestBuilderListings(t *testing.T) {
	ctx := context.Background()
	b := liteSchema(t, liteGrammar{}, nil, nil)
	usersTable(t, b)
	if err := b.Connection().Statement(ctx, `create view "active" as select * from users`); err != nil {
		t.Fatal(err)
	}
	schemas, err := b.GetSchemas(ctx)
	if err != nil || len(schemas) != 1 || !schemas[0].Default {
		t.Errorf("schemas = %+v, %v", schemas, err)
	}
	tables, err := b.GetTableListing(ctx, false)
	if err != nil || !slices.Equal(tables, []string{"posts", "users"}) {
		t.Errorf("tables = %v, %v", tables, err)
	}
	tables, _ = b.GetTableListing(ctx, true, "main")
	if !slices.Equal(tables, []string{"main.posts", "main.users"}) {
		t.Errorf("qualified = %v", tables)
	}
	if ok, err := b.HasView(ctx, "active"); !ok || err != nil {
		t.Errorf("HasView = %v, %v", ok, err)
	}
	if ok, _ := b.HasView(ctx, "main.nope"); ok {
		t.Error("HasView nope")
	}
	types, err := b.GetTypes(ctx)
	if err != nil || len(types) != 3 || types[0].SchemaQualifiedName != "main.mood" {
		t.Errorf("types = %+v, %v", types, err)
	}
	if v := b.ServerVersion(ctx); v != "17.0" {
		t.Error(v)
	}
	if b.Grammar() == nil || b.Dialect() == nil || b.Processor() == nil || b.Err() != nil {
		t.Error("accessors")
	}
}

func TestBuilderTableOperations(t *testing.T) {
	ctx := context.Background()
	b := liteSchema(t, liteGrammar{}, nil, nil)
	if err := b.Create(ctx, "a", func(t *Blueprint) { t.Integer("id") }); err != nil {
		t.Fatal(err)
	}
	if err := b.Rename(ctx, "a", "b"); err != nil {
		t.Fatal(err)
	}
	if ok, _ := b.HasTable(ctx, "b"); !ok {
		t.Error("rename")
	}
	if err := b.Table(ctx, "b", func(t *Blueprint) { t.RenameColumn("id", "key") }); err != nil {
		t.Fatal(err)
	}
	if ok, _ := b.HasColumn(ctx, "b", "key"); !ok {
		t.Error("rename column")
	}
	if err := b.Drop(ctx, "b"); err != nil {
		t.Fatal(err)
	}
	if err := b.DropIfExists(ctx, "b"); err != nil {
		t.Fatal(err)
	}
	if err := b.Drop(ctx, "b"); err == nil {
		t.Error("dropping a missing table succeeded")
	}

	// Statements honour the transaction carried by ctx.
	err := b.Connection().Transaction(ctx, func(ctx context.Context) error {
		if err := b.Create(ctx, "tx", func(t *Blueprint) { t.Integer("id") }); err != nil {
			return err
		}
		if ok, _ := b.HasTable(ctx, "tx"); !ok {
			t.Error("table not visible inside the transaction")
		}
		return errors.New("rollback")
	})
	if err == nil {
		t.Fatal("transaction did not fail")
	}
	if ok, _ := b.HasTable(ctx, "tx"); ok {
		t.Error("table survived the rollback")
	}

	// Pretend logs the statements without running them.
	queries, err := b.Connection().Pretend(ctx, func(ctx context.Context) error {
		return b.Create(ctx, "ghost", func(t *Blueprint) {
			t.ID()
			t.String("name").Comment("n")
		})
	})
	if err != nil || len(queries) != 2 || queries[0].SQL != `create table "ghost" ("id" bigserial not null primary key, "name" varchar(255) not null)` ||
		queries[1].SQL != `comment on column "ghost"."name" is 'n'` {
		t.Errorf("pretend = %+v, %v", queries, err)
	}
	if ok, _ := b.HasTable(ctx, "ghost"); ok {
		t.Error("pretend created the table")
	}

	// Foreign key constraint toggles.
	if err := b.DisableForeignKeyConstraints(ctx); err != nil {
		t.Fatal(err)
	}
	if err := b.EnableForeignKeyConstraints(ctx); err != nil {
		t.Fatal(err)
	}
	called := false
	if err := b.WithoutForeignKeyConstraints(ctx, func(context.Context) error { called = true; return nil }); err != nil || !called {
		t.Error("WithoutForeignKeyConstraints")
	}
	if err := b.WithoutForeignKeyConstraints(ctx, func(context.Context) error { return errors.New("x") }); err == nil || err.Error() != "x" {
		t.Error(err)
	}
}

// statements records the SQL run on c.
func statements(c *database.Connection) func() []string {
	var (
		mu  sync.Mutex
		out []string
	)
	c.BeforeExecuting(func(_ context.Context, q string, _ []any, _ *database.Connection) {
		mu.Lock()
		defer mu.Unlock()
		out = append(out, q)
	})
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(out)
	}
}

// Source: DatabasePostgresSchemaBuilder dropAllTables / dropAllViews /
// dropAllTypes, the search path and the excluded tables.
func TestPostgresDialectDropAll(t *testing.T) {
	ctx := context.Background()
	b := liteSchema(t, liteGrammar{}, PostgresDialect{}, map[string]any{"search_path": "main"})
	usersTable(t, b)
	if err := b.Create(ctx, "spatial_ref_sys", func(t *Blueprint) { t.Integer("id") }); err != nil {
		t.Fatal(err)
	}
	if err := b.Connection().Statement(ctx, `create view "active" as select * from users`); err != nil {
		t.Fatal(err)
	}
	ran := statements(b.Connection())
	_ = b.DropAllTables(ctx) // SQLite rejects "cascade"
	_ = b.DropAllViews(ctx)
	_ = b.DropAllTypes(ctx)
	var drops []string
	for _, q := range ran() {
		if strings.HasPrefix(q, "drop") {
			drops = append(drops, q)
		}
	}
	eq(t, drops,
		`drop table "main"."posts", "main"."users" cascade`,
		`drop view "main"."active" cascade`,
		`drop type "main"."mood" cascade`)

	// The dont_drop option replaces the excluded tables; domains drop
	// after types.
	b2 := liteSchema(t, liteGrammar{}, PostgresDialect{}, map[string]any{"search_path": "main", "dont_drop": []any{"main.users"}})
	usersTable(t, b2)
	ran = statements(b2.Connection())
	_ = b2.DropAllTables(ctx)
	if got := ran(); len(got) == 0 || !slices.Contains(got, `drop table "main"."posts" cascade`) {
		t.Errorf("dont_drop: %q", got)
	}
	b3 := liteSchema(t, liteGrammar{}, PostgresDialect{}, map[string]any{"search_path": "main"})
	ran = statements(b3.Connection())
	if err := b3.DropAllTables(ctx); err != nil {
		t.Error(err)
	}
	if err := b3.DropAllViews(ctx); err != nil {
		t.Error(err)
	}
	if got := ran(); slices.ContainsFunc(got, func(q string) bool { return strings.HasPrefix(q, "drop") }) {
		t.Errorf("nothing to drop: %q", got)
	}

	// Types and domains, with a type grammar that lists only a domain.
	b4 := New(liteConn(t, map[string]any{"search_path": "main"}), domainGrammar{}, PostgresDialect{}, nil)
	ran = statements(b4.Connection())
	_ = b4.DropAllTypes(ctx)
	eq(t, ran()[1:], `drop domain "main"."posint" cascade`)
}

type domainGrammar struct{ liteGrammar }

func (domainGrammar) CompileTypes(*Compiler, []string) string {
	return "select 'posint' as name, 'main' as schema, 'domain' as type, 'N' as category, 0 as implicit"
}

// Source: PostgresBuilder::getCurrentSchemaListing.
func TestPostgresDialectSearchPath(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		options map[string]any
		want    []string
	}{
		{nil, []string{"public"}},
		{map[string]any{"schema": "app"}, []string{"app"}},
		{map[string]any{"search_path": ""}, []string{"public"}},
		{map[string]any{"search_path": `"$user", public, "other"`}, []string{"golara", "public", "other"}},
		{map[string]any{"search_path": []any{"a", "b"}}, []string{"a", "b"}},
	} {
		cfg := database.ConnectionConfig{Driver: "pgsql", Username: "golara", Options: tc.options}
		if cfg.Options == nil {
			cfg.Options = map[string]any{}
		}
		b := For(database.NewConnection(cfg, nil, nil))
		got, err := b.CurrentSchemaListing(ctx)
		if err != nil || !slices.Equal(got, tc.want) {
			t.Errorf("%v: got %v, %v", tc.options, got, err)
		}
		name, _ := b.CurrentSchemaName(ctx)
		if name != tc.want[0] {
			t.Errorf("name = %q", name)
		}
		s, tbl, err := b.ParseSchemaAndTableCurrent(ctx, "users")
		if err != nil || s != tc.want[0] || tbl != "users" {
			t.Errorf("parse = %q %q %v", s, tbl, err)
		}
	}
	b := pgSchema("", nil)
	if s, tbl, err := b.ParseSchemaAndTableCurrent(ctx, "x.y"); s != "x" || tbl != "y" || err != nil {
		t.Error("explicit schema")
	}
	if _, _, err := b.ParseSchemaAndTableCurrent(ctx, "a.b.c"); err == nil {
		t.Error("three parts")
	}
}

// Source: DatabaseSchemaBuilderTest::testCreateDatabase,
// testDropDatabaseIfExists; DatabaseAbstractSchemaGrammarTest (same).
func TestBuilderDatabases(t *testing.T) {
	ctx := context.Background()
	conn := noDBConn("pgsql", "", map[string]any{"charset": "utf8"})
	b := For(conn)
	queries, err := conn.Pretend(ctx, func(ctx context.Context) error {
		if err := b.CreateDatabase(ctx, "app"); err != nil {
			return err
		}
		return b.DropDatabaseIfExists(ctx, "app")
	})
	if err != nil || len(queries) != 2 || queries[0].SQL != `create database "app" encoding "utf8"` || queries[1].SQL != `drop database if exists "app"` {
		t.Errorf("queries = %+v, %v", queries, err)
	}

	// The base grammar and dialect.
	base := New(noDBConn("x", "", nil), nil, nil, nil)
	queries, err = base.Connection().Pretend(ctx, func(ctx context.Context) error {
		if err := base.CreateDatabase(ctx, "foo"); err != nil {
			return err
		}
		return base.DropDatabaseIfExists(ctx, "foo")
	})
	if err != nil || queries[0].SQL != `create database "foo"` || queries[1].SQL != `drop database if exists "foo"` {
		t.Errorf("base = %+v, %v", queries, err)
	}
}

// Every builder method fails for an unregistered driver.
func TestBuilderUnknownDriver(t *testing.T) {
	ctx := context.Background()
	b := For(noDBConn("nope", "", nil))
	if b.Err() == nil || !strings.Contains(b.Err().Error(), `"nope"`) {
		t.Fatal(b.Err())
	}
	calls := map[string]error{
		"Create":       b.Create(ctx, "t", func(*Blueprint) {}),
		"Table":        b.Table(ctx, "t", func(*Blueprint) {}),
		"CreateDB":     b.CreateDatabase(ctx, "x"),
		"DropDB":       b.DropDatabaseIfExists(ctx, "x"),
		"DropAllT":     b.DropAllTables(ctx),
		"DropAllV":     b.DropAllViews(ctx),
		"DropAllTypes": b.DropAllTypes(ctx),
		"Enable":       b.EnableForeignKeyConstraints(ctx),
		"Without":      b.WithoutForeignKeyConstraints(ctx, nil),
	}
	_, calls["GetTables"] = b.GetTables(ctx)
	_, calls["GetViews"] = b.GetViews(ctx)
	_, calls["GetColumns"] = b.GetColumns(ctx, "t")
	_, calls["GetSchemas"] = b.GetSchemas(ctx)
	_, calls["HasTable"] = b.HasTable(ctx, "t")
	_, calls["GetTypes"] = b.GetTypes(ctx)
	_, calls["GetTableListing"] = b.GetTableListing(ctx, false)
	for name, err := range calls {
		if err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

// Source: DatabaseAbstractSchemaGrammarTest and the base grammar's
// unsupported features.
func TestBaseGrammarAndDialect(t *testing.T) {
	ctx := context.Background()
	b := New(noDBConn("x", "", nil), nil, nil, nil)
	c := b.compiler(ctx)
	g := BaseGrammar{}
	if g.Modifiers() != nil || g.FluentCommands() != nil || g.SupportsSchemaTransactions() || g.CompileTableExists(c, "", "t") != "" {
		t.Error("base grammar defaults")
	}
	for name, fn := range map[string]func() string{
		"schemas": func() string { return g.CompileSchemas(c) },
		"tables":  func() string { return g.CompileTables(c, nil) },
		"views":   func() string { return g.CompileViews(c, nil) },
		"types":   func() string { return g.CompileTypes(c, nil) },
		"columns": func() string { return g.CompileColumns(c, "", "t") },
		"indexes": func() string { return g.CompileIndexes(c, "", "t") },
		"fks":     func() string { return g.CompileForeignKeys(c, "", "t") },
		"enable":  func() string { return g.CompileEnableForeignKeyConstraints(c) },
		"disable": func() string { return g.CompileDisableForeignKeyConstraints(c) },
	} {
		if fn() != "" {
			t.Errorf("%s compiled", name)
		}
	}
	if c.Err() == nil {
		t.Error("no unsupported error")
	}
	var ue *UnsupportedError
	if !errors.As(c.Err(), &ue) || !strings.HasPrefix(ue.Error(), "schema: this database driver does not support ") {
		t.Error(c.Err())
	}

	for _, fn := range []func(*Blueprint){
		func(t *Blueprint) { t.Integer("a").Change() },
		func(t *Blueprint) { t.FullText("a") },
		func(t *Blueprint) { t.DropFullText("a") },
		func(t *Blueprint) { t.DropForeign("a") },
		func(t *Blueprint) { t.VectorIndex("a") },
		func(t *Blueprint) { t.Create(); t.Vector("a") },
		func(t *Blueprint) { t.Create(); t.Tsvector("a") },
		func(t *Blueprint) { t.Create(); t.Computed("a", "b") },
		func(t *Blueprint) { t.Create(); t.Integer("a") },
	} {
		bp := b.Blueprint("t", fn)
		c := b.compiler(ctx)
		for _, cmd := range bp.Commands() {
			if cmd.Name == cmdColumn {
				cmd.Name = CmdChange
			}
			g.CompileCommand(c, bp, cmd)
		}
		for _, col := range bp.Columns() {
			g.ColumnType(c, col)
		}
		if c.Err() == nil {
			t.Errorf("no error for %v", bp.Commands()[0].Name)
		}
	}
	// What the base grammar compiles.
	bp := b.Blueprint("t", func(t *Blueprint) {
		t.RenameColumn("a", "b")
		t.Foreign("x").References("id").On("o").OnDelete("cascade").OnUpdate("cascade")
		t.Drop()
	})
	stmts, err := bp.ToSQL(ctx)
	eq(t, stmts, `alter table "t" rename column "a" to "b"`, `alter table "t" add constraint "t_x_foreign" foreign key ("x") references "o" ("id") on delete cascade on update cascade`)
	if err != nil {
		t.Fatal(err)
	}
	if g.ColumnType(c, &ColumnDefinition{Type: "raw", Definition: "INT"}) != "INT" || g.Modify(c, bp, nil, "Nullable") != nil {
		t.Error("raw type")
	}

	d := BaseDialect{}
	for _, err := range []error{d.DropAllTables(ctx, b), d.DropAllViews(ctx, b), d.DropAllTypes(ctx, b)} {
		if !errors.As(err, &ue) {
			t.Error(err)
		}
	}
	if l, err := d.CurrentSchemaListing(ctx, b); l != nil || err != nil {
		t.Error("listing")
	}
	if n, err := d.CurrentSchemaName(ctx, b); n != "" || err != nil {
		t.Error("name")
	}
	if v := b.ServerVersion(ctx); v != "" {
		t.Error(v)
	}
	if err := b.EnsureExtensionExists(ctx, "vector"); err == nil {
		t.Error("extension on a non-Postgres driver")
	}
}

func TestPostgresExtensionsAndVersion(t *testing.T) {
	ctx := context.Background()
	conn := noDBConn("pgsql", "", nil)
	b := For(conn)
	queries, err := conn.Pretend(ctx, func(ctx context.Context) error {
		if err := b.EnsureExtensionExists(ctx, "postgis", "ext"); err != nil {
			return err
		}
		return b.EnsureVectorExtensionExists(ctx)
	})
	if err != nil || queries[0].SQL != `create extension if not exists "postgis" schema "ext"` || queries[1].SQL != `create extension if not exists "vector"` {
		t.Errorf("%+v %v", queries, err)
	}
	// Without a database the version is unknown (and compiles as modern).
	if v := b.ServerVersion(ctx); v != "" {
		t.Errorf("version = %q", v)
	}
	// With a database the dialect asks the server.
	lite := liteConn(t, nil)
	if v, err := (PostgresDialect{}).ServerVersion(ctx, New(lite, nil, nil, nil)); err == nil {
		t.Errorf("sqlite answered show server_version: %q", v)
	}
}

func TestRegisterAndLookup(t *testing.T) {
	Register("custom", liteGrammar{}, nil)
	t.Cleanup(func() {
		driversMu.Lock()
		delete(drivers, "custom")
		driversMu.Unlock()
	})
	d, ok := Lookup("custom")
	if !ok || d.Dialect == nil {
		t.Fatal("not registered")
	}
	if _, ok := d.Dialect.(BaseDialect); !ok {
		t.Error("nil dialect is not BaseDialect")
	}
	if b := For(noDBConn("custom", "", nil)); b.Err() != nil {
		t.Error(b.Err())
	}
	if _, ok := Lookup("pgsql"); !ok {
		t.Error("pgsql not registered")
	}
}

func TestCompilerHelpers(t *testing.T) {
	b := pgSchema("p_", map[string]any{"charset": "utf8", "n": 3})
	c := NewCompiler(context.TODO(), b.Grammar(), b)
	if c.Ctx == nil || c.Prefix() != "p_" || c.Config("charset") != "utf8" || c.ConfigValue("n") != 3 || c.Query() == nil {
		t.Error("compiler accessors")
	}
	if c.WrapTable(b.Blueprint("users")) != `"p_users"` || c.Wrap(&ColumnDefinition{Name: "a"}) != `"a"` {
		t.Error("wrapping")
	}
	if got := PrefixArray("drop", []string{"a", "b"}); !slices.Equal(got, []string{"drop a", "drop b"}) {
		t.Error(got)
	}
	if QuoteStrings([]string{"a", "b"}) != "'a', 'b'" || EscapeString("o'k") != "'o''k'" {
		t.Error("quoting")
	}
	c.Fail(errors.New("first"))
	c.Fail(errors.New("second"))
	if c.Err().Error() != "first" {
		t.Error(c.Err())
	}
	nc := NewCompiler(context.Background(), BaseGrammar{}, nil)
	if nc.Config("x") != "" || nc.ConfigValue("x") != nil || nc.ServerVersion() != "" {
		t.Error("nil builder")
	}
	if nc.DefaultValue(database.Raw("now()")) != "now()" || nc.DefaultValue(1.5) != "'1.5'" {
		t.Error("defaults")
	}
	for _, tc := range []struct {
		a, b string
		want int
	}{
		{"9.0", "9.1", -1}, {"12", "12.0", 0}, {"17.2 (Debian)", "12.0", 1}, {"10.11.6-MariaDB", "10.11.6", 0}, {"", "1", -1}, {"x", "", 0},
	} {
		if got := CompareVersions(tc.a, tc.b); got != tc.want {
			t.Errorf("CompareVersions(%q, %q) = %d", tc.a, tc.b, got)
		}
	}
	if VersionLess("", "12") || !VersionLess("11.9", "12") {
		t.Error("VersionLess")
	}
	for v, want := range map[any]bool{nil: false, true: true, "": false, "0": false, "false": false, "yes": true, 1: true, int64(0): false, 0.0: false, struct{}{}: true} {
		if truthy(v) != want {
			t.Errorf("truthy(%v)", v)
		}
	}
	if got := toStrings("a"); !slices.Equal(got, []string{"a"}) || toStrings(3) != nil || !slices.Equal(toStrings([]string{"x"}), []string{"x"}) {
		t.Error("toStrings")
	}
	if columnName(3) != "3" || columnName(&database.Expression{SQL: "e"}) != "e" || columnName(&ColumnDefinition{Name: "c"}) != "c" {
		t.Error("columnName")
	}
	if got := colsOf(nil); got != nil {
		t.Error(got)
	}
	if got := colsOf(5); len(got) != 1 {
		t.Error(got)
	}
}

func TestSettings(t *testing.T) {
	restoreDefaults(t)
	SetDefaultStringLength(191)
	if DefaultStringLength() != 191 {
		t.Error("string length")
	}
	SetDefaultTimePrecision(-1)
	if _, ok := DefaultTimePrecision(); ok {
		t.Error("time precision")
	}
	SetDefaultTimePrecision(6)
	if p, ok := DefaultTimePrecision(); !ok || p != 6 {
		t.Error("time precision 6")
	}
}
