package schema

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
)

func liteOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// liteMust returns a checker for (bool, error) results.
func liteMust(t *testing.T) func(bool, error) bool {
	return func(ok bool, err error) bool {
		t.Helper()
		liteOK(t, err)
		return ok
	}
}

// liteRealBuilder returns a SQLite builder reporting the real server
// version.
func liteRealBuilder(t *testing.T, prefix string, options map[string]any) *Builder {
	t.Helper()
	b := For(liteDB(t, prefix, options))
	liteOK(t, b.Err())
	return b
}

func liteColumn(t *testing.T, b *Builder, table, column string) query.ColumnInfo {
	t.Helper()
	col, ok, err := b.GetColumn(context.Background(), table, column)
	liteOK(t, err)
	if !ok {
		t.Fatalf("column %s.%s missing", table, column)
	}
	return col
}

// Source: tests/Integration/Database/Sqlite/DatabaseSchemaBlueprintTest::testRenamingAndChangingColumnsWork,
// testChangingColumnWithCollationWorks, testChangingCharColumnsWork,
// testChangingPrimaryAutoincrementColumnsToNonAutoincrementColumnsWork,
// testChangingDoubleColumnsWork, testChangingColumnsWithDefaultWorks,
// testRenameIndexWorks, testAddUniqueIndexWithoutNameWorks,
// testAddUniqueIndexWithNameWorks, testDropIndexOnColumnChangeWorks.
func TestSQLiteBlueprintAgainstDatabase(t *testing.T) {
	ctx := context.Background()
	fresh := func(create func(*Blueprint)) *Builder {
		b := liteRealBuilder(t, "", nil)
		liteOK(t, b.Create(ctx, "users", create))
		return b
	}

	b := fresh(func(t *Blueprint) { t.String("name"); t.String("age") })
	eq(t, sqlOf(t, b, "users", func(t *Blueprint) { t.RenameColumn("name", "first_name"); t.Integer("age").Change() }),
		`alter table "users" rename column "name" to "first_name"`,
		`create table "__temp__users" ("first_name" varchar not null, "age" integer not null)`,
		`insert into "__temp__users" ("first_name", "age") select "first_name", "age" from "users"`,
		`drop table "users"`,
		`alter table "__temp__users" rename to "users"`)

	b = fresh(func(t *Blueprint) { t.String("age") })
	for _, coll := range []string{"RTRIM", "NOCASE"} {
		eq(t, sqlOf(t, b, "users", func(t *Blueprint) { t.Integer("age").Collation(coll).Change() }),
			`create table "__temp__users" ("age" integer not null collate '`+coll+`')`,
			`insert into "__temp__users" ("age") select "age" from "users"`,
			`drop table "users"`,
			`alter table "__temp__users" rename to "users"`)
	}

	b = fresh(func(t *Blueprint) { t.String("name") })
	eq(t, sqlOf(t, b, "users", func(t *Blueprint) { t.Text("changed_col").Change() }),
		`create table "__temp__users" ("name" varchar not null)`,
		`insert into "__temp__users" ("name") select "name" from "users"`,
		`drop table "users"`,
		`alter table "__temp__users" rename to "users"`)

	b = fresh(func(t *Blueprint) { t.Increments("id") })
	eq(t, sqlOf(t, b, "users", func(t *Blueprint) { t.Binary("id").Change() }),
		`create table "__temp__users" ("id" blob not null, primary key ("id"))`,
		`insert into "__temp__users" ("id") select "id" from "users"`,
		`drop table "users"`,
		`alter table "__temp__users" rename to "users"`)

	b = liteRealBuilder(t, "", nil)
	liteOK(t, b.Create(ctx, "products", func(t *Blueprint) { t.Integer("price") }))
	eq(t, sqlOf(t, b, "products", func(t *Blueprint) { t.Double("price").Change() }),
		`create table "__temp__products" ("price" double not null)`,
		`insert into "__temp__products" ("price") select "price" from "products"`,
		`drop table "products"`,
		`alter table "__temp__products" rename to "products"`)

	b = liteRealBuilder(t, "", nil)
	liteOK(t, b.Create(ctx, "products", func(t *Blueprint) {
		t.Integer("changed_col")
		t.Timestamp("timestamp_col").UseCurrent()
		t.Integer("integer_col").Default(123)
		t.String("string_col").Default("value")
	}))
	eq(t, sqlOf(t, b, "products", func(t *Blueprint) { t.Text("changed_col").Change() }),
		`create table "__temp__products" ("changed_col" text not null, "timestamp_col" datetime not null default (CURRENT_TIMESTAMP), "integer_col" integer not null default ('123'), "string_col" varchar not null default ('value'))`,
		`insert into "__temp__products" ("changed_col", "timestamp_col", "integer_col", "string_col") select "changed_col", "timestamp_col", "integer_col", "string_col" from "products"`,
		`drop table "products"`,
		`alter table "__temp__products" rename to "products"`)

	b = fresh(func(t *Blueprint) { t.String("name"); t.String("age") })
	liteOK(t, b.Table(ctx, "users", func(t *Blueprint) { t.Index([]string{"name"}, "index1") }))
	eq(t, sqlOf(t, b, "users", func(t *Blueprint) { t.RenameIndex("index1", "index2") }),
		`drop index "index1"`, `create index "index2" on "users" ("name")`)

	b = fresh(func(t *Blueprint) { t.String("name").Nullable() })
	eq(t, sqlOf(t, b, "users", func(t *Blueprint) { t.String("name").Nullable().Unique().Change() }),
		`create table "__temp__users" ("name" varchar)`,
		`insert into "__temp__users" ("name") select "name" from "users"`,
		`drop table "users"`,
		`alter table "__temp__users" rename to "users"`,
		`create unique index "users_name_unique" on "users" ("name")`)
	eq(t, sqlOf(t, b, "users", func(t *Blueprint) { t.UnsignedInteger("name").Nullable().Unique("index1").Change() }),
		`create table "__temp__users" ("name" integer)`,
		`insert into "__temp__users" ("name") select "name" from "users"`,
		`drop table "users"`,
		`alter table "__temp__users" rename to "users"`,
		`create unique index "index1" on "users" ("name")`)
	if got := sqlOf(t, b, "users", func(t *Blueprint) { t.String("name").Nullable().Unique(false).Change() }); !slices.Contains(got, `drop index "users_name_unique"`) {
		t.Errorf("unique(false) change: %q", got)
	}
}

// Source: tests/Integration/Database/Sqlite/DatabaseSchemaBlueprintTest::testRenamingColumnsWorks,
// testAddColumnNamedCreateWorks,
// testItDoesNotSetPrecisionHigherThanSupportedWhenRenamingTimestamps,
// testItEnsuresDroppingForeignKeyIsAvailable; DatabaseSQLiteSchemaGrammarTest::testDropColumn,
// testRenameIndex.
func TestSQLiteAlterTables(t *testing.T) {
	ctx := context.Background()
	must := liteMust(t)
	b := liteRealBuilder(t, "prefix_", nil)
	liteOK(t, b.Create(ctx, "test", func(t *Blueprint) { t.String("foo"); t.String("baz") }))
	liteOK(t, b.Table(ctx, "test", func(t *Blueprint) { t.RenameColumn("foo", "bar"); t.RenameColumn("baz", "qux") }))
	if must(b.HasColumn(ctx, "test", "foo")) || must(b.HasColumn(ctx, "test", "baz")) || !must(b.HasColumns(ctx, "test", "bar", "qux")) {
		t.Error("rename columns")
	}

	liteOK(t, b.Table(ctx, "test", func(t *Blueprint) { t.String("create").Nullable() }))
	if !must(b.HasColumn(ctx, "test", "create")) {
		t.Error("column named create")
	}

	liteOK(t, b.Create(ctx, "users", func(t *Blueprint) { t.Timestamp("created_at"); t.String("email"); t.String("name") }))
	liteOK(t, b.Table(ctx, "users", func(t *Blueprint) { t.RenameColumn("created_at", "new_created_at") }))
	if !must(b.HasTable(ctx, "users")) || !must(b.HasColumn(ctx, "users", "name")) {
		t.Fatal("users")
	}
	liteOK(t, b.Table(ctx, "users", func(t *Blueprint) { t.DropColumn("name") }))
	if must(b.HasColumn(ctx, "users", "name")) {
		t.Error("name not dropped")
	}

	liteOK(t, b.Table(ctx, "users", func(t *Blueprint) { t.Index([]string{"new_created_at", "email"}, "index1") }))
	listing, err := b.GetIndexListing(ctx, "users")
	liteOK(t, err)
	if !slices.Contains(listing, "index1") || slices.Contains(listing, "index2") {
		t.Errorf("indexes = %v", listing)
	}
	liteOK(t, b.Table(ctx, "users", func(t *Blueprint) { t.RenameIndex("index1", "index2") }))
	if must(b.HasIndex(ctx, "users", "index1")) || !must(b.HasIndex(ctx, "users", []string{"new_created_at", "email"})) {
		t.Error("rename index")
	}
	idx, err := b.GetIndexes(ctx, "users")
	liteOK(t, err)
	if i := slices.IndexFunc(idx, func(x query.IndexInfo) bool { return x.Name == "index2" }); i < 0 || !slices.Equal(idx[i].Columns, []string{"new_created_at", "email"}) {
		t.Errorf("indexes = %+v", idx)
	}

	err = b.Table(ctx, "users", func(t *Blueprint) { t.DropForeign("something") })
	if err == nil || !strings.Contains(err.Error(), "dropping foreign keys by name") {
		t.Errorf("drop foreign by name: %v", err)
	}

	// Renaming a primary key index is refused.
	liteOK(t, b.Create(ctx, "codes", func(t *Blueprint) { t.String("code").Primary() }))
	pk, err := b.GetIndexes(ctx, "codes")
	liteOK(t, err)
	if len(pk) != 1 || !pk[0].Primary {
		t.Fatalf("codes indexes = %+v", pk)
	}
	if err := b.Table(ctx, "codes", func(t *Blueprint) { t.RenameIndex(pk[0].Name, "x") }); err == nil || !strings.Contains(err.Error(), "primary keys") {
		t.Errorf("rename primary: %v", err)
	}
}

// Recreating a table keeps its rows, defaults, indexes, foreign keys and
// generated columns.
func TestSQLiteRecreationPreservesData(t *testing.T) {
	ctx := context.Background()
	must := liteMust(t)
	b := liteRealBuilder(t, "", map[string]any{"foreign_key_constraints": true})
	conn := b.Connection()
	liteOK(t, b.Create(ctx, "teams", func(t *Blueprint) { t.ID(); t.String("name") }))
	liteOK(t, b.Create(ctx, "members", func(t *Blueprint) {
		t.ID()
		t.ForeignID("team_id").Constrained().CascadeOnDelete()
		t.String("name").Collation("NOCASE")
		t.String("email").Unique()
		t.Integer("score").Default(7)
		t.Integer("double_score").StoredAs(`"score" * 2`)
		t.Index("name")
	}))
	liteExec(t, conn,
		`insert into "teams" ("name") values ('a'), ('b')`,
		`insert into "members" ("team_id", "name", "email") values (1, 'Ann', 'ann@x'), (2, 'Bob', 'bob@x')`)

	liteOK(t, b.Table(ctx, "members", func(t *Blueprint) {
		t.RenameColumn("name", "full_name")
		t.Text("email").Change()
		t.String("nick").Nullable()
	}))

	rows, err := conn.SelectMaps(ctx, `select "full_name", "email", "score", "double_score" from "members" order by "id"`)
	liteOK(t, err)
	if len(rows) != 2 || rows[0]["full_name"] != "Ann" || rows[1]["email"] != "bob@x" || rows[0]["double_score"] != int64(14) {
		t.Fatalf("rows = %v", rows)
	}
	if col := liteColumn(t, b, "members", "email"); col.TypeName != "text" {
		t.Errorf("email = %+v", col)
	}
	if col := liteColumn(t, b, "members", "full_name"); col.Collation == nil || *col.Collation != "nocase" {
		t.Errorf("full_name = %+v", col)
	}
	if col := liteColumn(t, b, "members", "score"); col.Default == nil || *col.Default != "'7'" {
		t.Errorf("score = %+v", col)
	}
	if col := liteColumn(t, b, "members", "id"); !col.AutoIncrement {
		t.Errorf("id = %+v", col)
	}
	if !must(b.HasIndex(ctx, "members", []string{"email"}, "unique")) || !must(b.HasIndex(ctx, "members", []string{"full_name"})) {
		idx, _ := b.GetIndexes(ctx, "members")
		t.Errorf("indexes = %+v", idx)
	}
	fks, err := b.GetForeignKeys(ctx, "members")
	liteOK(t, err)
	if len(fks) != 1 || fks[0].ForeignTable != "teams" || fks[0].OnDelete != "cascade" || !slices.Equal(fks[0].Columns, []string{"team_id"}) {
		t.Errorf("foreign keys = %+v", fks)
	}
	// The cascade still works, so foreign keys were re-enabled.
	liteExec(t, conn, `delete from "teams" where "id" = 1`)
	if n, _ := conn.Scalar(ctx, `select count(*) from "members"`); n != int64(1) {
		t.Errorf("members after cascade = %v", n)
	}
	if v, _ := conn.Scalar(ctx, "pragma foreign_keys"); v != int64(1) {
		t.Errorf("foreign_keys = %v", v)
	}

	// Drop a foreign key and the primary key through recreation.
	liteOK(t, b.Table(ctx, "members", func(t *Blueprint) { t.DropForeign([]string{"team_id"}) }))
	if fks, _ := b.GetForeignKeys(ctx, "members"); len(fks) != 0 {
		t.Errorf("foreign keys after drop = %+v", fks)
	}
	liteOK(t, b.Create(ctx, "pairs", func(t *Blueprint) { t.Integer("a"); t.Integer("b"); t.Primary([]string{"a", "b"}) }))
	liteOK(t, b.Table(ctx, "pairs", func(t *Blueprint) { t.DropPrimary([]string{"a", "b"}) }))
	if must(b.HasIndex(ctx, "pairs", []string{"a", "b"}, "primary")) {
		t.Error("primary not dropped")
	}
	liteOK(t, b.Table(ctx, "pairs", func(t *Blueprint) { t.Primary("a") }))
	if !must(b.HasIndex(ctx, "pairs", []string{"a"}, "primary")) {
		t.Error("primary not added")
	}
	// A virtual column survives the recreation and is not copied.
	liteOK(t, b.Create(ctx, "v", func(t *Blueprint) { t.Integer("x"); t.Integer("y").VirtualAs(`"x" + 1`); t.Integer("z") }))
	liteExec(t, conn, `insert into "v" ("x", "z") values (1, 2)`)
	liteOK(t, b.Table(ctx, "v", func(t *Blueprint) { t.BigInteger("z").Change() }))
	if y, _ := conn.Scalar(ctx, `select "y" from "v"`); y != int64(2) {
		t.Errorf("virtual column = %v", y)
	}
}

// Source: tests/Integration/Database/Sqlite/DatabaseSchemaBuilderTest::testDropAllTablesWorksWithForeignKeys,
// testHasColumnAndIndexWithPrefixIndexDisabled,
// testHasColumnAndIndexWithPrefixIndexEnabled,
// testAlterTableAddForeignKeyWithPrefix,
// testAlterTableWithForeignKeyToTableNameThatNeedsQuoting,
// testAlterTableAddForeignKeyWithExpressionDefault;
// DatabaseSchemaBuilderIntegrationTest::testHasForeignKeyWithSQLiteForeignKeys,
// testHasColumnAndIndexWithPrefixIndexDisabled,
// testHasColumnAndIndexWithPrefixIndexEnabled.
func TestSQLiteSchemaBuilder(t *testing.T) {
	ctx := context.Background()
	must := liteMust(t)
	b := liteRealBuilder(t, "", map[string]any{"foreign_key_constraints": true})
	liteOK(t, b.Create(ctx, "table1", func(t *Blueprint) { t.Integer("id"); t.String("name") }))
	liteOK(t, b.Create(ctx, "table2", func(t *Blueprint) {
		t.Integer("id")
		t.String("user_id")
		t.Foreign("user_id").References("id").On("table1")
	}))
	if !must(b.HasTable(ctx, "table1")) || !must(b.HasTable(ctx, "table2")) {
		t.Fatal("tables missing")
	}
	liteOK(t, b.DropAllTables(ctx))
	if must(b.HasTable(ctx, "table1")) || must(b.HasTable(ctx, "table2")) {
		t.Error("tables not dropped")
	}

	for _, prefixed := range []bool{false, true} {
		b := liteRealBuilder(t, "example_", map[string]any{"prefix_indexes": prefixed})
		liteOK(t, b.Create(ctx, "table1", func(t *Blueprint) { t.Integer("id"); t.String("name").Index() }))
		want := "table1_name_index"
		if prefixed {
			want = "example_table1_name_index"
		}
		listing, err := b.GetIndexListing(ctx, "table1")
		liteOK(t, err)
		if !slices.Contains(listing, want) || !must(b.HasIndex(ctx, "table1", want)) || !must(b.HasColumn(ctx, "table1", "name")) {
			t.Errorf("prefix_indexes=%v: %v", prefixed, listing)
		}
	}

	b = liteRealBuilder(t, "example_", nil)
	liteOK(t, b.Create(ctx, "table1", func(t *Blueprint) { t.ID() }))
	liteOK(t, b.Create(ctx, "table2", func(t *Blueprint) { t.ID(); t.ForeignID("author_id").Constrained("table1") }))
	liteOK(t, b.Table(ctx, "table2", func(t *Blueprint) { t.ForeignID("moderator_id").Constrained("table1") }))
	fks, err := b.GetForeignKeys(ctx, "table2")
	liteOK(t, err)
	for _, col := range []string{"author_id", "moderator_id"} {
		if !slices.ContainsFunc(fks, func(fk query.ForeignKeyInfo) bool {
			return fk.ForeignTable == "example_table1" && slices.Equal(fk.ForeignColumns, []string{"id"}) && slices.Equal(fk.Columns, []string{col})
		}) {
			t.Errorf("%s foreign key missing: %+v", col, fks)
		}
	}
	if !must(b.HasForeignKey(ctx, "table2", []string{"author_id"})) || must(b.HasForeignKey(ctx, "table2", []string{"missing_id"})) {
		t.Error("HasForeignKey")
	}

	b = liteRealBuilder(t, "", nil)
	liteOK(t, b.Create(ctx, "group", func(t *Blueprint) { t.ID() }))
	liteOK(t, b.Create(ctx, "members", func(t *Blueprint) { t.ID(); t.ForeignID("group_id").Constrained("group"); t.String("name") }))
	liteOK(t, b.Table(ctx, "members", func(t *Blueprint) { t.String("name").Nullable().Change() }))
	fks, err = b.GetForeignKeys(ctx, "members")
	liteOK(t, err)
	if len(fks) != 1 || fks[0].ForeignTable != "group" || !slices.Equal(fks[0].Columns, []string{"group_id"}) {
		t.Errorf("quoted table foreign key: %+v", fks)
	}

	liteOK(t, b.Create(ctx, "items", func(t *Blueprint) { t.ID(); t.JSON("flags").Default(database.Raw("(JSON_ARRAY())")) }))
	liteOK(t, b.Table(ctx, "items", func(t *Blueprint) { t.ForeignID("item_id").Nullable().Constrained("items") }))
	fks, err = b.GetForeignKeys(ctx, "items")
	liteOK(t, err)
	if len(fks) != 1 || fks[0].ForeignTable != "items" || !slices.Equal(fks[0].Columns, []string{"item_id"}) {
		t.Errorf("items foreign keys = %+v", fks)
	}
	if col := liteColumn(t, b, "items", "flags"); col.Default == nil || *col.Default != "JSON_ARRAY()" {
		t.Errorf("flags = %+v", col)
	}
	if col := liteColumn(t, b, "items", "item_id"); !col.Nullable {
		t.Errorf("item_id = %+v", col)
	}
}

// Source: tests/Integration/Database/Sqlite/DatabaseSqliteSchemaBuilderTest::testGetTablesAndColumnListing,
// testGetViews, testGetRawIndex.
func TestSQLiteInspection(t *testing.T) {
	ctx := context.Background()
	must := liteMust(t)
	b := liteRealBuilder(t, "", nil)
	liteOK(t, b.Create(ctx, "users", func(t *Blueprint) {
		t.Integer("id")
		t.String("name")
		t.String("age")
		t.Enum("color", []string{"red", "blue"})
	}))
	tables, err := b.GetTables(ctx)
	liteOK(t, err)
	if len(tables) != 1 || tables[0].Name != "users" || tables[0].Schema != "main" || tables[0].SchemaQualifiedName != "main.users" {
		t.Fatalf("tables = %+v", tables)
	}
	cols, err := b.GetColumnListing(ctx, "users")
	liteOK(t, err)
	if !slices.Equal(cols, []string{"id", "name", "age", "color"}) {
		t.Errorf("columns = %v", cols)
	}
	if typ, err := b.GetColumnType(ctx, "users", "color", true); err != nil || !strings.HasPrefix(typ, "varchar") {
		t.Errorf("color type = %q, %v", typ, err)
	}
	liteOK(t, b.Create(ctx, "posts", func(t *Blueprint) { t.Integer("id"); t.String("title") }))
	if tables, _ := b.GetTables(ctx); len(tables) != 2 {
		t.Errorf("tables = %+v", tables)
	}
	liteOK(t, b.Drop(ctx, "posts"))

	liteExec(t, b.Connection(), "CREATE VIEW users_view\nAS\nSELECT name,age from users;")
	views, err := b.GetViews(ctx)
	liteOK(t, err)
	if len(views) != 1 || views[0].Name != "users_view" || !strings.Contains(views[0].Definition, "SELECT name,age") {
		t.Fatalf("views = %+v", views)
	}
	if !must(b.HasView(ctx, "users_view")) || !must(b.HasColumn(ctx, "users_view", "age")) {
		t.Error("HasView / view columns")
	}
	liteExec(t, b.Connection(), "DROP VIEW IF EXISTS users_view;")
	if views, _ := b.GetViews(ctx); len(views) != 0 {
		t.Errorf("views = %+v", views)
	}

	liteOK(t, b.Create(ctx, "table", func(t *Blueprint) {
		t.ID()
		t.Timestamps()
		t.RawIndex(`(strftime("%Y", created_at))`, "table_raw_index")
	}))
	idx, err := b.GetIndexes(ctx, "table")
	liteOK(t, err)
	i := slices.IndexFunc(idx, func(x query.IndexInfo) bool { return x.Name == "table_raw_index" })
	if i < 0 || len(idx[i].Columns) != 0 {
		t.Errorf("raw index = %+v", idx)
	}
	if _, err := b.GetTypes(ctx); err == nil {
		t.Error("user-defined types are not supported")
	}
	if err := b.DropAllTypes(ctx); err == nil {
		t.Error("dropping types is not supported")
	}
	if v := b.ServerVersion(ctx); compareVersions(v, "3.35") < 0 {
		t.Errorf("server version = %q", v)
	}
	if s, err := b.CurrentSchemaName(ctx); err != nil || s != "main" {
		t.Errorf("current schema = %q, %v", s, err)
	}
}

// The tables of SQLite before 3.37 are read from sqlite_master.
func TestSQLiteLegacyTableListing(t *testing.T) {
	ctx := context.Background()
	must := liteMust(t)
	b := liteBuilder(t, "", nil)
	b.SetServerVersion("3.36.0")
	liteOK(t, b.Create(ctx, "a", func(t *Blueprint) { t.Integer("id") }))
	liteExec(t, b.Connection(), `attach database ':memory:' as "other"`, `create table "other"."b" ("id" integer)`)
	tables, err := b.GetTables(ctx)
	liteOK(t, err)
	var names []string
	for _, tb := range tables {
		names = append(names, tb.SchemaQualifiedName)
	}
	if !slices.Equal(names, []string{"main.a", "other.b"}) {
		t.Errorf("tables = %v", names)
	}
	if !must(b.HasTable(ctx, "other.b")) || must(b.HasTable(ctx, "other.a")) {
		t.Error("HasTable with schema")
	}
}

// Source: tests/Integration/Database/SchemaBuilderSchemaNameTest (SQLite:
// an attached in-memory database as my_schema, with and without a prefix):
// testSchemas, testCreate, testRename, testDrop, testDropIfExists,
// testAddColumns, testRenameColumns, testModifyColumns, testDropColumns,
// testIndexes, testForeignKeysOnSameSchema, testHasView.
func TestSQLiteSchemaNames(t *testing.T) {
	for _, prefix := range []string{"", "example_"} {
		t.Run("prefix="+prefix, func(t *testing.T) {
			ctx := context.Background()
			must := liteMust(t)
			b := liteRealBuilder(t, prefix, map[string]any{"prefix_indexes": true})
			conn := b.Connection()
			liteExec(t, conn, "attach database ':memory:' as my_schema")
			name := func(n string) string { return prefix + n }

			schemas, err := b.GetSchemas(ctx)
			liteOK(t, err)
			var sn []string
			for _, s := range schemas {
				sn = append(sn, s.Name)
				if s.Default != (s.Name == "main") {
					t.Errorf("default schema = %+v", s)
				}
			}
			if !slices.Contains(sn, "main") || !slices.Contains(sn, "my_schema") {
				t.Errorf("schemas = %v", sn)
			}

			liteOK(t, b.Create(ctx, "my_schema.table", func(t *Blueprint) { t.ID(); t.String("title").Default("default schema title") }))
			liteOK(t, b.Create(ctx, "table", func(t *Blueprint) { t.ID(); t.String("name").Default("default name") }))
			if !must(b.HasTable(ctx, "my_schema.table")) || !must(b.HasTable(ctx, "table")) || must(b.HasTable(ctx, "my_schema.new_table")) {
				t.Fatal("HasTable")
			}
			listing, err := b.GetTableListing(ctx, true, "main", "my_schema")
			liteOK(t, err)
			if !slices.Equal(listing, []string{"main." + name("table"), "my_schema." + name("table")}) {
				t.Errorf("listing = %v", listing)
			}

			// Add, rename, modify and drop columns on both schemas.
			liteOK(t, b.Table(ctx, "my_schema.table", func(t *Blueprint) {
				t.String("name").Default("default schema name")
				t.Integer("count")
			}))
			cols, err := b.GetColumnListing(ctx, "my_schema.table")
			liteOK(t, err)
			if !slices.Equal(cols, []string{"id", "title", "name", "count"}) {
				t.Errorf("columns = %v", cols)
			}
			if c := liteColumn(t, b, "my_schema.table", "name"); c.Default == nil || !strings.Contains(*c.Default, "default schema name") {
				t.Errorf("name = %+v", c)
			}
			liteOK(t, b.Table(ctx, "my_schema.table", func(t *Blueprint) { t.RenameColumn("title", "new_title") }))
			liteOK(t, b.Table(ctx, "table", func(t *Blueprint) { t.RenameColumn("name", "new_name") }))
			if must(b.HasColumn(ctx, "my_schema.table", "title")) || !must(b.HasColumn(ctx, "my_schema.table", "new_title")) ||
				!must(b.HasColumn(ctx, "table", "new_name")) {
				t.Error("rename columns")
			}
			if c := liteColumn(t, b, "my_schema.table", "new_title"); c.Default == nil || !strings.Contains(*c.Default, "default schema title") {
				t.Errorf("new_title = %+v", c)
			}
			liteOK(t, b.Table(ctx, "my_schema.table", func(t *Blueprint) {
				t.String("name").Default("changed schema name").Change()
				t.BigInteger("count").Change()
			}))
			if c := liteColumn(t, b, "my_schema.table", "name"); c.Default == nil || !strings.Contains(*c.Default, "changed schema name") || c.TypeName != "varchar" {
				t.Errorf("modified name = %+v", c)
			}
			if typ, _ := b.GetColumnType(ctx, "my_schema.table", "count"); typ != "integer" {
				t.Errorf("count type = %q", typ)
			}
			liteOK(t, b.DropColumns(ctx, "my_schema.table", "name", "count"))
			if !must(b.HasColumns(ctx, "my_schema.table", "id", "new_title")) || must(b.HasColumn(ctx, "my_schema.table", "count")) {
				t.Error("drop columns")
			}

			// Indexes.
			for _, table := range []string{"my_schema.idx", "idx"} {
				liteOK(t, b.Create(ctx, table, func(t *Blueprint) {
					t.String("code").Primary()
					t.String("email").Unique()
					t.Integer("name").Index()
					t.Integer("title").Index()
				}))
				if !must(b.HasIndex(ctx, table, []string{"code"}, "primary")) ||
					!must(b.HasIndex(ctx, table, []string{"email"}, "unique")) ||
					!must(b.HasIndex(ctx, table, []string{"name"})) {
					idx, _ := b.GetIndexes(ctx, table)
					t.Errorf("%s indexes = %+v", table, idx)
				}
				titleIndex := strings.ReplaceAll(strings.ReplaceAll(table, "my_schema.", "my_schema."+prefix), ".", "_")
				if table == "idx" {
					titleIndex = prefix + "idx"
				}
				titleIndex += "_title_index"
				liteOK(t, b.Table(ctx, table, func(t *Blueprint) { t.RenameIndex(titleIndex, "new_index_name") }))
				if !must(b.HasIndex(ctx, table, "new_index_name")) || must(b.HasIndex(ctx, table, titleIndex)) {
					idx, _ := b.GetIndexes(ctx, table)
					t.Errorf("%s rename index %s: %+v", table, titleIndex, idx)
				}
				liteOK(t, b.Table(ctx, table, func(t *Blueprint) {
					t.DropPrimary([]string{"code"})
					t.DropUnique([]string{"email"})
					t.DropIndex([]string{"name"})
					t.DropIndex("new_index_name")
				}))
				if l, _ := b.GetIndexListing(ctx, table); len(l) != 0 {
					t.Errorf("%s indexes left: %v", table, l)
				}
			}

			// Foreign keys within the attached schema.
			liteOK(t, b.Create(ctx, "my_schema.my_tables", func(t *Blueprint) { t.ID() }))
			liteOK(t, b.Create(ctx, "my_schema.fk", func(t *Blueprint) { t.ID(); t.ForeignID("my_table_id").Constrained() }))
			liteOK(t, b.Create(ctx, "my_schema.second", func(t *Blueprint) {
				t.UnsignedBigInteger("table_id")
				t.Foreign("table_id").References("id").On("fk")
			}))
			fks, err := b.GetForeignKeys(ctx, "my_schema.fk")
			liteOK(t, err)
			if len(fks) != 1 || fks[0].ForeignTable != name("my_tables") || fks[0].ForeignSchema != "my_schema" || !slices.Equal(fks[0].ForeignColumns, []string{"id"}) {
				t.Errorf("fk = %+v", fks)
			}
			fks, err = b.GetForeignKeys(ctx, "my_schema.second")
			liteOK(t, err)
			if len(fks) != 1 || fks[0].ForeignTable != name("fk") || !slices.Equal(fks[0].Columns, []string{"table_id"}) {
				t.Errorf("second = %+v", fks)
			}
			liteOK(t, b.Table(ctx, "my_schema.fk", func(t *Blueprint) { t.DropForeign([]string{"my_table_id"}) }))
			if fks, _ := b.GetForeignKeys(ctx, "my_schema.fk"); len(fks) != 0 {
				t.Errorf("fk after drop = %+v", fks)
			}

			// Views.
			wrap := func(tbl string) string {
				c := b.compiler(ctx)
				return c.WrapTable(tbl)
			}
			liteExec(t, conn, "create view "+wrap("my_schema.view")+" (name) as select 1", "create view "+wrap("my_view")+" (name) as select 1")
			if !must(b.HasView(ctx, "my_schema.view")) || !must(b.HasView(ctx, "my_view")) ||
				!must(b.HasColumn(ctx, "my_schema.view", "name")) || !must(b.HasColumn(ctx, "my_view", "name")) {
				t.Error("views")
			}
			views, err := b.GetViews(ctx, "main", "my_schema")
			liteOK(t, err)
			var vn []string
			for _, v := range views {
				vn = append(vn, v.SchemaQualifiedName)
			}
			if !slices.Equal(vn, []string{"main." + name("my_view"), "my_schema." + name("view")}) {
				t.Errorf("views = %v", vn)
			}
			liteExec(t, conn, "drop view "+wrap("my_schema.view"), "drop view "+wrap("my_view"))
			if must(b.HasView(ctx, "my_schema.view")) || must(b.HasView(ctx, "my_view")) {
				t.Error("views not dropped")
			}

			// Rename and drop tables.
			liteOK(t, b.Rename(ctx, "my_schema.table", "new_table"))
			liteOK(t, b.Rename(ctx, "table", "my_table"))
			if !must(b.HasTable(ctx, "my_schema.new_table")) || must(b.HasTable(ctx, "my_schema.table")) ||
				!must(b.HasTable(ctx, "my_table")) || must(b.HasTable(ctx, "table")) {
				t.Error("rename tables")
			}
			liteOK(t, b.Drop(ctx, "my_schema.new_table"))
			liteOK(t, b.DropIfExists(ctx, "my_schema.fake_table"))
			if must(b.HasTable(ctx, "my_schema.new_table")) || !must(b.HasTable(ctx, "my_table")) {
				t.Error("drop")
			}
			if err := b.DropIfExists(ctx, "fake_schema.table"); err == nil {
				// SQLite reports an unknown database; the source framework's
				// test only runs this on servers that ignore it.
				t.Log("dropIfExists on an unknown schema succeeded")
			}
		})
	}
}

// Dropping everything: a database file is emptied, an in-memory database
// has its catalog rewritten, and views are deleted from sqlite_master.
func TestSQLiteDropAll(t *testing.T) {
	ctx := context.Background()
	must := liteMust(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "app.sqlite")

	b := liteRealBuilder(t, "", nil)
	liteOK(t, b.CreateDatabase(ctx, path))
	if fi, err := os.Stat(path); err != nil || fi.Size() != 0 {
		t.Fatalf("created database: %v %v", fi, err)
	}
	liteOK(t, b.DropDatabaseIfExists(ctx, path))
	liteOK(t, b.DropDatabaseIfExists(ctx, path))
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("database not dropped: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "keep"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := b.DropDatabaseIfExists(ctx, dir); err == nil {
		t.Error("removing a non-empty directory should fail")
	}

	liteOK(t, b.CreateDatabase(ctx, path))
	fb := liteRealBuilder(t, "", map[string]any{"database": path})
	liteOK(t, fb.Create(ctx, "a", func(t *Blueprint) { t.ID() }))
	liteExec(t, fb.Connection(), `create view "va" as select 1 as x`)
	liteOK(t, fb.DropAllViews(ctx))
	if must(fb.HasView(ctx, "va")) || !must(fb.HasTable(ctx, "a")) {
		t.Error("file: drop all views")
	}
	liteOK(t, fb.DropAllTables(ctx))
	if fi, err := os.Stat(path); err != nil || fi.Size() != 0 {
		t.Errorf("file not emptied: %v %v", fi, err)
	}

	mb := liteRealBuilder(t, "", nil)
	liteOK(t, mb.Create(ctx, "a", func(t *Blueprint) { t.ID(); t.String("n").Index() }))
	liteExec(t, mb.Connection(), `create view "va" as select 1 as x`)
	liteOK(t, mb.DropAllViews(ctx))
	if must(mb.HasView(ctx, "va")) || !must(mb.HasTable(ctx, "a")) {
		t.Error("memory: drop all views")
	}
	liteOK(t, mb.DropAllTables(ctx))
	if must(mb.HasTable(ctx, "a")) {
		t.Error("memory: drop all tables")
	}
	liteOK(t, mb.Create(ctx, "a", func(t *Blueprint) { t.ID() }))

	// An attached file is emptied too.
	other := filepath.Join(dir, "other.sqlite")
	liteOK(t, mb.CreateDatabase(ctx, other))
	liteExec(t, mb.Connection(), "attach database '"+filepath.ToSlash(other)+"' as other", `create table "other"."t" ("id" integer)`)
	if p, err := (SQLiteDialect{}).schemaPath(ctx, mb, "other"); err != nil || !strings.HasSuffix(filepath.ToSlash(p), "other.sqlite") {
		t.Errorf("schema path = %q, %v", p, err)
	}
	if p, _ := (SQLiteDialect{}).schemaPath(ctx, mb, "missing"); p != "" {
		t.Errorf("missing schema path = %q", p)
	}
}

// Foreign key constraints can be switched off and on, and DDL can be
// pretended.
func TestSQLiteForeignKeyConstraintsAndPretend(t *testing.T) {
	ctx := context.Background()
	must := liteMust(t)
	b := liteRealBuilder(t, "", map[string]any{"foreign_key_constraints": true})
	conn := b.Connection()
	liteOK(t, b.WithoutForeignKeyConstraints(ctx, func(ctx context.Context) error {
		v, err := conn.Scalar(ctx, "pragma foreign_keys")
		if v != int64(0) {
			t.Errorf("inside = %v", v)
		}
		return err
	}))
	if v, _ := conn.Scalar(ctx, "pragma foreign_keys"); v != int64(1) {
		t.Errorf("after = %v", v)
	}
	if v, err := (SQLiteDialect{}).Pragma(ctx, b, "foreign_keys"); err != nil || v != int64(1) {
		t.Errorf("pragma = %v, %v", v, err)
	}

	logged, err := conn.Pretend(ctx, func(ctx context.Context) error {
		return b.Create(ctx, "ghost", func(t *Blueprint) { t.ID() })
	})
	liteOK(t, err)
	if len(logged) != 1 || !strings.HasPrefix(logged[0].SQL, `create table "ghost"`) || must(b.HasTable(ctx, "ghost")) {
		t.Errorf("pretend = %+v", logged)
	}
}
