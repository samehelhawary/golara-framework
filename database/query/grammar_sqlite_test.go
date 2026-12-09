package query

import (
	"reflect"
	"testing"

	"github.com/samehelhawary/golara-framework/database"
)

// Source: DatabaseSQLiteQueryGrammarTest::testToRawSql
func TestSQLiteToRawSQL(t *testing.T) {
	g := SQLiteGrammar{}
	got := g.SubstituteBindingsIntoRawSQL(NewCompiler(g, ""), `select * from "users" where 'Hello''World?' IS NOT NULL AND "email" = ?`, []any{"foo"})
	if want := `select * from "users" where 'Hello''World?' IS NOT NULL AND "email" = 'foo'`; got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	raw, err := lite().From("users").Where("active", true).Where("data", []byte{0xde, 0xad}).ToRawSQL()
	if err != nil {
		t.Fatal(err)
	}
	if want := `select * from "users" where "active" = 1 and "data" = x'dead'`; raw != want {
		t.Fatalf("got  %s\nwant %s", raw, want)
	}
	if s, err := g.Escape(false, false); err != nil || s != "0" {
		t.Fatalf("Escape(false) = %q %v", s, err)
	}
	if s, err := g.Escape("ab", true); err != nil || s != "x'6162'" {
		t.Fatalf("Escape(binary) = %q %v", s, err)
	}
}

func liteRecords(rows ...map[string]any) []database.Record {
	keys := []string{"name", "type", "nullable", "default", "primary", "extra", "columns", "unique", "foreign_schema", "foreign_table", "foreign_columns", "on_update", "on_delete"}
	out := make([]database.Record, len(rows))
	for i, row := range rows {
		var kv []any
		for _, k := range keys {
			if v, ok := row[k]; ok {
				kv = append(kv, k, v)
			}
		}
		out[i] = rec(kv...)
	}
	return out
}

func liteStr(s string) *string { return &s }

// Source: DatabaseSQLiteProcessorTest::testProcessColumns
func TestSQLiteProcessColumns(t *testing.T) {
	listing := liteRecords(
		map[string]any{"name": "id", "type": "INTEGER", "nullable": "0", "default": "", "primary": "1", "extra": 1},
		map[string]any{"name": "name", "type": "varchar", "nullable": "1", "default": "foo", "primary": "0", "extra": 1},
		map[string]any{"name": "is_active", "type": "tinyint(1)", "nullable": "0", "default": "1", "primary": "0", "extra": 1},
		map[string]any{"name": "with/slash", "type": "tinyint(1)", "nullable": "0", "default": "1", "primary": "0", "extra": 1},
	)
	want := []ColumnInfo{
		{Name: "id", TypeName: "integer", Type: "integer", Default: liteStr(""), AutoIncrement: true},
		{Name: "name", TypeName: "varchar", Type: "varchar", Nullable: true, Default: liteStr("foo")},
		{Name: "is_active", TypeName: "tinyint", Type: "tinyint(1)", Default: liteStr("1")},
		{Name: "with/slash", TypeName: "tinyint", Type: "tinyint(1)", Default: liteStr("1")},
	}
	if got := (SQLiteProcessor{}).ProcessColumns(listing); !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
}

// Collations and generated columns are read from the create statement.
func TestSQLiteProcessColumnsSQL(t *testing.T) {
	createSQL := `CREATE TABLE "t" ("id" integer primary key autoincrement not null, "name" varchar collate NOCASE, ` +
		`"price" numeric default (1.5) check (price > 0) collate "rtrim", "total" integer as (price * (1 + (2))) stored, "v" text as (upper(name)))`
	listing := liteRecords(
		map[string]any{"name": "id", "type": "integer", "nullable": int64(0), "default": nil, "primary": int64(1), "extra": int64(0)},
		map[string]any{"name": "name", "type": "varchar", "nullable": int64(1), "default": nil, "primary": int64(0), "extra": int64(0)},
		map[string]any{"name": "price", "type": "numeric", "nullable": int64(1), "default": "1.5", "primary": int64(0), "extra": int64(0)},
		map[string]any{"name": "total", "type": "integer", "nullable": int64(1), "default": nil, "primary": int64(0), "extra": int64(3)},
		map[string]any{"name": "v", "type": "text", "nullable": int64(1), "default": nil, "primary": int64(0), "extra": int64(2)},
	)
	got := (SQLiteProcessor{}).ProcessColumnsSQL(listing, createSQL)
	if !got[0].AutoIncrement || got[0].Collation != nil || got[0].Default != nil {
		t.Errorf("id = %+v", got[0])
	}
	if got[1].Collation == nil || *got[1].Collation != "nocase" {
		t.Errorf("name collation = %v", got[1].Collation)
	}
	if got[2].Collation == nil || *got[2].Collation != "rtrim" {
		t.Errorf("price collation = %v", got[2].Collation)
	}
	if g := got[3].Generation; g == nil || g.Type != "stored" || g.Expression == nil || *g.Expression != "price * (1 + (2))" {
		t.Errorf("total generation = %+v", g)
	}
	if g := got[4].Generation; g == nil || g.Type != "virtual" || g.Expression == nil || *g.Expression != "upper(name)" {
		t.Errorf("v generation = %+v", g)
	}
	// Two primary key columns: neither auto-increments.
	two := liteRecords(
		map[string]any{"name": "a", "type": "integer", "primary": int64(1)},
		map[string]any{"name": "b", "type": "integer", "primary": int64(2)},
	)
	for _, c := range (SQLiteProcessor{}).ProcessColumns(two) {
		if c.AutoIncrement {
			t.Errorf("%s auto-increments", c.Name)
		}
	}
	// A generated column missing from the create statement has no expression.
	gen := (SQLiteProcessor{}).ProcessColumnsSQL(liteRecords(map[string]any{"name": "g", "type": "int", "extra": int64(2)}), "")
	if gen[0].Generation == nil || gen[0].Generation.Expression != nil {
		t.Errorf("g generation = %+v", gen[0].Generation)
	}
}

func TestSQLiteProcessIndexes(t *testing.T) {
	got := (SQLiteProcessor{}).ProcessIndexes(liteRecords(
		map[string]any{"name": "PRIMARY", "columns": "id", "unique": int64(1), "primary": int64(1)},
		map[string]any{"name": "Users_Email_Unique", "columns": "email,team", "unique": int64(1), "primary": int64(0)},
		map[string]any{"name": "pk2", "columns": "", "unique": int64(0), "primary": int64(1)},
	))
	want := []IndexInfo{
		{Name: "users_email_unique", Columns: []string{"email", "team"}, Unique: true},
		{Name: "pk2", Columns: []string{}, Primary: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
	one := (SQLiteProcessor{}).ProcessIndexes(liteRecords(map[string]any{"name": "primary", "columns": "id", "unique": 1, "primary": 1}))
	if len(one) != 1 || !one[0].Primary {
		t.Fatalf("single primary dropped: %+v", one)
	}
}

func TestSQLiteProcessForeignKeys(t *testing.T) {
	got := (SQLiteProcessor{}).ProcessForeignKeys(liteRecords(map[string]any{
		"columns": "user_id,team_id", "foreign_schema": "main", "foreign_table": "users",
		"foreign_columns": "id,team", "on_update": "NO ACTION", "on_delete": "CASCADE",
	}))
	want := []ForeignKeyInfo{{
		Columns: []string{"user_id", "team_id"}, ForeignSchema: "main", ForeignTable: "users",
		ForeignColumns: []string{"id", "team"}, OnUpdate: "no action", OnDelete: "cascade",
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
}

// Group limits use row_number(), which every SQLite bundled by the
// drivers supports (3.25+).
func TestSQLiteGroupLimit(t *testing.T) {
	b := lite().From("posts").GroupLimit(2, "user_id").OrderBy("id")
	eq(t, b, `select * from (select *, row_number() over (partition by "user_id" order by "id" asc) as "laravel_row" from "posts") as "laravel_table" where "laravel_row" <= 2 order by "laravel_row"`)
}

// Expression tables and direct grammar calls.
func TestSQLiteGrammarEdges(t *testing.T) {
	updated(t, lite().From(Raw("users")).Limit(1), setFooBar,
		`update users set "email" = ?, "name" = ? where "rowid" in (select "users"."rowid" from users limit 1)`, "foo", "bar")
	b := lite().From(Raw("users"))
	if err := b.Truncate(bg); err != nil {
		t.Fatal(err)
	}
	eqCall(t, fake(b).calls[0], `delete from sqlite_sequence where name = ?`, "users")
	g := SQLiteGrammar{}
	c := NewCompiler(g, "")
	if got := g.DateBasedWhere(c, "%W", nil, &Where{Column: "d", Operator: "=", Value: 1}); got != `strftime('%W', "d") = cast(? as text)` {
		t.Fatalf("DateBasedWhere = %s", got)
	}
}
