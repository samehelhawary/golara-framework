package query

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/database"
)

func TestSelectVectorDistance(t *testing.T) {
	eq(t, pg().From("docs").SelectVectorDistance("embedding", []float64{1, 2}),
		`select ("embedding" <=> ?) as "embedding_distance" from "docs"`, "[1,2]")
	eq(t, pg().From("docs").Select("id").SelectVectorDistance("embedding", []float64{1, 2}, "d"),
		`select "id", ("embedding" <=> ?) as "d" from "docs"`, "[1,2]")
	sqlErr(t, pg().From("docs").SelectVectorDistance("embedding", "text"), "string vectors")
	if err := base().From("docs").SelectVectorDistance("embedding", []float64{1}).Err(); !errors.Is(err, ErrVectorsUnsupported) {
		t.Fatalf("err = %v", err)
	}
	eq(t, pg().From("d").Where("id", 1).OrWhereVectorDistanceLessThan("e", []float64{1}, 0.5),
		`select * from "d" where "id" = ? or ("e" <=> ?) <= ?`, 1, "[1]", 0.5)
}

func TestEachByIDAndLazyByIDDesc(t *testing.T) {
	b := base().From("users")
	f := fake(b)
	pages(f, ids("id", 1, 2), ids("id", 3))
	var got []any
	if _, err := b.EachByID(bg, func(r database.Record, _ int) error { got = append(got, r.Value("id")); return nil }, 2, "id", ""); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, []any{1, 2, 3}) {
		t.Fatalf("EachByID %v", got)
	}
	eqCall(t, f.calls[1], `select * from "users" where "id" > ? order by "id" asc limit 2`, 2)

	b = base().From("users")
	f = fake(b)
	pages(f, ids("id", 5, 4), ids("id", 3))
	got = nil
	for r, err := range b.LazyByIDDesc(bg, 2, "id", "") {
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, r.Value("id"))
	}
	if !reflect.DeepEqual(got, []any{5, 4, 3}) {
		t.Fatalf("LazyByIDDesc %v", got)
	}
	eqCall(t, f.calls[1], `select * from "users" where "id" < ? order by "id" desc limit 2`, 4)
}

func TestPluckStripsAliases(t *testing.T) {
	if got := splitAsLiteral("a.b AS c as d"); !reflect.DeepEqual(got, []string{"a.b", "c", "d"}) {
		t.Fatalf("splitAsLiteral %q", got)
	}
	b := base().From("users")
	returns(b, rec("n", "taylor"), rec("n", "dayle"))
	got, err := b.Pluck(bg, "users.name as n")
	if err != nil || !reflect.DeepEqual(got, []any{"taylor", "dayle"}) {
		t.Fatalf("Pluck %v %v", got, err)
	}
	if s := b.stripTableForPluck(Raw("x as y")); s != "y" {
		t.Fatalf("strip expression %q", s)
	}
}

func TestRightAndStraightJoins(t *testing.T) {
	eq(t, base().From("users").RightJoin("contacts", "users.id", "=", "contacts.id"),
		`select * from "users" right join "contacts" on "users"."id" = "contacts"."id"`)
	eq(t, base().From("users").RightJoinWhere("contacts", "users.id", "=", "foo"),
		`select * from "users" right join "contacts" on "users"."id" = ?`, "foo")
	sqlErr(t, base().From("users").StraightJoinWhere("contacts", "users.id", "=", "foo"), "does not support straight joins")

	b := base().From("users").LeftJoin("contacts", "users.id", "=", "contacts.id")
	j := b.q.Joins[0]
	if j.Type() != "left" || j.Table() != "contacts" || j.Lateral() {
		t.Fatalf("join %q %v %v", j.Type(), j.Table(), j.Lateral())
	}
	l := pg().From("users").JoinLateral(pg().From("c"), "c").q.Joins[0]
	if !l.Lateral() {
		t.Fatal("lateral join not marked lateral")
	}
}

func TestOrWhereVariants(t *testing.T) {
	sqlErr(t, base().From("users").Where("id", 1).OrWhereBinary("name", "x"), "binary comparison")
	sqlErr(t, base().From("users").WhereNotBinary("name", "x").OrWhereNotBinary("name", "y"), "binary comparison")
	eq(t, pg().From("users").Where("id", 1).OrWhereLike("name", "x").OrWhereNotLike("name", "y"),
		`select * from "users" where "id" = ? or "name"::text ilike ? or "name"::text not ilike ?`, 1, "x", "y")
	eq(t, base().From("users").Where("id", 1).WhereInWith("id", []int{1, 2}, "or", true),
		`select * from "users" where "id" = ? or "id" not in (?, ?)`, 1, 1, 2)
	sqlErr(t, pg().From("users").OrWhereJSONOverlaps("o", []int{1}), "JSON overlaps")
	sqlErr(t, pg().From("users").WhereJSONDoesntOverlap("o", []int{1}), "JSON overlaps")
	sqlErr(t, pg().From("users").OrWhereJSONDoesntOverlap("o", []int{1}), "JSON overlaps")
	eq(t, pg().From("users").Where("id", 1).OrWhereFullText("body", "x"),
		`select * from "users" where "id" = ? or (to_tsvector('english', "body")) @@ plainto_tsquery('english', ?)`, 1, "x")
	freeze(t, "2024-03-05 10:00:00")
	eq(t, base().From("users").Where("id", 1).OrWhereTodayOrBefore("d").OrWhereAfterToday("d").OrWhereTodayOrAfter("d"),
		`select * from "users" where "id" = ? or date("d") <= ? or date("d") > ? or date("d") >= ?`, 1, "2024-03-05", "2024-03-05", "2024-03-05")
	n := base().From("users").Where("id", 1).ForNestedWhere()
	eq(t, n.Where("a", 2), `select * from "users" where "a" = ?`, 2)
}

func TestBaseGrammarDefaults(t *testing.T) {
	g := BaseGrammar{}
	newC := func() *Compiler { return NewCompiler(g, "") }
	failsWith := func(c *Compiler, want string) {
		t.Helper()
		if c.Err() == nil || !strings.Contains(c.Err().Error(), want) {
			t.Fatalf("err = %v, want %q", c.Err(), want)
		}
	}
	b := base().From("users")

	if v, ok := g.NoKeyUpdateLock().(bool); !ok || !v {
		t.Fatalf("NoKeyUpdateLock = %v", g.NoKeyUpdateLock())
	}
	eq(t, base().From("users").LockForNoKeyUpdate(), `select * from "users"`)
	if (PostgresGrammar{}).NoKeyUpdateLock() == true {
		t.Fatal("postgres should use a raw no key update lock")
	}

	if s := g.CompileExistsColumn("select 1"); s != "exists(select 1)" {
		t.Fatalf("CompileExistsColumn %q", s)
	}
	if s := g.CompileJSONValueCast("?"); s != "?" {
		t.Fatalf("CompileJSONValueCast %q", s)
	}
	if s := g.WrapJSONBooleanValue("true"); s != "true" {
		t.Fatalf("WrapJSONBooleanValue %q", s)
	}
	c := newC()
	g.WrapJSONBooleanSelector(c, "a->b")
	failsWith(c, "does not support JSON operations")

	c = newC()
	if c.Err() != nil {
		t.Fatal("fresh compiler has an error")
	}
	if s := g.CompileJoinLateral(c, nil, ""); s != "" {
		t.Fatalf("CompileJoinLateral %q", s)
	}
	failsWith(c, "does not support lateral joins")

	c = newC()
	g.CompileVectorDistanceExpression(c, "e")
	if !errors.Is(c.Err(), ErrVectorsUnsupported) {
		t.Fatalf("vector err = %v", c.Err())
	}

	c = newC()
	g.CompileUpdateFrom(c, b, nil)
	failsWith(c, "does not support the updateFrom method")
	c = newC()
	if g.PrepareBindingsForUpdateFrom(c, b, nil) != nil {
		t.Fatal("PrepareBindingsForUpdateFrom returned bindings")
	}
	failsWith(c, "does not support the updateFrom method")

	c = newC()
	g.CompileUpsert(c, b, nil, nil, nil)
	failsWith(c, "does not support upserts")
	c.Fail(errors.New("second"))
	failsWith(c, "upserts")

	c = newC()
	j := base().From("users as u").Join("contacts", "u.id", "=", "contacts.id").Where("u.id", 1)
	if s := g.CompileDelete(c, j); s != `delete "u" from "users" as "u" inner join "contacts" on "u"."id" = "contacts"."id" where "u"."id" = ?` {
		t.Fatalf("CompileDeleteWithJoins %q", s)
	}

	parts := CompileComponents(newC(), base().Select("a").From("t").Where("id", 1))
	if parts[1] != `select "a"` || parts[2] != `from "t"` || parts[5] != `where "id" = ?` || parts[0] != "" {
		t.Fatalf("CompileComponents %q", parts)
	}
}

func TestCloneWithoutEveryProperty(t *testing.T) {
	b := pg().Select("a").Distinct().From("t").Join("j", "t.id", "=", "j.id").Where("id", 1).
		GroupBy("a").Having("a", ">", 1).OrderBy("a").Limit(5).Offset(2).LockForUpdate().
		Union(pg().From("u")).Limit(3)
	c := b.CloneWithout("aggregate", "columns", "distinct", "from", "indexHint", "joins", "wheres", "groups",
		"havings", "orders", "limit", "groupLimit", "offset", "unions", "unionLimit", "unionOffset", "unionOrders", "lock")
	q := c.q
	if q.Columns != nil || q.Distinct || q.From != nil || q.Joins != nil || q.Wheres != nil || q.Groups != nil ||
		q.Havings != nil || q.Orders != nil || q.HasLimit || q.HasOffset || q.Unions != nil || q.HasUnionLimit || q.Lock.Set {
		t.Fatalf("CloneWithout left state: %+v", q)
	}
	if b.q.From == nil || b.q.Wheres == nil {
		t.Fatal("CloneWithout changed the original")
	}
	sqlErr(t, b.CloneWithout("bogus"), `unknown builder property "bogus"`)

	if n, ok := base().From("t").Limit(4).GetLimit(); !ok || n != 4 {
		t.Fatalf("GetLimit %d %v", n, ok)
	}
	if _, ok := base().From("t").GetLimit(); ok {
		t.Fatal("GetLimit set without limit")
	}
	if n, ok := base().From("t").Offset(6).GetOffset(); !ok || n != 6 {
		t.Fatalf("GetOffset %d %v", n, ok)
	}
	if _, ok := base().From("t").GetOffset(); ok {
		t.Fatal("GetOffset set without offset")
	}
}

type stringer string

func (s stringer) String() string { return string(s) }

func TestIntegerConversions(t *testing.T) {
	cases := []struct {
		in   any
		want int64
	}{
		{int8(1), 1}, {int16(2), 2}, {int32(3), 3}, {int64(4), 4}, {uint(5), 5}, {uint8(6), 6}, {uint16(7), 7},
		{uint32(8), 8}, {uint64(9), 9}, {float32(10.5), 10}, {11.9, 11}, {true, 1}, {false, 0}, {"12abc", 12},
		{[]byte("13"), 13}, {stringer("14x"), 14}, {"  -15", -15}, {".5e1", 5}, {"1e3", 1000}, {"2.9x", 2}, {"-1.5e2abc", -150}, {"7e", 7}, {"e5", 0}, {"+", 0}, {"abc", 0}, {struct{}{}, 0},
	}
	for _, tc := range cases {
		if got := toInt64(tc.in); got != tc.want {
			t.Errorf("toInt64(%#v) = %d, want %d", tc.in, got, tc.want)
		}
	}
	ids := []struct {
		in, want any
	}{
		{int64(1), int64(1)}, {2, int64(2)}, {int32(3), int64(3)}, {uint64(4), int64(4)}, {5.0, int64(5)},
		{[]byte("6"), int64(6)}, {" 7 ", int64(7)}, {"8.5", int64(8)}, {"abc", "abc"}, {nil, nil},
	}
	for _, tc := range ids {
		if got := numericID(tc.in); got != tc.want {
			t.Errorf("numericID(%#v) = %#v, want %#v", tc.in, got, tc.want)
		}
	}
	for v, want := range map[any]bool{nil: false, true: true, "": false, "0": false, "x": true, int64(0): false,
		1: true, int32(0): false, 0.5: true, 'r': true} {
		if truthy(v) != want {
			t.Errorf("truthy(%#v) != %v", v, want)
		}
	}
	if truthy([]byte("0")) || !truthy([]byte("1")) {
		t.Error("truthy([]byte)")
	}
}

func TestBaseProcessorListings(t *testing.T) {
	p := BaseProcessor{}
	types := p.ProcessTypes([]database.Record{rec("name", "mood", "schema", "public", "implicit", true, "type", "enum", "category", "e")})
	if types[0] != (TypeInfo{Name: "mood", Schema: "public", SchemaQualifiedName: "public.mood", Implicit: true, Type: "enum", Category: "e"}) {
		t.Fatalf("types %+v", types)
	}
	cols := p.ProcessColumns([]database.Record{rec("name", "id", "type_name", "int8", "type", "bigint", "collation", nil,
		"nullable", false, "default", "1", "auto_increment", int64(1), "comment", "pk")})
	cl := cols[0]
	if cl.Name != "id" || cl.TypeName != "int8" || cl.Type != "bigint" || cl.Collation != nil || cl.Nullable ||
		cl.Default == nil || *cl.Default != "1" || !cl.AutoIncrement || cl.Comment == nil || *cl.Comment != "pk" {
		t.Fatalf("columns %+v", cl)
	}
	idx := p.ProcessIndexes([]database.Record{rec("name", "pk", "columns", "a,b", "type", "btree", "unique", true, "primary", "1"),
		rec("name", "none", "columns", "")})
	if !reflect.DeepEqual(idx[0].Columns, []string{"a", "b"}) || !idx[0].Unique || !idx[0].Primary || len(idx[1].Columns) != 0 {
		t.Fatalf("indexes %+v", idx)
	}
	fks := p.ProcessForeignKeys([]database.Record{rec("name", "fk", "columns", "user_id", "foreign_schema", "public",
		"foreign_table", "users", "foreign_columns", "id", "on_update", "CASCADE", "on_delete", "NO ACTION")})
	if fk := fks[0]; fk.ForeignTable != "users" || fk.OnUpdate != "cascade" || fk.OnDelete != "no action" ||
		!reflect.DeepEqual(fk.ForeignColumns, []string{"id"}) {
		t.Fatalf("foreign keys %+v", fks)
	}
}

func TestRegisterGrammar(t *testing.T) {
	RegisterGrammar("coverage-test", BaseGrammar{}, nil)
	d, ok := GrammarFor("coverage-test")
	if !ok {
		t.Fatal("grammar not registered")
	}
	if _, isBase := d.Processor.(BaseProcessor); !isBase {
		t.Fatalf("processor %T", d.Processor)
	}
	if _, ok := GrammarFor("no-such-driver"); ok {
		t.Fatal("unknown driver found")
	}
}

func TestSliceAndEscapeHelpers(t *testing.T) {
	for _, v := range []any{[]any{1}, []string{"a"}, []int{1}, []int8{1}, []int16{1}, []int32{1}, []int64{1}, []uint{1},
		[]uint16{1}, []uint32{1}, []uint64{1}, []float32{1}, []float64{1}, []bool{true}} {
		if s, ok := toAnySlice(v); !ok || len(s) != 1 {
			t.Errorf("toAnySlice(%T) = %v %v", v, s, ok)
		}
	}
	if _, ok := toAnySlice(3); ok {
		t.Error("toAnySlice(int) is a slice")
	}
	got := appendFlat(nil, BindingList{1, []int{2, 3}, []byte("x")})
	if !reflect.DeepEqual(got, []any{1, 2, 3, []byte("x")}) {
		t.Fatalf("appendFlat %v", got)
	}

	if s, err := escapeString("it's", false, nil); err != nil || s != "'it''s'" {
		t.Fatalf("escape %q %v", s, err)
	}
	if _, err := escapeString("x", true, nil); err == nil {
		t.Error("binary escape without escaper succeeded")
	}
	if s, _ := escapeString("x", true, func(b []byte) string { return "B" + string(b) }); s != "Bx" {
		t.Errorf("binary escape %q", s)
	}
	if _, err := escapeString("a\x00b", false, nil); err == nil {
		t.Error("null byte escaped")
	}
	if _, err := escapeString("\xff", false, nil); err == nil {
		t.Error("invalid UTF-8 escaped")
	}
}

func TestLockAndCursorEdges(t *testing.T) {
	sqlErr(t, base().From("users").Lock(3), "lock must be a bool or a string")
	if b := base().From("users").LockForUpdate().Lock(nil); b.q.Lock.Set {
		t.Fatal("Lock(nil) kept the lock")
	}

	b := base().From("users").Lock(2)
	for _, err := range b.Cursor(bg) {
		if err == nil || !strings.Contains(err.Error(), "lock must be") {
			t.Fatalf("cursor err = %v", err)
		}
	}
	b = base().From("users")
	f := fake(b)
	f.selectFn = func(string, []any) []database.Record { return ids("id", 1, 2, 3) }
	b.AfterQuery(func(rs []database.Record) []database.Record {
		if rs[0].Value("id") == 2 {
			return []database.Record{}
		}
		return rs
	})
	var got []any
	for r, err := range b.Cursor(bg) {
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, r.Value("id"))
		if len(got) == 2 {
			break
		}
	}
	if !reflect.DeepEqual(got, []any{1, 3}) {
		t.Fatalf("cursor %v", got)
	}

	if (&RecordNotFoundError{Message: "nope"}).Error() != "nope" || (&RecordNotFoundError{}).Error() != ErrRecordNotFound.Error() {
		t.Error("RecordNotFoundError message")
	}
}
