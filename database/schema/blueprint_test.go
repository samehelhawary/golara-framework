package schema

import (
	"context"
	"database/sql/driver"
	"errors"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/database"
)

func commandIndex(t *testing.T, b *Builder, table string, fn func(*Blueprint)) string {
	t.Helper()
	bp := b.Blueprint(table, fn)
	for _, c := range bp.Commands() {
		if c.Name != cmdColumn {
			return c.Index
		}
	}
	t.Fatal("no index command")
	return ""
}

// Source: DatabaseSchemaBlueprintTest::testIndexDefaultNames,
// testIndexDefaultNamesWhenPrefixSupplied, testDropIndexDefaultNames,
// testDropIndexDefaultNamesWhenPrefixSupplied.
func TestBlueprintIndexDefaultNames(t *testing.T) {
	plain := pgSchema("", map[string]any{"prefix_indexes": true})
	prefixed := pgSchema("prefix_", map[string]any{"prefix_indexes": true})
	cases := []struct {
		table string
		fn    func(*Blueprint)
		want  string
	}{
		{"users", func(b *Blueprint) { b.Unique([]string{"foo", "bar"}) }, "users_foo_bar_unique"},
		{"users", func(b *Blueprint) { b.Index("foo") }, "users_foo_index"},
		{"geo", func(b *Blueprint) { b.SpatialIndex("coordinates") }, "geo_coordinates_spatialindex"},
		{"users", func(b *Blueprint) { b.DropUnique([]string{"foo", "bar"}) }, "users_foo_bar_unique"},
		{"users", func(b *Blueprint) { b.DropIndex([]string{"foo"}) }, "users_foo_index"},
		{"geo", func(b *Blueprint) { b.DropSpatialIndex([]string{"coordinates"}) }, "geo_coordinates_spatialindex"},
	}
	for _, tc := range cases {
		if got := commandIndex(t, plain, tc.table, tc.fn); got != tc.want {
			t.Errorf("got %q want %q", got, tc.want)
		}
		if got := commandIndex(t, prefixed, tc.table, tc.fn); got != "prefix_"+tc.want {
			t.Errorf("prefixed: got %q want %q", got, "prefix_"+tc.want)
		}
	}
	// Without prefix_indexes the prefix is left out; "-" and "." become "_".
	if got := commandIndex(t, pgSchema("p_", nil), "my-schema.users", func(b *Blueprint) { b.Index("a.b") }); got != "my_schema_users_a_b_index" {
		t.Error(got)
	}
	if got := commandIndex(t, prefixed, "s.users", func(b *Blueprint) { b.Index("a") }); got != "s_prefix_users_a_index" {
		t.Error(got)
	}
	// Index names of expressions use the expression SQL.
	if got := commandIndex(t, plain, "t", func(b *Blueprint) { b.DropIndex([]any{database.Raw("x")}) }); got != "t_x_index" {
		t.Error(got)
	}
}

// Source: DatabaseSchemaBlueprintTest::testToSqlRunsCommandsFromBlueprint
// (the statements run through the connection; ToSQL is idempotent).
func TestBlueprintToSQLIsIdempotent(t *testing.T) {
	bp := pgSchema("", nil).Blueprint("users", func(b *Blueprint) {
		b.String("email").Unique()
		b.Integer("n").Comment("c")
	})
	first, err := bp.ToSQL(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	second, _ := bp.ToSQL(context.Background())
	eq(t, second, first...)
	if len(first) != 4 {
		t.Errorf("got %q", first)
	}
}

// Source: DatabaseSchemaBlueprintTest::testDefaultCurrentDate and
// testDefaultCurrentYear (Postgres assertions).
func TestBlueprintDefaultCurrent(t *testing.T) {
	eq(t, pgSQL(t, "users", func(b *Blueprint) { b.Date("created").UseCurrent() }), `alter table "users" add column "created" date not null default CURRENT_DATE`)
	eq(t, pgSQL(t, "users", func(b *Blueprint) { b.Year("birth_year").UseCurrent() }), `alter table "users" add column "birth_year" integer not null default EXTRACT(YEAR FROM CURRENT_DATE)`)
}

// Source: DatabaseSchemaBlueprintTest::testRemoveColumn, testDropColumn.
func TestBlueprintRemoveAndDropColumn(t *testing.T) {
	eq(t, pgSQL(t, "users", func(b *Blueprint) {
		b.String("foo")
		b.String("remove_this")
		b.RemoveColumn("remove_this")
	}), `alter table "users" add column "foo" varchar(255) not null`)
	eq(t, pgSQL(t, "users", func(b *Blueprint) { b.DropColumn("foo") }), `alter table "users" drop column "foo"`)
}

// Source: DatabaseSchemaBlueprintTest::testDefaultUsing*Morph (Postgres
// assertions).
func TestBlueprintMorphs(t *testing.T) {
	restoreDefaults(t)
	index := `create index "comments_commentable_type_commentable_id_index" on "comments" ("commentable_type", "commentable_id")`
	for _, tc := range []struct {
		name, keyType, idType string
		nullable              bool
	}{
		{"testDefaultUsingIdMorph", "int", "bigint", false},
		{"testDefaultUsingNullableIdMorph", "int", "bigint", true},
		{"testDefaultUsingUuidMorph", "uuid", "uuid", false},
		{"testDefaultUsingNullableUuidMorph", "uuid", "uuid", true},
		{"testDefaultUsingUlidMorph", "ulid", "char(26)", false},
		{"testDefaultUsingNullableUlidMorph", "ulid", "char(26)", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := SetDefaultMorphKeyType(tc.keyType); err != nil {
				t.Fatal(err)
			}
			null := "not null"
			if tc.nullable {
				null = "null"
			}
			eq(t, pgSQL(t, "comments", func(b *Blueprint) {
				if tc.nullable {
					b.NullableMorphs("commentable")
				} else {
					b.Morphs("commentable")
				}
			}),
				`alter table "comments" add column "commentable_type" varchar(255) `+null,
				`alter table "comments" add column "commentable_id" `+tc.idType+` `+null,
				index)
		})
	}
	if err := SetDefaultMorphKeyType("bogus"); err == nil {
		t.Error("bogus morph key type accepted")
	}
	MorphUsingUUIDs()
	if DefaultMorphKeyType() != "uuid" {
		t.Error("MorphUsingUUIDs")
	}
	MorphUsingULIDs()
	if DefaultMorphKeyType() != "ulid" {
		t.Error("MorphUsingULIDs")
	}
	eq(t, pgSQL(t, "c", func(b *Blueprint) { b.NumericMorphs("m", "idx") }),
		`alter table "c" add column "m_type" varchar(255) not null`,
		`alter table "c" add column "m_id" bigint not null`,
		`create index "idx" on "c" ("m_type", "m_id")`)
	eq(t, pgSQL(t, "c", func(b *Blueprint) { b.NullableNumericMorphs("m") })[1:2], `alter table "c" add column "m_id" bigint null`)
	eq(t, pgSQL(t, "c", func(b *Blueprint) { b.UUIDMorphs("m") })[1:2], `alter table "c" add column "m_id" uuid not null`)
	eq(t, pgSQL(t, "c", func(b *Blueprint) { b.ULIDMorphs("m") })[1:2], `alter table "c" add column "m_id" char(26) not null`)
	eq(t, pgSQL(t, "c", func(b *Blueprint) { b.NullableUUIDMorphs("m") })[1:2], `alter table "c" add column "m_id" uuid null`)
	eq(t, pgSQL(t, "c", func(b *Blueprint) { b.NullableULIDMorphs("m") })[1:2], `alter table "c" add column "m_id" char(26) null`)
	// The "after" argument places the columns.
	bp := pgSchema("", nil).Blueprint("c", func(b *Blueprint) { b.NumericMorphs("m", "", "title") })
	if cols := bp.Columns(); cols[0].AfterColumn != "title" || cols[1].AfterColumn != "m_type" {
		t.Error("after not set")
	}
}

type nonIncrementedModel struct{}

func (nonIncrementedModel) TableName() string { return "model_using_non_incremented_ints" }

type uuidModel struct{}

func (uuidModel) TableName() string { return "model" }
func (uuidModel) KeyType() string   { return "uuid" }
func (uuidModel) ForeignKey() string {
	return "model_using_uuid_id"
}

type ulidFKModel struct{}

func (ulidFKModel) TableName() string  { return "model" }
func (ulidFKModel) KeyType() string    { return "ulid" }
func (ulidFKModel) ForeignKey() string { return "model_using_ulid_id" }

type internalKeyModel struct{}

func (internalKeyModel) TableName() string { return "users" }
func (internalKeyModel) KeyName() string   { return "internal_id" }

// Source: DatabaseSchemaBlueprintTest::testGenerateRelationship*,
// testDropRelationship*, testDropConstrainedRelationship* (Postgres
// assertions).
func TestBlueprintRelationshipColumns(t *testing.T) {
	add := func(col string) string { return `alter table "posts" add column ` + col }
	fk := func(col, table, key string) string {
		return `alter table "posts" add constraint "posts_` + col + `_foreign" foreign key ("` + col + `") references "` + table + `" ("` + key + `")`
	}
	eq(t, pgSQL(t, "posts", func(b *Blueprint) { b.ForeignIDFor(userModel{}) }), add(`"user_id" bigint not null`))
	eq(t, pgSQL(t, "posts", func(b *Blueprint) { b.ForeignIDFor(nonIncrementedModel{}) }), add(`"model_using_non_incremented_int_id" bigint not null`))
	eq(t, pgSQL(t, "posts", func(b *Blueprint) { b.ForeignIDFor(uuidModel{}) }), add(`"model_using_uuid_id" uuid not null`))
	eq(t, pgSQL(t, "posts", func(b *Blueprint) { b.ForeignUUIDFor(uuidModel{}) }), add(`"model_using_uuid_id" uuid not null`))
	eq(t, pgSQL(t, "posts", func(b *Blueprint) { b.ForeignULIDFor(ulidFKModel{}) }), add(`"model_using_ulid_id" char(26) not null`))
	eq(t, pgSQL(t, "posts", func(b *Blueprint) { b.ForeignUUIDFor(uuidModel{}).Constrained() }),
		add(`"model_using_uuid_id" uuid not null`), fk("model_using_uuid_id", "model", "id"))
	eq(t, pgSQL(t, "posts", func(b *Blueprint) { b.ForeignULIDFor(ulidFKModel{}).Constrained() }),
		add(`"model_using_ulid_id" char(26) not null`), fk("model_using_ulid_id", "model", "id"))
	eq(t, pgSQL(t, "posts", func(b *Blueprint) { b.ForeignIDFor(internalKeyModel{}).Constrained() }),
		add(`"user_internal_id" bigint not null`), fk("user_internal_id", "users", "internal_id"))
	eq(t, pgSQL(t, "posts", func(b *Blueprint) { b.ForeignIDFor(userModel{}, "author_id") }), add(`"author_id" bigint not null`))
	eq(t, pgSQL(t, "posts", func(b *Blueprint) { b.DropForeignIDFor(userModel{}) }), `alter table "posts" drop column "user_id"`)
	eq(t, pgSQL(t, "posts", func(b *Blueprint) { b.DropForeignIDFor(uuidModel{}) }), `alter table "posts" drop column "model_using_uuid_id"`)
	eq(t, pgSQL(t, "posts", func(b *Blueprint) { b.DropConstrainedForeignIDFor(userModel{}) }),
		`alter table "posts" drop constraint "posts_user_id_foreign"`, `alter table "posts" drop column "user_id"`)
	eq(t, pgSQL(t, "posts", func(b *Blueprint) { b.DropConstrainedForeignIDFor(uuidModel{}) }),
		`alter table "posts" drop constraint "posts_model_using_uuid_id_foreign"`, `alter table "posts" drop column "model_using_uuid_id"`)
}

type stringer string

func (s stringer) String() string { return string(s) }

type valuer string

func (v valuer) Value() (driver.Value, error) { return string(v), nil }

type badValuer struct{}

func (badValuer) Value() (driver.Value, error) { return nil, errors.New("boom") }

// Source: DatabaseSchemaBlueprintTest::testColumnDefault (Postgres
// assertions; a backed enum is a fmt.Stringer or driver.Valuer in Go).
func TestBlueprintColumnDefault(t *testing.T) {
	want := `alter table "posts" add column "note" varchar(255) not null default 'this will work'`
	apos := `alter table "posts" add column "note" varchar(255) not null default 'this''ll work too'`
	eq(t, pgSQL(t, "posts", func(b *Blueprint) { b.TinyText("note").Default("this will work") }), want)
	eq(t, pgSQL(t, "posts", func(b *Blueprint) { b.TinyText("note").Default("this'll work too") }), apos)
	eq(t, pgSQL(t, "posts", func(b *Blueprint) { b.TinyText("note").Default(stringer("this will work")) }), want)
	eq(t, pgSQL(t, "posts", func(b *Blueprint) { b.TinyText("note").Default(valuer("this'll work too")) }), apos)
	eq(t, pgSQL(t, "posts", func(b *Blueprint) { b.TinyText("note").Default([]byte("this will work")) }), want)
	_, err := pgSchema("", nil).Blueprint("posts", func(b *Blueprint) { b.Text("n").Default(badValuer{}) }).ToSQL(context.Background())
	if err == nil || err.Error() != "boom" {
		t.Errorf("err = %v", err)
	}
}

// Column and command accessors that the golden tests do not reach.
func TestBlueprintAccessors(t *testing.T) {
	b := pgSchema("", nil)
	bp := b.Blueprint("users", func(t *Blueprint) {
		t.Create()
		t.Engine("x")
		t.InnoDB()
		t.Charset("utf8")
		t.Collation("c")
		t.String("a").Change()
		t.String("b")
		t.After("b", func(t *Blueprint) {
			t.String("c")
			t.String("d")
		})
	})
	if bp.TableName() != "users" || bp.Builder() != b || !bp.Creating() || bp.EngineName != "InnoDB" || bp.CharsetName != "utf8" || bp.CollationName != "c" {
		t.Error("table options")
	}
	if len(bp.AddedColumns()) != 3 || len(bp.ChangedColumns()) != 1 || len(bp.CommandsNamed(CmdCreate)) != 1 {
		t.Error("columns")
	}
	if c := bp.Columns(); c[2].AfterColumn != "b" || c[3].AfterColumn != "c" || bp.AfterColumn != "" {
		t.Error("after")
	}
	if bp.State() != nil || bp.Err() != nil {
		t.Error("state")
	}

	// Errors recorded while describing are returned by ToSQL and Build.
	bad := b.Blueprint("t", func(t *Blueprint) { t.DropIndex(5) })
	if _, err := bad.ToSQL(context.Background()); err == nil || !strings.Contains(err.Error(), "got int") {
		t.Errorf("err = %v", err)
	}
	if err := bad.Build(context.Background()); err == nil {
		t.Error("Build returned no error")
	}
	if _, err := NewBlueprint(nil, "t").ToSQL(context.Background()); !errors.Is(err, errNoBuilder) {
		t.Error(err)
	}
	// An unsupported feature fails compilation.
	if _, err := b.Blueprint("t", func(t *Blueprint) { t.Computed("c", "a+b") }).ToSQL(context.Background()); err == nil {
		t.Error("computed compiled on postgres")
	}
}
