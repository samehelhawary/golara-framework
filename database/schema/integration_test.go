package schema

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
)

// The Postgres integration tests run against the docker compose service:
//
//	docker compose up -d postgres
//	GOLARA_DB_INTEGRATION=1 go test ./database/schema/
//
// GOLARA_DB_PGSQL_URL overrides the default URL.
func pgIntegration(t *testing.T) *Builder {
	t.Helper()
	if os.Getenv("GOLARA_DB_INTEGRATION") == "" {
		t.Skip("set GOLARA_DB_INTEGRATION=1 to run against docker compose")
	}
	u := os.Getenv("GOLARA_DB_PGSQL_URL")
	if u == "" {
		u = "postgres://golara:secret@127.0.0.1:5432/golara?sslmode=disable"
	}
	cfg, err := database.ParseConnectionConfig("pgsql", map[string]any{"url": u, "timezone": "UTC", "search_path": "public"})
	if err != nil {
		t.Fatal(err)
	}
	c, err := database.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := c.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Disconnect() })
	b := For(c)
	ctx = context.Background()
	for _, stmt := range []string{
		"drop schema if exists golara_s cascade",
		"drop table if exists golara_s_posts, golara_s_users, golara_s_renamed cascade",
		"drop view if exists golara_s_active",
		"drop type if exists golara_s_mood cascade",
	} {
		if err := c.Statement(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		for _, stmt := range []string{
			"drop schema if exists golara_s cascade",
			"drop table if exists golara_s_posts, golara_s_users, golara_s_renamed cascade",
			"drop type if exists golara_s_mood cascade",
		} {
			_ = c.Statement(context.Background(), stmt)
		}
	})
	return b
}

// Source: Integration/Database/Postgres/PostgresSchemaBuilderTest and the
// Postgres parts of DatabaseSchemaBuilderIntegrationTest.
func TestPostgresIntegration(t *testing.T) {
	b := pgIntegration(t)
	ctx := context.Background()
	if v := b.ServerVersion(ctx); v == "" {
		t.Error("no server version")
	}

	err := b.Create(ctx, "golara_s_users", func(t *Blueprint) {
		t.ID()
		t.String("email").Unique()
		t.String("name").Nullable().Comment("display name")
		t.JSONB("meta").Nullable()
		t.Integer("votes").Default(0)
		t.Timestamps()
		t.Comment("people")
	})
	if err != nil {
		t.Fatal(err)
	}
	err = b.Create(ctx, "golara_s_posts", func(t *Blueprint) {
		t.Increments("id").StartingValue(1000)
		t.ForeignID("user_id").Constrained("golara_s_users").CascadeOnDelete()
		t.Text("body")
		t.FullText("body")
		t.Integer("words").Nullable()
		t.Integer("doubled").StoredAs("words * 2").Nullable()
	})
	if err != nil {
		t.Fatal(err)
	}

	if ok, err := b.HasTable(ctx, "golara_s_users"); !ok || err != nil {
		t.Errorf("HasTable = %v, %v", ok, err)
	}
	if ok, _ := b.HasTable(ctx, "public.golara_s_users"); !ok {
		t.Error("HasTable schema-qualified")
	}
	if ok, _ := b.HasTable(ctx, "golara_s_missing"); ok {
		t.Error("HasTable missing")
	}
	if ok, _ := b.HasColumns(ctx, "golara_s_users", "email", "NAME"); !ok {
		t.Error("HasColumns")
	}
	typ, err := b.GetColumnType(ctx, "golara_s_users", "email", true)
	if err != nil || typ != "character varying(255)" {
		t.Errorf("full type = %q, %v", typ, err)
	}
	if typ, _ := b.GetColumnType(ctx, "golara_s_users", "email"); typ != "varchar" {
		t.Errorf("type = %q", typ)
	}
	col, ok, err := b.GetColumn(ctx, "golara_s_users", "name")
	if err != nil || !ok || col.Comment == nil || *col.Comment != "display name" || !col.Nullable {
		t.Errorf("column = %+v, %v", col, err)
	}
	cols, _ := b.GetColumns(ctx, "golara_s_posts")
	if i := slices.IndexFunc(cols, func(c query.ColumnInfo) bool { return c.Name == "doubled" }); i < 0 || cols[i].Generation == nil || cols[i].Generation.Type != "stored" {
		t.Errorf("generated column = %+v", cols)
	}
	if ok, _ := b.HasIndex(ctx, "golara_s_users", []string{"email"}, "unique"); !ok {
		t.Error("unique index")
	}
	if ok, _ := b.HasIndex(ctx, "golara_s_users", "golara_s_users_pkey", "primary"); !ok {
		t.Error("primary index")
	}
	if ok, _ := b.HasIndex(ctx, "golara_s_posts", "golara_s_posts_body_fulltext", "gin"); !ok {
		t.Error("fulltext index")
	}
	if ok, _ := b.HasForeignKey(ctx, "golara_s_posts", []string{"user_id"}); !ok {
		t.Error("foreign key")
	}
	fks, _ := b.GetForeignKeys(ctx, "golara_s_posts")
	if len(fks) != 1 || fks[0].OnDelete != "cascade" || fks[0].ForeignTable != "golara_s_users" {
		t.Errorf("fks = %+v", fks)
	}
	tables, _ := b.GetTables(ctx, "public")
	i := slices.IndexFunc(tables, func(t query.TableInfo) bool { return t.Name == "golara_s_users" })
	if i < 0 || tables[i].Comment == nil || *tables[i].Comment != "people" {
		t.Errorf("tables = %+v", tables)
	}

	// The starting value of the serial.
	c := b.Connection()
	if err := c.Statement(ctx, "insert into golara_s_users (email) values ('a@b.c')"); err != nil {
		t.Fatal(err)
	}
	if err := c.Statement(ctx, "insert into golara_s_posts (user_id, body) select id, 'hello' from golara_s_users"); err != nil {
		t.Fatal(err)
	}
	if id, _ := c.Scalar(ctx, "select max(id) from golara_s_posts"); id != int64(1000) {
		t.Errorf("starting value: id = %v (%T)", id, id)
	}

	// Change, rename and drop columns.
	err = b.Table(ctx, "golara_s_users", func(t *Blueprint) {
		t.String("email", 100).Change()
		t.Integer("votes").Nullable().Change()
		t.RenameColumn("meta", "data")
		t.DropTimestamps()
		t.DropUnique([]string{"email"})
		t.Index("name", "golara_s_users_name_idx")
	})
	if err != nil {
		t.Fatal(err)
	}
	if typ, _ := b.GetColumnType(ctx, "golara_s_users", "email", true); typ != "character varying(100)" {
		t.Errorf("changed type = %q", typ)
	}
	if v, _, _ := b.GetColumn(ctx, "golara_s_users", "votes"); !v.Nullable {
		t.Error("votes not nullable")
	}
	listing, _ := b.GetColumnListing(ctx, "golara_s_users")
	if !slices.Equal(listing, []string{"id", "email", "name", "data", "votes"}) {
		t.Errorf("listing = %v", listing)
	}
	if err := b.Table(ctx, "golara_s_users", func(t *Blueprint) { t.RenameIndex("golara_s_users_name_idx", "golara_s_users_name_ix") }); err != nil {
		t.Fatal(err)
	}
	if ok, _ := b.HasIndex(ctx, "golara_s_users", "golara_s_users_name_ix"); !ok {
		t.Error("renamed index")
	}

	// Schema-qualified tables and their indexes.
	if err := c.Statement(ctx, "create schema golara_s"); err != nil {
		t.Fatal(err)
	}
	if err := b.Create(ctx, "golara_s.items", func(t *Blueprint) {
		t.ID()
		t.String("sku").Index()
	}); err != nil {
		t.Fatal(err)
	}
	if ok, _ := b.HasIndex(ctx, "golara_s.items", []string{"sku"}); !ok {
		t.Error("schema-qualified index")
	}
	if err := b.Table(ctx, "golara_s.items", func(t *Blueprint) { t.DropIndex([]string{"sku"}) }); err != nil {
		t.Fatal(err)
	}
	if ok, _ := b.HasIndex(ctx, "golara_s.items", []string{"sku"}); ok {
		t.Error("index not dropped")
	}
	if ok, _ := b.HasTable(ctx, "golara_s.items"); !ok {
		t.Error("schema table")
	}

	// Views and types.
	if err := c.Statement(ctx, "create view golara_s_active as select * from golara_s_users"); err != nil {
		t.Fatal(err)
	}
	if ok, _ := b.HasView(ctx, "golara_s_active"); !ok {
		t.Error("HasView")
	}
	if err := c.Statement(ctx, "create type golara_s_mood as enum ('happy', 'sad')"); err != nil {
		t.Fatal(err)
	}
	types, _ := b.GetTypes(ctx, "public")
	if !slices.ContainsFunc(types, func(t query.TypeInfo) bool { return t.Name == "golara_s_mood" && !t.Implicit }) {
		t.Errorf("types = %+v", types)
	}

	// DDL is transactional on Postgres.
	err = c.Transaction(ctx, func(ctx context.Context) error {
		if err := b.Create(ctx, "golara_s_tx", func(t *Blueprint) { t.ID() }); err != nil {
			return err
		}
		return errors.New("rollback")
	})
	if err == nil {
		t.Fatal("no rollback")
	}
	if ok, _ := b.HasTable(ctx, "golara_s_tx"); ok {
		t.Error("table survived rollback")
	}

	if err := b.WithoutForeignKeyConstraints(ctx, func(context.Context) error { return nil }); err != nil {
		t.Error(err)
	}
	if err := b.Rename(ctx, "golara_s_posts", "golara_s_renamed"); err != nil {
		t.Fatal(err)
	}
	if err := b.Drop(ctx, "golara_s_renamed"); err != nil {
		t.Fatal(err)
	}
	if err := b.DropIfExists(ctx, "golara_s_renamed"); err != nil {
		t.Fatal(err)
	}
	if err := c.Statement(ctx, "drop view golara_s_active"); err != nil {
		t.Fatal(err)
	}
}

// Source: PostgresSchemaBuilderTest::testDropAllTablesOnAllSchemas and
// friends, on a dedicated schema so the shared database is untouched.
func TestPostgresIntegrationDropAll(t *testing.T) {
	b := pgIntegration(t)
	ctx := context.Background()
	c := b.Connection()
	if err := c.Statement(ctx, "create schema golara_s"); err != nil {
		t.Fatal(err)
	}
	cfg := c.Config()
	cfg.Options = map[string]any{"search_path": "golara_s"}
	for k, v := range c.Config().Options {
		if k != "search_path" {
			cfg.Options[k] = v
		}
	}
	scoped, err := database.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = scoped.Disconnect() })
	sb := For(scoped)
	for _, stmt := range []string{
		"create table golara_s.a (id int)",
		"create table golara_s.b (id int)",
		"create view golara_s.v as select * from golara_s.a",
		"create type golara_s.t as enum ('x')",
		"create domain golara_s.d as int check (value > 0)",
	} {
		if err := scoped.Statement(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	if err := sb.DropAllViews(ctx); err != nil {
		t.Fatal(err)
	}
	if err := sb.DropAllTables(ctx); err != nil {
		t.Fatal(err)
	}
	if err := sb.DropAllTypes(ctx); err != nil {
		t.Fatal(err)
	}
	tables, _ := sb.GetTables(ctx, "golara_s")
	views, _ := sb.GetViews(ctx, "golara_s")
	types, _ := sb.GetTypes(ctx, "golara_s")
	if len(tables)+len(views) != 0 {
		t.Errorf("left: %v %v", tables, views)
	}
	for _, ty := range types {
		if !ty.Implicit {
			t.Errorf("type left: %+v", ty)
		}
	}
}
