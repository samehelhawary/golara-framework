package sqlserver

import (
	"context"
	"os"
	"slices"
	"testing"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
	"github.com/samehelhawary/golara-framework/database/schema"
)

const ssSchemaDB = "golara_schema_test"

// ssSchemaIntegration creates a scratch database on the docker compose SQL
// Server and returns a schema builder on it; the database is dropped after
// the test.
func ssSchemaIntegration(t *testing.T) *schema.Builder {
	t.Helper()
	master := ssIntegration(t)
	ctx := context.Background()
	mb := schema.For(master)
	if err := mb.DropDatabaseIfExists(ctx, ssSchemaDB); err != nil {
		t.Fatal(err)
	}
	if err := mb.CreateDatabase(ctx, ssSchemaDB); err != nil {
		t.Fatal(err)
	}
	password := os.Getenv("GOLARA_DB_SQLSRV_PASSWORD")
	if password == "" {
		password = "Golara!Secret123"
	}
	cfg, err := database.ParseConnectionConfig("sqlsrv_schema", map[string]any{
		"driver": DriverName, "host": "127.0.0.1", "port": 1433, "database": ssSchemaDB,
		"username": "sa", "password": password, "encrypt": "disable", "trust_server_certificate": "true",
	})
	if err != nil {
		t.Fatal(err)
	}
	c, err := database.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = c.Disconnect()
		if err := mb.DropDatabaseIfExists(context.Background(), ssSchemaDB); err != nil {
			t.Errorf("drop database: %v", err)
		}
	})
	return schema.For(c)
}

func TestSchemaIntegration(t *testing.T) {
	b := ssSchemaIntegration(t)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	has := func(table string) bool {
		t.Helper()
		ok, err := b.HasTable(ctx, table)
		must(err)
		return ok
	}

	must(b.Create(ctx, "users", func(bp *schema.Blueprint) {
		bp.ID()
		bp.String("email").Unique()
		bp.String("name", 100).Nullable().Default("anon")
		bp.Boolean("active").Default(true)
		bp.Enum("role", []string{"member", "admin"}).Default("member")
		bp.Decimal("balance", 8, 2).Default(0)
		bp.JSON("settings").Nullable()
		bp.UUID("token").Nullable()
		bp.Date("born").Nullable()
		bp.Timestamp("seen_at", 3).Nullable()
		bp.Integer("a").Default(1)
		bp.Integer("b").Default(2)
		bp.Computed("total", "a + b").Persisted()
		bp.Timestamps()
	}))
	must(b.Create(ctx, "posts", func(bp *schema.Blueprint) {
		bp.ID()
		bp.ForeignID("user_id").Constrained().CascadeOnDelete()
		bp.String("title")
		bp.Text("body")
		bp.Index([]string{"user_id", "title"})
	}))
	if !has("users") || !has("posts") || has("missing") {
		t.Fatal("HasTable")
	}

	cols, err := b.GetColumns(ctx, "users")
	must(err)
	byName := map[string]query.ColumnInfo{}
	for _, c := range cols {
		byName[c.Name] = c
	}
	// Like the source framework, nvarchar lengths are reported in bytes
	// (sys.columns.max_length), so nvarchar(255) reads as nvarchar(510).
	if !byName["id"].AutoIncrement || byName["email"].Type != "nvarchar(510)" || !byName["name"].Nullable ||
		byName["name"].Default == nil || *byName["name"].Default != "('anon')" || byName["total"].Generation == nil {
		t.Errorf("columns = %+v", cols)
	}
	idx, err := b.GetIndexes(ctx, "posts")
	must(err)
	if ok, _ := b.HasIndex(ctx, "posts", []string{"user_id", "title"}); !ok {
		t.Errorf("indexes = %+v", idx)
	}
	if ok, _ := b.HasIndex(ctx, "users", "users_email_unique", "unique"); !ok {
		t.Error("unique index missing")
	}
	fks, err := b.GetForeignKeys(ctx, "posts")
	must(err)
	if len(fks) != 1 || fks[0].ForeignTable != "users" || fks[0].OnDelete != "cascade" || !slices.Equal(fks[0].Columns, []string{"user_id"}) {
		t.Errorf("foreign keys = %+v", fks)
	}
	tables, err := b.GetTableListing(ctx, false)
	must(err)
	if !slices.Contains(tables, "users") || !slices.Contains(tables, "posts") {
		t.Errorf("tables = %v", tables)
	}
	name, err := b.CurrentSchemaName(ctx)
	must(err)
	if name != "dbo" {
		t.Errorf("current schema = %q", name)
	}
	if v := b.ServerVersion(ctx); v == "" {
		t.Error("no server version")
	}

	// Columns with default and check constraints can be changed and dropped.
	must(b.Table(ctx, "users", func(bp *schema.Blueprint) {
		bp.String("name", 150).Nullable().Default("someone").Change()
	}))
	cols, err = b.GetColumns(ctx, "users")
	must(err)
	for _, c := range cols {
		if c.Name == "name" && (c.Type != "nvarchar(300)" || c.Default == nil || *c.Default != "('someone')") {
			t.Errorf("changed column = %+v", c)
		}
	}
	must(b.Table(ctx, "users", func(bp *schema.Blueprint) {
		bp.DropColumn("role", "active")
		bp.RenameColumn("born", "birthday")
		bp.RenameIndex("users_email_unique", "users_mail_unique")
	}))
	if ok, _ := b.HasColumns(ctx, "users", "birthday", "email"); !ok {
		t.Error("rename column")
	}
	if ok, _ := b.HasColumn(ctx, "users", "role"); ok {
		t.Error("role not dropped")
	}
	if ok, _ := b.HasIndex(ctx, "users", "users_mail_unique"); !ok {
		t.Error("rename index")
	}

	// Foreign keys and indexes can be dropped; tables renamed.
	must(b.Table(ctx, "posts", func(bp *schema.Blueprint) {
		bp.DropForeign([]string{"user_id"})
		bp.DropIndex([]string{"user_id", "title"})
	}))
	fks, err = b.GetForeignKeys(ctx, "posts")
	must(err)
	if len(fks) != 0 {
		t.Errorf("foreign keys after drop = %+v", fks)
	}
	must(b.Rename(ctx, "posts", "articles"))
	if has("posts") || !has("articles") {
		t.Error("rename table")
	}

	// Temporary tables, foreign key toggles, views and drop all.
	must(b.Connection().Transaction(ctx, func(ctx context.Context) error {
		return b.Create(ctx, "scratch", func(bp *schema.Blueprint) {
			bp.Temporary()
			bp.Increments("id")
		})
	}))
	must(b.WithoutForeignKeyConstraints(ctx, func(context.Context) error { return nil }))
	must(b.Connection().Statement(ctx, `create view "active_users" as select id from "users"`))
	views, err := b.GetViews(ctx)
	must(err)
	if len(views) != 1 || views[0].Name != "active_users" {
		t.Errorf("views = %+v", views)
	}
	must(b.Create(ctx, "comments", func(bp *schema.Blueprint) {
		bp.ID()
		bp.ForeignID("user_id").Constrained()
	}))
	must(b.DropAllViews(ctx))
	must(b.DropAllTables(ctx))
	tables, err = b.GetTableListing(ctx, false)
	must(err)
	if len(tables) != 0 {
		t.Errorf("tables after drop all = %v", tables)
	}
	must(b.DropIfExists(ctx, "users"))
}
