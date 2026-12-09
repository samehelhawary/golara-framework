package schema

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
)

// mySchema returns a MySQL (or MariaDB) builder without a database.
func mySchema(driver, prefix, version string, options map[string]any) *Builder {
	b := For(noDBConn(driver, prefix, options))
	b.SetServerVersion(version)
	return b
}

// myCharset are the connection options of the source tests that expect a
// charset and collation on create table.
var myCharset = map[string]any{"charset": "utf8", "collation": "utf8_unicode_ci"}

// myCase is one golden case run on the MySQL and the MariaDB grammar.
type myCase struct {
	name    string // source test(s)
	fn      func(b *Blueprint)
	want    []string
	maria   []string // MariaDB statements when they differ
	opts    map[string]any
	prefix  string
	version string // MySQL server version (default 8.4.0)
	mariaV  string // MariaDB server version (default 11.4.2-MariaDB)
	only    string // "mysql" or "mariadb" to run on one grammar
}

func myRun(t *testing.T, cases []myCase) {
	t.Helper()
	for _, tc := range cases {
		for _, driver := range []string{"mysql", "mariadb"} {
			if tc.only != "" && tc.only != driver {
				continue
			}
			t.Run(tc.name+"/"+driver, func(t *testing.T) {
				version, want := tc.version, tc.want
				if version == "" {
					version = "8.4.0"
				}
				if driver == "mariadb" {
					version = tc.mariaV
					if version == "" {
						version = "11.4.2-MariaDB"
					}
					if tc.maria != nil {
						want = tc.maria
					}
				}
				eq(t, sqlOf(t, mySchema(driver, tc.prefix, version, tc.opts), "users", func(b *Blueprint) {
					b.table = myTable(tc.name)
					tc.fn(b)
				}), want...)
			})
		}
	}
}

// myTable lets a case pick its table through a "table:" prefix in its
// name ("geo:testAddingGeometry"); the default is users.
func myTable(name string) string {
	if before, _, ok := strings.Cut(name, ":"); ok {
		return before
	}
	return "users"
}

func myAdd(table, col string) string { return "alter table `" + table + "` add " + col }

// Source: DatabaseMySqlSchemaGrammarTest and DatabaseMariaDbSchemaGrammarTest
// (table, index and key commands).
func TestMySQLTableCommands(t *testing.T) {
	createUsers := func(b *Blueprint) {
		b.Create()
		b.Increments("id")
		b.String("email")
	}
	const usersCols = "(`id` int unsigned not null auto_increment primary key, `email` varchar(255) not null)"
	myRun(t, []myCase{
		{name: "testBasicCreateTable", opts: myCharset, fn: createUsers,
			want: []string{"create table `users` " + usersCols + " default character set utf8 collate 'utf8_unicode_ci'"}},
		{name: "testBasicCreateTable/alter", fn: func(b *Blueprint) { b.Increments("id"); b.String("email") },
			want: []string{myAdd("users", "`id` int unsigned not null auto_increment primary key"), myAdd("users", "`email` varchar(255) not null")}},
		{name: "testBasicCreateTable/uuid", mariaV: "10.7.0", fn: func(b *Blueprint) { b.Create(); b.UUID("id").Primary() },
			want:  []string{"create table `users` (`id` char(36) not null, primary key (`id`))"},
			maria: []string{"create table `users` (`id` uuid not null, primary key (`id`))"}},
		{name: "testAutoIncrementStartingValue", opts: myCharset, fn: func(b *Blueprint) {
			b.Create()
			b.Increments("id").StartingValue(1000)
			b.String("email")
		}, want: []string{
			"create table `users` " + usersCols + " default character set utf8 collate 'utf8_unicode_ci'",
			"alter table `users` auto_increment = 1000",
		}},
		{name: "testAddColumnsWithMultipleAutoIncrementStartingValue", fn: func(b *Blueprint) {
			b.ID().From(100)
			b.String("name").From(200)
		}, want: []string{
			myAdd("users", "`id` bigint unsigned not null auto_increment primary key"),
			myAdd("users", "`name` varchar(255) not null"),
			"alter table `users` auto_increment = 100",
		}},
		{name: "testEngineCreateTable", opts: myCharset, fn: func(b *Blueprint) { createUsers(b); b.Engine("InnoDB") },
			want: []string{"create table `users` " + usersCols + " default character set utf8 collate 'utf8_unicode_ci' engine = InnoDB"}},
		{name: "testEngineCreateTable/config", opts: map[string]any{"charset": "utf8", "collation": "utf8_unicode_ci", "engine": "InnoDB"}, fn: createUsers,
			want: []string{"create table `users` " + usersCols + " default character set utf8 collate 'utf8_unicode_ci' engine = InnoDB"}},
		{name: "testCharsetCollationCreateTable", fn: func(b *Blueprint) {
			createUsers(b)
			b.Charset("utf8mb4")
			b.Collation("utf8mb4_unicode_ci")
		}, want: []string{"create table `users` " + usersCols + " default character set utf8mb4 collate 'utf8mb4_unicode_ci'"}},
		{name: "testCharsetCollationCreateTable/column", opts: myCharset, fn: func(b *Blueprint) {
			b.Create()
			b.Increments("id")
			b.String("email").Charset("utf8mb4").Collation("utf8mb4_unicode_ci")
		}, want: []string{"create table `users` (`id` int unsigned not null auto_increment primary key, `email` varchar(255) character set utf8mb4 collate 'utf8mb4_unicode_ci' not null) default character set utf8 collate 'utf8_unicode_ci'"}},
		{name: "testBasicCreateTableWithPrefix", prefix: "prefix_", fn: createUsers,
			want: []string{"create table `prefix_users` " + usersCols}},
		{name: "testCreateTemporaryTable", fn: func(b *Blueprint) { createUsers(b); b.Temporary() },
			want: []string{"create temporary table `users` " + usersCols}},
		{name: "testDropTable", fn: func(b *Blueprint) { b.Drop() }, want: []string{"drop table `users`"}},
		{name: "testDropTableIfExists", fn: func(b *Blueprint) { b.DropIfExists() }, want: []string{"drop table if exists `users`"}},
		{name: "testDropColumn", fn: func(b *Blueprint) { b.DropColumn("foo") }, want: []string{"alter table `users` drop `foo`"}},
		{name: "testDropColumn/many", fn: func(b *Blueprint) { b.DropColumn("foo", "bar") }, want: []string{"alter table `users` drop `foo`, drop `bar`"}},
		{name: "testDropPrimary", fn: func(b *Blueprint) { b.DropPrimary() }, want: []string{"alter table `users` drop primary key"}},
		{name: "testDropUnique", fn: func(b *Blueprint) { b.DropUnique("foo") }, want: []string{"alter table `users` drop index `foo`"}},
		{name: "testDropIndex", fn: func(b *Blueprint) { b.DropIndex("foo") }, want: []string{"alter table `users` drop index `foo`"}},
		{name: "testDropFullText", fn: func(b *Blueprint) { b.DropFullText("foo") }, want: []string{"alter table `users` drop index `foo`"}},
		{name: "geo:testDropSpatialIndex", fn: func(b *Blueprint) { b.DropSpatialIndex([]string{"coordinates"}) },
			want: []string{"alter table `geo` drop index `geo_coordinates_spatialindex`"}},
		{name: "testDropForeign", fn: func(b *Blueprint) { b.DropForeign("foo") }, want: []string{"alter table `users` drop foreign key `foo`"}},
		{name: "testDropTimestamps", fn: func(b *Blueprint) { b.DropTimestamps() }, want: []string{"alter table `users` drop `created_at`, drop `updated_at`"}},
		{name: "testDropTimestampsTz", fn: func(b *Blueprint) { b.DropTimestampsTz() }, want: []string{"alter table `users` drop `created_at`, drop `updated_at`"}},
		{name: "photos:testDropMorphs", fn: func(b *Blueprint) { b.DropMorphs("imageable") }, want: []string{
			"alter table `photos` drop index `photos_imageable_type_imageable_id_index`",
			"alter table `photos` drop `imageable_type`, drop `imageable_id`",
		}},
		{name: "testRenameTable", fn: func(b *Blueprint) { b.Rename("foo") }, want: []string{"rename table `users` to `foo`"}},
		{name: "testRenameIndex", fn: func(b *Blueprint) { b.RenameIndex("foo", "bar") }, want: []string{"alter table `users` rename index `foo` to `bar`"}},
		{name: "testAddingPrimaryKey", fn: func(b *Blueprint) { b.Primary("foo", "bar") }, want: []string{"alter table `users` add primary key (`foo`)"}},
		{name: "testAddingPrimaryKeyWithAlgorithm", fn: func(b *Blueprint) { b.Primary("foo", "bar", "hash") },
			want: []string{"alter table `users` add primary key using hash(`foo`)"}},
		{name: "testAddingUniqueKey", fn: func(b *Blueprint) { b.Unique("foo", "bar") }, want: []string{"alter table `users` add unique `bar`(`foo`)"}},
		{name: "testAddingIndex", fn: func(b *Blueprint) { b.Index([]string{"foo", "bar"}, "baz") },
			want: []string{"alter table `users` add index `baz`(`foo`, `bar`)"}},
		{name: "testAddingIndexWithAlgorithm", fn: func(b *Blueprint) { b.Index([]string{"foo", "bar"}, "baz", "hash") },
			want: []string{"alter table `users` add index `baz` using hash(`foo`, `bar`)"}},
		{name: "testAddingFulltextIndex", fn: func(b *Blueprint) { b.FullText("body") },
			want: []string{"alter table `users` add fulltext `users_body_fulltext`(`body`)"}},
		{name: "geo:testAddingSpatialIndex", fn: func(b *Blueprint) { b.SpatialIndex("coordinates") },
			want: []string{"alter table `geo` add spatial index `geo_coordinates_spatialindex`(`coordinates`)"}},
		{name: "geo:testAddingFluentSpatialIndex", fn: func(b *Blueprint) { b.Geometry("coordinates", "point").SpatialIndex() }, want: []string{
			myAdd("geo", "`coordinates` point not null"),
			"alter table `geo` add spatial index `geo_coordinates_spatialindex`(`coordinates`)",
		}},
		{name: "testAddingRawIndex", fn: func(b *Blueprint) { b.RawIndex("(function(column))", "raw_index") },
			want: []string{"alter table `users` add index `raw_index`((function(column)))"}},
		{name: "testAddingForeignKey", fn: func(b *Blueprint) { b.Foreign("foo_id").References("id").On("orders") },
			want: []string{"alter table `users` add constraint `users_foo_id_foreign` foreign key (`foo_id`) references `orders` (`id`)"}},
		{name: "testAddingForeignKey/cascadeOnDelete", fn: func(b *Blueprint) { b.Foreign("foo_id").References("id").On("orders").CascadeOnDelete() },
			want: []string{"alter table `users` add constraint `users_foo_id_foreign` foreign key (`foo_id`) references `orders` (`id`) on delete cascade"}},
		{name: "testAddingForeignKey/cascadeOnUpdate", fn: func(b *Blueprint) { b.Foreign("foo_id").References("id").On("orders").CascadeOnUpdate() },
			want: []string{"alter table `users` add constraint `users_foo_id_foreign` foreign key (`foo_id`) references `orders` (`id`) on update cascade"}},
		{name: "testTableComment", fn: func(b *Blueprint) { b.Comment("Look at my comment, it's amazing") },
			want: []string{"alter table `users` comment = 'Look at my comment, it''s amazing'"}},
		{name: "testRenameColumn", fn: func(b *Blueprint) { b.RenameColumn("foo", "bar") },
			want: []string{"alter table `users` rename column `foo` to `bar`"}},
		{name: "testDropVectorIndex", only: "mariadb", fn: func(b *Blueprint) { b.DropVectorIndex([]string{"embeddings"}) },
			want: []string{"alter table `users` drop index `users_embeddings_vectorindex`"}},
		{name: "vectorIndex", only: "mariadb", fn: func(b *Blueprint) { b.VectorIndex("embedding").Lock("none") },
			want: []string{"alter table `users` add vector index `users_embedding_vectorindex`(`embedding`) M=6 DISTANCE=cosine, lock=none"}},
		{name: "vectorColumnIndex", only: "mariadb", fn: func(b *Blueprint) { b.Vector("embedding", 3).Index() }, want: []string{
			myAdd("users", "`embedding` vector(3) not null"),
			"alter table `users` add vector index `users_embedding_vectorindex`(`embedding`) M=6 DISTANCE=cosine",
		}},
	})
}

// Source: DatabaseMySqlSchemaGrammarTest and DatabaseMariaDbSchemaGrammarTest
// (column types and modifiers).
func TestMySQLColumns(t *testing.T) {
	add := func(col string) []string { return []string{myAdd("users", col)} }
	myRun(t, []myCase{
		{name: "testAddingIncrementingID", fn: func(b *Blueprint) { b.Increments("id") }, want: add("`id` int unsigned not null auto_increment primary key")},
		{name: "testAddingSmallIncrementingID", fn: func(b *Blueprint) { b.SmallIncrements("id") }, want: add("`id` smallint unsigned not null auto_increment primary key")},
		{name: "testAddingID", fn: func(b *Blueprint) { b.ID() }, want: add("`id` bigint unsigned not null auto_increment primary key")},
		{name: "testAddingID/named", fn: func(b *Blueprint) { b.ID("foo") }, want: add("`foo` bigint unsigned not null auto_increment primary key")},
		{name: "testAddingBigIncrementingID", fn: func(b *Blueprint) { b.BigIncrements("id") }, want: add("`id` bigint unsigned not null auto_increment primary key")},
		{name: "testAddingColumnInTableFirst", fn: func(b *Blueprint) { b.String("name").First() }, want: add("`name` varchar(255) not null first")},
		{name: "testAddingColumnAfterAnotherColumn", fn: func(b *Blueprint) { b.String("name").After("foo") }, want: add("`name` varchar(255) not null after `foo`")},
		{name: "testAddingMultipleColumnsAfterAnotherColumn", fn: func(b *Blueprint) {
			b.After("foo", func(b *Blueprint) {
				b.String("one")
				b.String("two")
			})
			b.String("three")
		}, want: []string{
			myAdd("users", "`one` varchar(255) not null after `foo`"),
			myAdd("users", "`two` varchar(255) not null after `one`"),
			myAdd("users", "`three` varchar(255) not null"),
		}},
		{name: "products:testAddingGeneratedColumn", fn: func(b *Blueprint) {
			b.Integer("price")
			b.Integer("discounted_virtual").VirtualAs("price - 5")
			b.Integer("discounted_stored").StoredAs("price - 5")
		}, want: []string{
			myAdd("products", "`price` int not null"),
			myAdd("products", "`discounted_virtual` int as (price - 5)"),
			myAdd("products", "`discounted_stored` int as (price - 5) stored"),
		}},
		{name: "products:testAddingGeneratedColumn/notNull", fn: func(b *Blueprint) {
			b.Integer("price")
			b.Integer("discounted_virtual").VirtualAs("price - 5").Nullable(false)
			b.Integer("discounted_stored").StoredAs("price - 5").Nullable(false)
		}, want: []string{
			myAdd("products", "`price` int not null"),
			myAdd("products", "`discounted_virtual` int as (price - 5) not null"),
			myAdd("products", "`discounted_stored` int as (price - 5) stored not null"),
		}},
		{name: "links:testAddingGeneratedColumnWithCharset", fn: func(b *Blueprint) {
			b.String("url", 2083).Charset("ascii")
			b.String("url_hash_virtual", 64).VirtualAs("sha2(url, 256)").Charset("ascii")
			b.String("url_hash_stored", 64).StoredAs("sha2(url, 256)").Charset("ascii")
		}, want: []string{
			myAdd("links", "`url` varchar(2083) character set ascii not null"),
			myAdd("links", "`url_hash_virtual` varchar(64) character set ascii as (sha2(url, 256))"),
			myAdd("links", "`url_hash_stored` varchar(64) character set ascii as (sha2(url, 256)) stored"),
		}},
		{name: "products:testAddingGeneratedColumnByExpression", fn: func(b *Blueprint) {
			b.Integer("price")
			b.Integer("discounted_virtual").VirtualAs(database.Raw("price - 5"))
			b.Integer("discounted_stored").StoredAs(database.Raw("price - 5"))
		}, want: []string{
			myAdd("products", "`price` int not null"),
			myAdd("products", "`discounted_virtual` int as (price - 5)"),
			myAdd("products", "`discounted_stored` int as (price - 5) stored"),
		}},
		{name: "testAddingInvisibleColumn", fn: func(b *Blueprint) { b.String("secret", 64).Nullable(false).Invisible() }, want: add("`secret` varchar(64) not null invisible")},
		{name: "testAddingString", fn: func(b *Blueprint) { b.String("foo") }, want: add("`foo` varchar(255) not null")},
		{name: "testAddingString/length", fn: func(b *Blueprint) { b.String("foo", 100) }, want: add("`foo` varchar(100) not null")},
		{name: "testAddingString/default", fn: func(b *Blueprint) { b.String("foo", 100).Nullable().Default("bar") }, want: add("`foo` varchar(100) null default 'bar'")},
		{name: "testAddingString/expression", fn: func(b *Blueprint) { b.String("foo", 100).Nullable().Default(database.Raw("CURRENT TIMESTAMP")) },
			want: add("`foo` varchar(100) null default CURRENT TIMESTAMP")},
		{name: "testAddingString/enum", fn: func(b *Blueprint) { b.String("foo", 100).Nullable().Default(stringer("bar")) }, want: add("`foo` varchar(100) null default 'bar'")},
		{name: "testAddingText", fn: func(b *Blueprint) { b.Text("foo") }, want: add("`foo` text not null")},
		{name: "testAddingMediumText", fn: func(b *Blueprint) { b.MediumText("foo") }, want: add("`foo` mediumtext not null")},
		{name: "testAddingLongText", fn: func(b *Blueprint) { b.LongText("foo") }, want: add("`foo` longtext not null")},
		{name: "testAddingChar", fn: func(b *Blueprint) { b.Char("foo", 2) }, want: add("`foo` char(2) not null")},
		{name: "testAddingBigInteger", fn: func(b *Blueprint) { b.BigInteger("foo") }, want: add("`foo` bigint not null")},
		{name: "testAddingBigInteger/autoIncrement", fn: func(b *Blueprint) { b.BigInteger("foo").AutoIncrement() }, want: add("`foo` bigint not null auto_increment primary key")},
		{name: "testAddingInteger", fn: func(b *Blueprint) { b.Integer("foo") }, want: add("`foo` int not null")},
		{name: "testAddingInteger/autoIncrement", fn: func(b *Blueprint) { b.Integer("foo").AutoIncrement() }, want: add("`foo` int not null auto_increment primary key")},
		{name: "testAddingIncrementsWithStartingValues", fn: func(b *Blueprint) { b.ID().StartingValue(1000) }, want: []string{
			myAdd("users", "`id` bigint unsigned not null auto_increment primary key"),
			"alter table `users` auto_increment = 1000",
		}},
		{name: "testAddingMediumInteger", fn: func(b *Blueprint) { b.MediumInteger("foo") }, want: add("`foo` mediumint not null")},
		{name: "testAddingMediumInteger/autoIncrement", fn: func(b *Blueprint) { b.MediumInteger("foo").AutoIncrement() }, want: add("`foo` mediumint not null auto_increment primary key")},
		{name: "testAddingSmallInteger", fn: func(b *Blueprint) { b.SmallInteger("foo") }, want: add("`foo` smallint not null")},
		{name: "testAddingSmallInteger/autoIncrement", fn: func(b *Blueprint) { b.SmallInteger("foo").AutoIncrement() }, want: add("`foo` smallint not null auto_increment primary key")},
		{name: "testAddingTinyInteger", fn: func(b *Blueprint) { b.TinyInteger("foo") }, want: add("`foo` tinyint not null")},
		{name: "testAddingTinyInteger/autoIncrement", fn: func(b *Blueprint) { b.TinyInteger("foo").AutoIncrement() }, want: add("`foo` tinyint not null auto_increment primary key")},
		{name: "testAddingFloat", fn: func(b *Blueprint) { b.Float("foo", 5) }, want: add("`foo` float(5) not null")},
		{name: "testAddingFloat/noPrecision", fn: func(b *Blueprint) { b.Float("foo", 0) }, want: add("`foo` float not null")},
		{name: "testAddingDouble", fn: func(b *Blueprint) { b.Double("foo") }, want: add("`foo` double not null")},
		{name: "testAddingDecimal", fn: func(b *Blueprint) { b.Decimal("foo", 5, 2) }, want: add("`foo` decimal(5, 2) not null")},
		{name: "testAddingBoolean", fn: func(b *Blueprint) { b.Boolean("foo") }, want: add("`foo` tinyint(1) not null")},
		{name: "testAddingEnum", fn: func(b *Blueprint) {
			b.Enum("role", []string{"member", "admin"})
			b.Enum("status", []string{"bar"})
		}, want: []string{myAdd("users", "`role` enum('member', 'admin') not null"), myAdd("users", "`status` enum('bar') not null")}},
		{name: "testAddingSet", fn: func(b *Blueprint) { b.Set("role", []string{"member", "admin"}) }, want: add("`role` set('member', 'admin') not null")},
		{name: "testAddingJson", fn: func(b *Blueprint) { b.JSON("foo") }, want: add("`foo` json not null")},
		{name: "testAddingJsonb", fn: func(b *Blueprint) { b.JSONB("foo") }, want: add("`foo` json not null")},
		{name: "testAddingDate", version: "8.0.13", mariaV: "10.3.0", fn: func(b *Blueprint) { b.Date("foo") }, want: add("`foo` date not null")},
		{name: "testAddingDateWithDefaultCurrent", version: "8.0.13", mariaV: "10.3.0", fn: func(b *Blueprint) { b.Date("foo").UseCurrent() },
			want: add("`foo` date not null default (CURDATE())")},
		{name: "testAddingDateWithDefaultCurrentOn57", only: "mysql", version: "5.7", fn: func(b *Blueprint) { b.Date("foo").UseCurrent() }, want: add("`foo` date not null")},
		{name: "testAddingYear", version: "8.0.13", mariaV: "10.3.0", fn: func(b *Blueprint) { b.Year("birth_year") }, want: add("`birth_year` year not null")},
		{name: "testAddingYearWithDefaultCurrent", version: "8.0.13", mariaV: "10.3.0", fn: func(b *Blueprint) { b.Year("birth_year").UseCurrent() },
			want: add("`birth_year` year not null default (YEAR(CURDATE()))")},
		{name: "testAddingYearWithDefaultCurrentOn57", only: "mysql", version: "5.7", fn: func(b *Blueprint) { b.Year("birth_year").UseCurrent() },
			want: add("`birth_year` year not null")},
		{name: "testAddingDateTime", fn: func(b *Blueprint) { b.DateTime("foo") }, want: add("`foo` datetime not null")},
		{name: "testAddingDateTime/precision", fn: func(b *Blueprint) { b.DateTime("foo", 1) }, want: add("`foo` datetime(1) not null")},
		{name: "testAddingDateTimeWithDefaultCurrent", fn: func(b *Blueprint) { b.DateTime("foo").UseCurrent() }, want: add("`foo` datetime not null default CURRENT_TIMESTAMP")},
		{name: "testAddingDateTimeWithOnUpdateCurrent", fn: func(b *Blueprint) { b.DateTime("foo").UseCurrentOnUpdate() },
			want: add("`foo` datetime not null on update CURRENT_TIMESTAMP")},
		{name: "testAddingDateTimeWithDefaultCurrentAndOnUpdateCurrent", fn: func(b *Blueprint) { b.DateTime("foo").UseCurrent().UseCurrentOnUpdate() },
			want: add("`foo` datetime not null default CURRENT_TIMESTAMP on update CURRENT_TIMESTAMP")},
		{name: "testAddingDateTimeWithDefaultCurrentOnUpdateCurrentAndPrecision", fn: func(b *Blueprint) { b.DateTime("foo", 3).UseCurrent().UseCurrentOnUpdate() },
			want: add("`foo` datetime(3) not null default CURRENT_TIMESTAMP(3) on update CURRENT_TIMESTAMP(3)")},
		{name: "testAddingDateTimeTz", fn: func(b *Blueprint) { b.DateTimeTz("foo", 1) }, want: add("`foo` datetime(1) not null")},
		{name: "testAddingDateTimeTz/noPrecision", fn: func(b *Blueprint) { b.DateTimeTz("foo") }, want: add("`foo` datetime not null")},
		{name: "testAddingTime", fn: func(b *Blueprint) { b.Time("created_at") }, want: add("`created_at` time not null")},
		{name: "testAddingTimeWithPrecision", fn: func(b *Blueprint) { b.Time("created_at", 1) }, want: add("`created_at` time(1) not null")},
		{name: "testAddingTimeTz", fn: func(b *Blueprint) { b.TimeTz("created_at") }, want: add("`created_at` time not null")},
		{name: "testAddingTimeTzWithPrecision", fn: func(b *Blueprint) { b.TimeTz("created_at", 1) }, want: add("`created_at` time(1) not null")},
		{name: "testAddingTimestamp", fn: func(b *Blueprint) { b.Timestamp("created_at") }, want: add("`created_at` timestamp not null")},
		{name: "testAddingTimestampWithPrecision", fn: func(b *Blueprint) { b.Timestamp("created_at", 1) }, want: add("`created_at` timestamp(1) not null")},
		{name: "testAddingTimestampWithDefault", fn: func(b *Blueprint) { b.Timestamp("created_at").Default("2015-07-22 11:43:17") },
			want: add("`created_at` timestamp not null default '2015-07-22 11:43:17'")},
		{name: "testAddingTimestampWithDefaultCurrentSpecifyingPrecision", fn: func(b *Blueprint) { b.Timestamp("created_at", 1).UseCurrent() },
			want: add("`created_at` timestamp(1) not null default CURRENT_TIMESTAMP(1)")},
		{name: "testAddingTimestampWithOnUpdateCurrentSpecifyingPrecision", fn: func(b *Blueprint) { b.Timestamp("created_at", 1).UseCurrentOnUpdate() },
			want: add("`created_at` timestamp(1) not null on update CURRENT_TIMESTAMP(1)")},
		{name: "testAddingTimestampWithDefaultCurrentAndOnUpdateCurrentSpecifyingPrecision", fn: func(b *Blueprint) {
			b.Timestamp("created_at", 1).UseCurrent().UseCurrentOnUpdate()
		}, want: add("`created_at` timestamp(1) not null default CURRENT_TIMESTAMP(1) on update CURRENT_TIMESTAMP(1)")},
		{name: "testAddingTimestampTz", fn: func(b *Blueprint) { b.TimestampTz("created_at") }, want: add("`created_at` timestamp not null")},
		{name: "testAddingTimestampTzWithPrecision", fn: func(b *Blueprint) { b.TimestampTz("created_at", 1) }, want: add("`created_at` timestamp(1) not null")},
		{name: "testAddingTimeStampTzWithDefault", fn: func(b *Blueprint) { b.TimestampTz("created_at").Default("2015-07-22 11:43:17") },
			want: add("`created_at` timestamp not null default '2015-07-22 11:43:17'")},
		{name: "testAddingTimestamps", fn: func(b *Blueprint) { b.Timestamps() },
			want: []string{myAdd("users", "`created_at` timestamp null"), myAdd("users", "`updated_at` timestamp null")}},
		{name: "testAddingTimestampsTz", fn: func(b *Blueprint) { b.TimestampsTz() },
			want: []string{myAdd("users", "`created_at` timestamp null"), myAdd("users", "`updated_at` timestamp null")}},
		{name: "testAddingRememberToken", fn: func(b *Blueprint) { b.RememberToken() }, want: add("`remember_token` varchar(100) null")},
		{name: "testAddingBinary", fn: func(b *Blueprint) { b.Binary("foo") }, want: add("`foo` blob not null")},
		{name: "testAddingBinary/varbinary", fn: func(b *Blueprint) { b.Binary("foo", 16) }, want: add("`foo` varbinary(16) not null")},
		{name: "testAddingBinary/fixed", fn: func(b *Blueprint) { b.Binary("foo", 16, true) }, want: add("`foo` binary(16) not null")},
		{name: "testAddingUuid", mariaV: "10.7.0", fn: func(b *Blueprint) { b.UUID("foo") }, want: add("`foo` char(36) not null"), maria: add("`foo` uuid not null")},
		{name: "testAddingUuidOn106", only: "mariadb", mariaV: "10.6.21", fn: func(b *Blueprint) { b.UUID("foo") }, want: add("`foo` char(36) not null")},
		{name: "testAddingUuidDefaultsColumnName", mariaV: "10.7.0", fn: func(b *Blueprint) { b.UUID() }, want: add("`uuid` char(36) not null"), maria: add("`uuid` uuid not null")},
		{name: "testAddingIpAddress", fn: func(b *Blueprint) { b.IPAddress("foo") }, want: add("`foo` varchar(45) not null")},
		{name: "testAddingIpAddressDefaultsColumnName", fn: func(b *Blueprint) { b.IPAddress() }, want: add("`ip_address` varchar(45) not null")},
		{name: "testAddingMacAddress", fn: func(b *Blueprint) { b.MACAddress("foo") }, want: add("`foo` varchar(17) not null")},
		{name: "testAddingMacAddressDefaultsColumnName", fn: func(b *Blueprint) { b.MACAddress() }, want: add("`mac_address` varchar(17) not null")},
		{name: "geo:testAddingGeometry", fn: func(b *Blueprint) { b.Geometry("coordinates") }, want: []string{myAdd("geo", "`coordinates` geometry not null")}},
		{name: "geo:testAddingGeography", fn: func(b *Blueprint) { b.Geography("coordinates") },
			want:  []string{myAdd("geo", "`coordinates` geometry srid 4326 not null")},
			maria: []string{myAdd("geo", "`coordinates` geometry ref_system_id=4326 not null")}},
		{name: "geo:testAddingPoint", fn: func(b *Blueprint) { b.Geometry("coordinates", "point") }, want: []string{myAdd("geo", "`coordinates` point not null")}},
		{name: "geo:testAddingPointWithSrid", fn: func(b *Blueprint) { b.Geometry("coordinates", "point", 4326) },
			want:  []string{myAdd("geo", "`coordinates` point srid 4326 not null")},
			maria: []string{myAdd("geo", "`coordinates` point ref_system_id=4326 not null")}},
		{name: "geo:testAddingPointWithSridColumn", fn: func(b *Blueprint) { b.Geometry("coordinates", "point", 4326).After("id") },
			want:  []string{myAdd("geo", "`coordinates` point srid 4326 not null after `id`")},
			maria: []string{myAdd("geo", "`coordinates` point ref_system_id=4326 not null after `id`")}},
		{name: "geo:testAddingLineString", fn: func(b *Blueprint) { b.Geometry("coordinates", "linestring") }, want: []string{myAdd("geo", "`coordinates` linestring not null")}},
		{name: "geo:testAddingPolygon", fn: func(b *Blueprint) { b.Geometry("coordinates", "polygon") }, want: []string{myAdd("geo", "`coordinates` polygon not null")}},
		{name: "geo:testAddingGeometryCollection", fn: func(b *Blueprint) { b.Geometry("coordinates", "geometrycollection") },
			want: []string{myAdd("geo", "`coordinates` geometrycollection not null")}},
		{name: "geo:testAddingMultiPoint", fn: func(b *Blueprint) { b.Geometry("coordinates", "multipoint") }, want: []string{myAdd("geo", "`coordinates` multipoint not null")}},
		{name: "geo:testAddingMultiLineString", fn: func(b *Blueprint) { b.Geometry("coordinates", "multilinestring") },
			want: []string{myAdd("geo", "`coordinates` multilinestring not null")}},
		{name: "geo:testAddingMultiPolygon", fn: func(b *Blueprint) { b.Geometry("coordinates", "multipolygon") }, want: []string{myAdd("geo", "`coordinates` multipolygon not null")}},
		{name: "geo:unknownSubtype", fn: func(b *Blueprint) { b.Geometry("coordinates", "Circle") }, want: []string{myAdd("geo", "`coordinates` geometry not null")}},
		{name: "testAddingComment", fn: func(b *Blueprint) { b.String("foo").Comment("Escape ' when using words like it's") },
			want: add(`` + "`foo`" + ` varchar(255) not null comment 'Escape \' when using words like it\'s'`)},
		{name: "testAddingComment/slashes", fn: func(b *Blueprint) { b.String("foo").Comment("a \"b\" \\c\x00") },
			want: add("`foo` varchar(255) not null comment 'a \\\"b\\\" \\\\c\\0'")},
		{name: "embeddings:testAddingVector", fn: func(b *Blueprint) { b.Vector("embedding", 384) }, want: []string{myAdd("embeddings", "`embedding` vector(384) not null")}},
		{name: "embeddings:vectorWithoutDimensions", fn: func(b *Blueprint) { b.Vector("embedding") }, want: []string{myAdd("embeddings", "`embedding` vector not null")}},
		{name: "testRawColumn", fn: func(b *Blueprint) { b.RawColumn("legacy_boolean", "INT(1)").Nullable() }, want: add("`legacy_boolean` INT(1) null")},
		{name: "testTinyTextColumn", fn: func(b *Blueprint) { b.TinyText("note") }, want: add("`note` tinytext not null")},
		{name: "testTinyTextNullableColumn", fn: func(b *Blueprint) { b.TinyText("note").Nullable() }, want: add("`note` tinytext null")},
		{name: "testColumnDefault", fn: func(b *Blueprint) { b.TinyText("note").Default("this will work") }, want: add("`note` tinytext not null default 'this will work'")},
		{name: "testColumnDefault/apostrophe", fn: func(b *Blueprint) { b.TinyText("note").Default("this'll work too") },
			want: add("`note` tinytext not null default 'this''ll work too'")},
		{name: "testColumnDefault/enum", fn: func(b *Blueprint) { b.TinyText("note").Default(valuer("this'll work too")) },
			want: add("`note` tinytext not null default 'this''ll work too'")},
		{name: "testColumnDefault/bool", fn: func(b *Blueprint) { b.Boolean("active").Default(true) }, want: add("`active` tinyint(1) not null default '1'")},
	})
}

// Source: DatabaseMySqlSchemaGrammarTest::testCreateTableWithVirtualAsColumn,
// testCreateTableWithVirtualAsColumnWhenJsonColumnHasArrayKey,
// testCreateTableWithStoredAsColumn (and the MariaDB versions).
func TestMySQLGeneratedJSONColumns(t *testing.T) {
	create := func(fn func(b *Blueprint)) func(b *Blueprint) {
		return func(b *Blueprint) { b.Create(); fn(b) }
	}
	myRun(t, []myCase{
		{name: "testCreateTableWithVirtualAsColumn", opts: myCharset, fn: create(func(b *Blueprint) {
			b.String("my_column")
			b.String("my_other_column").VirtualAs("my_column")
		}), want: []string{"create table `users` (`my_column` varchar(255) not null, `my_other_column` varchar(255) as (my_column)) default character set utf8 collate 'utf8_unicode_ci'"}},
		{name: "testCreateTableWithVirtualAsColumn/json", fn: create(func(b *Blueprint) {
			b.String("my_json_column")
			b.String("my_other_column").VirtualAsJSON("my_json_column->some_attribute")
		}),
			want:  []string{"create table `users` (`my_json_column` varchar(255) not null, `my_other_column` varchar(255) as (json_unquote(json_extract(`my_json_column`, '$.\"some_attribute\"'))))"},
			maria: []string{"create table `users` (`my_json_column` varchar(255) not null, `my_other_column` varchar(255) as (json_value(`my_json_column`, '$.\"some_attribute\"')))"}},
		{name: "testCreateTableWithVirtualAsColumn/nested", fn: create(func(b *Blueprint) {
			b.String("my_json_column")
			b.String("my_other_column").VirtualAsJSON("my_json_column->some_attribute->nested")
		}),
			want:  []string{"create table `users` (`my_json_column` varchar(255) not null, `my_other_column` varchar(255) as (json_unquote(json_extract(`my_json_column`, '$.\"some_attribute\".\"nested\"'))))"},
			maria: []string{"create table `users` (`my_json_column` varchar(255) not null, `my_other_column` varchar(255) as (json_value(`my_json_column`, '$.\"some_attribute\".\"nested\"')))"}},
		{name: "testCreateTableWithVirtualAsColumnWhenJsonColumnHasArrayKey", fn: create(func(b *Blueprint) {
			b.String("my_json_column").VirtualAsJSON("my_json_column->foo[0][1]")
		}),
			want:  []string{"create table `users` (`my_json_column` varchar(255) as (json_unquote(json_extract(`my_json_column`, '$.\"foo\"[0][1]'))))"},
			maria: []string{"create table `users` (`my_json_column` varchar(255) as (json_value(`my_json_column`, '$.\"foo\"[0][1]')))"}},
		{name: "testCreateTableWithStoredAsColumn", opts: myCharset, fn: create(func(b *Blueprint) {
			b.String("my_column")
			b.String("my_other_column").StoredAs("my_column")
		}), want: []string{"create table `users` (`my_column` varchar(255) not null, `my_other_column` varchar(255) as (my_column) stored) default character set utf8 collate 'utf8_unicode_ci'"}},
		{name: "testCreateTableWithStoredAsColumn/json", fn: create(func(b *Blueprint) {
			b.String("my_json_column")
			b.String("my_other_column").StoredAsJSON("my_json_column->some_attribute")
		}),
			want:  []string{"create table `users` (`my_json_column` varchar(255) not null, `my_other_column` varchar(255) as (json_unquote(json_extract(`my_json_column`, '$.\"some_attribute\"'))) stored)"},
			maria: []string{"create table `users` (`my_json_column` varchar(255) not null, `my_other_column` varchar(255) as (json_value(`my_json_column`, '$.\"some_attribute\"')) stored)"}},
		{name: "testCreateTableWithStoredAsColumn/nested", fn: create(func(b *Blueprint) {
			b.String("my_json_column")
			b.String("my_other_column").StoredAsJSON("my_json_column->some_attribute->nested")
		}),
			want:  []string{"create table `users` (`my_json_column` varchar(255) not null, `my_other_column` varchar(255) as (json_unquote(json_extract(`my_json_column`, '$.\"some_attribute\".\"nested\"'))) stored)"},
			maria: []string{"create table `users` (`my_json_column` varchar(255) not null, `my_other_column` varchar(255) as (json_value(`my_json_column`, '$.\"some_attribute\".\"nested\"')) stored)"}},
		{name: "virtualAsJSON/plain", fn: create(func(b *Blueprint) { b.String("copy").VirtualAsJSON("other") }),
			want: []string{"create table `users` (`copy` varchar(255) as (other))"}},
	})
}

// Source: DatabaseMySqlSchemaGrammarTest::testAddingColumnWithAlgorithm …
// testAddingIndexWithIndexTypeAndInplaceAlgorithm (the DDL algorithm and
// lock options).
func TestMySQLAlgorithmAndLock(t *testing.T) {
	myRun(t, []myCase{
		{name: "testAddingColumnWithAlgorithm", fn: func(b *Blueprint) { b.String("name").Instant() },
			want: []string{"alter table `users` add `name` varchar(255) not null, algorithm=instant"}},
		{name: "testChangingColumnWithAlgorithm", fn: func(b *Blueprint) { b.String("name", 100).Change().Instant() },
			want: []string{"alter table `users` modify `name` varchar(100) not null, algorithm=instant"}},
		{name: "testDroppingColumnWithAlgorithm", fn: func(b *Blueprint) { b.DropColumn("name").Instant() },
			want: []string{"alter table `users` drop `name`, algorithm=instant"}},
		{name: "testAddingColumnWithLock", fn: func(b *Blueprint) { b.String("name").Lock("none") },
			want: []string{"alter table `users` add `name` varchar(255) not null, lock=none"}},
		{name: "testChangingColumnWithLock", fn: func(b *Blueprint) { b.String("name", 100).Change().Lock("none") },
			want: []string{"alter table `users` modify `name` varchar(100) not null, lock=none"}},
		{name: "testDroppingColumnWithLock", fn: func(b *Blueprint) { b.DropColumn("name").Lock("none") },
			want: []string{"alter table `users` drop `name`, lock=none"}},
		{name: "testColumnWithBothAlgorithmAndLock", fn: func(b *Blueprint) { b.String("name").Instant().Lock("none") },
			want: []string{"alter table `users` add `name` varchar(255) not null, algorithm=instant, lock=none"}},
		{name: "testAddingIndexWithLock", fn: func(b *Blueprint) { b.Index("name").Lock("none") },
			want: []string{"alter table `users` add index `users_name_index`(`name`), lock=none"}},
		{name: "testAddingUniqueIndexWithLock", fn: func(b *Blueprint) { b.Unique("email").Lock("shared") },
			want: []string{"alter table `users` add unique `users_email_unique`(`email`), lock=shared"}},
		{name: "testAddingPrimaryKeyWithLock", fn: func(b *Blueprint) { b.Primary("id").Lock("exclusive") },
			want: []string{"alter table `users` add primary key (`id`), lock=exclusive"}},
		{name: "testAddingForeignKeyWithLock", fn: func(b *Blueprint) { b.Foreign("user_id").References("id").On("accounts").Lock("none") },
			want: []string{"alter table `users` add constraint `users_user_id_foreign` foreign key (`user_id`) references `accounts` (`id`), lock=none"}},
		{name: "testAddingFullTextIndexWithLock", fn: func(b *Blueprint) { b.FullText("content").Lock("shared") },
			want: []string{"alter table `users` add fulltext `users_content_fulltext`(`content`), lock=shared"}},
		{name: "testAddingSpatialIndexWithLock", fn: func(b *Blueprint) { b.SpatialIndex("location").Lock("default") },
			want: []string{"alter table `users` add spatial index `users_location_spatialindex`(`location`), lock=default"}},
		{name: "testIndexWithAlgorithmAndLock", fn: func(b *Blueprint) { b.Index("name", "custom_idx").Algorithm("btree").Lock("none") },
			want: []string{"alter table `users` add index `custom_idx` using btree(`name`), lock=none"}},
		{name: "testAddingIndexWithInplaceAlgorithm", fn: func(b *Blueprint) { b.Index("name").Inplace() },
			want: []string{"alter table `users` add index `users_name_index`(`name`), algorithm=inplace"}},
		{name: "testAddingUniqueIndexWithInplaceAlgorithm", fn: func(b *Blueprint) { b.Unique("email").Inplace() },
			want: []string{"alter table `users` add unique `users_email_unique`(`email`), algorithm=inplace"}},
		{name: "testAddingPrimaryKeyWithInplaceAlgorithm", fn: func(b *Blueprint) { b.Primary("id").Inplace() },
			want: []string{"alter table `users` add primary key (`id`), algorithm=inplace"}},
		{name: "testAddingForeignKeyWithInplaceAlgorithm", fn: func(b *Blueprint) { b.Foreign("user_id").References("id").On("accounts").Inplace() },
			want: []string{"alter table `users` add constraint `users_user_id_foreign` foreign key (`user_id`) references `accounts` (`id`), algorithm=inplace"}},
		{name: "testAddingFullTextIndexWithInplaceAlgorithm", fn: func(b *Blueprint) { b.FullText("content").Inplace() },
			want: []string{"alter table `users` add fulltext `users_content_fulltext`(`content`), algorithm=inplace"}},
		{name: "testAddingSpatialIndexWithInplaceAlgorithm", fn: func(b *Blueprint) { b.SpatialIndex("location").Inplace() },
			want: []string{"alter table `users` add spatial index `users_location_spatialindex`(`location`), algorithm=inplace"}},
		{name: "testAddingIndexWithInplaceAlgorithmAndLock", fn: func(b *Blueprint) { b.Index("name").Inplace().Lock("none") },
			want: []string{"alter table `users` add index `users_name_index`(`name`), algorithm=inplace, lock=none"}},
		{name: "testAddingPrimaryKeyWithInplaceAlgorithmAndLock", fn: func(b *Blueprint) { b.Primary("id").Inplace().Lock("none") },
			want: []string{"alter table `users` add primary key (`id`), algorithm=inplace, lock=none"}},
		{name: "testAddingForeignKeyWithInplaceAlgorithmAndLock", fn: func(b *Blueprint) {
			b.Foreign("user_id").References("id").On("accounts").Inplace().Lock("none")
		}, want: []string{"alter table `users` add constraint `users_user_id_foreign` foreign key (`user_id`) references `accounts` (`id`), algorithm=inplace, lock=none"}},
		{name: "testAddingIndexWithoutInplaceAlgorithm", fn: func(b *Blueprint) { b.Index("name").Inplace(false) },
			want: []string{"alter table `users` add index `users_name_index`(`name`)"}},
		{name: "testAddingIndexWithIndexTypeAndInplaceAlgorithm", fn: func(b *Blueprint) {
			b.Index("name", "custom_idx").Algorithm("btree").Inplace().Lock("none")
		}, want: []string{"alter table `users` add index `custom_idx` using btree(`name`), algorithm=inplace, lock=none"}},
	})
}

// Source: DatabaseMySqlSchemaGrammarTest::testAddingForeignID,
// testAddingForeignIdSpecifyingIndexNameInConstraint, testAddingForeignUuid
// and the MySQL assertions of the DatabaseSchemaBlueprintTest relationship
// and morph tests.
func TestMySQLRelationshipColumns(t *testing.T) {
	fk := func(table, col, on, key string) string {
		return "alter table `" + table + "` add constraint `" + table + "_" + col + "_foreign` foreign key (`" + col + "`) references `" + on + "` (`" + key + "`)"
	}
	idCols := func(typ string) []string {
		return []string{
			myAdd("users", "`foo` "+typ+" not null"),
			myAdd("users", "`company_id` "+typ+" not null"), fk("users", "company_id", "companies", "id"),
			myAdd("users", "`laravel_idea_id` "+typ+" not null"), fk("users", "laravel_idea_id", "laravel_ideas", "id"),
			myAdd("users", "`team_id` "+typ+" not null"), fk("users", "team_id", "teams", "id"),
			myAdd("users", "`team_column_id` "+typ+" not null"), fk("users", "team_column_id", "teams", "id"),
		}
	}
	myRun(t, []myCase{
		{name: "testAddingForeignID", fn: func(b *Blueprint) {
			b.ForeignID("foo")
			b.ForeignID("company_id").Constrained()
			b.ForeignID("laravel_idea_id").Constrained()
			b.ForeignID("team_id").References("id").On("teams")
			b.ForeignID("team_column_id").Constrained("teams")
		}, want: idCols("bigint unsigned")},
		{name: "testAddingForeignIdSpecifyingIndexNameInConstraint", fn: func(b *Blueprint) { b.ForeignID("company_id").Constrained("", "", "my_index") }, want: []string{
			myAdd("users", "`company_id` bigint unsigned not null"),
			"alter table `users` add constraint `my_index` foreign key (`company_id`) references `companies` (`id`)",
		}},
		{name: "testAddingForeignUuid", mariaV: "10.7.0", fn: func(b *Blueprint) {
			b.ForeignUUID("foo")
			b.ForeignUUID("company_id").Constrained()
			b.ForeignUUID("laravel_idea_id").Constrained()
			b.ForeignUUID("team_id").References("id").On("teams")
			b.ForeignUUID("team_column_id").Constrained("teams")
		}, want: idCols("char(36)"), maria: idCols("uuid")},
		{name: "posts:testGenerateRelationshipColumnWithIncrementalModel", fn: func(b *Blueprint) { b.ForeignIDFor(userModel{}) },
			want: []string{myAdd("posts", "`user_id` bigint unsigned not null")}},
		{name: "posts:testGenerateRelationshipColumnWithNonIncrementalModel", fn: func(b *Blueprint) { b.ForeignIDFor(nonIncrementedModel{}) },
			want: []string{myAdd("posts", "`model_using_non_incremented_int_id` bigint unsigned not null")}},
		{name: "posts:testGenerateRelationshipColumnWithUuidModel", fn: func(b *Blueprint) { b.ForeignIDFor(uuidModel{}) },
			want: []string{myAdd("posts", "`model_using_uuid_id` char(36) not null")}, maria: []string{myAdd("posts", "`model_using_uuid_id` uuid not null")}},
		{name: "posts:testGenerateUuidRelationshipColumnWithUuidModel", only: "mysql", fn: func(b *Blueprint) { b.ForeignUUIDFor(uuidModel{}) },
			want: []string{myAdd("posts", "`model_using_uuid_id` char(36) not null")}},
		{name: "posts:testGenerateUlidRelationshipColumnWithUlidModel", fn: func(b *Blueprint) { b.ForeignULIDFor(ulidFKModel{}) },
			want: []string{myAdd("posts", "`model_using_ulid_id` char(26) not null")}},
		{name: "posts:testGenerateRelationshipConstrainedColumn", fn: func(b *Blueprint) { b.ForeignIDFor(userModel{}).Constrained() },
			want: []string{myAdd("posts", "`user_id` bigint unsigned not null"), fk("posts", "user_id", "users", "id")}},
		{name: "posts:testGenerateUuidRelationshipConstrainedColumn", only: "mysql", fn: func(b *Blueprint) { b.ForeignUUIDFor(uuidModel{}).Constrained() },
			want: []string{myAdd("posts", "`model_using_uuid_id` char(36) not null"), fk("posts", "model_using_uuid_id", "model", "id")}},
		{name: "posts:testGenerateUlidRelationshipConstrainedColumn", fn: func(b *Blueprint) { b.ForeignULIDFor(ulidFKModel{}).Constrained() },
			want: []string{myAdd("posts", "`model_using_ulid_id` char(26) not null"), fk("posts", "model_using_ulid_id", "model", "id")}},
		{name: "posts:testGenerateRelationshipForModelWithNonStandardPrimaryKeyName", fn: func(b *Blueprint) { b.ForeignIDFor(internalKeyModel{}).Constrained() },
			want: []string{myAdd("posts", "`user_internal_id` bigint unsigned not null"), fk("posts", "user_internal_id", "users", "internal_id")}},
		{name: "posts:testDropRelationshipColumnWithIncrementalModel", fn: func(b *Blueprint) { b.DropForeignIDFor(userModel{}) },
			want: []string{"alter table `posts` drop `user_id`"}},
		{name: "posts:testDropRelationshipColumnWithUuidModel", fn: func(b *Blueprint) { b.DropForeignIDFor(uuidModel{}) },
			want: []string{"alter table `posts` drop `model_using_uuid_id`"}},
		{name: "posts:testDropConstrainedRelationshipColumnWithIncrementalModel", fn: func(b *Blueprint) { b.DropConstrainedForeignIDFor(userModel{}) },
			want: []string{"alter table `posts` drop foreign key `posts_user_id_foreign`", "alter table `posts` drop `user_id`"}},
		{name: "posts:testDropConstrainedRelationshipColumnWithUuidModel", fn: func(b *Blueprint) { b.DropConstrainedForeignIDFor(uuidModel{}) },
			want: []string{"alter table `posts` drop foreign key `posts_model_using_uuid_id_foreign`", "alter table `posts` drop `model_using_uuid_id`"}},
	})

	morph := func(null, typ string) []string {
		return []string{
			myAdd("comments", "`commentable_type` varchar(255) "+null),
			myAdd("comments", "`commentable_id` "+typ+" "+null),
			"alter table `comments` add index `comments_commentable_type_commentable_id_index`(`commentable_type`, `commentable_id`)",
		}
	}
	for _, kt := range []struct{ key, typ string }{{"int", "bigint unsigned"}, {"uuid", "char(36)"}, {"ulid", "char(26)"}} {
		t.Run("testDefaultUsing"+kt.key+"Morph", func(t *testing.T) {
			restoreDefaults(t)
			if err := SetDefaultMorphKeyType(kt.key); err != nil {
				t.Fatal(err)
			}
			b := mySchema("mysql", "", "8.4.0", nil)
			eq(t, sqlOf(t, b, "comments", func(b *Blueprint) { b.Morphs("commentable") }), morph("not null", kt.typ)...)
			eq(t, sqlOf(t, b, "comments", func(b *Blueprint) { b.NullableMorphs("commentable") }), morph("null", kt.typ)...)
		})
	}
}

// Source: DatabaseSchemaBlueprintTest::testNativeColumnModifyingOnMySql,
// testRemoveColumn, testDefaultCurrentDate, testDefaultCurrentDateTime,
// testDefaultCurrentTimestamp, testDefaultCurrentYear, testRenameColumn,
// testDropColumn (MySQL assertions).
func TestMySQLBlueprint(t *testing.T) {
	myRun(t, []myCase{
		{name: "testNativeColumnModifyingOnMySql", only: "mysql", fn: func(b *Blueprint) {
			b.Double("amount").Nullable().Invisible().After("name").Change()
			b.Timestamp("added_at", 4).Nullable(false).UseCurrent().UseCurrentOnUpdate().Change()
			b.Enum("difficulty", []string{"easy", "hard"}).Default("easy").Charset("utf8mb4").Collation("unicode").Change()
			b.Geometry("positions", "multipolygon", 1234).StoredAs("expression").Change()
			b.String("old_name", 50).RenameTo("new_name").Change()
			b.BigIncrements("id").First().From(10).Comment("my comment").Change()
		}, want: []string{
			"alter table `users` modify `amount` double null invisible after `name`",
			"alter table `users` modify `added_at` timestamp(4) not null default CURRENT_TIMESTAMP(4) on update CURRENT_TIMESTAMP(4)",
			"alter table `users` modify `difficulty` enum('easy', 'hard') character set utf8mb4 collate 'unicode' not null default 'easy'",
			"alter table `users` modify `positions` multipolygon srid 1234 as (expression) stored",
			"alter table `users` change `old_name` `new_name` varchar(50) not null",
			"alter table `users` modify `id` bigint unsigned not null auto_increment comment 'my comment' first",
			"alter table `users` auto_increment = 10",
		}},
		{name: "changePrimaryAutoIncrement", only: "mysql", fn: func(b *Blueprint) { b.BigIncrements("id").Primary().Change() },
			want: []string{"alter table `users` modify `id` bigint unsigned not null auto_increment primary key"}},
		{name: "testRemoveColumn", fn: func(b *Blueprint) {
			b.String("foo")
			b.String("remove_this")
			b.RemoveColumn("remove_this")
		}, want: []string{myAdd("users", "`foo` varchar(255) not null")}},
		{name: "testDefaultCurrentDate", version: "8.0.13", fn: func(b *Blueprint) { b.Date("created").UseCurrent() },
			want: []string{myAdd("users", "`created` date not null default (CURDATE())")}},
		{name: "testDefaultCurrentDate/57", only: "mysql", version: "5.7", fn: func(b *Blueprint) { b.Date("created").UseCurrent() },
			want: []string{myAdd("users", "`created` date not null")}},
		{name: "testDefaultCurrentDate/mariaOnMySQLDriver", only: "mysql", version: "5.5.5-10.3.0-MariaDB", fn: func(b *Blueprint) { b.Date("created").UseCurrent() },
			want: []string{myAdd("users", "`created` date not null default (CURDATE())")}},
		{name: "testDefaultCurrentDateTime", fn: func(b *Blueprint) { b.DateTime("created").UseCurrent() },
			want: []string{myAdd("users", "`created` datetime not null default CURRENT_TIMESTAMP")}},
		{name: "testDefaultCurrentTimestamp", fn: func(b *Blueprint) { b.Timestamp("created").UseCurrent() },
			want: []string{myAdd("users", "`created` timestamp not null default CURRENT_TIMESTAMP")}},
		{name: "testDefaultCurrentYear", version: "8.0.13", fn: func(b *Blueprint) { b.Year("birth_year").UseCurrent() },
			want: []string{myAdd("users", "`birth_year` year not null default (YEAR(CURDATE()))")}},
		{name: "testDefaultCurrentYear/57", only: "mysql", version: "5.7", fn: func(b *Blueprint) { b.Year("birth_year").UseCurrent() },
			want: []string{myAdd("users", "`birth_year` year not null")}},
		{name: "testRenameColumn/8.0.4", only: "mysql", version: "8.0.4", fn: func(b *Blueprint) { b.RenameColumn("foo", "bar") },
			want: []string{"alter table `users` rename column `foo` to `bar`"}},
		{name: "testDropColumn/blueprint", fn: func(b *Blueprint) { b.DropColumn("foo") }, want: []string{"alter table `users` drop `foo`"}},
	})
}

// myColumnsDialect answers GetColumns from a fixed list, for the legacy
// rename tests.
type myColumnsDialect struct {
	MySQLDialect
	cols []query.ColumnInfo
}

func (d myColumnsDialect) GetColumns(context.Context, *Builder, string, string) ([]query.ColumnInfo, error) {
	if d.cols == nil {
		return nil, errors.New("no columns")
	}
	return d.cols, nil
}

func myStr(s string) *string { return &s }

// Source: DatabaseSchemaBlueprintTest::testNativeRenameColumnOnMysql57,
// testNativeRenameColumnOnLegacyMariaDB.
func TestMySQLLegacyRenameColumn(t *testing.T) {
	cols := []query.ColumnInfo{
		{Name: "name", Type: "varchar(255)", TypeName: "varchar", Nullable: true, Collation: myStr("utf8mb4_unicode_ci"), Default: myStr("foo")},
		{Name: "id", Type: "bigint unsigned", TypeName: "bigint", Comment: myStr("lorem ipsum"), AutoIncrement: true},
		{Name: "generated", Type: "int", TypeName: "int", Generation: &query.Generation{Type: "stored", Expression: myStr("expression")}},
		{Name: "foo", Type: "int", TypeName: "int", Nullable: true, Default: myStr("NULL")},
		{Name: "virtual", Type: "int", TypeName: "int", Generation: &query.Generation{Type: "virtual", Expression: myStr("a + 1")}},
		{Name: "at", Type: "timestamp", TypeName: "timestamp", Default: myStr("CURRENT_TIMESTAMP")},
	}
	rename := func(b *Blueprint) {
		b.RenameColumn("name", "title")
		b.RenameColumn("id", "key")
		b.RenameColumn("generated", "new_generated")
	}
	want := []string{
		"alter table `users` change `name` `title` varchar(255) collate 'utf8mb4_unicode_ci' null default 'foo'",
		"alter table `users` change `id` `key` bigint unsigned not null auto_increment comment 'lorem ipsum'",
		"alter table `users` change `generated` `new_generated` int as (expression) stored not null",
	}

	b := New(noDBConn("mysql", "", nil), MySQLGrammar{}, myColumnsDialect{cols: cols}, nil)
	b.SetServerVersion("5.7")
	eq(t, sqlOf(t, b, "users", rename), want...)

	b = New(noDBConn("mariadb", "", nil), MariaDBGrammar{}, myColumnsDialect{cols: cols}, nil)
	b.SetServerVersion("10.1.35")
	eq(t, sqlOf(t, b, "users", func(bp *Blueprint) {
		rename(bp)
		bp.RenameColumn("foo", "bar")
		bp.RenameColumn("virtual", "v2")
		bp.RenameColumn("at", "at2")
	}), append(want,
		"alter table `users` change `foo` `bar` int null default NULL",
		"alter table `users` change `virtual` `v2` int as (a + 1) not null",
		"alter table `users` change `at` `at2` timestamp not null default CURRENT_TIMESTAMP",
	)...)

	// A missing column, a failing listing and a builder-less compiler fail.
	if _, err := b.Blueprint("users", func(bp *Blueprint) { bp.RenameColumn("nope", "x") }).ToSQL(context.Background()); err == nil ||
		!strings.Contains(err.Error(), `column "nope" not found`) {
		t.Errorf("missing column: %v", err)
	}
	b = New(noDBConn("mysql", "", nil), MySQLGrammar{}, myColumnsDialect{}, nil)
	b.SetServerVersion("5.7")
	if _, err := b.Blueprint("users", func(bp *Blueprint) { bp.RenameColumn("a", "b") }).ToSQL(context.Background()); err == nil {
		t.Error("listing error not reported")
	}
	c := &Compiler{G: MySQLGrammar{}}
	(MySQLGrammar{}).compileLegacyRenameColumn(c, &Blueprint{table: "t"}, &Command{From: "a", To: "b"})
	if c.err == nil {
		t.Error("no builder: no error")
	}
}

// Source: DatabaseMySqlSchemaGrammarTest::testCreateDatabase,
// testDropDatabaseIfExists, testDropAllTables, testDropAllViews,
// testDropAllTablesWithPrefixAndSchema, testDropAllViewsWithPrefixAndSchema,
// testCompileForeignKeysConstrainsReferentialConstraints (and MariaDB).
func TestMySQLCompileStatements(t *testing.T) {
	for _, driver := range []string{"mysql", "mariadb"} {
		t.Run(driver, func(t *testing.T) {
			b := mySchema(driver, "prefix_", "8.4.0", map[string]any{"charset": "utf8mb4_foo", "collation": "utf8mb4_unicode_ci_foo"})
			c := NewCompiler(context.Background(), b.Grammar(), b)
			g := b.Grammar()
			if got := g.CompileCreateDatabase(c, "my_database_a"); got != "create database `my_database_a` default character set `utf8mb4_foo` default collate `utf8mb4_unicode_ci_foo`" {
				t.Errorf("create database = %q", got)
			}
			if got := g.CompileDropDatabaseIfExists(c, "my_database_a"); got != "drop database if exists `my_database_a`" {
				t.Errorf("drop database = %q", got)
			}
			d := myDropGrammar(c)
			if got := d.CompileDropAllTables(c, []string{"alpha", "beta", "gamma"}); got != "drop table `alpha`, `beta`, `gamma`" {
				t.Errorf("drop all tables = %q", got)
			}
			if got := d.CompileDropAllViews(c, []string{"alpha", "beta", "gamma"}); got != "drop view `alpha`, `beta`, `gamma`" {
				t.Errorf("drop all views = %q", got)
			}
			if got := d.CompileDropAllTables(c, []string{"schema.alpha", "schema.beta", "schema.gamma"}); got != "drop table `schema`.`alpha`, `schema`.`beta`, `schema`.`gamma`" {
				t.Errorf("drop all tables (schema) = %q", got)
			}
			if got := d.CompileDropAllViews(c, []string{"schema.alpha", "schema.beta", "schema.gamma"}); got != "drop view `schema`.`alpha`, `schema`.`beta`, `schema`.`gamma`" {
				t.Errorf("drop all views (schema) = %q", got)
			}
			sql := g.CompileForeignKeys(c, "", "users")
			for _, want := range []string{
				"where kc.table_schema = schema() and kc.table_name = 'users' and kc.referenced_table_name is not null",
				"and rc.constraint_schema = schema() and rc.table_name = 'users' ",
			} {
				if !strings.Contains(sql, want) {
					t.Errorf("foreign keys missing %q in %q", want, sql)
				}
			}
			sql = g.CompileForeignKeys(c, "my_schema", "users")
			for _, want := range []string{
				"where kc.table_schema = 'my_schema' and kc.table_name = 'users' and kc.referenced_table_name is not null",
				"and rc.constraint_schema = 'my_schema' and rc.table_name = 'users' ",
			} {
				if !strings.Contains(sql, want) {
					t.Errorf("foreign keys missing %q in %q", want, sql)
				}
			}
			if got := g.CompileEnableForeignKeyConstraints(c); got != "SET FOREIGN_KEY_CHECKS=1;" {
				t.Errorf("enable = %q", got)
			}
			if got := g.CompileDisableForeignKeyConstraints(c); got != "SET FOREIGN_KEY_CHECKS=0;" {
				t.Errorf("disable = %q", got)
			}
			if got := g.CompileTableExists(c, "", "prefix_table"); got != "select exists (select 1 from information_schema.tables where table_schema = schema() and table_name = 'prefix_table' and table_type in ('BASE TABLE', 'SYSTEM VERSIONED')) as `exists`" {
				t.Errorf("table exists = %q", got)
			}
			if got := g.CompileTableExists(c, "db", "t"); !strings.Contains(got, "table_schema = 'db' and table_name = 't'") {
				t.Errorf("table exists (schema) = %q", got)
			}
			if got := g.CompileSchemas(c); got != "select schema_name as name, schema_name = schema() as `default` from information_schema.schemata where schema_name not in ('information_schema', 'mysql', 'ndbinfo', 'performance_schema', 'sys') order by schema_name" {
				t.Errorf("schemas = %q", got)
			}
			for _, tc := range []struct {
				schemas []string
				want    string
			}{
				{nil, "table_schema not in ('information_schema', 'mysql', 'ndbinfo', 'performance_schema', 'sys') order by"},
				{[]string{"a"}, "table_schema = 'a' order by"},
				{[]string{"a", "b"}, "table_schema in ('a', 'b') order by"},
			} {
				if got := g.CompileTables(c, tc.schemas); !strings.Contains(got, tc.want) {
					t.Errorf("tables(%v) = %q", tc.schemas, got)
				}
				if got := g.CompileViews(c, tc.schemas); !strings.Contains(got, tc.want) {
					t.Errorf("views(%v) = %q", tc.schemas, got)
				}
			}
			if got := g.CompileIndexes(c, "", "users"); !strings.Contains(got, "where table_schema = schema() and table_name = 'users' group by") {
				t.Errorf("indexes = %q", got)
			}
			cols := g.CompileColumns(c, "db", "users")
			if !strings.Contains(cols, "table_schema = 'db' and c.table_name = 'users'") && !strings.Contains(cols, "table_schema = 'db' and table_name = 'users'") {
				t.Errorf("columns = %q", cols)
			}
			if isJSON := strings.Contains(cols, "json_valid"); isJSON != (driver == "mariadb") {
				t.Errorf("columns json detection = %v for %s", isJSON, driver)
			}
			if got := g.CompileColumns(c, "", "users"); !strings.Contains(got, "schema()") {
				t.Errorf("columns (current schema) = %q", got)
			}
			if !slices.Equal(g.FluentCommands(), []string{CmdAutoIncrementStartingValues}) || g.SupportsSchemaTransactions() {
				t.Error("fluent commands / schema transactions")
			}
		})
	}
}

// Source: DatabaseMySQLSchemaBuilderTest::testHasTable,
// testGetColumnListing and DatabaseMariaDbSchemaBuilderTest (the SQL the
// builder sends, recorded in pretend mode).
func TestMySQLBuilderQueries(t *testing.T) {
	for _, driver := range []string{"mysql", "mariadb"} {
		t.Run(driver, func(t *testing.T) {
			b := mySchema(driver, "prefix_", "8.4.0", nil)
			conn := b.Connection()
			c := NewCompiler(context.Background(), b.Grammar(), b)
			logged, err := conn.Pretend(context.Background(), func(ctx context.Context) error {
				if _, err := b.HasTable(ctx, "table"); err != nil {
					return err
				}
				_, err := b.GetColumnListing(ctx, "table")
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
			want := []string{b.Grammar().CompileTableExists(c, "", "prefix_table"), b.Grammar().CompileColumns(c, "", "prefix_table")}
			if len(logged) != 2 || logged[0].SQL != want[0] || logged[1].SQL != want[1] {
				t.Errorf("queries = %+v, want %q", logged, want)
			}
		})
	}
}

// TestMySQLGrammarErrors covers the types and commands MySQL rejects.
func TestMySQLGrammarErrors(t *testing.T) {
	b := mySchema("mysql", "", "8.4.0", nil)
	for name, fn := range map[string]func(*Blueprint){
		"computed":    func(b *Blueprint) { b.Computed("c", "a + b") },
		"tsvector":    func(b *Blueprint) { b.Tsvector("t") },
		"vectorIndex": func(b *Blueprint) { b.VectorIndex("embedding") },
	} {
		if _, err := b.Blueprint("users", fn).ToSQL(context.Background()); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if _, err := b.Blueprint("users", func(b *Blueprint) { b.Computed("c", "a + b") }).ToSQL(context.Background()); !errors.Is(err, errMySQLComputed) {
		t.Errorf("computed error = %v", err)
	}
	// Grammars are registered for both drivers.
	for _, driver := range []string{"mysql", "mariadb"} {
		if d, ok := Lookup(driver); !ok || d.Grammar == nil {
			t.Errorf("%s not registered", driver)
		}
	}
	if _, ok := mySchema("mariadb", "", "", nil).Grammar().(VectorIndexDefaulter); !ok {
		t.Error("MariaDB grammar has no vector index defaults")
	}
	if myAddSlashes("plain") != "plain" {
		t.Error("addslashes changed a plain string")
	}
}
