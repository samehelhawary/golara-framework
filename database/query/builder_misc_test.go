package query

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/database"
)

// Source: DatabaseQueryBuilderTest::testWhereExpression
func TestWhereExpression(t *testing.T) {
	eqNoBind(t, base().Select("*").From("orders").Where(condExpr("1 = 1")), `select * from "orders" where 1 = 1`)
}

// Source: DatabaseQueryBuilderTest::testWhereRowValues, testWhereRowValuesArityMismatch,
// testWhereRowValuesInvalidOperator
func TestWhereRowValues(t *testing.T) {
	cols := []any{"last_update", "order_number"}
	eq(t, base().Select("*").From("orders").WhereRowValues(cols, "<", []any{1, 2}), `select * from "orders" where ("last_update", "order_number") < (?, ?)`)
	eq(t, base().Select("*").From("orders").Where("company_id", 1).OrWhereRowValues(cols, "<", []any{1, 2}),
		`select * from "orders" where "company_id" = ? or ("last_update", "order_number") < (?, ?)`)
	eq(t, base().Select("*").From("orders").WhereRowValues(cols, "<", []any{1, Raw("2")}), `select * from "orders" where ("last_update", "order_number") < (?, 2)`, 1)
	sqlErr(t, base().Select("*").From("orders").WhereRowValues([]any{"last_update"}, "<", []any{1, 2}), "the number of columns must match the number of values")
	sqlErr(t, base().Select("*").From("orders").WhereRowValues(cols, "< (1, 2) or 1=1 or (1, 2) <", []any{1, 2}), "invalid operator passed to whereRowValues method")
}

// Source: DatabaseQueryBuilderTest::testWhereJsonContainsPostgres, testWhereJsonDoesntContainPostgres
func TestWhereJSONContainsPostgres(t *testing.T) {
	eq(t, pg().Select("*").From("users").WhereJSONContains("options", []string{"en"}), `select * from "users" where ("options")::jsonb @> ?`, `["en"]`)
	eq(t, pg().Select("*").From("users").WhereJSONContains("users.options->languages", []string{"en"}), `select * from "users" where ("users"."options"->'languages')::jsonb @> ?`, `["en"]`)
	eq(t, pg().Select("*").From("users").Where("id", "=", 1).OrWhereJSONContains("options->languages", Raw(`'["en"]'`)),
		`select * from "users" where "id" = ? or ("options"->'languages')::jsonb @> '["en"]'`, 1)
	eq(t, pg().Select("*").From("users").WhereJSONDoesntContain("options->languages", []string{"en"}), `select * from "users" where not ("options"->'languages')::jsonb @> ?`, `["en"]`)
	eq(t, pg().Select("*").From("users").Where("id", "=", 1).OrWhereJSONDoesntContain("options->languages", Raw(`'["en"]'`)),
		`select * from "users" where "id" = ? or not ("options"->'languages')::jsonb @> '["en"]'`, 1)
}

// Source: DatabaseQueryBuilderTest::testWhereJsonContainsKeyPostgres, testWhereJsonDoesntContainKeyPostgres
func TestWhereJSONContainsKeyPostgres(t *testing.T) {
	u := func() *Builder { return pg().Select("*").From("users") }
	eq(t, u().WhereJSONContainsKey("users.options->languages"), `select * from "users" where coalesce(("users"."options")::jsonb ?? 'languages', false)`)
	eq(t, u().WhereJSONContainsKey("options->language->primary"), `select * from "users" where coalesce(("options"->'language')::jsonb ?? 'primary', false)`)
	eq(t, u().Where("id", "=", 1).OrWhereJSONContainsKey("options->languages"), `select * from "users" where "id" = ? or coalesce(("options")::jsonb ?? 'languages', false)`)
	eq(t, u().WhereJSONContainsKey("options->languages[0][1]"),
		`select * from "users" where case when jsonb_typeof(("options"->'languages'->0)::jsonb) = 'array' then jsonb_array_length(("options"->'languages'->0)::jsonb) >= 2 else false end`)
	eq(t, u().WhereJSONContainsKey("options->languages[-1]"),
		`select * from "users" where case when jsonb_typeof(("options"->'languages')::jsonb) = 'array' then jsonb_array_length(("options"->'languages')::jsonb) >= 1 else false end`)
	eq(t, u().WhereJSONDoesntContainKey("options->languages"), `select * from "users" where not coalesce(("options")::jsonb ?? 'languages', false)`)
	eq(t, u().Where("id", "=", 1).OrWhereJSONDoesntContainKey("options->languages"), `select * from "users" where "id" = ? or not coalesce(("options")::jsonb ?? 'languages', false)`)
	eq(t, u().WhereJSONDoesntContainKey("options->languages[0][1]"),
		`select * from "users" where not case when jsonb_typeof(("options"->'languages'->0)::jsonb) = 'array' then jsonb_array_length(("options"->'languages'->0)::jsonb) >= 2 else false end`)
	eq(t, u().WhereJSONDoesntContainKey("options->languages[-1]"),
		`select * from "users" where not case when jsonb_typeof(("options"->'languages')::jsonb) = 'array' then jsonb_array_length(("options"->'languages')::jsonb) >= 1 else false end`)
}

// Source: DatabaseQueryBuilderTest::testWhereJsonLengthPostgres
func TestWhereJSONLengthPostgres(t *testing.T) {
	eq(t, pg().Select("*").From("users").WhereJSONLength("options", 0), `select * from "users" where jsonb_array_length(("options")::jsonb) = ?`, int64(0))
	eq(t, pg().Select("*").From("users").WhereJSONLength("users.options->languages", ">", 0), `select * from "users" where jsonb_array_length(("users"."options"->'languages')::jsonb) > ?`, int64(0))
	eq(t, pg().Select("*").From("users").Where("id", "=", 1).OrWhereJSONLength("options->languages", Raw("0")),
		`select * from "users" where "id" = ? or jsonb_array_length(("options"->'languages')::jsonb) = 0`, 1)
	eq(t, pg().Select("*").From("users").Where("id", "=", 1).OrWhereJSONLength("options->languages", ">", Raw("0")),
		`select * from "users" where "id" = ? or jsonb_array_length(("options"->'languages')::jsonb) > 0`, 1)
}

// Source: DatabaseQueryBuilderTest::testFrom, testFromSubWithoutAlias
func TestFromSubquery(t *testing.T) {
	eq(t, base().From(base().From("users"), "u"), `select * from (select * from "users") as "u"`)
	eq(t, base().SelectRaw("1").From(func(q *Builder) { q.SelectRaw("1 as a") }), `select 1 from (select 1 as a) as ""`)
}

// Source: DatabaseQueryBuilderTest::testFromSub, testFromSubWithPrefix, testFromSubWithoutBindings
func TestFromSub(t *testing.T) {
	sub := func(q *Builder) {
		q.Select(Raw("max(last_seen_at) as last_seen_at")).From("user_sessions").Where("foo", "=", "1")
	}
	eq(t, base().FromSub(sub, "sessions").Where("bar", "<", "10"),
		`select * from (select max(last_seen_at) as last_seen_at from "user_sessions" where "foo" = ?) as "sessions" where "bar" < ?`, "1", "10")
	eq(t, base("prefix_").FromSub(sub, "sessions").Where("bar", "<", "10"),
		`select * from (select max(last_seen_at) as last_seen_at from "prefix_user_sessions" where "foo" = ?) as "prefix_sessions" where "bar" < ?`, "1", "10")
	eq(t, base().FromSub(func(q *Builder) { q.Select(Raw("max(last_seen_at) as last_seen_at")).From("user_sessions") }, "sessions"),
		`select * from (select max(last_seen_at) as last_seen_at from "user_sessions") as "sessions"`)
	if base().FromSub([]string{"invalid"}, "sessions").Err() == nil {
		t.Fatal("invalid subquery accepted")
	}
}

// Source: DatabaseQueryBuilderTest::testFromRaw, testFromRawWithWhereOnTheMainQuery
func TestFromRaw(t *testing.T) {
	eq(t, base().FromRaw(`(select max(last_seen_at) as last_seen_at from "user_sessions") as "sessions"`),
		`select * from (select max(last_seen_at) as last_seen_at from "user_sessions") as "sessions"`)
	eq(t, base().FromRaw(`(select max(last_seen_at) as last_seen_at from "sessions") as "last_seen_at"`).Where("last_seen_at", ">", "1520652582"),
		`select * from (select max(last_seen_at) as last_seen_at from "sessions") as "last_seen_at" where "last_seen_at" > ?`, "1520652582")
}

// Source: DatabaseQueryBuilderTest::testFromQuestionMarkOperatorOnPostgres,
// testWhereColumnQuestionMarkOperatorOnPostgres, testJoinQuestionMarkOperatorOnPostgres
func TestQuestionMarkOperatorsOnPostgres(t *testing.T) {
	for _, op := range []string{"?", "?|", "?&"} {
		esc := "?" + op
		eq(t, pg().Select("*").From("users").Where("roles", op, "superuser"), `select * from "users" where "roles" `+esc+` ?`)
		eq(t, pg().Select("*").From("users").WhereColumn("foo", op, "_foo"), `select * from "users" where "foo" `+esc+` "_foo"`)
	}
	eq(t, pg().Select([]any{"countries.*", Raw(`count(users.*) as "users"`)}).From("countries").Join("users", "users.country_codes", "?", "countries.code"),
		`select "countries".*, count(users.*) as "users" from "countries" inner join "users" on "users"."country_codes" ?? "countries"."code"`)
}

// Source: DatabaseQueryBuilderTest::testClone, testCloneWithout, testCloneWithoutBindings
func TestClone(t *testing.T) {
	b := base().Select("*").From("users")
	c := b.Clone().Where("email", "foo")
	eq(t, b, `select * from "users"`)
	eq(t, c, `select * from "users" where "email" = ?`)

	b = base().Select("*").From("users").Where("email", "foo").OrderBy("email")
	eq(t, b.CloneWithout("orders"), `select * from "users" where "email" = ?`)
	eq(t, b, `select * from "users" where "email" = ? order by "email" asc`)

	c = b.CloneWithout("wheres").CloneWithoutBindings(BindingWhere)
	eq(t, b, `select * from "users" where "email" = ? order by "email" asc`, "foo")
	eqNoBind(t, c, `select * from "users" order by "email" asc`)
}

// Source: DatabaseQueryBuilderTest::testWhereVectorSimilarToOnPostgres, testWhereVectorDistanceLessThanOnPostgres
func TestWhereVectorOnPostgres(t *testing.T) {
	eq(t, pg().Select("*").From("documents").WhereVectorSimilarTo("embedding", []float64{1, 2, 3}, 0.4, true).Limit(10),
		`select * from "documents" where ("embedding" <=> ?) <= ? order by ("embedding" <=> ?) asc limit 10`, "[1,2,3]", 0.6, "[1,2,3]")
	eq(t, pg().Select("*").From("documents").WhereVectorDistanceLessThan("embedding", []float64{1, 2, 3}, 0.5),
		`select * from "documents" where ("embedding" <=> ?) <= ?`, "[1,2,3]", 0.5)
}

// Source: DatabaseQueryBuilderTest::testToRawSql
func TestToRawSQL(t *testing.T) {
	got, err := base().Select("*").From("users").Where("email", "foo").ToRawSQL()
	if err != nil || got != `select * from "users" where "email" = 'foo'` {
		t.Fatalf("ToRawSQL = %s %v", got, err)
	}
}

// pages returns a selectFn that serves the given pages in order.
func pages(f *fakeConn, ps ...[]database.Record) {
	f.selectFn = func(string, []any) []database.Record {
		if len(ps) == 0 {
			return nil
		}
		p := ps[0]
		ps = ps[1:]
		return p
	}
}

func ids(col string, vs ...any) []database.Record {
	out := make([]database.Record, len(vs))
	for i, v := range vs {
		out[i] = rec(col, v)
	}
	return out
}

func sqls(f *fakeConn) []string {
	out := make([]string, len(f.calls))
	for i, c := range f.calls {
		out[i] = c.sql
	}
	return out
}

// Source: DatabaseQueryBuilderTest::testChunkWithLastChunkComplete, testChunkWithLastChunkPartial,
// testChunkCanBeStoppedByReturningFalse, testChunkWithCountZero
func TestChunk(t *testing.T) {
	run := func(count int, stop bool, ps ...[]database.Record) ([]int, *fakeConn, bool) {
		b := base().From("users").OrderBy("foobar")
		f := fake(b)
		pages(f, ps...)
		var seen []int
		done, err := b.Chunk(bg, count, func(r []database.Record, page int) error {
			seen = append(seen, len(r))
			if stop {
				return ErrStop
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return seen, f, done
	}
	seen, f, done := run(2, false, ids("id", 1, 2), ids("id", 3, 4), nil)
	if !reflect.DeepEqual(seen, []int{2, 2}) || !done {
		t.Fatalf("seen %v done %v", seen, done)
	}
	want := []string{
		`select * from "users" order by "foobar" asc limit 2 offset 0`,
		`select * from "users" order by "foobar" asc limit 2 offset 2`,
		`select * from "users" order by "foobar" asc limit 2 offset 4`,
	}
	if got := sqls(f); !reflect.DeepEqual(got, want) {
		t.Fatalf("queries %v", got)
	}
	if seen, f, _ = run(2, false, ids("id", 1, 2), ids("id", 3)); !reflect.DeepEqual(seen, []int{2, 1}) || len(f.calls) != 2 {
		t.Fatalf("seen %v calls %d", seen, len(f.calls))
	}
	if seen, f, done = run(2, true, ids("id", 1, 2), ids("id", 3)); !reflect.DeepEqual(seen, []int{2}) || len(f.calls) != 1 || done {
		t.Fatalf("seen %v calls %d done %v", seen, len(f.calls), done)
	}
	if seen, f, _ = run(0, false); len(seen) != 0 || len(f.calls) != 0 {
		t.Fatalf("count 0 ran queries")
	}

	if _, err := base().From("users").Chunk(bg, 2, func([]database.Record, int) error { return nil }); !errors.Is(err, ErrOrderRequired) {
		t.Fatalf("err = %v", err)
	}
}

// Source: DatabaseQueryBuilderTest::testChunkByIdOnArrays, testChunkPaginatesUsingIdWithLastChunkComplete,
// testChunkPaginatesUsingIdWithLastChunkPartial, testChunkPaginatesUsingIdWithCountZero,
// testChunkPaginatesUsingIdWithAlias, testChunkPaginatesUsingIdDesc
func TestChunkByID(t *testing.T) {
	b := base().From("users")
	f := fake(b)
	pages(f, ids("someIdField", 1, 2), ids("someIdField", 10, 11), nil)
	var seen int
	if _, err := b.ChunkByID(bg, 2, func(r []database.Record, _ int) error { seen++; return nil }, "someIdField", ""); err != nil {
		t.Fatal(err)
	}
	if seen != 2 {
		t.Fatalf("seen %d", seen)
	}
	want := []string{
		`select * from "users" where "someIdField" is not null order by "someIdField" asc limit 2`,
		`select * from "users" where "someIdField" > ? order by "someIdField" asc limit 2`,
		`select * from "users" where "someIdField" > ? order by "someIdField" asc limit 2`,
	}
	if got := sqls(f); !reflect.DeepEqual(got, want) {
		t.Fatalf("queries %v", got)
	}
	if !reflect.DeepEqual(f.calls[1].bindings, []any{2}) || !reflect.DeepEqual(f.calls[2].bindings, []any{11}) {
		t.Fatalf("bindings %v %v", f.calls[1].bindings, f.calls[2].bindings)
	}

	b = base().From("users")
	f = fake(b)
	pages(f, ids("someIdField", 1, 2), ids("someIdField", 10))
	if _, err := b.ChunkByID(bg, 2, func([]database.Record, int) error { return nil }, "someIdField", ""); err != nil || len(f.calls) != 2 {
		t.Fatalf("calls %d err %v", len(f.calls), err)
	}

	b = base().From("users")
	if _, err := b.ChunkByID(bg, 0, func([]database.Record, int) error { t.Fatal("called"); return nil }, "someIdField", ""); err != nil || len(fake(b).calls) != 0 {
		t.Fatalf("count 0 ran queries: %v", err)
	}

	b = base().From("table")
	f = fake(b)
	pages(f, ids("table_id", 1, 10), nil)
	if _, err := b.ChunkByID(bg, 2, func([]database.Record, int) error { return nil }, "table.id", "table_id"); err != nil {
		t.Fatal(err)
	}
	eqCall(t, f.last(t), `select * from "table" where "table"."id" > ? order by "table"."id" asc limit 2`, 10)

	b = base().From("users")
	f = fake(b)
	pages(f, ids("someIdField", 10, 1), nil)
	if _, err := b.ChunkByIDDesc(bg, 2, func([]database.Record, int) error { return nil }, "someIdField", ""); err != nil {
		t.Fatal(err)
	}
	eqCall(t, f.last(t), `select * from "users" where "someIdField" < ? order by "someIdField" desc limit 2`, 1)

	b = base().From("users")
	pages(fake(b), ids("other", 1, 2))
	if _, err := b.ChunkByID(bg, 2, func([]database.Record, int) error { return nil }, "id", ""); err == nil || !strings.Contains(err.Error(), "is not present") {
		t.Fatalf("err = %v", err)
	}
}

func TestEachAndLazy(t *testing.T) {
	b := base().From("users").OrderBy("id")
	pages(fake(b), ids("id", 1, 2), ids("id", 3))
	var got []any
	if _, err := b.Each(bg, func(r database.Record, _ int) error { got = append(got, r.Value("id")); return nil }, 2); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, []any{1, 2, 3}) {
		t.Fatalf("Each %v", got)
	}

	b = base().From("users").OrderBy("id")
	pages(fake(b), ids("id", 1, 2), ids("id", 3))
	got = nil
	for r, err := range b.Lazy(bg, 2) {
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, r.Value("id"))
	}
	if !reflect.DeepEqual(got, []any{1, 2, 3}) {
		t.Fatalf("Lazy %v", got)
	}

	b = base().From("users")
	f := fake(b)
	pages(f, ids("id", 1, 2), ids("id", 3))
	got = nil
	for r, err := range b.LazyByID(bg, 2, "", "") {
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, r.Value("id"))
	}
	if !reflect.DeepEqual(got, []any{1, 2, 3}) {
		t.Fatalf("LazyByID %v", got)
	}

	b = base().From("users")
	pages(fake(b), ids("id", 1, 2, 3))
	got = nil
	for r, err := range b.Cursor(bg) {
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, r.Value("id"))
		if len(got) == 2 {
			break
		}
	}
	if !reflect.DeepEqual(got, []any{1, 2}) {
		t.Fatalf("Cursor %v", got)
	}
}

type user struct {
	ID   int64
	Name string
}

func (u *user) ScanRecord(r database.Record) error {
	id, ok := r.Value("id").(int64)
	if !ok {
		return fmt.Errorf("id is %T", r.Value("id"))
	}
	u.ID, u.Name = id, fmt.Sprint(r.Value("name"))
	return nil
}

func TestScan(t *testing.T) {
	b := base().From("users")
	returns(b, rec("id", int64(1), "name", "a"), rec("id", int64(2), "name", "b"))
	us, err := Scan[user](bg, b)
	if err != nil || !reflect.DeepEqual(us, []user{{1, "a"}, {2, "b"}}) {
		t.Fatalf("Scan = %v %v", us, err)
	}

	b = base().From("users")
	returns(b, rec("id", int64(1), "name", "a"))
	u, ok, err := ScanOne[user](bg, b)
	if err != nil || !ok || u.ID != 1 {
		t.Fatalf("ScanOne = %v %v %v", u, ok, err)
	}
	if _, ok, err := ScanOne[user](bg, base().From("users")); ok || err != nil {
		t.Fatalf("ScanOne empty = %v %v", ok, err)
	}

	b = base().From("users")
	returns(b, rec("id", "x"))
	if _, err := Scan[user](bg, b); err == nil {
		t.Fatal("scan error lost")
	}

	b = base().From("users")
	returns(b, rec("id", int64(5)))
	names, err := ScanWith(bg, b, func(r database.Record) (int64, error) { return r.Value("id").(int64) * 2, nil })
	if err != nil || !reflect.DeepEqual(names, []int64{10}) {
		t.Fatalf("ScanWith = %v %v", names, err)
	}

	b = base().From("users")
	returns(b, rec("id", int64(5)), rec("id", int64(6)))
	var n int64
	for v, err := range ScanCursor(bg, b, func(r database.Record) (int64, error) { return r.Value("id").(int64), nil }) {
		if err != nil {
			t.Fatal(err)
		}
		n += v
	}
	if n != 11 {
		t.Fatalf("ScanCursor sum %d", n)
	}
}

// Source: DatabaseQueryBuilderTest::testMergeWheresCanMergeWheresAndBindings
func TestMergeWheres(t *testing.T) {
	src := base().Where("a", 1)
	b := base().From("users").Where("b", 2).MergeWheres(src.Clauses().Wheres, src.BindingsOf(BindingWhere))
	eq(t, b, `select * from "users" where "b" = ? and "a" = ?`, 2, 1)
}
