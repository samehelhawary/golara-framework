package schema

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/database"
)

type pgCase struct {
	name  string // source test
	table string
	fn    func(*Blueprint)
	want  []string
}

func runPG(t *testing.T, cases []pgCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			table := tc.table
			if table == "" {
				table = "users"
			}
			eq(t, pgSQL(t, table, tc.fn), tc.want...)
		})
	}
}

func create(fn func(*Blueprint)) func(*Blueprint) {
	return func(t *Blueprint) { t.Create(); fn(t) }
}

// Source: DatabasePostgresSchemaGrammarTest (create, drop and rename).
func TestPostgresTableCommands(t *testing.T) {
	runPG(t, []pgCase{
		{"testBasicCreateTable", "", create(func(t *Blueprint) {
			t.Increments("id")
			t.String("email")
			t.String("name").Collation("nb_NO.utf8")
		}), []string{`create table "users" ("id" serial not null primary key, "email" varchar(255) not null, "name" varchar(255) collate "nb_NO.utf8" not null)`}},
		{"testBasicCreateTable/alter", "", func(t *Blueprint) {
			t.Increments("id")
			t.String("email")
		}, []string{
			`alter table "users" add column "id" serial not null primary key`,
			`alter table "users" add column "email" varchar(255) not null`,
		}},
		{"testCreateTableWithAutoIncrementStartingValue", "", create(func(t *Blueprint) {
			t.Increments("id").StartingValue(1000)
			t.String("email")
			t.String("name").Collation("nb_NO.utf8")
		}), []string{
			`create table "users" ("id" serial not null primary key, "email" varchar(255) not null, "name" varchar(255) collate "nb_NO.utf8" not null)`,
			`select setval(pg_get_serial_sequence('"users"', 'id'), 1000, false)`,
		}},
		{"testAddColumnsWithMultipleAutoIncrementStartingValue", "", func(t *Blueprint) {
			t.ID().From(100)
			t.Increments("code").From(200)
			t.String("name").From(300)
		}, []string{
			`alter table "users" add column "id" bigserial not null primary key`,
			`alter table "users" add column "code" serial not null primary key`,
			`alter table "users" add column "name" varchar(255) not null`,
			`select setval(pg_get_serial_sequence('"users"', 'id'), 100, false)`,
			`select setval(pg_get_serial_sequence('"users"', 'code'), 200, false)`,
		}},
		{"testCreateTableAndCommentColumn", "", create(func(t *Blueprint) {
			t.Increments("id")
			t.String("email").Comment("my first comment")
		}), []string{
			`create table "users" ("id" serial not null primary key, "email" varchar(255) not null)`,
			`comment on column "users"."email" is 'my first comment'`,
		}},
		{"testCreateTemporaryTable", "", create(func(t *Blueprint) {
			t.Temporary()
			t.Increments("id")
			t.String("email")
		}), []string{`create temporary table "users" ("id" serial not null primary key, "email" varchar(255) not null)`}},
		{"testDropTable", "", func(t *Blueprint) { t.Drop() }, []string{`drop table "users"`}},
		{"testDropTableIfExists", "", func(t *Blueprint) { t.DropIfExists() }, []string{`drop table if exists "users"`}},
		{"testDropColumn", "", func(t *Blueprint) { t.DropColumn("foo") }, []string{`alter table "users" drop column "foo"`}},
		{"testDropColumn/many", "", func(t *Blueprint) { t.DropColumn("foo", "bar") }, []string{`alter table "users" drop column "foo", drop column "bar"`}},
		{"testDropPrimary", "", func(t *Blueprint) { t.DropPrimary() }, []string{`alter table "users" drop constraint "users_pkey"`}},
		{"testDropUnique", "", func(t *Blueprint) { t.DropUnique("foo") }, []string{`alter table "users" drop constraint "foo"`}},
		{"testDropIndex", "", func(t *Blueprint) { t.DropIndex("foo") }, []string{`drop index "foo"`}},
		{"testDropIndexOnSchemaQualifiedTable", "tenant.users", func(t *Blueprint) {
			t.DropIndex([]string{"email"})
			t.DropIndex("foo")
			t.DropIndex("other.bar")
		}, []string{`drop index "tenant"."tenant_users_email_index"`, `drop index "tenant"."foo"`, `drop index "other"."bar"`}},
		{"testDropSpatialIndex", "geo", func(t *Blueprint) { t.DropSpatialIndex([]string{"coordinates"}) }, []string{`drop index "geo_coordinates_spatialindex"`}},
		{"testDropVectorIndex", "posts", func(t *Blueprint) { t.DropVectorIndex([]string{"embeddings"}) }, []string{`drop index "posts_embeddings_vectorindex"`}},
		{"testDropForeign", "", func(t *Blueprint) { t.DropForeign("foo") }, []string{`alter table "users" drop constraint "foo"`}},
		{"testDropTimestamps", "", func(t *Blueprint) { t.DropTimestamps() }, []string{`alter table "users" drop column "created_at", drop column "updated_at"`}},
		{"testDropTimestampsTz", "", func(t *Blueprint) { t.DropTimestampsTz() }, []string{`alter table "users" drop column "created_at", drop column "updated_at"`}},
		{"testDropMorphs", "photos", func(t *Blueprint) { t.DropMorphs("imageable") }, []string{
			`drop index "photos_imageable_type_imageable_id_index"`,
			`alter table "photos" drop column "imageable_type", drop column "imageable_id"`,
		}},
		{"testRenameTable", "", func(t *Blueprint) { t.Rename("foo") }, []string{`alter table "users" rename to "foo"`}},
		{"testRenameIndex", "", func(t *Blueprint) { t.RenameIndex("foo", "bar") }, []string{`alter index "foo" rename to "bar"`}},
		{"testRenameIndexOnSchemaQualifiedTable", "tenant.users", func(t *Blueprint) { t.RenameIndex("foo", "bar") }, []string{`alter index "tenant"."foo" rename to "bar"`}},
		{"DatabaseSchemaBlueprintTest::testRenameColumn", "", func(t *Blueprint) { t.RenameColumn("foo", "bar") }, []string{`alter table "users" rename column "foo" to "bar"`}},
		{"DatabaseSchemaBlueprintTest::testTableComment", "posts", func(t *Blueprint) { t.Comment("Look at my comment, it is amazing") },
			[]string{`comment on table "posts" is 'Look at my comment, it is amazing'`}},
	})
}

// Source: DatabasePostgresSchemaGrammarTest (indexes and foreign keys).
func TestPostgresIndexes(t *testing.T) {
	runPG(t, []pgCase{
		{"testAddingPrimaryKey", "", func(t *Blueprint) { t.Primary("foo") }, []string{`alter table "users" add primary key ("foo")`}},
		{"testAddingUniqueKey", "", func(t *Blueprint) { t.Unique("foo", "bar") }, []string{`alter table "users" add constraint "bar" unique ("foo")`}},
		{"testAddingUniqueKeyWithNullsNotDistinct", "", func(t *Blueprint) { t.Unique("foo", "bar").NullsNotDistinct() },
			[]string{`alter table "users" add constraint "bar" unique nulls not distinct ("foo")`}},
		{"testAddingUniqueKeyWithNullsDistinct", "", func(t *Blueprint) { t.Unique("foo", "bar").NullsNotDistinct(false) },
			[]string{`alter table "users" add constraint "bar" unique nulls distinct ("foo")`}},
		{"testAddingUniqueKeyOnline", "", func(t *Blueprint) { t.Unique("foo").Online() }, []string{
			`create unique index concurrently "users_foo_unique" on "users" ("foo")`,
			`alter table "users" add constraint "users_foo_unique" unique using index "users_foo_unique"`,
		}},
		{"testAddingUniqueKey/algorithm+deferrable", "", func(t *Blueprint) {
			t.Unique("foo", "bar", "btree").Deferrable().InitiallyImmediate(false)
		}, []string{
			`create unique index "bar" on "users" using btree ("foo")`,
			`alter table "users" add constraint "bar" unique using index "bar" deferrable initially deferred`,
		}},
		{"testAddingIndex", "", func(t *Blueprint) { t.Index([]string{"foo", "bar"}, "baz") }, []string{`create index "baz" on "users" ("foo", "bar")`}},
		{"testAddingIndexWithAlgorithm", "", func(t *Blueprint) { t.Index([]string{"foo", "bar"}, "baz", "hash") }, []string{`create index "baz" on "users" using hash ("foo", "bar")`}},
		{"testAddingIndexOnline", "", func(t *Blueprint) { t.Index("foo", "baz").Online() }, []string{`create index concurrently "baz" on "users" ("foo")`}},
		{"testAddingFulltextIndex", "", func(t *Blueprint) { t.FullText("body") },
			[]string{`create index "users_body_fulltext" on "users" using gin ((to_tsvector('english', "body")))`}},
		{"testAddingFulltextIndexMultipleColumns", "", func(t *Blueprint) { t.FullText([]string{"body", "title"}) },
			[]string{`create index "users_body_title_fulltext" on "users" using gin ((to_tsvector('english', "body") || to_tsvector('english', "title")))`}},
		{"testAddingFulltextIndexWithLanguage", "", func(t *Blueprint) { t.FullText("body").Language("spanish") },
			[]string{`create index "users_body_fulltext" on "users" using gin ((to_tsvector('spanish', "body")))`}},
		{"testAddingFulltextIndexOnline", "", func(t *Blueprint) { t.FullText("body").Online() },
			[]string{`create index concurrently "users_body_fulltext" on "users" using gin ((to_tsvector('english', "body")))`}},
		{"testAddingFulltextIndexWithFluency", "", func(t *Blueprint) { t.String("body").Fulltext() }, []string{
			`alter table "users" add column "body" varchar(255) not null`,
			`create index "users_body_fulltext" on "users" using gin ((to_tsvector('english', "body")))`,
		}},
		{"testAddingSpatialIndex", "geo", func(t *Blueprint) { t.SpatialIndex("coordinates") },
			[]string{`create index "geo_coordinates_spatialindex" on "geo" using gist ("coordinates")`}},
		{"testAddingSpatialIndexOnline", "geo", func(t *Blueprint) { t.SpatialIndex("coordinates").Online() },
			[]string{`create index concurrently "geo_coordinates_spatialindex" on "geo" using gist ("coordinates")`}},
		{"testAddingFluentSpatialIndex", "geo", func(t *Blueprint) { t.Geometry("coordinates", "point").SpatialIndex() }, []string{
			`alter table "geo" add column "coordinates" geometry(point) not null`,
			`create index "geo_coordinates_spatialindex" on "geo" using gist ("coordinates")`,
		}},
		{"testAddingSpatialIndexWithOperatorClass", "geo", func(t *Blueprint) { t.SpatialIndex("coordinates", "my_index", "point_ops") },
			[]string{`create index "my_index" on "geo" using gist ("coordinates" point_ops)`}},
		{"testAddingSpatialIndexWithOperatorClassMultipleColumns", "geo", func(t *Blueprint) {
			t.SpatialIndex([]string{"coordinates", "location"}, "my_index", "point_ops")
		}, []string{`create index "my_index" on "geo" using gist ("coordinates" point_ops, "location" point_ops)`}},
		{"testAddingSpatialIndexWithOperatorClassOnline", "geo", func(t *Blueprint) { t.SpatialIndex("coordinates", "my_index", "point_ops").Online() },
			[]string{`create index concurrently "my_index" on "geo" using gist ("coordinates" point_ops)`}},
		{"testAddingVectorIndex", "posts", func(t *Blueprint) { t.VectorIndex("embeddings") },
			[]string{`create index "posts_embeddings_vectorindex" on "posts" using hnsw ("embeddings" vector_cosine_ops)`}},
		{"testAddingVectorIndexOnline", "posts", func(t *Blueprint) { t.VectorIndex("embeddings").Online() },
			[]string{`create index concurrently "posts_embeddings_vectorindex" on "posts" using hnsw ("embeddings" vector_cosine_ops)`}},
		{"testAddingVectorIndexWithName", "posts", func(t *Blueprint) { t.VectorIndex("embeddings", "my_vector_index") },
			[]string{`create index "my_vector_index" on "posts" using hnsw ("embeddings" vector_cosine_ops)`}},
		{"testAddingFluentVectorIndex", "posts", func(t *Blueprint) { t.Vector("embeddings", 1536).VectorIndex() }, []string{
			`alter table "posts" add column "embeddings" vector(1536) not null`,
			`create index "posts_embeddings_vectorindex" on "posts" using hnsw ("embeddings" vector_cosine_ops)`,
		}},
		{"testAddingFluentIndexOnVectorColumn", "posts", func(t *Blueprint) { t.Vector("embeddings", 1536).Index() }, []string{
			`alter table "posts" add column "embeddings" vector(1536) not null`,
			`create index "posts_embeddings_vectorindex" on "posts" using hnsw ("embeddings" vector_cosine_ops)`,
		}},
		{"testAddingRawIndex", "", func(t *Blueprint) { t.RawIndex("(function(column))", "raw_index") },
			[]string{`create index "raw_index" on "users" ((function(column)))`}},
		{"testAddingRawIndexOnline", "", func(t *Blueprint) { t.RawIndex("(function(column))", "raw_index").Online() },
			[]string{`create index concurrently "raw_index" on "users" ((function(column)))`}},
		{"testAddingForeignID", "", func(t *Blueprint) {
			t.ForeignID("foo")
			t.ForeignID("company_id").Constrained()
			t.ForeignID("laravel_idea_id").Constrained()
			t.ForeignID("team_id").References("id").On("teams")
			t.ForeignID("team_column_id").Constrained("teams")
		}, []string{
			`alter table "users" add column "foo" bigint not null`,
			`alter table "users" add column "company_id" bigint not null`,
			`alter table "users" add constraint "users_company_id_foreign" foreign key ("company_id") references "companies" ("id")`,
			`alter table "users" add column "laravel_idea_id" bigint not null`,
			`alter table "users" add constraint "users_laravel_idea_id_foreign" foreign key ("laravel_idea_id") references "laravel_ideas" ("id")`,
			`alter table "users" add column "team_id" bigint not null`,
			`alter table "users" add constraint "users_team_id_foreign" foreign key ("team_id") references "teams" ("id")`,
			`alter table "users" add column "team_column_id" bigint not null`,
			`alter table "users" add constraint "users_team_column_id_foreign" foreign key ("team_column_id") references "teams" ("id")`,
		}},
		{"testAddingForeignIdSpecifyingIndexNameInConstraint", "", func(t *Blueprint) {
			t.ForeignID("company_id").Constrained("", "", "my_index")
		}, []string{
			`alter table "users" add column "company_id" bigint not null`,
			`alter table "users" add constraint "my_index" foreign key ("company_id") references "companies" ("id")`,
		}},
		{"testAddingForeignUuid", "", func(t *Blueprint) {
			t.ForeignUUID("foo")
			t.ForeignUUID("company_id").Constrained()
			t.ForeignUUID("laravel_idea_id").Constrained()
			t.ForeignUUID("team_id").References("id").On("teams")
			t.ForeignUUID("team_column_id").Constrained("teams")
		}, []string{
			`alter table "users" add column "foo" uuid not null`,
			`alter table "users" add column "company_id" uuid not null`,
			`alter table "users" add constraint "users_company_id_foreign" foreign key ("company_id") references "companies" ("id")`,
			`alter table "users" add column "laravel_idea_id" uuid not null`,
			`alter table "users" add constraint "users_laravel_idea_id_foreign" foreign key ("laravel_idea_id") references "laravel_ideas" ("id")`,
			`alter table "users" add column "team_id" uuid not null`,
			`alter table "users" add constraint "users_team_id_foreign" foreign key ("team_id") references "teams" ("id")`,
			`alter table "users" add column "team_column_id" uuid not null`,
			`alter table "users" add constraint "users_team_column_id_foreign" foreign key ("team_column_id") references "teams" ("id")`,
		}},
		{"testCompileForeign/deferrable", "", func(t *Blueprint) {
			t.Foreign("parent_id").References("id").On("parents").OnDelete("cascade").Deferrable()
		}, []string{`alter table "users" add constraint "users_parent_id_foreign" foreign key ("parent_id") references "parents" ("id") on delete cascade deferrable`}},
		{"testCompileForeign/notDeferrable", "", func(t *Blueprint) {
			t.Foreign("parent_id").References("id").On("parents").OnDelete("cascade").Deferrable(false).InitiallyImmediate()
		}, []string{`alter table "users" add constraint "users_parent_id_foreign" foreign key ("parent_id") references "parents" ("id") on delete cascade not deferrable`}},
		{"testCompileForeign/initiallyDeferred", "", func(t *Blueprint) {
			t.Foreign("parent_id").References("id").On("parents").OnDelete("cascade").Deferrable().InitiallyImmediate(false)
		}, []string{`alter table "users" add constraint "users_parent_id_foreign" foreign key ("parent_id") references "parents" ("id") on delete cascade deferrable initially deferred`}},
		{"testCompileForeign/notValid", "", func(t *Blueprint) {
			t.Foreign("parent_id").References("id").On("parents").OnDelete("cascade").Deferrable().NotValid()
		}, []string{`alter table "users" add constraint "users_parent_id_foreign" foreign key ("parent_id") references "parents" ("id") on delete cascade deferrable not valid`}},
		{"ForeignKeyDefinition actions", "", func(t *Blueprint) {
			t.Foreign("a").References("id").On("x").CascadeOnUpdate().RestrictOnDelete()
			t.Foreign("b").References("id").On("x").NullOnDelete().NoActionOnUpdate()
			t.Foreign("c").References("id").On("x").CascadeOnDelete().RestrictOnUpdate()
			t.Foreign("d").References("id").On("x").NoActionOnDelete().NullOnUpdate()
		}, []string{
			`alter table "users" add constraint "users_a_foreign" foreign key ("a") references "x" ("id") on delete restrict on update cascade`,
			`alter table "users" add constraint "users_b_foreign" foreign key ("b") references "x" ("id") on delete set null on update no action`,
			`alter table "users" add constraint "users_c_foreign" foreign key ("c") references "x" ("id") on delete cascade on update restrict`,
			`alter table "users" add constraint "users_d_foreign" foreign key ("d") references "x" ("id") on delete no action on update set null`,
		}},
		{"dropConstrainedForeignId", "posts", func(t *Blueprint) { t.DropConstrainedForeignID("user_id") }, []string{
			`alter table "posts" drop constraint "posts_user_id_foreign"`,
			`alter table "posts" drop column "user_id"`,
		}},
	})
}

// Source: DatabasePostgresSchemaGrammarTest (column types).
func TestPostgresColumnTypes(t *testing.T) {
	add := func(col string) []string { return []string{`alter table "users" add column ` + col} }
	runPG(t, []pgCase{
		{"testAddingVector", "embeddings", func(t *Blueprint) { t.Vector("embedding", 384) }, []string{`alter table "embeddings" add column "embedding" vector(384) not null`}},
		{"testAddingVector/noDimensions", "", func(t *Blueprint) { t.Vector("e") }, add(`"e" vector not null`)},
		{"testAddingTsvectorColumn", "test", func(t *Blueprint) { t.Tsvector("search_vector") }, []string{`alter table "test" add column "search_vector" tsvector not null`}},
		{"testAddingNullableTsvectorColumn", "test", func(t *Blueprint) { t.Tsvector("search_vector").Nullable() }, []string{`alter table "test" add column "search_vector" tsvector null`}},
		{"testAddingTsvectorColumnWithStoredAs", "test", func(t *Blueprint) {
			t.Tsvector("search_vector").Nullable().StoredAs("to_tsvector('english', coalesce(name, ''))")
		}, []string{`alter table "test" add column "search_vector" tsvector null generated always as (to_tsvector('english', coalesce(name, ''))) stored`}},
		{"testAddingIncrementingID", "", func(t *Blueprint) { t.Increments("id") }, add(`"id" serial not null primary key`)},
		{"testAddingSmallIncrementingID", "", func(t *Blueprint) { t.SmallIncrements("id") }, add(`"id" smallserial not null primary key`)},
		{"testAddingMediumIncrementingID", "", func(t *Blueprint) { t.MediumIncrements("id") }, add(`"id" serial not null primary key`)},
		{"tinyIncrements", "", func(t *Blueprint) { t.TinyIncrements("id") }, add(`"id" smallserial not null primary key`)},
		{"integerIncrements", "", func(t *Blueprint) { t.IntegerIncrements("id") }, add(`"id" serial not null primary key`)},
		{"testAddingID", "", func(t *Blueprint) { t.ID() }, add(`"id" bigserial not null primary key`)},
		{"testAddingID/foo", "", func(t *Blueprint) { t.ID("foo") }, add(`"foo" bigserial not null primary key`)},
		{"testAddingBigIncrementingID", "", func(t *Blueprint) { t.BigIncrements("id") }, add(`"id" bigserial not null primary key`)},
		{"testAddingString", "", func(t *Blueprint) { t.String("foo") }, add(`"foo" varchar(255) not null`)},
		{"testAddingString/100", "", func(t *Blueprint) { t.String("foo", 100) }, add(`"foo" varchar(100) not null`)},
		{"testAddingString/default", "", func(t *Blueprint) { t.String("foo", 100).Nullable().Default("bar") }, add(`"foo" varchar(100) null default 'bar'`)},
		{"testAddingCharWithoutLengthLimit", "", func(t *Blueprint) { t.Char("foo") }, add(`"foo" char(255) not null`)},
		{"testAddingText", "", func(t *Blueprint) { t.Text("foo") }, add(`"foo" text not null`)},
		{"mediumText", "", func(t *Blueprint) { t.MediumText("foo") }, add(`"foo" text not null`)},
		{"longText", "", func(t *Blueprint) { t.LongText("foo") }, add(`"foo" text not null`)},
		{"DatabaseSchemaBlueprintTest::testTinyTextColumn", "posts", func(t *Blueprint) { t.TinyText("note") }, []string{`alter table "posts" add column "note" varchar(255) not null`}},
		{"DatabaseSchemaBlueprintTest::testTinyTextNullableColumn", "posts", func(t *Blueprint) { t.TinyText("note").Nullable() }, []string{`alter table "posts" add column "note" varchar(255) null`}},
		{"DatabaseSchemaBlueprintTest::testRawColumn", "posts", func(t *Blueprint) { t.RawColumn("legacy_boolean", "INT(1)").Nullable() }, []string{`alter table "posts" add column "legacy_boolean" INT(1) null`}},
		{"testAddingBigInteger", "", func(t *Blueprint) { t.BigInteger("foo") }, add(`"foo" bigint not null`)},
		{"testAddingBigInteger/autoIncrement", "", func(t *Blueprint) { t.BigInteger("foo").AutoIncrement() }, add(`"foo" bigserial not null primary key`)},
		{"testAddingInteger", "", func(t *Blueprint) { t.Integer("foo") }, add(`"foo" integer not null`)},
		{"testAddingInteger/autoIncrement", "", func(t *Blueprint) { t.Integer("foo").AutoIncrement() }, add(`"foo" serial not null primary key`)},
		{"testAddingMediumInteger", "", func(t *Blueprint) { t.MediumInteger("foo") }, add(`"foo" integer not null`)},
		{"testAddingMediumInteger/autoIncrement", "", func(t *Blueprint) { t.MediumInteger("foo").AutoIncrement() }, add(`"foo" serial not null primary key`)},
		{"testAddingTinyInteger", "", func(t *Blueprint) { t.TinyInteger("foo") }, add(`"foo" smallint not null`)},
		{"testAddingTinyInteger/autoIncrement", "", func(t *Blueprint) { t.TinyInteger("foo").AutoIncrement() }, add(`"foo" smallserial not null primary key`)},
		{"testAddingSmallInteger", "", func(t *Blueprint) { t.SmallInteger("foo") }, add(`"foo" smallint not null`)},
		{"testAddingSmallInteger/autoIncrement", "", func(t *Blueprint) { t.SmallInteger("foo").AutoIncrement() }, add(`"foo" smallserial not null primary key`)},
		{"testAddingFloat", "", func(t *Blueprint) { t.Float("foo", 5) }, add(`"foo" float(5) not null`)},
		{"float/default", "", func(t *Blueprint) { t.Float("foo") }, add(`"foo" float(53) not null`)},
		{"float/zero", "", func(t *Blueprint) { t.Float("foo", 0) }, add(`"foo" float not null`)},
		{"testAddingDouble", "", func(t *Blueprint) { t.Double("foo") }, add(`"foo" double precision not null`)},
		{"testAddingDecimal", "", func(t *Blueprint) { t.Decimal("foo", 5, 2) }, add(`"foo" decimal(5, 2) not null`)},
		{"decimal/default", "", func(t *Blueprint) { t.Decimal("foo") }, add(`"foo" decimal(8, 2) not null`)},
		{"testAddingBoolean", "", func(t *Blueprint) { t.Boolean("foo") }, add(`"foo" boolean not null`)},
		{"testAddingEnum", "", func(t *Blueprint) {
			t.Enum("role", []string{"member", "admin"})
			t.Enum("status", []string{"bar"})
		}, []string{
			`alter table "users" add column "role" varchar(255) check ("role" in ('member', 'admin')) not null`,
			`alter table "users" add column "status" varchar(255) check ("status" in ('bar')) not null`,
		}},
		{"testAddingDate", "", func(t *Blueprint) { t.Date("foo") }, add(`"foo" date not null`)},
		{"testAddingDateWithDefaultCurrent", "", func(t *Blueprint) { t.Date("foo").UseCurrent() }, add(`"foo" date not null default CURRENT_DATE`)},
		{"testAddingYear", "", func(t *Blueprint) { t.Year("birth_year") }, add(`"birth_year" integer not null`)},
		{"testAddingYearWithDefaultCurrent", "", func(t *Blueprint) { t.Year("birth_year").UseCurrent() }, add(`"birth_year" integer not null default EXTRACT(YEAR FROM CURRENT_DATE)`)},
		{"testAddingJson", "", func(t *Blueprint) { t.JSON("foo") }, add(`"foo" json not null`)},
		{"testAddingJsonb", "", func(t *Blueprint) { t.JSONB("foo") }, add(`"foo" jsonb not null`)},
		{"testAddingTimestamps", "", func(t *Blueprint) { t.Timestamps() }, []string{
			`alter table "users" add column "created_at" timestamp(0) without time zone null`,
			`alter table "users" add column "updated_at" timestamp(0) without time zone null`,
		}},
		{"testAddingTimestamps/tz", "", func(t *Blueprint) { t.TimestampsTz() }, []string{
			`alter table "users" add column "created_at" timestamp(0) with time zone null`,
			`alter table "users" add column "updated_at" timestamp(0) with time zone null`,
		}},
		{"nullableTimestamps", "", func(t *Blueprint) { t.NullableTimestamps(3) }, []string{
			`alter table "users" add column "created_at" timestamp(3) without time zone null`,
			`alter table "users" add column "updated_at" timestamp(3) without time zone null`,
		}},
		{"nullableTimestampsTz", "", func(t *Blueprint) { t.NullableTimestampsTz() }, []string{
			`alter table "users" add column "created_at" timestamp(0) with time zone null`,
			`alter table "users" add column "updated_at" timestamp(0) with time zone null`,
		}},
		{"datetimes", "", func(t *Blueprint) { t.Datetimes() }, []string{
			`alter table "users" add column "created_at" timestamp(0) without time zone null`,
			`alter table "users" add column "updated_at" timestamp(0) without time zone null`,
		}},
		{"softDeletes", "", func(t *Blueprint) {
			t.SoftDeletes()
			t.SoftDeletesTz("removed_at", 2)
			t.SoftDeletesDatetime()
		}, []string{
			`alter table "users" add column "deleted_at" timestamp(0) without time zone null`,
			`alter table "users" add column "removed_at" timestamp(2) with time zone null`,
			`alter table "users" add column "deleted_at" timestamp(0) without time zone null`,
		}},
		{"DatabaseSchemaBlueprintTest::testDefaultCurrentDateTime", "", func(t *Blueprint) { t.DateTime("created").UseCurrent() },
			add(`"created" timestamp(0) without time zone not null default CURRENT_TIMESTAMP`)},
		{"DatabaseSchemaBlueprintTest::testDefaultCurrentTimestamp", "", func(t *Blueprint) { t.Timestamp("created").UseCurrent() },
			add(`"created" timestamp(0) without time zone not null default CURRENT_TIMESTAMP`)},
		{"timestampTz/useCurrent", "", func(t *Blueprint) { t.TimestampTz("created").UseCurrent() },
			add(`"created" timestamp(0) with time zone not null default CURRENT_TIMESTAMP`)},
		{"testAddingBinary", "", func(t *Blueprint) { t.Binary("foo") }, add(`"foo" bytea not null`)},
		{"binary/length", "", func(t *Blueprint) { t.Binary("foo", 16, true) }, add(`"foo" bytea not null`)},
		{"testAddingUuid", "", func(t *Blueprint) { t.UUID("foo") }, add(`"foo" uuid not null`)},
		{"testAddingUuidDefaultsColumnName", "", func(t *Blueprint) { t.UUID() }, add(`"uuid" uuid not null`)},
		{"ulid", "", func(t *Blueprint) { t.ULID() }, add(`"ulid" char(26) not null`)},
		{"ulid/named", "", func(t *Blueprint) { t.ULID("key", 30) }, add(`"key" char(30) not null`)},
		{"foreignUlid", "", func(t *Blueprint) { t.ForeignULID("team_id") }, add(`"team_id" char(26) not null`)},
		{"testAddingGeneratedAs", "", func(t *Blueprint) { t.Increments("foo").GeneratedAs() },
			add(`"foo" integer not null generated by default as identity primary key`)},
		{"testAddingGeneratedAs/always", "", func(t *Blueprint) { t.Increments("foo").GeneratedAs().Always() },
			add(`"foo" integer not null generated always as identity primary key`)},
		{"testAddingGeneratedAs/sequence", "", func(t *Blueprint) { t.Increments("foo").GeneratedAs("increment by 10 start with 100") },
			add(`"foo" integer not null generated by default as identity (increment by 10 start with 100) primary key`)},
		{"testAddingGeneratedAs/notPrimary", "", func(t *Blueprint) { t.Integer("foo").GeneratedAs() },
			add(`"foo" integer not null generated by default as identity`)},
		{"testAddingVirtualAs", "", func(t *Blueprint) {
			t.Integer("foo").Nullable()
			t.Boolean("bar").VirtualAs("foo is not null")
		}, []string{
			`alter table "users" add column "foo" integer null`,
			`alter table "users" add column "bar" boolean not null generated always as (foo is not null) virtual`,
		}},
		{"testAddingVirtualAs/expression", "", func(t *Blueprint) {
			t.Boolean("bar").VirtualAs(database.Raw("foo is not null"))
		}, add(`"bar" boolean not null generated always as (foo is not null) virtual`)},
		{"testAddingStoredAs", "", func(t *Blueprint) {
			t.Integer("foo").Nullable()
			t.Boolean("bar").StoredAs("foo is not null")
		}, []string{
			`alter table "users" add column "foo" integer null`,
			`alter table "users" add column "bar" boolean not null generated always as (foo is not null) stored`,
		}},
		{"testAddingStoredAs/expression", "", func(t *Blueprint) {
			t.Boolean("bar").StoredAs(database.Raw("foo is not null"))
		}, add(`"bar" boolean not null generated always as (foo is not null) stored`)},
		{"testAddingIpAddress", "", func(t *Blueprint) { t.IPAddress("foo") }, add(`"foo" inet not null`)},
		{"testAddingIpAddressDefaultsColumnName", "", func(t *Blueprint) { t.IPAddress() }, add(`"ip_address" inet not null`)},
		{"testAddingMacAddress", "", func(t *Blueprint) { t.MACAddress("foo") }, add(`"foo" macaddr not null`)},
		{"testAddingMacAddressDefaultsColumnName", "", func(t *Blueprint) { t.MACAddress() }, add(`"mac_address" macaddr not null`)},
		{"testAddingGeometry", "geo", func(t *Blueprint) { t.Geometry("coordinates") }, []string{`alter table "geo" add column "coordinates" geometry not null`}},
		{"testAddingGeography", "geo", func(t *Blueprint) { t.Geography("coordinates", "pointzm", 4269) }, []string{`alter table "geo" add column "coordinates" geography(pointzm,4269) not null`}},
		{"geography/default", "geo", func(t *Blueprint) { t.Geography("coordinates") }, []string{`alter table "geo" add column "coordinates" geography not null`}},
		{"testAddingPoint", "geo", func(t *Blueprint) { t.Geometry("coordinates", "point") }, []string{`alter table "geo" add column "coordinates" geometry(point) not null`}},
		{"testAddingPointWithSrid", "geo", func(t *Blueprint) { t.Geometry("coordinates", "point", 4269) }, []string{`alter table "geo" add column "coordinates" geometry(point,4269) not null`}},
		{"testAddingLineString", "geo", func(t *Blueprint) { t.Geometry("coordinates", "linestring") }, []string{`alter table "geo" add column "coordinates" geometry(linestring) not null`}},
		{"testAddingPolygon", "geo", func(t *Blueprint) { t.Geometry("coordinates", "polygon") }, []string{`alter table "geo" add column "coordinates" geometry(polygon) not null`}},
		{"testAddingGeometryCollection", "geo", func(t *Blueprint) { t.Geometry("coordinates", "geometrycollection") }, []string{`alter table "geo" add column "coordinates" geometry(geometrycollection) not null`}},
		{"testAddingMultiPoint", "geo", func(t *Blueprint) { t.Geometry("coordinates", "multipoint") }, []string{`alter table "geo" add column "coordinates" geometry(multipoint) not null`}},
		{"testAddingMultiLineString", "geo", func(t *Blueprint) { t.Geometry("coordinates", "multilinestring") }, []string{`alter table "geo" add column "coordinates" geometry(multilinestring) not null`}},
		{"testAddingMultiPolygon", "geo", func(t *Blueprint) { t.Geometry("coordinates", "multipolygon") }, []string{`alter table "geo" add column "coordinates" geometry(multipolygon) not null`}},
		{"rememberToken", "", func(t *Blueprint) { t.RememberToken() }, add(`"remember_token" varchar(100) null`)},
		{"default/bool+number", "", func(t *Blueprint) {
			t.Boolean("a").Default(true)
			t.Boolean("b").Default(false)
			t.Integer("c").Default(5)
			t.String("d").Default("it's")
		}, []string{
			`alter table "users" add column "a" boolean not null default '1'`,
			`alter table "users" add column "b" boolean not null default '0'`,
			`alter table "users" add column "c" integer not null default '5'`,
			`alter table "users" add column "d" varchar(255) not null default 'it''s'`,
		}},
	})
}

// Source: DatabasePostgresSchemaGrammarTest::testAddingDatetimeMethods
// (datetimeAndPrecisionProvider).
func TestPostgresDatetimePrecision(t *testing.T) {
	restoreDefaults(t)
	methods := []struct {
		name string
		typ  string
		fn   func(*Blueprint, string, ...int) *ColumnDefinition
	}{
		{"datetime", "timestamp", (*Blueprint).DateTime},
		{"datetimeTz", "timestamp", (*Blueprint).DateTimeTz},
		{"timestamp", "timestamp", (*Blueprint).Timestamp},
		{"timestampTz", "timestamp", (*Blueprint).TimestampTz},
		{"time", "time", (*Blueprint).Time},
		{"timeTz", "time", (*Blueprint).TimeTz},
	}
	precisions := []struct {
		name     string
		user     []int
		grammar  int // -1: none
		expected string
	}{
		{"user can override grammar default", []int{1}, -1, "(1)"},
		{"fallback to grammar default", nil, 5, "(5)"},
		{"fallback to database default", nil, -1, ""},
	}
	for _, m := range methods {
		for _, p := range precisions {
			t.Run(m.name+"/"+p.name, func(t *testing.T) {
				SetDefaultTimePrecision(p.grammar)
				got := pgSQL(t, "users", func(b *Blueprint) { m.fn(b, "created_at", p.user...) })
				with := "without"
				if strings.HasSuffix(m.name, "Tz") {
					with = "with"
				}
				eq(t, got, fmt.Sprintf(`alter table "users" add column "created_at" %s%s %s time zone not null`, m.typ, p.expected, with))
			})
		}
	}
}

// Source: DatabasePostgresSchemaGrammarTest::testAddingStringWithoutLengthLimit,
// testAddingCharWithoutLengthLimit.
func TestPostgresStringWithoutLength(t *testing.T) {
	restoreDefaults(t)
	SetDefaultStringLength(0)
	eq(t, pgSQL(t, "users", func(b *Blueprint) { b.String("foo") }), `alter table "users" add column "foo" varchar not null`)
	eq(t, pgSQL(t, "users", func(b *Blueprint) { b.Char("foo") }), `alter table "users" add column "foo" char not null`)
	if DefaultStringLength() != 0 {
		t.Fatal("DefaultStringLength not stored")
	}
}

// Source: DatabasePostgresSchemaGrammarTest::testAddUsingKeywordToColumnOnChange,
// plus the change paths of each modifier.
func TestPostgresChange(t *testing.T) {
	runPG(t, []pgCase{
		{"testAddUsingKeywordToColumnOnChange", "currency_rates", func(t *Blueprint) { t.Date("name").Using("name::date").Change() }, []string{
			`alter table "currency_rates" alter column "name" type date using name::date, alter column "name" set not null, alter column "name" drop default, alter column "name" drop identity if exists`,
			`comment on column "currency_rates"."name" is NULL`,
		}},
		{"change/nullable+default+comment", "", func(t *Blueprint) {
			t.String("name", 50).Nullable().Default("x").Collation("C").Comment("c").Change()
		}, []string{
			`alter table "users" alter column "name" type varchar(50) collate "C", alter column "name" drop not null, alter column "name" set default 'x', alter column "name" drop identity if exists`,
			`comment on column "users"."name" is 'c'`,
		}},
		{"change/clears comment", "", func(t *Blueprint) { t.Integer("n").Change() }, []string{
			`alter table "users" alter column "n" type integer, alter column "n" set not null, alter column "n" drop default, alter column "n" drop identity if exists`,
			`comment on column "users"."n" is NULL`,
		}},
		{"change/autoIncrement keeps identity and default", "", func(t *Blueprint) { t.BigInteger("id").AutoIncrement().Change() }, []string{
			`alter table "users" alter column "id" type bigint, alter column "id" set not null`,
			`comment on column "users"."id" is NULL`,
		}},
		{"change/generatedAs", "", func(t *Blueprint) { t.Integer("id").GeneratedAs().Always().Change() }, []string{
			`alter table "users" alter column "id" type integer, alter column "id" set not null, alter column "id" drop default, alter column "id" drop identity if exists, alter column "id" add  generated always as identity`,
			`comment on column "users"."id" is NULL`,
		}},
		{"change/drop expression", "", func(t *Blueprint) { t.Integer("v").VirtualAs(nil).StoredAs(nil).Change() }, []string{
			`alter table "users" alter column "v" type integer, alter column "v" set not null, alter column "v" drop default, alter column "v" drop expression if exists, alter column "v" drop expression if exists, alter column "v" drop identity if exists`,
			`comment on column "users"."v" is NULL`,
		}},
		{"change/drop unique fluently", "", func(t *Blueprint) { t.String("email").Unique(false).Change() }, []string{
			`alter table "users" alter column "email" type varchar(255), alter column "email" set not null, alter column "email" drop default, alter column "email" drop identity if exists`,
			`alter table "users" drop constraint "users_email_unique"`,
			`comment on column "users"."email" is NULL`,
		}},
	})

	// Changing a generated expression is unsupported.
	_, err := pgSchema("", nil).Blueprint("users", func(t *Blueprint) { t.Integer("v").StoredAs("a + 1").Change() }).ToSQL(context.Background())
	var ue *UnsupportedError
	if !errors.As(err, &ue) || !strings.Contains(err.Error(), "modifying generated columns") {
		t.Errorf("err = %v", err)
	}
}

// Source: DatabasePostgresSchemaGrammarTest::testCreateDatabase,
// testDropDatabaseIfExists, testDropAll*, testCompileColumns*.
func TestPostgresCompileStatements(t *testing.T) {
	ctx := context.Background()
	b := pgSchema("", map[string]any{"charset": "utf8_foo"})
	c := b.compiler(ctx)
	g := PostgresGrammar{}
	if got := g.CompileCreateDatabase(c, "my_database_a"); got != `create database "my_database_a" encoding "utf8_foo"` {
		t.Error(got)
	}
	if got := g.CompileCreateDatabase(pgSchema("", nil).compiler(ctx), "db"); got != `create database "db"` {
		t.Error(got)
	}
	if got := g.CompileDropDatabaseIfExists(c, "my_database_a"); got != `drop database if exists "my_database_a"` {
		t.Error(got)
	}
	names := []string{"alpha", "beta", "gamma"}
	if got := g.CompileDropAllTables(c, names); got != `drop table "alpha", "beta", "gamma" cascade` {
		t.Error(got)
	}
	if got := g.CompileDropAllViews(c, names); got != `drop view "alpha", "beta", "gamma" cascade` {
		t.Error(got)
	}
	if got := g.CompileDropAllTypes(c, names); got != `drop type "alpha", "beta", "gamma" cascade` {
		t.Error(got)
	}
	pc := pgSchema("prefix_", nil).compiler(ctx)
	qualified := []string{"schema.alpha", "schema.beta", "schema.gamma"}
	if got := g.CompileDropAllTables(pc, qualified); got != `drop table "schema"."alpha", "schema"."beta", "schema"."gamma" cascade` {
		t.Error(got)
	}
	if got := g.CompileDropAllViews(pc, qualified); got != `drop view "schema"."alpha", "schema"."beta", "schema"."gamma" cascade` {
		t.Error(got)
	}
	if got := g.CompileDropAllTypes(pc, qualified); got != `drop type "schema"."alpha", "schema"."beta", "schema"."gamma" cascade` {
		t.Error(got)
	}
	if got := g.CompileDropAllDomains(pc, qualified); got != `drop domain "schema"."alpha", "schema"."beta", "schema"."gamma" cascade` {
		t.Error(got)
	}

	cols := g.CompileColumns(c, "public", "table")
	for _, want := range []string{"where c.relname = 'table' and n.nspname = 'public'", "pg_catalog.pg_collation", "a.attgenerated as generated"} {
		if !strings.Contains(cols, want) {
			t.Errorf("columns: missing %q", want)
		}
	}
	legacy := pgSchema("", nil)
	legacy.SetServerVersion("8.0.2")
	cols = g.CompileColumns(legacy.compiler(ctx), "public", "table")
	for _, want := range []string{"where c.relname = 'table' and n.nspname = 'public'", "null as collation", "'' as generated"} {
		if !strings.Contains(cols, want) {
			t.Errorf("legacy columns: missing %q", want)
		}
	}
	if strings.Contains(cols, "pg_catalog.pg_collation") || strings.Contains(cols, "a.attgenerated") {
		t.Error("legacy columns use new catalog columns")
	}
	if got := g.CompileColumns(c, "", "t"); !strings.Contains(got, "n.nspname = current_schema()") {
		t.Error(got)
	}

	if got := g.CompileTableExists(c, "", "users"); !strings.Contains(got, "n.nspname = current_schema() and c.relname = 'users'") {
		t.Error(got)
	}
	if got := g.CompileTables(c, nil); !strings.Contains(got, `n.nspname <> 'information_schema' and n.nspname not like 'pg\_%'`) {
		t.Error(got)
	}
	if got := g.CompileTables(c, []string{"a", "b"}); !strings.Contains(got, "n.nspname in ('a', 'b')") {
		t.Error(got)
	}
	if got := g.CompileViews(c, []string{"a"}); !strings.Contains(got, "schemaname = 'a' order by") {
		t.Error(got)
	}
	if got := g.CompileTypes(c, nil); !strings.HasSuffix(got, `n.nspname <> 'information_schema' and n.nspname not like 'pg\_%'`) {
		t.Error(got)
	}
	if got := g.CompileSchemas(c); !strings.HasPrefix(got, `select nspname as name, nspname = current_schema() as "default"`) {
		t.Error(got)
	}
	if got := g.CompileIndexes(c, "s", "t"); !strings.Contains(got, "where tc.relname = 't' and tn.nspname = 's' ") {
		t.Error(got)
	}
	if got := g.CompileForeignKeys(c, "", "t"); !strings.Contains(got, "tc.relname = 't' and tn.nspname = current_schema() ") {
		t.Error(got)
	}
	if g.CompileEnableForeignKeyConstraints(c) != "SET CONSTRAINTS ALL IMMEDIATE;" || g.CompileDisableForeignKeyConstraints(c) != "SET CONSTRAINTS ALL DEFERRED;" {
		t.Error("foreign key constraint statements")
	}
	if !g.SupportsSchemaTransactions() {
		t.Error("postgres supports schema transactions")
	}
}

// Source: DatabaseSchemaBlueprintTest::testGenerateRelationshipColumnWithUlidModel
// (Postgres assertion) and the other ForeignIdFor cases.
func TestPostgresForeignIDFor(t *testing.T) {
	eq(t, pgSQL(t, "posts", func(b *Blueprint) { b.ForeignIDFor(ulidModel{}) }),
		`alter table "posts" add column "model_using_ulid_id" char(26) not null`)
	eq(t, pgSQL(t, "posts", func(b *Blueprint) { b.ForeignIDFor(userModel{}).Constrained() }),
		`alter table "posts" add column "user_id" bigint not null`,
		`alter table "posts" add constraint "posts_user_id_foreign" foreign key ("user_id") references "users" ("id")`)
}
