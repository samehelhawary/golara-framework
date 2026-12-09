package schema

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/database"
)

// liteDB opens an in-memory SQLite connection (foreign key checks off, as
// SQLite's default) with the given prefix and options.
func liteDB(t *testing.T, prefix string, options map[string]any) *database.Connection {
	t.Helper()
	cfg := map[string]any{"driver": "sqlite", "database": ":memory:", "prefix": prefix}
	for k, v := range options {
		cfg[k] = v
	}
	parsed, err := database.ParseConnectionConfig("sqlite", cfg)
	if err != nil {
		t.Fatal(err)
	}
	c, err := database.Open(parsed)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Disconnect() })
	return c
}

// liteBuilder returns the registered SQLite builder on a fresh in-memory
// database, reporting server version 3.35 like the source framework's
// grammar tests.
func liteBuilder(t *testing.T, prefix string, options map[string]any) *Builder {
	t.Helper()
	b := For(liteDB(t, prefix, options))
	if err := b.Err(); err != nil {
		t.Fatal(err)
	}
	b.SetServerVersion("3.35")
	return b
}

// liteSQL compiles a blueprint on a fresh SQLite builder.
func liteSQL(t *testing.T, table string, fn func(*Blueprint)) []string {
	t.Helper()
	return sqlOf(t, liteBuilder(t, "", nil), table, fn)
}

// liteErr compiles a blueprint and returns its error.
func liteErr(t *testing.T, b *Builder, table string, fn func(*Blueprint)) error {
	t.Helper()
	_, err := b.Blueprint(table, fn).ToSQL(context.Background())
	return err
}

func liteExec(t *testing.T, c *database.Connection, stmts ...string) {
	t.Helper()
	for _, s := range stmts {
		if err := c.Statement(context.Background(), s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
}

// Source: DatabaseSQLiteSchemaGrammarTest::testBasicCreateTable,
// testCreateTemporaryTable, testDropTable, testDropTableIfExists,
// testDropUnique, testDropIndex, testDropIndexWithSchema, testRenameTable,
// testAddingPrimaryKey, testAddingForeignKey, testAddingUniqueKey,
// testAddingIndex, testAddingUniqueKeyWithSchema, testAddingIndexWithSchema,
// testAddingRawIndex, testDroppingColumnsWorks.
func TestSQLiteTableCommands(t *testing.T) {
	eq(t, liteSQL(t, "users", func(t *Blueprint) { t.Create(); t.Increments("id"); t.String("email") }),
		`create table "users" ("id" integer primary key autoincrement not null, "email" varchar not null)`)
	eq(t, liteSQL(t, "users", func(t *Blueprint) { t.Increments("id"); t.String("email") }),
		`alter table "users" add column "id" integer primary key autoincrement not null`,
		`alter table "users" add column "email" varchar not null`)
	eq(t, liteSQL(t, "users", func(t *Blueprint) { t.Create(); t.Temporary(); t.Increments("id"); t.String("email") }),
		`create temporary table "users" ("id" integer primary key autoincrement not null, "email" varchar not null)`)
	eq(t, liteSQL(t, "users", func(t *Blueprint) { t.Drop() }), `drop table "users"`)
	eq(t, liteSQL(t, "users", func(t *Blueprint) { t.DropIfExists() }), `drop table if exists "users"`)
	eq(t, liteSQL(t, "users", func(t *Blueprint) { t.DropUnique("foo") }), `drop index "foo"`)
	eq(t, liteSQL(t, "users", func(t *Blueprint) { t.DropIndex("foo") }), `drop index "foo"`)
	eq(t, liteSQL(t, "my_schema.users", func(t *Blueprint) { t.DropIndex("foo") }), `drop index "my_schema"."foo"`)
	eq(t, liteSQL(t, "users", func(t *Blueprint) { t.Rename("foo") }), `alter table "users" rename to "foo"`)
	eq(t, liteSQL(t, "users", func(t *Blueprint) { t.Create(); t.String("foo").Primary() }),
		`create table "users" ("foo" varchar not null, primary key ("foo"))`)
	eq(t, liteSQL(t, "users", func(t *Blueprint) {
		t.Create()
		t.String("foo").Primary()
		t.String("order_id")
		t.Foreign("order_id").References("id").On("orders")
	}), `create table "users" ("foo" varchar not null, "order_id" varchar not null, foreign key("order_id") references "orders"("id"), primary key ("foo"))`)
	eq(t, liteSQL(t, "users", func(t *Blueprint) { t.Unique("foo", "bar") }), `create unique index "bar" on "users" ("foo")`)
	eq(t, liteSQL(t, "users", func(t *Blueprint) { t.Index([]string{"foo", "bar"}, "baz") }), `create index "baz" on "users" ("foo", "bar")`)
	eq(t, liteSQL(t, "foo.users", func(t *Blueprint) { t.Unique("foo", "bar") }), `create unique index "foo"."bar" on "users" ("foo")`)
	eq(t, liteSQL(t, "foo.users", func(t *Blueprint) { t.Index([]string{"foo", "bar"}, "baz") }), `create index "foo"."baz" on "users" ("foo", "bar")`)
	eq(t, liteSQL(t, "users", func(t *Blueprint) { t.RawIndex("(function(column))", "raw_index") }),
		`create index "raw_index" on "users" ((function(column)))`)
	eq(t, liteSQL(t, "users", func(t *Blueprint) { t.DropColumn("name") }), `alter table "users" drop column "name"`)
	eq(t, liteSQL(t, "users", func(t *Blueprint) {
		t.Create()
		t.String("a")
		t.Foreign("a").References("id").On("x").CascadeOnDelete().CascadeOnUpdate()
	}), `create table "users" ("a" varchar not null, foreign key("a") references "x"("id") on delete cascade on update cascade)`)
	eq(t, sqlOf(t, liteBuilder(t, "p_", nil), "users", func(t *Blueprint) { t.Index("a", "i"); t.DropColumn("a", "b") }),
		`create index "i" on "p_users" ("a")`, `alter table "p_users" drop column "a"`, `alter table "p_users" drop column "b"`)
}

// Source: DatabaseSQLiteSchemaGrammarTest::testDropSpatialIndex,
// testAddingSpatialIndex, testAddingFluentSpatialIndex, and
// tests/Integration/Database/Sqlite/DatabaseSchemaBlueprintTest::testItEnsuresDroppingForeignKeyIsAvailable.
func TestSQLiteUnsupportedCommands(t *testing.T) {
	b := liteBuilder(t, "", nil)
	for name, fn := range map[string]func(*Blueprint){
		"dropSpatialIndex":     func(t *Blueprint) { t.DropSpatialIndex([]string{"coordinates"}) },
		"spatialIndex":         func(t *Blueprint) { t.SpatialIndex("coordinates") },
		"fluentSpatialIndex":   func(t *Blueprint) { t.Geometry("coordinates").SpatialIndex() },
		"dropForeignByName":    func(t *Blueprint) { t.DropForeign("something") },
		"computed":             func(t *Blueprint) { t.Computed("c", "1 + 1") },
		"fulltext":             func(t *Blueprint) { t.FullText("body") },
		"vector":               func(t *Blueprint) { t.Vector("v", 3) },
		"renameMissingIndex":   func(t *Blueprint) { t.RenameIndex("missing", "other") },
		"threePartReferences!": nil,
	} {
		if fn == nil {
			continue
		}
		var unsupported *UnsupportedError
		err := liteErr(t, b, "geo", fn)
		switch name {
		case "dropSpatialIndex", "spatialIndex", "fluentSpatialIndex":
			if !errors.Is(err, errSQLiteSpatialIndexes) {
				t.Errorf("%s: %v", name, err)
			}
		case "dropForeignByName":
			if !errors.As(err, &unsupported) || unsupported.Feature != "dropping foreign keys by name" {
				t.Errorf("%s: %v", name, err)
			}
		case "computed":
			if !errors.Is(err, errSQLiteComputed) {
				t.Errorf("%s: %v", name, err)
			}
		default:
			if err == nil {
				t.Errorf("%s: no error", name)
			}
		}
	}
	if err := liteErr(t, b, "a.b.c", func(t *Blueprint) { t.Index("x") }); err == nil {
		t.Error("three-part reference accepted")
	}
}

// Source: DatabaseSQLiteSchemaGrammarTest::testAddingIncrementingID,
// testAddingSmallIncrementingID, testAddingMediumIncrementingID,
// testAddingID, testAddingBigIncrementingID, testAddingString,
// testAddingText, testAddingBigInteger, testAddingInteger,
// testAddingMediumInteger, testAddingTinyInteger, testAddingSmallInteger,
// testAddingFloat, testAddingDouble, testAddingDecimal, testAddingBoolean,
// testAddingEnum, testAddingJson, testAddingJsonb, testAddingDate,
// testAddingDateWithDefaultCurrent, testAddingYear,
// testAddingYearWithDefaultCurrent, testAddingDateTime*,
// testAddingTime*, testAddingTimestamp*, testAddingTimestamps(Tz),
// testAddingRememberToken, testAddingBinary, testAddingUuid*,
// testAddingIpAddress*, testAddingMacAddress*, testAddingGeometry;
// DatabaseSchemaBlueprintTest::testDefaultCurrentDate,
// testDefaultCurrentDateTime, testDefaultCurrentTimestamp,
// testDefaultCurrentYear, testRenameColumn, testDropColumn,
// testTinyTextColumn, testTinyTextNullableColumn, testRawColumn (SQLite
// assertions).
func TestSQLiteColumnTypes(t *testing.T) {
	add := func(table, def string) string { return `alter table "` + table + `" add column ` + def }
	cases := []struct {
		name string
		fn   func(*Blueprint)
		want []string
	}{
		{"testAddingIncrementingID", func(t *Blueprint) { t.Increments("id") }, []string{add("users", `"id" integer primary key autoincrement not null`)}},
		{"testAddingSmallIncrementingID", func(t *Blueprint) { t.SmallIncrements("id") }, []string{add("users", `"id" integer primary key autoincrement not null`)}},
		{"testAddingMediumIncrementingID", func(t *Blueprint) { t.MediumIncrements("id") }, []string{add("users", `"id" integer primary key autoincrement not null`)}},
		{"testAddingTinyIncrementingID", func(t *Blueprint) { t.TinyIncrements("id") }, []string{add("users", `"id" integer primary key autoincrement not null`)}},
		{"testAddingID", func(t *Blueprint) { t.ID() }, []string{add("users", `"id" integer primary key autoincrement not null`)}},
		{"testAddingID foo", func(t *Blueprint) { t.ID("foo") }, []string{add("users", `"foo" integer primary key autoincrement not null`)}},
		{"testAddingBigIncrementingID", func(t *Blueprint) { t.BigIncrements("id") }, []string{add("users", `"id" integer primary key autoincrement not null`)}},
		{"testAddingString", func(t *Blueprint) { t.String("foo") }, []string{add("users", `"foo" varchar not null`)}},
		{"testAddingString 100", func(t *Blueprint) { t.String("foo", 100) }, []string{add("users", `"foo" varchar not null`)}},
		{"testAddingString default", func(t *Blueprint) { t.String("foo", 100).Nullable().Default("bar") }, []string{add("users", `"foo" varchar default 'bar'`)}},
		{"testAddingChar", func(t *Blueprint) { t.Char("foo", 2) }, []string{add("users", `"foo" varchar not null`)}},
		{"testAddingText", func(t *Blueprint) { t.Text("foo") }, []string{add("users", `"foo" text not null`)}},
		{"testAddingMediumText", func(t *Blueprint) { t.MediumText("foo") }, []string{add("users", `"foo" text not null`)}},
		{"testAddingLongText", func(t *Blueprint) { t.LongText("foo") }, []string{add("users", `"foo" text not null`)}},
		{"testAddingBigInteger", func(t *Blueprint) { t.BigInteger("foo") }, []string{add("users", `"foo" integer not null`)}},
		{"testAddingBigInteger auto", func(t *Blueprint) { t.BigInteger("foo").AutoIncrement() }, []string{add("users", `"foo" integer primary key autoincrement not null`)}},
		{"testAddingInteger", func(t *Blueprint) { t.Integer("foo") }, []string{add("users", `"foo" integer not null`)}},
		{"testAddingInteger auto", func(t *Blueprint) { t.Integer("foo").AutoIncrement() }, []string{add("users", `"foo" integer primary key autoincrement not null`)}},
		{"testAddingMediumInteger", func(t *Blueprint) { t.MediumInteger("foo") }, []string{add("users", `"foo" integer not null`)}},
		{"testAddingMediumInteger auto", func(t *Blueprint) { t.MediumInteger("foo").AutoIncrement() }, []string{add("users", `"foo" integer primary key autoincrement not null`)}},
		{"testAddingTinyInteger", func(t *Blueprint) { t.TinyInteger("foo") }, []string{add("users", `"foo" integer not null`)}},
		{"testAddingTinyInteger auto", func(t *Blueprint) { t.TinyInteger("foo").AutoIncrement() }, []string{add("users", `"foo" integer primary key autoincrement not null`)}},
		{"testAddingSmallInteger", func(t *Blueprint) { t.SmallInteger("foo") }, []string{add("users", `"foo" integer not null`)}},
		{"testAddingSmallInteger auto", func(t *Blueprint) { t.SmallInteger("foo").AutoIncrement() }, []string{add("users", `"foo" integer primary key autoincrement not null`)}},
		{"testAddingFloat", func(t *Blueprint) { t.Float("foo", 5) }, []string{add("users", `"foo" float not null`)}},
		{"testAddingDouble", func(t *Blueprint) { t.Double("foo") }, []string{add("users", `"foo" double not null`)}},
		{"testAddingDecimal", func(t *Blueprint) { t.Decimal("foo", 5, 2) }, []string{add("users", `"foo" numeric not null`)}},
		{"testAddingBoolean", func(t *Blueprint) { t.Boolean("foo") }, []string{add("users", `"foo" tinyint(1) not null`)}},
		{"testAddingEnum", func(t *Blueprint) { t.Enum("role", []string{"member", "admin"}); t.Enum("status", []string{"bar"}) }, []string{
			add("users", `"role" varchar check ("role" in ('member', 'admin')) not null`),
			add("users", `"status" varchar check ("status" in ('bar')) not null`),
		}},
		{"testAddingJson", func(t *Blueprint) { t.JSON("foo") }, []string{add("users", `"foo" text not null`)}},
		{"testAddingJsonb", func(t *Blueprint) { t.JSONB("foo") }, []string{add("users", `"foo" text not null`)}},
		{"testAddingDate", func(t *Blueprint) { t.Date("foo") }, []string{add("users", `"foo" date not null`)}},
		{"testAddingDateWithDefaultCurrent", func(t *Blueprint) { t.Date("foo").UseCurrent() }, []string{add("users", `"foo" date not null default CURRENT_DATE`)}},
		{"testAddingYear", func(t *Blueprint) { t.Year("birth_year") }, []string{add("users", `"birth_year" integer not null`)}},
		{"testAddingYearWithDefaultCurrent", func(t *Blueprint) { t.Year("birth_year").UseCurrent() }, []string{add("users", `"birth_year" integer not null default (CAST(strftime('%Y', 'now') AS INTEGER))`)}},
		{"testAddingDateTime", func(t *Blueprint) { t.DateTime("created_at") }, []string{add("users", `"created_at" datetime not null`)}},
		{"testAddingDateTimeWithPrecision", func(t *Blueprint) { t.DateTime("created_at", 1) }, []string{add("users", `"created_at" datetime not null`)}},
		{"testAddingDateTimeTz", func(t *Blueprint) { t.DateTimeTz("created_at") }, []string{add("users", `"created_at" datetime not null`)}},
		{"testAddingDateTimeTzWithPrecision", func(t *Blueprint) { t.DateTimeTz("created_at", 1) }, []string{add("users", `"created_at" datetime not null`)}},
		{"testAddingTime", func(t *Blueprint) { t.Time("created_at") }, []string{add("users", `"created_at" time not null`)}},
		{"testAddingTimeWithPrecision", func(t *Blueprint) { t.Time("created_at", 1) }, []string{add("users", `"created_at" time not null`)}},
		{"testAddingTimeTz", func(t *Blueprint) { t.TimeTz("created_at") }, []string{add("users", `"created_at" time not null`)}},
		{"testAddingTimeTzWithPrecision", func(t *Blueprint) { t.TimeTz("created_at", 1) }, []string{add("users", `"created_at" time not null`)}},
		{"testAddingTimestamp", func(t *Blueprint) { t.Timestamp("created_at") }, []string{add("users", `"created_at" datetime not null`)}},
		{"testAddingTimestampWithPrecision", func(t *Blueprint) { t.Timestamp("created_at", 1) }, []string{add("users", `"created_at" datetime not null`)}},
		{"testAddingTimestampTz", func(t *Blueprint) { t.TimestampTz("created_at") }, []string{add("users", `"created_at" datetime not null`)}},
		{"testAddingTimestampTzWithPrecision", func(t *Blueprint) { t.TimestampTz("created_at", 1) }, []string{add("users", `"created_at" datetime not null`)}},
		{"testAddingTimestamps", func(t *Blueprint) { t.Timestamps() }, []string{add("users", `"created_at" datetime`), add("users", `"updated_at" datetime`)}},
		{"testAddingTimestampsTz", func(t *Blueprint) { t.TimestampsTz() }, []string{add("users", `"created_at" datetime`), add("users", `"updated_at" datetime`)}},
		{"testAddingRememberToken", func(t *Blueprint) { t.RememberToken() }, []string{add("users", `"remember_token" varchar`)}},
		{"testAddingBinary", func(t *Blueprint) { t.Binary("foo") }, []string{add("users", `"foo" blob not null`)}},
		{"testAddingUuid", func(t *Blueprint) { t.UUID("foo") }, []string{add("users", `"foo" varchar not null`)}},
		{"testAddingUuidDefaultsColumnName", func(t *Blueprint) { t.UUID() }, []string{add("users", `"uuid" varchar not null`)}},
		{"testAddingUlid", func(t *Blueprint) { t.ULID("foo") }, []string{add("users", `"foo" varchar not null`)}},
		{"testAddingIpAddress", func(t *Blueprint) { t.IPAddress("foo") }, []string{add("users", `"foo" varchar not null`)}},
		{"testAddingIpAddressDefaultsColumnName", func(t *Blueprint) { t.IPAddress() }, []string{add("users", `"ip_address" varchar not null`)}},
		{"testAddingMacAddress", func(t *Blueprint) { t.MACAddress("foo") }, []string{add("users", `"foo" varchar not null`)}},
		{"testAddingMacAddressDefaultsColumnName", func(t *Blueprint) { t.MACAddress() }, []string{add("users", `"mac_address" varchar not null`)}},
		{"testAddingGeography", func(t *Blueprint) { t.Geography("coordinates") }, []string{add("users", `"coordinates" geometry not null`)}},
		{"testAddingCollated", func(t *Blueprint) { t.String("foo").Collation("NOCASE") }, []string{add("users", `"foo" varchar not null collate 'NOCASE'`)}},
		{"testAddingBoolDefault", func(t *Blueprint) { t.Boolean("foo").Default(true) }, []string{add("users", `"foo" tinyint(1) not null default '1'`)}},
		// DatabaseSchemaBlueprintTest (SQLite assertions).
		{"testDefaultCurrentDateTime", func(t *Blueprint) { t.DateTime("created").UseCurrent() }, []string{add("users", `"created" datetime not null default CURRENT_TIMESTAMP`)}},
		{"testDefaultCurrentTimestamp", func(t *Blueprint) { t.Timestamp("created").UseCurrent() }, []string{add("users", `"created" datetime not null default CURRENT_TIMESTAMP`)}},
		{"testRenameColumn", func(t *Blueprint) { t.RenameColumn("foo", "bar") }, []string{`alter table "users" rename column "foo" to "bar"`}},
		{"testDropColumn", func(t *Blueprint) { t.DropColumn("foo") }, []string{`alter table "users" drop column "foo"`}},
		{"testTinyTextColumn", func(t *Blueprint) { t.TinyText("note") }, []string{add("users", `"note" text not null`)}},
		{"testTinyTextNullableColumn", func(t *Blueprint) { t.TinyText("note").Nullable() }, []string{add("users", `"note" text`)}},
		{"testRawColumn", func(t *Blueprint) { t.RawColumn("legacy_boolean", "INT(1)").Nullable() }, []string{add("users", `"legacy_boolean" INT(1)`)}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) { eq(t, liteSQL(t, "users", tc.fn), tc.want...) })
	}
	geo := liteSQL(t, "geo", func(t *Blueprint) { t.Geometry("coordinates") })
	eq(t, geo, `alter table "geo" add column "coordinates" geometry not null`)
}

// Source: DatabaseSQLiteSchemaGrammarTest::testAddingNativeJson,
// testAddingNativeJsonb.
func TestSQLiteNativeJSON(t *testing.T) {
	b := liteBuilder(t, "", map[string]any{"use_native_json": true, "use_native_jsonb": true})
	eq(t, sqlOf(t, b, "users", func(t *Blueprint) { t.JSON("foo"); t.JSONB("bar") }),
		`alter table "users" add column "foo" json not null`, `alter table "users" add column "bar" jsonb not null`)
}

// Source: DatabaseSQLiteSchemaGrammarTest::testAddingGeneratedColumn,
// testAddingGeneratedColumnByExpression, testCreateTableWithVirtualAsColumn,
// testCreateTableWithVirtualAsColumnWhenJsonColumnHasArrayKey,
// testCreateTableWithStoredAsColumn.
func TestSQLiteGeneratedColumns(t *testing.T) {
	eq(t, liteSQL(t, "products", func(t *Blueprint) {
		t.Create()
		t.Integer("price")
		t.Integer("discounted_virtual").VirtualAs(`"price" - 5`)
		t.Integer("discounted_stored").StoredAs(`"price" - 5`)
	}), `create table "products" ("price" integer not null, "discounted_virtual" integer as ("price" - 5), "discounted_stored" integer as ("price" - 5) stored)`)
	eq(t, liteSQL(t, "products", func(t *Blueprint) {
		t.Integer("price")
		t.Integer("discounted_virtual").VirtualAs(`"price" - 5`).Nullable(false)
		t.Integer("discounted_stored").StoredAs(`"price" - 5`).Nullable(false)
	}),
		`alter table "products" add column "price" integer not null`,
		`alter table "products" add column "discounted_virtual" integer not null as ("price" - 5)`,
		`alter table "products" add column "discounted_stored" integer not null as ("price" - 5) stored`)
	eq(t, liteSQL(t, "products", func(t *Blueprint) {
		t.Create()
		t.Integer("price")
		t.Integer("discounted_virtual").VirtualAs(database.Raw(`"price" - 5`))
		t.Integer("discounted_stored").StoredAs(database.Raw(`"price" - 5`))
	}), `create table "products" ("price" integer not null, "discounted_virtual" integer as ("price" - 5), "discounted_stored" integer as ("price" - 5) stored)`)

	eq(t, liteSQL(t, "users", func(t *Blueprint) {
		t.Create()
		t.String("my_column")
		t.String("my_other_column").VirtualAs("my_column")
	}), `create table "users" ("my_column" varchar not null, "my_other_column" varchar as (my_column))`)
	eq(t, liteSQL(t, "users", func(t *Blueprint) {
		t.Create()
		t.String("my_json_column")
		t.String("my_other_column").VirtualAsJSON("my_json_column->some_attribute")
	}), `create table "users" ("my_json_column" varchar not null, "my_other_column" varchar as (json_extract("my_json_column", '$."some_attribute"')))`)
	eq(t, liteSQL(t, "users", func(t *Blueprint) {
		t.Create()
		t.String("my_json_column")
		t.String("my_other_column").VirtualAsJSON("my_json_column->some_attribute->nested")
	}), `create table "users" ("my_json_column" varchar not null, "my_other_column" varchar as (json_extract("my_json_column", '$."some_attribute"."nested"')))`)
	eq(t, liteSQL(t, "users", func(t *Blueprint) {
		t.Create()
		t.String("my_json_column").VirtualAsJSON("my_json_column->foo[0][1]")
	}), `create table "users" ("my_json_column" varchar as (json_extract("my_json_column", '$."foo"[0][1]')))`)
	eq(t, liteSQL(t, "users", func(t *Blueprint) {
		t.Create()
		t.String("my_column")
		t.String("my_other_column").StoredAs("my_column")
	}), `create table "users" ("my_column" varchar not null, "my_other_column" varchar as (my_column) stored)`)
	eq(t, liteSQL(t, "users", func(t *Blueprint) {
		t.Create()
		t.String("my_json_column")
		t.String("my_other_column").StoredAsJSON("my_json_column->some_attribute")
	}), `create table "users" ("my_json_column" varchar not null, "my_other_column" varchar as (json_extract("my_json_column", '$."some_attribute"')) stored)`)
	eq(t, liteSQL(t, "users", func(t *Blueprint) {
		t.Create()
		t.String("my_json_column")
		t.String("my_other_column").StoredAsJSON("my_json_column->some_attribute->nested")
	}), `create table "users" ("my_json_column" varchar not null, "my_other_column" varchar as (json_extract("my_json_column", '$."some_attribute"."nested"')) stored)`)
	// A JSON path without a selector is used as is.
	eq(t, liteSQL(t, "users", func(t *Blueprint) { t.Create(); t.String("c").VirtualAsJSON("plain") }),
		`create table "users" ("c" varchar as (plain))`)
}

// Source: DatabaseSQLiteSchemaGrammarTest::testAddingForeignID,
// testAddingForeignUuid, testAddingForeignIdSpecifyingIndexNameInConstraint.
func TestSQLiteForeignIDRecreatesTable(t *testing.T) {
	for _, typ := range []string{"integer", "varchar"} {
		foreign := func(bp *Blueprint, name string) *ColumnDefinition {
			if typ == "integer" {
				return bp.ForeignID(name)
			}
			return bp.ForeignUUID(name)
		}
		got := liteSQL(t, "users", func(t *Blueprint) {
			foreign(t, "foo")
			foreign(t, "company_id").Constrained()
			foreign(t, "laravel_idea_id").Constrained()
			foreign(t, "team_id").References("id").On("teams")
			foreign(t, "team_column_id").Constrained("teams")
		})
		col := func(n string) string { return `"` + n + `" ` + typ + ` not null` }
		cols := []string{col("foo"), col("company_id")}
		fks := []string{`foreign key("company_id") references "companies"("id")`}
		rebuild := func() []string {
			names := make([]string, 0, len(cols))
			for _, c := range cols {
				names = append(names, c[:strings.Index(c, " ")])
			}
			n := strings.Join(names, ", ")
			return []string{
				`create table "__temp__users" (` + strings.Join(cols, ", ") + ", " + strings.Join(fks, ", ") + ")",
				`insert into "__temp__users" (` + n + `) select ` + n + ` from "users"`,
				`drop table "users"`,
				`alter table "__temp__users" rename to "users"`,
			}
		}
		want := []string{`alter table "users" add column ` + col("foo"), `alter table "users" add column ` + col("company_id")}
		want = append(want, rebuild()...)
		for _, next := range []struct{ col, table string }{{"laravel_idea_id", "laravel_ideas"}, {"team_id", "teams"}, {"team_column_id", "teams"}} {
			cols = append(cols, col(next.col))
			fks = append(fks, `foreign key("`+next.col+`") references "`+next.table+`"("id")`)
			want = append(want, `alter table "users" add column `+col(next.col))
			want = append(want, rebuild()...)
		}
		eq(t, got, want...)
	}

	eq(t, liteSQL(t, "users", func(t *Blueprint) { t.ForeignID("company_id").Constrained("", "", "my_index") }),
		`alter table "users" add column "company_id" integer not null`,
		`create table "__temp__users" ("company_id" integer not null, foreign key("company_id") references "companies"("id"))`,
		`insert into "__temp__users" ("company_id") select "company_id" from "users"`,
		`drop table "users"`,
		`alter table "__temp__users" rename to "users"`)
}

// Source: DatabaseSQLiteSchemaGrammarTest::testRenamingAndChangingColumnsWork,
// testRenamingAndChangingColumnsWorkWithSchema (the table is created in a
// real database instead of a mocked builder).
func TestSQLiteRenamingAndChangingColumns(t *testing.T) {
	b := liteBuilder(t, "", nil)
	liteExec(t, b.Connection(),
		`create table "users" ("name" varchar not null, "age" varchar not null)`,
		`attach database ':memory:' as my_schema`,
		`create table "my_schema"."users" ("name" varchar not null, "age" varchar not null)`)
	eq(t, sqlOf(t, b, "users", func(t *Blueprint) { t.RenameColumn("name", "first_name"); t.Integer("age").Change() }),
		`alter table "users" rename column "name" to "first_name"`,
		`create table "__temp__users" ("first_name" varchar not null, "age" integer not null)`,
		`insert into "__temp__users" ("first_name", "age") select "first_name", "age" from "users"`,
		`drop table "users"`,
		`alter table "__temp__users" rename to "users"`)
	eq(t, sqlOf(t, b, "my_schema.users", func(t *Blueprint) { t.RenameColumn("name", "first_name"); t.Integer("age").Change() }),
		`alter table "my_schema"."users" rename column "name" to "first_name"`,
		`create table "my_schema"."__temp__users" ("first_name" varchar not null, "age" integer not null)`,
		`insert into "my_schema"."__temp__users" ("first_name", "age") select "first_name", "age" from "my_schema"."users"`,
		`drop table "my_schema"."users"`,
		`alter table "my_schema"."__temp__users" rename to "users"`)
}

// Dropping a column recreates the table before SQLite 3.35; foreign key
// checks are suspended around the recreation when they are on.
func TestSQLiteLegacyDropColumnAndForeignKeyPragma(t *testing.T) {
	b := liteBuilder(t, "", map[string]any{"foreign_key_constraints": true})
	b.SetServerVersion("3.34.1")
	liteExec(t, b.Connection(), `create table "users" ("id" integer primary key autoincrement not null, "name" varchar, "age" integer)`)
	eq(t, sqlOf(t, b, "users", func(t *Blueprint) { t.DropColumn("age") }),
		`pragma foreign_keys = 0`,
		`create table "__temp__users" ("id" integer primary key autoincrement not null, "name" varchar)`,
		`insert into "__temp__users" ("id", "name") select "id", "name" from "users"`,
		`drop table "users"`,
		`alter table "__temp__users" rename to "users"`,
		`pragma foreign_keys = 1`)
	if err := b.Table(context.Background(), "users", func(t *Blueprint) { t.DropColumn("age") }); err != nil {
		t.Fatal(err)
	}
	if has, _ := b.HasColumn(context.Background(), "users", "age"); has {
		t.Error("age not dropped")
	}
}

// Source: SQLiteGrammar inspection queries (compileSchemas,
// compileTableExists, compileTables, compileLegacyTables, compileViews,
// compileColumns, compileIndexes, compileForeignKeys, compileDropAllTables,
// compileDropAllViews, compileRebuild, pragma).
func TestSQLiteCompileStatements(t *testing.T) {
	b := liteBuilder(t, "", nil)
	c := b.compiler(context.Background())
	g := SQLiteGrammar{}
	checks := map[string]string{
		g.CompileSchemas(c):                              `select name, file as path, name = 'main' as "default" from pragma_database_list order by name`,
		g.CompileTableExists(c, "", "users"):             `select exists (select 1 from "main".sqlite_master where name = 'users' and type = 'table') as "exists"`,
		g.CompileTableExists(c, "s", "users"):            `select exists (select 1 from "s".sqlite_master where name = 'users' and type = 'table') as "exists"`,
		g.CompileTables(c, nil):                          `select tl.name as name, tl.schema as schema from pragma_table_list as tl where tl.type in ('table', 'virtual') and tl.name not like 'sqlite\_%' escape '\' order by tl.schema, tl.name`,
		g.CompileTables(c, []string{"main"}):             `select tl.name as name, tl.schema as schema from pragma_table_list as tl where tl.schema = 'main' and tl.type in ('table', 'virtual') and tl.name not like 'sqlite\_%' escape '\' order by tl.schema, tl.name`,
		g.CompileTables(c, []string{"main", "x"}):        `select tl.name as name, tl.schema as schema from pragma_table_list as tl where tl.schema in ('main', 'x') and tl.type in ('table', 'virtual') and tl.name not like 'sqlite\_%' escape '\' order by tl.schema, tl.name`,
		g.CompileLegacyTables(c, "main", false):          `select name, 'main' as schema from "main".sqlite_master where type = 'table' and name not like 'sqlite\_%' escape '\' order by name`,
		g.CompileLegacyTables(c, "main", true):           `select m.tbl_name as name, 'main' as schema, sum(s.pgsize) as size from "main".sqlite_master as m join dbstat('main') as s on s.name = m.name where m.type in ('table', 'index') and m.tbl_name not like 'sqlite\_%' escape '\' group by m.tbl_name order by m.tbl_name`,
		g.CompileViews(c, nil):                           `select name, 'main' as schema, sql as definition from "main".sqlite_master where type = 'view' order by name`,
		g.CompileColumns(c, "", "users"):                 `select name, type, not "notnull" as "nullable", dflt_value as "default", pk as "primary", hidden as "extra" from pragma_table_xinfo('users', 'main') order by cid asc`,
		g.CompileForeignKeys(c, "", "posts"):             `select group_concat("from") as columns, 'main' as foreign_schema, "table" as foreign_table, group_concat("to") as foreign_columns, on_update, on_delete from (select * from pragma_foreign_key_list('posts', 'main') order by id desc, seq) group by id, "table", on_update, on_delete`,
		g.CompileDropAllTables(c, ""):                    `delete from "main".sqlite_master where type in ('table', 'index', 'trigger')`,
		g.CompileDropAllViews(c, "x"):                    `delete from "x".sqlite_master where type in ('view')`,
		g.CompileRebuild(c, ""):                          `vacuum "main"`,
		g.CompileSQLCreateStatement(c, "", "t", "table"): `select "sql" from "main".sqlite_master where type = 'table' and name = 't'`,
		g.Pragma("foreign_keys"):                         `pragma foreign_keys`,
		g.Pragma("foreign_keys", nil):                    `pragma foreign_keys`,
		g.CompileEnableForeignKeyConstraints(c):          `pragma foreign_keys = 1`,
		g.CompileDisableForeignKeyConstraints(c):         `pragma foreign_keys = 0`,
	}
	for got, want := range checks {
		if got != want {
			t.Errorf("got  %s\nwant %s", got, want)
		}
	}
	if !strings.Contains(g.CompileTablesWithSize(c, nil, true), "join dbstat(tl.schema) as s") {
		t.Error("size subquery missing")
	}
	if !strings.Contains(g.CompileIndexes(c, "", "users"), "pragma_index_info(il.name, 'main')") {
		t.Error("index listing")
	}
	if g.SupportsSchemaTransactions() || len(g.FluentCommands()) != 0 {
		t.Error("SQLite has no schema transactions or fluent commands")
	}
}
