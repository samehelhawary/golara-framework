package query

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/database"
)

// Tests for Go-specific behavior and paths the source suite covers only
// through other grammars or mocks.

func TestNewResolvesGrammarByDriver(t *testing.T) {
	f := newFake("")
	f.driver = "pgsql"
	b := New(f)
	if _, ok := b.Grammar().(PostgresGrammar); !ok {
		t.Fatalf("grammar = %T", b.Grammar())
	}
	if _, ok := b.Processor().(PostgresProcessor); !ok {
		t.Fatalf("processor = %T", b.Processor())
	}
	if b.Connection() != Conn(f) {
		t.Fatal("connection not kept")
	}
	eq(t, Table(f, "users", "u").Where("id", 1), `select * from "users" as "u" where "id" = ?`, 1)

	f = newFake("")
	f.driver = "oracle"
	if New(f).Err() == nil {
		t.Fatal("unknown driver accepted")
	}
	if !slicesContain(Drivers(), "pgsql") {
		t.Fatalf("drivers = %v", Drivers())
	}
}

func slicesContain(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

func TestFirstErrorWins(t *testing.T) {
	b := base().From("users").OrderBy("a", "sideways").WhereRowValues([]any{"a"}, "<", []any{1, 2})
	if !strings.Contains(b.Err().Error(), "direction") {
		t.Fatalf("err = %v", b.Err())
	}
	if _, err := b.Get(bg); err == nil {
		t.Fatal("Get ran a failed builder")
	}
	if len(fake(b).calls) != 0 {
		t.Fatal("a statement ran")
	}
}

func TestBaseGrammarUnsupportedFeatures(t *testing.T) {
	u := func() *Builder { return base().Select("*").From("users") }
	for name, b := range map[string]*Builder{
		"case sensitive like": u().WhereLike("name", "a", true),
		"fulltext":            u().WhereFullText("body", "x"),
		"JSON contains":       u().WhereJSONContains("o", []string{"a"}),
		"JSON overlaps":       u().WhereJSONOverlaps("o", []string{"a"}),
		"JSON contains key":   u().WhereJSONContainsKey("o->a"),
		"JSON length":         u().WhereJSONLength("o", 1),
		"vector":              u().WhereVectorDistanceLessThan("e", []float64{1}, 0.5),
	} {
		if _, err := b.ToSQL(); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	eq(t, u().WhereLike("name", "a"), `select * from "users" where "name" like ?`, "a")
	eq(t, u().WhereNotLike("name", "a"), `select * from "users" where "name" not like ?`, "a")
}

func TestBaseGrammarDateWheres(t *testing.T) {
	u := func() *Builder { return base().Select("*").From("users") }
	eq(t, u().WhereDate("created_at", "2015-12-21"), `select * from "users" where date("created_at") = ?`, "2015-12-21")
	eq(t, u().WhereTime("created_at", ">=", "22:00"), `select * from "users" where time("created_at") >= ?`, "22:00")
	eq(t, u().WhereDay("created_at", 1), `select * from "users" where day("created_at") = ?`, "01")
	eq(t, u().WhereMonth("created_at", 5), `select * from "users" where month("created_at") = ?`, "05")
	eq(t, u().WhereYear("created_at", 2014), `select * from "users" where year("created_at") = ?`, 2014)
	day := time.Date(2024, 3, 9, 10, 11, 12, 0, time.UTC)
	eq(t, u().WhereDate("created_at", day), `select * from "users" where date("created_at") = ?`, "2024-03-09")
	eq(t, u().WhereTime("created_at", day), `select * from "users" where time("created_at") = ?`, "10:11:12")
	eq(t, u().WhereDay("created_at", day), `select * from "users" where day("created_at") = ?`, "09")
	eq(t, u().WhereMonth("created_at", day), `select * from "users" where month("created_at") = ?`, "03")
	eq(t, u().WhereYear("created_at", day), `select * from "users" where year("created_at") = ?`, "2024")
	eq(t, u().OrWhereDate("a", "2015-12-21").OrWhereTime("b", "10:00"), `select * from "users" where date("a") = ? or time("b") = ?`)
}

func TestTodayHelpers(t *testing.T) {
	freeze(t, "2022-04-20 23:45:06")
	u := func() *Builder { return base().Select("*").From("posts") }
	eq(t, u().WhereToday("at"), `select * from "posts" where date("at") = ?`, "2022-04-20")
	eq(t, u().WhereBeforeToday("at"), `select * from "posts" where date("at") < ?`, "2022-04-20")
	eq(t, u().WhereTodayOrBefore("at"), `select * from "posts" where date("at") <= ?`, "2022-04-20")
	eq(t, u().WhereAfterToday("at"), `select * from "posts" where date("at") > ?`, "2022-04-20")
	eq(t, u().WhereTodayOrAfter("at"), `select * from "posts" where date("at") >= ?`, "2022-04-20")
	eq(t, u().Where("id", 1).OrWhereToday("at"), `select * from "posts" where "id" = ? or date("at") = ?`, 1, "2022-04-20")
	eq(t, u().Where("id", 1).OrWhereBeforeToday([]string{"a", "b"}), `select * from "posts" where "id" = ? or date("a") < ? or date("b") < ?`, 1, "2022-04-20", "2022-04-20")
}

// The group limit compiles to a row_number() window, as in the source
// framework's testGroupLimit (base grammar part).
func TestGroupLimit(t *testing.T) {
	eq(t, base().From("players").OrderByDesc("points").GroupLimit(3, "team_id"),
		`select * from (select *, row_number() over (partition by "team_id" order by "points" desc) as "laravel_row" from "players") as "laravel_table" where "laravel_row" <= 3 order by "laravel_row"`)
	eq(t, base().From("players").OrderByDesc("points").GroupLimit(3, "team_id").Offset(1),
		`select * from (select *, row_number() over (partition by "team_id" order by "points" desc) as "laravel_row" from "players") as "laravel_table" where "laravel_row" <= 4 and "laravel_row" > 1 order by "laravel_row"`)

	b := base().From("players").OrderByDesc("points").GroupLimit(1, "team_id")
	returns(b, rec("id", 1, "laravel_row", int64(1)))
	got, err := b.Get(bg)
	if err != nil || len(got) != 1 {
		t.Fatal(err)
	}
	if _, ok := got[0].Get("laravel_row"); ok {
		t.Fatal("laravel_row was not removed")
	}
}

func TestLocksAndMisc(t *testing.T) {
	eq(t, pg().Select("*").From("foo").LockForUpdate(), `select * from "foo" for update`)
	eq(t, pg().Select("*").From("foo").SharedLock(), `select * from "foo" for share`)
	eq(t, base().Select("*").From("foo").LockForUpdate(), `select * from "foo"`)
	eq(t, base().Select("*").From("foo").Lock("lock in share mode"), `select * from "foo" lock in share mode`)
	eq(t, base().Select("*").From("users").Skip(5).Take(10), `select * from "users" limit 10 offset 5`)
	eq(t, base().Select("*").From("users").OrderBy("a").ReorderDesc("b"), `select * from "users" order by "b" desc`)
	eq(t, base().Select("*").From("users").UseIndex("idx").ForceIndex("idx2").IgnoreIndex("idx3"), `select * from "users"`)
	eq(t, base().Select("*").From("users").Timeout(5), `select * from "users"`)
	eq(t, base().Select("*").From("users").HavingNotBetween("id", []int{1, 2}).OrHavingBetween("id", []int{3, 4}).OrHavingNotBetween("id", []int{5, 6}),
		`select * from "users" having "id" not between ? and ? or "id" between ? and ? or "id" not between ? and ?`, 1, 2, 3, 4, 5, 6)

	b := base().Select("a", "b").From("users")
	if got := b.GetColumns(); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Fatalf("GetColumns = %v", got)
	}
	if b.IsJoin() {
		t.Fatal("IsJoin on a query")
	}
	if b.Raw("now()").SQL != "now()" {
		t.Fatal("Raw")
	}
	b.UseWriteConnection()
	if _, err := b.Get(bg); err != nil {
		t.Fatal(err)
	}
	if !fake(b).last(t).write {
		t.Fatal("UseWriteConnection did not read from the writer")
	}
	b = pg().Select("*").From("users").LockForUpdate()
	if _, err := b.Get(bg); err != nil || !fake(b).last(t).write {
		t.Fatalf("locked select did not use the writer: %v", err)
	}
}

func TestBindingAccessors(t *testing.T) {
	b := base().Select("*").From("users").Where("a", 1).Having("b", ">", 2)
	if got := b.BindingsOf(BindingHaving); !reflect.DeepEqual(got, []any{2}) {
		t.Fatalf("BindingsOf = %v", got)
	}
	b.SetBindings([]any{9}, BindingWhere)
	binds(t, b, 9, 2)
	for bt := BindingSelect; bt <= BindingUnionOrder; bt++ {
		if bt.String() == "" {
			t.Fatalf("binding type %d has no name", bt)
		}
	}
	if got := Values([]int{1, 2}); !reflect.DeepEqual(got, []any{1, 2}) {
		t.Fatalf("Values = %v", got)
	}
	for _, v := range []any{[]string{"a"}, []int64{1}, []float64{1}, []bool{true}, []int32{1}, []uint{1}, []any{1}} {
		eq(t, base().From("t").WhereIn("a", v), `select * from "t" where "a" in (`+strings.TrimSuffix(strings.Repeat("?, ", lenOf(v)), ", ")+`)`)
	}
}

func lenOf(v any) int {
	return reflect.ValueOf(v).Len()
}

func TestExecutionExtras(t *testing.T) {
	b := base().From("users")
	returns(b, rec("id", 1))
	if r, err := b.Sole(bg); err != nil || r.Value("id") != 1 {
		t.Fatalf("Sole = %v %v", r, err)
	}
	b = base().From("users")
	returns(b, rec("id", 1), rec("id", 2))
	var multi *MultipleRecordsFoundError
	if _, err := b.Sole(bg); !errors.As(err, &multi) || multi.Count != 2 || multi.Error() == "" {
		t.Fatalf("Sole err = %v", err)
	}
	if _, err := base().From("users").Sole(bg); !errors.Is(err, ErrRecordNotFound) {
		t.Fatalf("Sole err = %v", err)
	}
	b = base().From("users")
	f := returns(b, rec("name", "x"))
	if v, err := b.SoleValue(bg, "name"); err != nil || v != "x" {
		t.Fatalf("SoleValue = %v %v", v, err)
	}
	eqCall(t, f.last(t), `select "name" from "users" limit 2`)

	b = base().From("users")
	returns(b, rec("aggregate", "12.5"))
	if v, err := b.NumericAggregate(bg, "avg", "score"); err != nil || v != 12.5 {
		t.Fatalf("NumericAggregate = %v (%T) %v", v, v, err)
	}
	b = base().From("users")
	returns(b, rec("aggregate", nil))
	if v, err := b.Sum(bg, "x"); err != nil || v != int64(0) {
		t.Fatalf("Sum of nothing = %v %v", v, err)
	}

	b = base().From("users").Where("id", 1)
	f = returns(b, rec("QUERY PLAN", "seq scan"))
	if plan, err := b.Explain(bg); err != nil || len(plan) != 1 {
		t.Fatalf("Explain = %v %v", plan, err)
	}
	eqCall(t, f.last(t), `EXPLAIN select * from "users" where "id" = ?`, 1)

	b = base().From("users").AfterQuery(func(rs []database.Record) []database.Record { return rs[:1] })
	returns(b, rec("id", 1), rec("id", 2))
	if got, _ := b.Get(bg); len(got) != 1 {
		t.Fatalf("AfterQuery not applied: %d", len(got))
	}
}

func TestIncrementDecrement(t *testing.T) {
	updated(t, base().From("users").Where("id", 1), func(b *Builder) (int64, error) { return b.Increment(bg, "votes", 1) },
		`update "users" set "votes" = "votes" + 1 where "id" = ?`, 1)
	updated(t, base().From("users").Where("id", 1), func(b *Builder) (int64, error) { return b.Decrement(bg, "votes", 5) },
		`update "users" set "votes" = "votes" - 5 where "id" = ?`, 1)
	updated(t, base().From("users").Where("id", 1), func(b *Builder) (int64, error) {
		return b.Increment(bg, "votes", 1, map[string]any{"name": "foo"})
	}, `update "users" set "votes" = "votes" + 1, "name" = ? where "id" = ?`, "foo", 1)
	updated(t, base().From("users").Where("id", 1), func(b *Builder) (int64, error) {
		return b.Increment(bg, "votes", 1, map[string]any{"votes": Raw("0")})
	}, `update "users" set "votes" = 0 where "id" = ?`, 1)
	updated(t, base().From("users"), func(b *Builder) (int64, error) {
		return b.DecrementEach(bg, map[string]any{"a": 1, "b": 2.5})
	}, `update "users" set "a" = "a" - 1, "b" = "b" - 2.5`)
	if _, err := base().From("users").Increment(bg, "votes", "x"); err == nil {
		t.Fatal("non-numeric amount accepted")
	}
}

func TestToRawSQLEscaping(t *testing.T) {
	for v, want := range map[any]string{
		nil: "null", true: "1", false: "0", 7: "7", int64(8): "8", 1.5: "1.5", "o'k": `'o''k'`,
	} {
		got, err := base().From("t").WhereRaw("a = ?", v).ToRawSQL()
		if err != nil || got != `select * from "t" where a = `+want {
			t.Errorf("%v: %s %v", v, got, err)
		}
	}
	got, _ := pg().From("t").WhereRaw("a = ? and b = ?", true, []byte{1, 2}).ToRawSQL()
	if got != `select * from "t" where a = true and b = '\x0102'::bytea` {
		t.Fatalf("pg raw = %s", got)
	}
	if _, err := base().From("t").WhereRaw("a = ?", []byte{1}).ToRawSQL(); err == nil {
		t.Fatal("binary escaped by the base grammar")
	}
	if _, err := base().From("t").WhereRaw("a = ?", "a\x00b").ToRawSQL(); err == nil {
		t.Fatal("null byte escaped")
	}
}

func TestGrammarSmallMethods(t *testing.T) {
	var g Grammar = BaseGrammar{}
	if g.CompileSavepoint("s") != "SAVEPOINT s" || g.CompileSavepointRollBack("s") != "ROLLBACK TO SAVEPOINT s" || !g.SupportsSavepoints() {
		t.Fatal("savepoints")
	}
	if g.DateFormat() != "2006-01-02 15:04:05" || g.CompileThreadCount() != "" {
		t.Fatal("small methods")
	}
	if (PostgresGrammar{}).CompileThreadCount() == "" {
		t.Fatal("postgres thread count")
	}
	if QuoteString("a") != "'a'" || !IsJSONSelector("a->b") {
		t.Fatal("helpers")
	}
	c := NewCompiler(g, "")
	if got := WrapSegments(c, []string{"a", "b"}); got != `"a"."b"` {
		t.Fatalf("WrapSegments = %s", got)
	}
	field, path := WrapJSONFieldAndPath(c, "meta->tags[0]->name")
	if field != `"meta"` || path != `, '$."tags"[0]."name"'` {
		t.Fatalf("WrapJSONFieldAndPath = %s %s", field, path)
	}
	if e := (UnsupportedError{Feature: "x"}); e.Error() != "query: this database engine does not support x" {
		t.Fatal("UnsupportedError")
	}
}

func TestProcessors(t *testing.T) {
	p := BaseProcessor{}
	if got := p.ProcessSchemas([]database.Record{rec("name", "public", "path", nil, "default", true)}); !got[0].Default || got[0].Name != "public" {
		t.Fatalf("schemas %+v", got)
	}
	tables := p.ProcessTables([]database.Record{rec("name", "users", "schema", "public", "size", int64(10), "comment", nil)})
	if tables[0].SchemaQualifiedName != "public.users" || *tables[0].Size != 10 || tables[0].Comment != nil {
		t.Fatalf("tables %+v", tables)
	}
	views := p.ProcessViews([]database.Record{rec("name", "v", "schema", nil, "definition", "select 1")})
	if views[0].SchemaQualifiedName != "v" {
		t.Fatalf("views %+v", views)
	}
	idx := (PostgresProcessor{}).ProcessIndexes([]database.Record{rec("name", "Users_PKey", "columns", "id,name", "type", "BTREE", "unique", true, "primary", true)})
	if !reflect.DeepEqual(idx[0], IndexInfo{Name: "users_pkey", Columns: []string{"id", "name"}, Type: "btree", Unique: true, Primary: true}) {
		t.Fatalf("indexes %+v", idx)
	}
	fks := (PostgresProcessor{}).ProcessForeignKeys([]database.Record{rec("name", "fk", "columns", "user_id", "foreign_schema", "public", "foreign_table", "users", "foreign_columns", "id", "on_update", "c", "on_delete", "n")})
	if fks[0].OnUpdate != "cascade" || fks[0].OnDelete != "set null" {
		t.Fatalf("fks %+v", fks)
	}
	types := (PostgresProcessor{}).ProcessTypes([]database.Record{rec("name", "mood", "schema", "public", "implicit", false, "type", "e", "category", "E")})
	if types[0].Type != "enum" || types[0].Category != "enum" || types[0].SchemaQualifiedName != "public.mood" {
		t.Fatalf("types %+v", types)
	}
	cols := (PostgresProcessor{}).ProcessColumns([]database.Record{rec("name", "full", "type_name", "text", "type", "text", "collation", nil, "nullable", true, "default", "a || b", "comment", nil, "generated", "s")})
	if cols[0].Generation == nil || cols[0].Generation.Type != "stored" || cols[0].Default != nil {
		t.Fatalf("generated column %+v", cols[0])
	}

	b := pgProc()
	if _, err := b.From("users").InsertGetID(bg, map[string]any{"a": 1}); !errors.Is(err, ErrNoInsertID) {
		t.Fatalf("err = %v", err)
	}
}

func TestGroupLimitCompilesRepeatably(t *testing.T) {
	b := base().From("players").Where("active", true).OrderByRaw("points desc, ?", 1).GroupLimit(3, "team_id").Offset(1)
	const want = `select * from (select *, row_number() over (partition by "team_id" order by points desc, ?) as "laravel_row" from "players" where "active" = ?) as "laravel_table" where "laravel_row" <= 4 and "laravel_row" > 1 order by "laravel_row"`
	eq(t, b, want, 1, true)
	eq(t, b, want, 1, true)
}
