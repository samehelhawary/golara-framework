package query

import (
	"reflect"
	"slices"
	"testing"

	"github.com/samehelhawary/golara-framework/database"
)

// Golden tests ported from tests/Database/DatabasePostgresQueryGrammarTest.php
// and DatabasePostgresProcessorTest.php.

// Source: DatabasePostgresQueryGrammarTest::testToRawSql
func TestPostgresToRawSQL(t *testing.T) {
	g := PostgresGrammar{}
	got := g.SubstituteBindingsIntoRawSQL(NewCompiler(g, ""), `select * from "users" where '{}' ?? 'Hello\'\'World?' AND "email" = ?`, []any{"foo"})
	if want := `select * from "users" where '{}' ? 'Hello\'\'World?' AND "email" = 'foo'`; got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

// Source: DatabasePostgresQueryGrammarTest::testCustomOperators
func TestPostgresCustomOperators(t *testing.T) {
	PostgresCustomOperators("@@@", "@>", "")
	PostgresCustomOperators("@@>")
	ops := PostgresGrammar{}.Operators()
	if !slices.Contains(ops, "@@@") || !slices.Contains(ops, "@@>") || slices.Contains(ops, "") {
		t.Fatalf("operators = %v", ops)
	}
	seen := map[string]bool{}
	for _, op := range ops {
		if seen[op] {
			t.Fatalf("duplicate operator %q", op)
		}
		seen[op] = true
	}
	eq(t, pg().Select("*").From("t").Where("a", "@@@", "b"), `select * from "t" where "a" @@@ ?`, "b")
}

// Source: DatabasePostgresQueryGrammarTest::testCompileTruncate
func TestPostgresCompileTruncate(t *testing.T) {
	t.Cleanup(func() { PostgresCascadeOnTruncate(true) })
	g := PostgresGrammar{}
	b := pg().From("users")
	check := func(want string) {
		t.Helper()
		got := g.CompileTruncate(NewCompiler(g, ""), b)
		if !reflect.DeepEqual(got, []Statement{{SQL: want}}) {
			t.Fatalf("got %#v, want %s", got, want)
		}
	}
	check(`truncate "users" restart identity cascade`)
	PostgresCascadeOnTruncate(false)
	check(`truncate "users" restart identity`)
	PostgresCascadeOnTruncate(true)
	check(`truncate "users" restart identity cascade`)
}

func strp(s string) *string { return &s }

// Source: DatabasePostgresProcessorTest::testProcessColumns
func TestPostgresProcessColumns(t *testing.T) {
	listing := [][]any{
		{"id", "int4", "integer", "", true, "nextval('employee_id_seq'::regclass)", "", false},
		{"name", "varchar", "character varying(100)", "collate", false, "", "foo", false},
		{"balance", "numeric", "numeric(8,2)", "", true, "4", "NULL", false},
		{"birth_date", "timestamp", "timestamp(6) without time zone", "", false, "", "", false},
	}
	cols := []string{"name", "type_name", "type", "collation", "nullable", "default", "comment", "generated"}
	records := make([]database.Record, len(listing))
	for i, row := range listing {
		records[i] = database.NewRecord(cols, row)
	}
	want := []ColumnInfo{
		{Name: "id", TypeName: "int4", Type: "integer", Collation: strp(""), Nullable: true, Default: strp("nextval('employee_id_seq'::regclass)"), AutoIncrement: true, Comment: strp("")},
		{Name: "name", TypeName: "varchar", Type: "character varying(100)", Collation: strp("collate"), Default: strp(""), Comment: strp("foo")},
		{Name: "balance", TypeName: "numeric", Type: "numeric(8,2)", Collation: strp(""), Nullable: true, Default: strp("4"), Comment: strp("NULL")},
		{Name: "birth_date", TypeName: "timestamp", Type: "timestamp(6) without time zone", Collation: strp(""), Default: strp(""), Comment: strp("")},
	}
	if got := (PostgresProcessor{}).ProcessColumns(records); !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
}
