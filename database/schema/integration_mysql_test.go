package schema

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
)

// The MySQL and MariaDB integration tests run against the docker compose
// services in a scratch database they create and drop:
//
//	docker compose up -d mysql mariadb
//	GOLARA_DB_INTEGRATION=1 go test ./database/schema/
//
// GOLARA_DB_MYSQL_URL and GOLARA_DB_MARIADB_URL override the server URLs
// (a database path in them is replaced).
const myScratchDB = "golara_my_schema"

func myOpen(t *testing.T, driver, db string) *database.Connection {
	t.Helper()
	u := os.Getenv(map[string]string{"mysql": "GOLARA_DB_MYSQL_URL", "mariadb": "GOLARA_DB_MARIADB_URL"}[driver])
	if u == "" {
		u = map[string]string{"mysql": "mysql://root@127.0.0.1:3306", "mariadb": "mariadb://root@127.0.0.1:3307"}[driver]
	}
	// The URL may carry a database path (as the other packages' tests
	// read it); the database is replaced, as stateOpen does.
	pu, err := url.Parse(u)
	if err != nil {
		t.Fatal(err)
	}
	pu.Path = "/" + db
	cfg, err := database.ParseConnectionConfig(driver, map[string]any{
		"url": pu.String(), "charset": "utf8mb4", "collation": "utf8mb4_unicode_ci", "timezone": "+00:00",
	})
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
	return c
}

// myIntegration creates the scratch database through the builder and
// returns a builder on it.
func myIntegration(t *testing.T, driver string) *Builder {
	t.Helper()
	if os.Getenv("GOLARA_DB_INTEGRATION") == "" {
		t.Skip("set GOLARA_DB_INTEGRATION=1 to run against docker compose")
	}
	admin := For(myOpen(t, driver, "golara"))
	ctx := context.Background()
	if err := admin.DropDatabaseIfExists(ctx, myScratchDB); err != nil {
		t.Fatal(err)
	}
	if err := admin.CreateDatabase(ctx, myScratchDB); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.DropDatabaseIfExists(context.Background(), myScratchDB) })
	return For(myOpen(t, driver, myScratchDB))
}

// Source: DatabaseSchemaBuilderIntegrationTest and the MySQL parts of
// Integration/Database/SchemaBuilderTest: create, inspect, alter, rename and
// drop on a live server.
func TestMySQLIntegration(t *testing.T) {
	for _, driver := range []string{"mysql", "mariadb"} {
		t.Run(driver, func(t *testing.T) { myIntegrationRun(t, driver) })
	}
}

func myIntegrationRun(t *testing.T, driver string) {
	b := myIntegration(t, driver)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	v := b.ServerVersion(ctx)
	if v == "" || strings.Contains(v, "MariaDB") != (driver == "mariadb") {
		t.Fatalf("server version %q", v)
	}

	must(b.Create(ctx, "users", func(t *Blueprint) {
		t.ID()
		t.String("email").Unique()
		t.String("name").Nullable().Comment("display name")
		t.JSON("settings").Nullable()
		t.Enum("role", []string{"member", "admin"}).Default("member")
		t.Decimal("balance", 10, 2).Default(0)
		t.Boolean("active").Default(true)
		t.UUID("token").Nullable()
		t.Timestamp("seen_at").Nullable().UseCurrent().UseCurrentOnUpdate()
		t.Date("joined_on").UseCurrent()
		t.Timestamps()
		t.SoftDeletes()
		t.Index("name")
		t.Engine("InnoDB")
		t.Comment("people")
	}))
	must(b.Create(ctx, "posts", func(t *Blueprint) {
		t.ID().StartingValue(100)
		t.ForeignID("user_id").Constrained("users").CascadeOnDelete()
		t.String("title")
		t.Text("body").Nullable()
		t.Integer("price")
		t.Integer("discounted").VirtualAs("price - 5")
		t.JSON("meta").Nullable()
		t.String("lang").Nullable().StoredAsJSON("meta->lang")
		t.FullText("body")
		t.Index([]string{"title", "price"})
	}))

	for _, table := range []string{"users", "posts"} {
		if ok, err := b.HasTable(ctx, table); err != nil || !ok {
			t.Fatalf("HasTable(%s) = %v, %v", table, ok, err)
		}
	}
	if ok, _ := b.HasTable(ctx, "missing"); ok {
		t.Error("HasTable(missing) = true")
	}
	if ok, err := b.HasColumns(ctx, "users", "email", "deleted_at"); err != nil || !ok {
		t.Errorf("HasColumns = %v, %v", ok, err)
	}
	if typ, err := b.GetColumnType(ctx, "users", "email", true); err != nil || typ != "varchar(255)" {
		t.Errorf("email type = %q, %v", typ, err)
	}
	cols, err := b.GetColumns(ctx, "posts")
	must(err)
	byName := map[string]int{}
	for i, c := range cols {
		byName[c.Name] = i
	}
	if c := cols[byName["id"]]; !c.AutoIncrement {
		t.Errorf("posts.id = %+v", c)
	}
	if c := cols[byName["discounted"]]; c.Generation == nil || c.Generation.Type != "virtual" {
		t.Errorf("posts.discounted = %+v", c)
	}
	if c := cols[byName["lang"]]; c.Generation == nil || c.Generation.Type != "stored" {
		t.Errorf("posts.lang = %+v", c)
	}
	if c := cols[byName["meta"]]; c.TypeName != "json" {
		t.Errorf("posts.meta type = %q", c.TypeName)
	}
	idx, err := b.GetIndexListing(ctx, "posts")
	must(err)
	for _, want := range []string{"primary", "posts_body_fulltext", "posts_title_price_index", "posts_user_id_foreign"} {
		if !slices.Contains(idx, want) {
			t.Errorf("posts indexes %v miss %s", idx, want)
		}
	}
	if ok, _ := b.HasIndex(ctx, "users", []string{"email"}, "unique"); !ok {
		t.Error("users email unique index not found")
	}
	fks, err := b.GetForeignKeys(ctx, "posts")
	must(err)
	if len(fks) != 1 || fks[0].ForeignTable != "users" || fks[0].OnDelete != "cascade" || !slices.Equal(fks[0].Columns, []string{"user_id"}) {
		t.Errorf("posts foreign keys = %+v", fks)
	}
	tables, err := b.GetTables(ctx)
	must(err)
	for _, tb := range tables {
		if tb.Name == "users" && (tb.Comment == nil || *tb.Comment != "people" || tb.Engine == nil || *tb.Engine != "InnoDB") {
			t.Errorf("users table = %+v", tb)
		}
	}

	// The auto-increment starting value applies.
	must(b.Connection().Insert(ctx, "insert into users (email) values (?)", "a@example.com"))
	must(b.Connection().Insert(ctx, "insert into posts (user_id, title, price, meta) values (1, 'x', 10, '{\"lang\": \"en\"}')"))
	r, _, err := b.Connection().SelectOne(ctx, "select id, discounted, lang from posts")
	must(err)
	str := func(col string) string {
		if bs, ok := r.Value(col).([]byte); ok {
			return string(bs)
		}
		return fmt.Sprint(r.Value(col))
	}
	if str("id") != "100" || str("discounted") != "5" || str("lang") != "en" {
		t.Errorf("posts row = %v", r.Map())
	}

	// Alter: add after, change, rename column and index, drop index and
	// foreign key, drop columns.
	must(b.Table(ctx, "posts", func(t *Blueprint) {
		t.String("slug", 100).Nullable().After("title")
		t.String("title", 120).Change()
		t.RenameColumn("body", "content")
		t.RenameIndex("posts_title_price_index", "posts_tp_index")
	}))
	cols, err = b.GetColumns(ctx, "posts")
	must(err)
	names := make([]string, len(cols))
	for i, c := range cols {
		names[i] = c.Name
		if c.Name == "title" && c.Type != "varchar(120)" {
			t.Errorf("changed title type = %q", c.Type)
		}
	}
	if i := slices.Index(names, "slug"); i < 0 || names[i-1] != "title" || !slices.Contains(names, "content") {
		t.Errorf("columns after alter = %v", names)
	}
	if ok, _ := b.HasIndex(ctx, "posts", "posts_tp_index"); !ok {
		t.Error("renamed index not found")
	}
	must(b.Table(ctx, "posts", func(t *Blueprint) {
		t.DropForeign([]string{"user_id"})
		t.DropIndex("posts_tp_index")
		t.DropColumn("slug")
	}))
	if fks, _ := b.GetForeignKeys(ctx, "posts"); len(fks) != 0 {
		t.Errorf("foreign keys after drop = %+v", fks)
	}
	if ok, _ := b.HasColumn(ctx, "posts", "slug"); ok {
		t.Error("slug not dropped")
	}

	// The legacy rename path (servers before rename column) changes the
	// column with its current definition.
	legacy := For(b.Connection())
	legacy.SetServerVersion(map[string]string{"mysql": "5.7.44", "mariadb": "10.1.0-MariaDB"}[driver])
	must(legacy.Table(ctx, "users", func(t *Blueprint) {
		t.RenameColumn("name", "display_name")
		t.RenameColumn("id", "user_key")
	}))
	ucols, err := b.GetColumns(ctx, "users")
	must(err)
	for _, c := range ucols {
		switch c.Name {
		case "display_name":
			if !c.Nullable || c.Comment == nil || *c.Comment != "display name" {
				t.Errorf("legacy rename lost the definition: %+v", c)
			}
		case "user_key":
			if !c.AutoIncrement {
				t.Errorf("legacy rename lost auto_increment: %+v", c)
			}
		case "name", "id":
			t.Errorf("column %s not renamed", c.Name)
		}
	}

	// Rename the table, then views and the drop-all helpers.
	must(b.Rename(ctx, "posts", "articles"))
	if ok, _ := b.HasTable(ctx, "articles"); !ok {
		t.Error("renamed table not found")
	}
	must(b.Connection().Statement(ctx, "create view active_users as select email from users"))
	if ok, err := b.HasView(ctx, "active_users"); err != nil || !ok {
		t.Errorf("HasView = %v, %v", ok, err)
	}
	listing, err := b.CurrentSchemaListing(ctx)
	must(err)
	if !slices.Equal(listing, []string{myScratchDB}) {
		t.Errorf("schema listing = %v", listing)
	}
	schemas, err := b.GetSchemas(ctx)
	must(err)
	if !slices.ContainsFunc(schemas, func(s query.SchemaInfo) bool { return s.Name == myScratchDB && s.Default }) {
		t.Errorf("schemas = %+v", schemas)
	}
	must(b.DropAllViews(ctx))
	if ok, _ := b.HasView(ctx, "active_users"); ok {
		t.Error("view not dropped")
	}
	// A foreign key between the remaining tables: dropping all tables
	// turns the checks off around the drop.
	must(b.Table(ctx, "articles", func(t *Blueprint) { t.Foreign("user_id").References("user_key").On("users") }))
	must(b.DropAllTables(ctx))
	if left, err := b.GetTableListing(ctx, false, myScratchDB); err != nil || len(left) != 0 {
		t.Errorf("tables left = %v, %v", left, err)
	}
	must(b.DropAllTables(ctx)) // nothing to drop
	must(b.DropAllViews(ctx))
	if err := b.DropAllTypes(ctx); err == nil {
		t.Error("DropAllTypes: no error on MySQL")
	}
}
