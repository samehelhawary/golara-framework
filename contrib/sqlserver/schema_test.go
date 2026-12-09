package sqlserver

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/schema"
)

// ssSchema returns a SQL Server schema builder on a connection that is
// never opened: enough to compile.
func ssSchema(prefix string) *schema.Builder {
	conn := database.NewConnection(database.ConnectionConfig{Name: "sqlsrv", Driver: DriverName, Prefix: prefix, Options: map[string]any{}}, nil, nil)
	return schema.For(conn)
}

// ssSQL compiles a blueprint built by fn.
func ssSQL(t *testing.T, prefix, table string, fn func(*schema.Blueprint)) []string {
	t.Helper()
	stmts, err := ssSchema(prefix).Blueprint(table, fn).ToSQL(context.Background())
	if err != nil {
		t.Fatalf("ToSQL: %v", err)
	}
	return stmts
}

func ssEq(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("statements differ\n got: %q\nwant: %q", got, want)
	}
}

func ssContains(t *testing.T, got []string, n int, want string) {
	t.Helper()
	if len(got) != n || !strings.Contains(got[n-1], want) {
		t.Errorf("statements %q: want %d with the last containing %q", got, n, want)
	}
}

// Source: DatabaseSqlServerSchemaGrammarTest::testBasicCreateTable
func TestSchemaBasicCreateTable(t *testing.T) {
	cols := func(bp *schema.Blueprint) {
		bp.Increments("id")
		bp.String("email")
	}
	ssEq(t, ssSQL(t, "", "users", func(bp *schema.Blueprint) { bp.Create(); cols(bp) }),
		`create table "users" ("id" int not null identity primary key, "email" nvarchar(255) not null)`)
	ssEq(t, ssSQL(t, "", "users", cols),
		`alter table "users" add "id" int not null identity primary key`,
		`alter table "users" add "email" nvarchar(255) not null`)
	ssEq(t, ssSQL(t, "prefix_", "users", func(bp *schema.Blueprint) { bp.Create(); cols(bp) }),
		`create table "prefix_users" ("id" int not null identity primary key, "email" nvarchar(255) not null)`)
}

// Source: DatabaseSqlServerSchemaGrammarTest::testCreateTemporaryTable, testCreateTemporaryTableWithPrefix
func TestSchemaCreateTemporaryTable(t *testing.T) {
	fn := func(bp *schema.Blueprint) {
		bp.Create()
		bp.Temporary()
		bp.Increments("id")
		bp.String("email")
	}
	ssEq(t, ssSQL(t, "", "users", fn), `create table "#users" ("id" int not null identity primary key, "email" nvarchar(255) not null)`)
	ssEq(t, ssSQL(t, "prefix_", "users", fn), `create table "#prefix_users" ("id" int not null identity primary key, "email" nvarchar(255) not null)`)
}

// Source: DatabaseSqlServerSchemaGrammarTest::testDropTable, testDropTableIfExists
func TestSchemaDropTable(t *testing.T) {
	ssEq(t, ssSQL(t, "", "users", func(bp *schema.Blueprint) { bp.Drop() }), `drop table "users"`)
	ssEq(t, ssSQL(t, "prefix_", "users", func(bp *schema.Blueprint) { bp.Drop() }), `drop table "prefix_users"`)
	ssEq(t, ssSQL(t, "", "users", func(bp *schema.Blueprint) { bp.DropIfExists() }),
		`if object_id(N'"users"', 'U') is not null drop table "users"`)
	ssEq(t, ssSQL(t, "prefix_", "users", func(bp *schema.Blueprint) { bp.DropIfExists() }),
		`if object_id(N'"prefix_users"', 'U') is not null drop table "prefix_users"`)
}

// Source: DatabaseSqlServerSchemaGrammarTest::testDropColumn, testDropTimestamps, testDropTimestampsTz;
// DatabaseSchemaBlueprintTest::testDropColumn
func TestSchemaDropColumn(t *testing.T) {
	ssContains(t, ssSQL(t, "", "users", func(bp *schema.Blueprint) { bp.DropColumn("foo") }), 1, `alter table "users" drop column "foo"`)
	ssContains(t, ssSQL(t, "", "users", func(bp *schema.Blueprint) { bp.DropColumn("foo", "bar") }), 1, `alter table "users" drop column "foo", "bar"`)
	ssContains(t, ssSQL(t, "", "users", func(bp *schema.Blueprint) { bp.DropTimestamps() }), 1, `alter table "users" drop column "created_at", "updated_at"`)
	ssContains(t, ssSQL(t, "", "users", func(bp *schema.Blueprint) { bp.DropTimestampsTz() }), 1, `alter table "users" drop column "created_at", "updated_at"`)
}

// Source: DatabaseSqlServerSchemaGrammarTest::testDropColumnDropsCreatesSqlToDropDefaultConstraints
func TestSchemaDropColumnDropsDefaultConstraints(t *testing.T) {
	ssEq(t, ssSQL(t, "", "foo", func(bp *schema.Blueprint) { bp.DropColumn("bar") }),
		`DECLARE @sql NVARCHAR(MAX) = '';SELECT @sql += 'ALTER TABLE "foo" DROP CONSTRAINT ' + OBJECT_NAME([default_object_id]) + ';' FROM sys.columns WHERE [object_id] = OBJECT_ID(N'"foo"') AND [name] in ('bar') AND [default_object_id] <> 0;SELECT @sql += 'ALTER TABLE "foo" DROP CONSTRAINT ' + [name] + ';' FROM sys.check_constraints WHERE [parent_object_id] = OBJECT_ID(N'"foo"') AND COL_NAME([parent_object_id], [parent_column_id]) in ('bar');EXEC(@sql);alter table "foo" drop column "bar"`)
}

// Source: DatabaseSqlServerSchemaGrammarTest::testDropPrimary, testDropUnique, testDropIndex,
// testDropSpatialIndex, testDropForeign, testRenameTable, testRenameIndex
func TestSchemaDropsAndRenames(t *testing.T) {
	cases := []struct {
		name  string
		table string
		fn    func(*schema.Blueprint)
		want  string
	}{
		{"testDropPrimary", "users", func(bp *schema.Blueprint) { bp.DropPrimary("foo") }, `alter table "users" drop constraint "foo"`},
		{"testDropUnique", "users", func(bp *schema.Blueprint) { bp.DropUnique("foo") }, `drop index "foo" on "users"`},
		{"testDropIndex", "users", func(bp *schema.Blueprint) { bp.DropIndex("foo") }, `drop index "foo" on "users"`},
		{"testDropSpatialIndex", "geo", func(bp *schema.Blueprint) { bp.DropSpatialIndex([]string{"coordinates"}) }, `drop index "geo_coordinates_spatialindex" on "geo"`},
		{"testDropForeign", "users", func(bp *schema.Blueprint) { bp.DropForeign("foo") }, `alter table "users" drop constraint "foo"`},
		{"testRenameTable", "users", func(bp *schema.Blueprint) { bp.Rename("foo") }, `sp_rename N'"users"', "foo"`},
		{"testRenameIndex", "users", func(bp *schema.Blueprint) { bp.RenameIndex("foo", "bar") }, `sp_rename N'"users"."foo"', "bar", N'INDEX'`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) { ssEq(t, ssSQL(t, "", tc.table, tc.fn), tc.want) })
	}
}

// Source: DatabaseSqlServerSchemaGrammarTest::testDropConstrainedForeignId
func TestSchemaDropConstrainedForeignID(t *testing.T) {
	ssEq(t, ssSQL(t, "", "users", func(bp *schema.Blueprint) { bp.DropConstrainedForeignID("foo") }),
		`alter table "users" drop constraint "users_foo_foreign"`,
		`DECLARE @sql NVARCHAR(MAX) = '';SELECT @sql += 'ALTER TABLE "users" DROP CONSTRAINT ' + OBJECT_NAME([default_object_id]) + ';' FROM sys.columns WHERE [object_id] = OBJECT_ID(N'"users"') AND [name] in ('foo') AND [default_object_id] <> 0;SELECT @sql += 'ALTER TABLE "users" DROP CONSTRAINT ' + [name] + ';' FROM sys.check_constraints WHERE [parent_object_id] = OBJECT_ID(N'"users"') AND COL_NAME([parent_object_id], [parent_column_id]) in ('foo');EXEC(@sql);alter table "users" drop column "foo"`)
}

// Source: DatabaseSqlServerSchemaGrammarTest::testDropMorphs
func TestSchemaDropMorphs(t *testing.T) {
	got := ssSQL(t, "", "photos", func(bp *schema.Blueprint) { bp.DropMorphs("imageable") })
	if len(got) != 2 || got[0] != `drop index "photos_imageable_type_imageable_id_index" on "photos"` ||
		!strings.Contains(got[1], `alter table "photos" drop column "imageable_type", "imageable_id"`) {
		t.Errorf("got %q", got)
	}
}

// Source: DatabaseSqlServerSchemaGrammarTest::testAddingPrimaryKey, testAddingUniqueKey,
// testAddingUniqueKeyOnline, testAddingIndex, testAddingIndexOnline, testAddingSpatialIndex, testAddingRawIndex
func TestSchemaIndexes(t *testing.T) {
	cases := []struct {
		name  string
		table string
		fn    func(*schema.Blueprint)
		want  string
	}{
		{"testAddingPrimaryKey", "users", func(bp *schema.Blueprint) { bp.Primary("foo", "bar") }, `alter table "users" add constraint "bar" primary key ("foo")`},
		{"testAddingUniqueKey", "users", func(bp *schema.Blueprint) { bp.Unique("foo", "bar") }, `create unique index "bar" on "users" ("foo")`},
		{"testAddingUniqueKeyOnline", "users", func(bp *schema.Blueprint) { bp.Unique("foo", "bar").Online() }, `create unique index "bar" on "users" ("foo") with (online = on)`},
		{"testAddingIndex", "users", func(bp *schema.Blueprint) { bp.Index([]string{"foo", "bar"}, "baz") }, `create index "baz" on "users" ("foo", "bar")`},
		{"testAddingIndexOnline", "users", func(bp *schema.Blueprint) { bp.Index([]string{"foo", "bar"}, "baz").Online() }, `create index "baz" on "users" ("foo", "bar") with (online = on)`},
		{"testAddingSpatialIndex", "geo", func(bp *schema.Blueprint) { bp.SpatialIndex("coordinates") }, `create spatial index "geo_coordinates_spatialindex" on "geo" ("coordinates")`},
		{"testAddingRawIndex", "users", func(bp *schema.Blueprint) { bp.RawIndex("(function(column))", "raw_index") }, `create index "raw_index" on "users" ((function(column)))`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) { ssEq(t, ssSQL(t, "", tc.table, tc.fn), tc.want) })
	}
}

// Source: DatabaseSqlServerSchemaGrammarTest::testAddingFluentSpatialIndex
func TestSchemaFluentSpatialIndex(t *testing.T) {
	got := ssSQL(t, "", "geo", func(bp *schema.Blueprint) { bp.Geometry("coordinates", "point").SpatialIndex() })
	if len(got) != 2 || got[1] != `create spatial index "geo_coordinates_spatialindex" on "geo" ("coordinates")` {
		t.Errorf("got %q", got)
	}
}

// Source: DatabaseSqlServerSchemaGrammarTest::testAdding* (one column each)
func TestSchemaColumnTypes(t *testing.T) {
	cases := []struct {
		name  string
		table string
		fn    func(*schema.Blueprint)
		want  string
	}{
		{"testAddingIncrementingID", "users", func(bp *schema.Blueprint) { bp.Increments("id") }, `alter table "users" add "id" int not null identity primary key`},
		{"testAddingSmallIncrementingID", "users", func(bp *schema.Blueprint) { bp.SmallIncrements("id") }, `alter table "users" add "id" smallint not null identity primary key`},
		{"testAddingMediumIncrementingID", "users", func(bp *schema.Blueprint) { bp.MediumIncrements("id") }, `alter table "users" add "id" int not null identity primary key`},
		{"testAddingID", "users", func(bp *schema.Blueprint) { bp.ID() }, `alter table "users" add "id" bigint not null identity primary key`},
		{"testAddingID/foo", "users", func(bp *schema.Blueprint) { bp.ID("foo") }, `alter table "users" add "foo" bigint not null identity primary key`},
		{"testAddingBigIncrementingID", "users", func(bp *schema.Blueprint) { bp.BigIncrements("id") }, `alter table "users" add "id" bigint not null identity primary key`},
		{"testAddingString", "users", func(bp *schema.Blueprint) { bp.String("foo") }, `alter table "users" add "foo" nvarchar(255) not null`},
		{"testAddingString/100", "users", func(bp *schema.Blueprint) { bp.String("foo", 100) }, `alter table "users" add "foo" nvarchar(100) not null`},
		{"testAddingString/default", "users", func(bp *schema.Blueprint) { bp.String("foo", 100).Nullable().Default("bar") }, `alter table "users" add "foo" nvarchar(100) null default 'bar'`},
		{"testAddingText", "users", func(bp *schema.Blueprint) { bp.Text("foo") }, `alter table "users" add "foo" nvarchar(max) not null`},
		{"testAddingBigInteger", "users", func(bp *schema.Blueprint) { bp.BigInteger("foo") }, `alter table "users" add "foo" bigint not null`},
		{"testAddingBigInteger/auto", "users", func(bp *schema.Blueprint) { bp.BigInteger("foo").AutoIncrement() }, `alter table "users" add "foo" bigint not null identity primary key`},
		{"testAddingInteger", "users", func(bp *schema.Blueprint) { bp.Integer("foo") }, `alter table "users" add "foo" int not null`},
		{"testAddingInteger/auto", "users", func(bp *schema.Blueprint) { bp.Integer("foo").AutoIncrement() }, `alter table "users" add "foo" int not null identity primary key`},
		{"testAddingMediumInteger", "users", func(bp *schema.Blueprint) { bp.MediumInteger("foo") }, `alter table "users" add "foo" int not null`},
		{"testAddingMediumInteger/auto", "users", func(bp *schema.Blueprint) { bp.MediumInteger("foo").AutoIncrement() }, `alter table "users" add "foo" int not null identity primary key`},
		{"testAddingTinyInteger", "users", func(bp *schema.Blueprint) { bp.TinyInteger("foo") }, `alter table "users" add "foo" tinyint not null`},
		{"testAddingTinyInteger/auto", "users", func(bp *schema.Blueprint) { bp.TinyInteger("foo").AutoIncrement() }, `alter table "users" add "foo" tinyint not null identity primary key`},
		{"testAddingSmallInteger", "users", func(bp *schema.Blueprint) { bp.SmallInteger("foo") }, `alter table "users" add "foo" smallint not null`},
		{"testAddingSmallInteger/auto", "users", func(bp *schema.Blueprint) { bp.SmallInteger("foo").AutoIncrement() }, `alter table "users" add "foo" smallint not null identity primary key`},
		{"testAddingFloat", "users", func(bp *schema.Blueprint) { bp.Float("foo", 5) }, `alter table "users" add "foo" float(5) not null`},
		{"testAddingDouble", "users", func(bp *schema.Blueprint) { bp.Double("foo") }, `alter table "users" add "foo" double precision not null`},
		{"testAddingDecimal", "users", func(bp *schema.Blueprint) { bp.Decimal("foo", 5, 2) }, `alter table "users" add "foo" decimal(5, 2) not null`},
		{"testAddingBoolean", "users", func(bp *schema.Blueprint) { bp.Boolean("foo") }, `alter table "users" add "foo" bit not null`},
		{"testAddingJson", "users", func(bp *schema.Blueprint) { bp.JSON("foo") }, `alter table "users" add "foo" nvarchar(max) not null`},
		{"testAddingJsonb", "users", func(bp *schema.Blueprint) { bp.JSONB("foo") }, `alter table "users" add "foo" nvarchar(max) not null`},
		{"testAddingDate", "users", func(bp *schema.Blueprint) { bp.Date("foo") }, `alter table "users" add "foo" date not null`},
		{"testAddingDateWithDefaultCurrent", "users", func(bp *schema.Blueprint) { bp.Date("foo").UseCurrent() }, `alter table "users" add "foo" date not null default CAST(GETDATE() AS DATE)`},
		{"testAddingYear", "users", func(bp *schema.Blueprint) { bp.Year("birth_year") }, `alter table "users" add "birth_year" int not null`},
		{"testAddingYearWithDefaultCurrent", "users", func(bp *schema.Blueprint) { bp.Year("birth_year").UseCurrent() }, `alter table "users" add "birth_year" int not null default CAST(YEAR(GETDATE()) AS INTEGER)`},
		{"testAddingDateTime", "users", func(bp *schema.Blueprint) { bp.DateTime("created_at") }, `alter table "users" add "created_at" datetime not null`},
		{"testAddingDateTimeWithPrecision", "users", func(bp *schema.Blueprint) { bp.DateTime("created_at", 1) }, `alter table "users" add "created_at" datetime2(1) not null`},
		{"testAddingDateTimeTz", "users", func(bp *schema.Blueprint) { bp.DateTimeTz("foo") }, `alter table "users" add "foo" datetimeoffset not null`},
		{"testAddingDateTimeTzWithPrecision", "users", func(bp *schema.Blueprint) { bp.DateTimeTz("foo", 1) }, `alter table "users" add "foo" datetimeoffset(1) not null`},
		{"testAddingTime", "users", func(bp *schema.Blueprint) { bp.Time("created_at") }, `alter table "users" add "created_at" time not null`},
		{"testAddingTimeWithPrecision", "users", func(bp *schema.Blueprint) { bp.Time("created_at", 1) }, `alter table "users" add "created_at" time(1) not null`},
		{"testAddingTimeTz", "users", func(bp *schema.Blueprint) { bp.TimeTz("created_at") }, `alter table "users" add "created_at" time not null`},
		{"testAddingTimeTzWithPrecision", "users", func(bp *schema.Blueprint) { bp.TimeTz("created_at", 1) }, `alter table "users" add "created_at" time(1) not null`},
		{"testAddingTimestamp", "users", func(bp *schema.Blueprint) { bp.Timestamp("created_at") }, `alter table "users" add "created_at" datetime not null`},
		{"testAddingTimestampWithPrecision", "users", func(bp *schema.Blueprint) { bp.Timestamp("created_at", 1) }, `alter table "users" add "created_at" datetime2(1) not null`},
		{"testAddingTimestampTz", "users", func(bp *schema.Blueprint) { bp.TimestampTz("created_at") }, `alter table "users" add "created_at" datetimeoffset not null`},
		{"testAddingTimestampTzWithPrecision", "users", func(bp *schema.Blueprint) { bp.TimestampTz("created_at", 1) }, `alter table "users" add "created_at" datetimeoffset(1) not null`},
		{"testAddingRememberToken", "users", func(bp *schema.Blueprint) { bp.RememberToken() }, `alter table "users" add "remember_token" nvarchar(100) null`},
		{"testAddingBinary", "users", func(bp *schema.Blueprint) { bp.Binary("foo") }, `alter table "users" add "foo" varbinary(max) not null`},
		{"testAddingUuid", "users", func(bp *schema.Blueprint) { bp.UUID("foo") }, `alter table "users" add "foo" uniqueidentifier not null`},
		{"testAddingUuidDefaultsColumnName", "users", func(bp *schema.Blueprint) { bp.UUID() }, `alter table "users" add "uuid" uniqueidentifier not null`},
		{"testAddingIpAddress", "users", func(bp *schema.Blueprint) { bp.IPAddress("foo") }, `alter table "users" add "foo" nvarchar(45) not null`},
		{"testAddingIpAddressDefaultsColumnName", "users", func(bp *schema.Blueprint) { bp.IPAddress() }, `alter table "users" add "ip_address" nvarchar(45) not null`},
		{"testAddingMacAddress", "users", func(bp *schema.Blueprint) { bp.MACAddress("foo") }, `alter table "users" add "foo" nvarchar(17) not null`},
		{"testAddingMacAddressDefaultsColumnName", "users", func(bp *schema.Blueprint) { bp.MACAddress() }, `alter table "users" add "mac_address" nvarchar(17) not null`},
		{"testAddingGeometry", "geo", func(bp *schema.Blueprint) { bp.Geometry("coordinates") }, `alter table "geo" add "coordinates" geometry not null`},
		{"testAddingGeography", "geo", func(bp *schema.Blueprint) { bp.Geography("coordinates") }, `alter table "geo" add "coordinates" geography not null`},
		// Source: DatabaseSchemaBlueprintTest::testDefaultCurrentDate, testDefaultCurrentDateTime,
		// testDefaultCurrentTimestamp, testDefaultCurrentYear, testTinyTextColumn,
		// testTinyTextNullableColumn, testRawColumn
		{"blueprint/testDefaultCurrentDate", "users", func(bp *schema.Blueprint) { bp.Date("created").UseCurrent() }, `alter table "users" add "created" date not null default CAST(GETDATE() AS DATE)`},
		{"blueprint/testDefaultCurrentDateTime", "users", func(bp *schema.Blueprint) { bp.DateTime("created").UseCurrent() }, `alter table "users" add "created" datetime not null default CURRENT_TIMESTAMP`},
		{"blueprint/testDefaultCurrentTimestamp", "users", func(bp *schema.Blueprint) { bp.Timestamp("created").UseCurrent() }, `alter table "users" add "created" datetime not null default CURRENT_TIMESTAMP`},
		{"blueprint/testDefaultCurrentYear", "users", func(bp *schema.Blueprint) { bp.Year("birth_year").UseCurrent() }, `alter table "users" add "birth_year" int not null default CAST(YEAR(GETDATE()) AS INTEGER)`},
		{"blueprint/testTinyTextColumn", "posts", func(bp *schema.Blueprint) { bp.TinyText("note") }, `alter table "posts" add "note" nvarchar(255) not null`},
		{"blueprint/testTinyTextNullableColumn", "posts", func(bp *schema.Blueprint) { bp.TinyText("note").Nullable() }, `alter table "posts" add "note" nvarchar(255) null`},
		{"blueprint/testRawColumn", "posts", func(bp *schema.Blueprint) { bp.RawColumn("legacy_boolean", "INT(1)").Nullable() }, `alter table "posts" add "legacy_boolean" INT(1) null`},
		{"blueprint/testRenameColumn", "users", func(bp *schema.Blueprint) { bp.RenameColumn("foo", "bar") }, `sp_rename N'"users"."foo"', "bar", N'COLUMN'`},
		// Golara: the remaining types.
		{"char", "users", func(bp *schema.Blueprint) { bp.Char("foo", 2) }, `alter table "users" add "foo" nchar(2) not null`},
		{"charDefault", "users", func(bp *schema.Blueprint) { bp.Char("foo") }, `alter table "users" add "foo" nchar(255) not null`},
		{"mediumText", "users", func(bp *schema.Blueprint) { bp.MediumText("foo") }, `alter table "users" add "foo" nvarchar(max) not null`},
		{"longText", "users", func(bp *schema.Blueprint) { bp.LongText("foo") }, `alter table "users" add "foo" nvarchar(max) not null`},
		{"float", "users", func(bp *schema.Blueprint) { bp.Float("foo", 0) }, `alter table "users" add "foo" float not null`},
		{"binaryLength", "users", func(bp *schema.Blueprint) { bp.Binary("foo", 16) }, `alter table "users" add "foo" varbinary(16) not null`},
		{"binaryFixed", "users", func(bp *schema.Blueprint) { bp.Binary("foo", 16, true) }, `alter table "users" add "foo" binary(16) not null`},
		{"timestampTzCurrent", "users", func(bp *schema.Blueprint) { bp.TimestampTz("foo").UseCurrent() }, `alter table "users" add "foo" datetimeoffset not null default CURRENT_TIMESTAMP`},
		{"collation", "users", func(bp *schema.Blueprint) { bp.String("foo").Collation("Latin1_General_CS_AS") }, `alter table "users" add "foo" nvarchar(255) collate Latin1_General_CS_AS not null`},
		{"booleanDefault", "users", func(bp *schema.Blueprint) { bp.Boolean("foo").Default(true) }, `alter table "users" add "foo" bit not null default '1'`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) { ssEq(t, ssSQL(t, "", tc.table, tc.fn), tc.want) })
	}
}

// Source: DatabaseSqlServerSchemaGrammarTest::testAddingForeignID, testAddingForeignUuid
func TestSchemaForeignIDs(t *testing.T) {
	for _, typ := range []string{"bigint", "uniqueidentifier"} {
		got := ssSQL(t, "", "users", func(bp *schema.Blueprint) {
			add := bp.ForeignID
			if typ == "uniqueidentifier" {
				add = bp.ForeignUUID
			}
			add("foo")
			add("company_id").Constrained()
			add("laravel_idea_id").Constrained()
			add("team_id").References("id").On("teams")
			add("team_column_id").Constrained("teams")
		})
		ssEq(t, got,
			`alter table "users" add "foo" `+typ+` not null`,
			`alter table "users" add "company_id" `+typ+` not null`,
			`alter table "users" add constraint "users_company_id_foreign" foreign key ("company_id") references "companies" ("id")`,
			`alter table "users" add "laravel_idea_id" `+typ+` not null`,
			`alter table "users" add constraint "users_laravel_idea_id_foreign" foreign key ("laravel_idea_id") references "laravel_ideas" ("id")`,
			`alter table "users" add "team_id" `+typ+` not null`,
			`alter table "users" add constraint "users_team_id_foreign" foreign key ("team_id") references "teams" ("id")`,
			`alter table "users" add "team_column_id" `+typ+` not null`,
			`alter table "users" add constraint "users_team_column_id_foreign" foreign key ("team_column_id") references "teams" ("id")`)
	}
}

// Source: DatabaseSqlServerSchemaGrammarTest::testAddingForeignIdSpecifyingIndexNameInConstraint
func TestSchemaForeignIDIndexName(t *testing.T) {
	ssEq(t, ssSQL(t, "", "users", func(bp *schema.Blueprint) { bp.ForeignID("company_id").Constrained("", "", "my_index") }),
		`alter table "users" add "company_id" bigint not null`,
		`alter table "users" add constraint "my_index" foreign key ("company_id") references "companies" ("id")`)
}

// Source: DatabaseSqlServerSchemaGrammarTest::testAddingEnum
func TestSchemaEnum(t *testing.T) {
	ssEq(t, ssSQL(t, "", "users", func(bp *schema.Blueprint) {
		bp.Enum("role", []string{"member", "admin"})
		bp.Enum("status", []string{"bar"})
	}),
		`alter table "users" add "role" nvarchar(255) check ("role" in (N'member', N'admin')) not null`,
		`alter table "users" add "status" nvarchar(255) check ("status" in (N'bar')) not null`)
}

// Source: DatabaseSqlServerSchemaGrammarTest::testAddingTimestamps, testAddingTimestampsTz
func TestSchemaTimestamps(t *testing.T) {
	ssEq(t, ssSQL(t, "", "users", func(bp *schema.Blueprint) { bp.Timestamps() }),
		`alter table "users" add "created_at" datetime null`,
		`alter table "users" add "updated_at" datetime null`)
	ssEq(t, ssSQL(t, "", "users", func(bp *schema.Blueprint) { bp.TimestampsTz() }),
		`alter table "users" add "created_at" datetimeoffset null`,
		`alter table "users" add "updated_at" datetimeoffset null`)
}

// Source: DatabaseSqlServerSchemaGrammarTest::testAddingGeneratedColumn (the Expression variant
// compiles the same SQL; Go's Computed takes the expression as a string)
func TestSchemaGeneratedColumn(t *testing.T) {
	ssEq(t, ssSQL(t, "", "products", func(bp *schema.Blueprint) {
		bp.Integer("price")
		bp.Computed("discounted_virtual", "price - 5")
		bp.Computed("discounted_stored", "price - 5").Persisted()
	}),
		`alter table "products" add "price" int not null`,
		`alter table "products" add "discounted_virtual" as (price - 5)`,
		`alter table "products" add "discounted_stored" as (price - 5) persisted`)
}

// Source: DatabaseSqlServerSchemaGrammarTest::testQuoteString, testQuoteStringOnArray
func TestSchemaQuoteString(t *testing.T) {
	if got := QuoteString("中文測試"); got != "N'中文測試'" {
		t.Errorf("QuoteString = %q", got)
	}
	if got := QuoteStrings([]string{"中文", "測試"}); got != "N'中文', N'測試'" {
		t.Errorf("QuoteStrings = %q", got)
	}
}

// Source: DatabaseSqlServerSchemaGrammarTest::testCreateDatabase, testDropDatabaseIfExists
func TestSchemaCreateAndDropDatabaseGrammar(t *testing.T) {
	c := schema.NewCompiler(context.Background(), SchemaGrammar{}, ssSchema(""))
	g := SchemaGrammar{}
	for _, name := range []string{"my_database_a", "my_database_b"} {
		if got := g.CompileCreateDatabase(c, name); got != `create database "`+name+`"` {
			t.Errorf("create = %q", got)
		}
		if got := g.CompileDropDatabaseIfExists(c, name); got != `drop database if exists "`+name+`"` {
			t.Errorf("drop = %q", got)
		}
	}
}

// pretend runs fn on a pretending connection and returns the statements.
func pretend(t *testing.T, fn func(ctx context.Context, b *schema.Builder) error) []string {
	t.Helper()
	b := ssSchema("")
	logged, err := b.Connection().Pretend(context.Background(), func(ctx context.Context) error { return fn(ctx, b) })
	if err != nil {
		t.Fatal(err)
	}
	out := make([]string, len(logged))
	for i, q := range logged {
		out[i] = q.SQL
	}
	return out
}

// Source: SqlServerBuilderTest::testCreateDatabase, testDropDatabaseIfExists
func TestSchemaBuilderCreateAndDropDatabase(t *testing.T) {
	ssEq(t, pretend(t, func(ctx context.Context, b *schema.Builder) error {
		return b.CreateDatabase(ctx, "my_temporary_database_a")
	}), `create database "my_temporary_database_a"`)
	ssEq(t, pretend(t, func(ctx context.Context, b *schema.Builder) error {
		return b.DropDatabaseIfExists(ctx, "my_temporary_database_b")
	}), `drop database if exists "my_temporary_database_b"`)
}

// Golara: the source compiles these through SqlServerBuilder.
func TestSchemaDialectDropAll(t *testing.T) {
	g := SchemaGrammar{}
	ssEq(t, pretend(t, func(ctx context.Context, b *schema.Builder) error { return b.DropAllTables(ctx) }),
		g.CompileDropAllForeignKeys(), "EXEC sp_msforeachtable 'DROP TABLE ?'")
	ssEq(t, pretend(t, func(ctx context.Context, b *schema.Builder) error { return b.DropAllViews(ctx) }),
		g.CompileDropAllViews())
	ssEq(t, pretend(t, func(ctx context.Context, b *schema.Builder) error { return b.EnableForeignKeyConstraints(ctx) }),
		`EXEC sp_msforeachtable @command1="print '?'", @command2="ALTER TABLE ? WITH CHECK CHECK CONSTRAINT all";`)
	ssEq(t, pretend(t, func(ctx context.Context, b *schema.Builder) error { return b.DisableForeignKeyConstraints(ctx) }),
		`EXEC sp_msforeachtable "ALTER TABLE ? NOCHECK CONSTRAINT all";`)
	var unsupported *schema.UnsupportedError
	if err := ssSchema("").DropAllTypes(context.Background()); !errors.As(err, &unsupported) {
		t.Errorf("DropAllTypes = %v", err)
	}
}

// Golara: changing columns drops the default constraint first and re-adds
// the default through the fluent default command.
func TestSchemaChangeColumn(t *testing.T) {
	dropDefault := func(col string) string {
		return `DECLARE @sql NVARCHAR(MAX) = '';SELECT @sql += 'ALTER TABLE "users" DROP CONSTRAINT ' + OBJECT_NAME([default_object_id]) + ';' FROM sys.columns WHERE [object_id] = OBJECT_ID(N'"users"') AND [name] in ('` + col + `') AND [default_object_id] <> 0;EXEC(@sql)`
	}
	ssEq(t, ssSQL(t, "", "users", func(bp *schema.Blueprint) {
		bp.String("name", 50).Nullable().Default("x").Change()
		bp.Integer("votes").Change()
	}),
		dropDefault("name"),
		`alter table "users" alter column "name" nvarchar(50) null`,
		dropDefault("votes"),
		`alter table "users" alter column "votes" int not null`,
		`alter table "users" add default 'x' for "name"`)
	ssEq(t, ssSQL(t, "", "users", func(bp *schema.Blueprint) {
		bp.Computed("total", "a + b").Persisted().Change()
		bp.Computed("other", "a - b").Change()
		bp.BigIncrements("id").Change()
	}),
		dropDefault("total"), `alter table "users" alter column "total" as (a + b) add persisted`,
		dropDefault("other"), `alter table "users" alter column "other" as (a - b) drop persisted`,
		dropDefault("id"), `alter table "users" alter column "id" bigint not null`)
}

// Golara: identity without "primary key" when the blueprint adds one;
// unsupported commands report an error.
func TestSchemaPrimaryAndUnsupported(t *testing.T) {
	ssEq(t, ssSQL(t, "", "users", func(bp *schema.Blueprint) {
		bp.Create()
		bp.Increments("id")
		bp.Primary("id", "pk")
	}),
		`create table "users" ("id" int not null identity)`,
		`alter table "users" add constraint "pk" primary key ("id")`)
	// Comments are skipped, like the source framework's missing compile method.
	ssEq(t, ssSQL(t, "", "users", func(bp *schema.Blueprint) {
		bp.String("foo").Comment("bar")
		bp.Comment("table")
	}), `alter table "users" add "foo" nvarchar(255) not null`)
	for name, fn := range map[string]func(*schema.Blueprint){
		"fulltext":     func(bp *schema.Blueprint) { bp.FullText("body") },
		"dropFullText": func(bp *schema.Blueprint) { bp.DropFullText("body_fulltext") },
		"vector":       func(bp *schema.Blueprint) { bp.Vector("embedding", 3) },
	} {
		var unsupported *schema.UnsupportedError
		if _, err := ssSchema("").Blueprint("posts", fn).ToSQL(context.Background()); !errors.As(err, &unsupported) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

// Golara: the inspection queries.
func TestSchemaInspectionQueries(t *testing.T) {
	c := schema.NewCompiler(context.Background(), SchemaGrammar{}, ssSchema(""))
	g := SchemaGrammar{}
	checks := []struct{ got, want string }{
		{g.CompileTableExists(c, "", "users"), `select (case when object_id(N'users', 'U') is null then 0 else 1 end) as [exists]`},
		{g.CompileTableExists(c, "dbo", "users"), `select (case when object_id(N'dbo.users', 'U') is null then 0 else 1 end) as [exists]`},
		{g.CompileSchemas(c), "select name, iif(schema_id = schema_id(), 1, 0) as [default] from sys.schemas where name not in ('information_schema', 'sys') and name not like 'db[_]%' order by name"},
	}
	for _, ch := range checks {
		if ch.got != ch.want {
			t.Errorf("got  %q\nwant %q", ch.got, ch.want)
		}
	}
	for _, tc := range []struct {
		sql  string
		want string
	}{
		{g.CompileTables(c, nil), "where t.is_ms_shipped = 0 and t.name <> 'sysdiagrams' group by"},
		{g.CompileTables(c, []string{"dbo"}), "and schema_name(t.schema_id) = N'dbo' group by"},
		{g.CompileViews(c, []string{"a", "b"}), "and schema_name(v.schema_id) in (N'a', N'b') order by"},
		{g.CompileColumns(c, "", "users"), "obj.name = N'users' and scm.name = schema_name() order by"},
		{g.CompileColumns(c, "dbo", "users"), "scm.name = N'dbo' order by"},
		{g.CompileIndexes(c, "", "users"), "where tbl.name = N'users' and scm.name = schema_name() group by"},
		{g.CompileForeignKeys(c, "dbo", "users"), "where lt.name = N'users' and ls.name = N'dbo' group by"},
	} {
		if !strings.Contains(tc.sql, tc.want) {
			t.Errorf("%q does not contain %q", tc.sql, tc.want)
		}
	}
}

func TestSchemaRegistered(t *testing.T) {
	d, ok := schema.Lookup(DriverName)
	if !ok {
		t.Fatal("sqlsrv schema grammar not registered")
	}
	if _, ok := d.Grammar.(SchemaGrammar); !ok {
		t.Errorf("grammar = %T", d.Grammar)
	}
	if _, ok := d.Dialect.(SchemaDialect); !ok {
		t.Errorf("dialect = %T", d.Dialect)
	}
	g := SchemaGrammar{}
	if !g.SupportsSchemaTransactions() || !slices.Equal(g.FluentCommands(), []string{schema.CmdDefault}) {
		t.Error("grammar settings")
	}
}
