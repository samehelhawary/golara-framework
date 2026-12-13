package dbrule

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
	"github.com/samehelhawary/golara-framework/validation"
)

// testDB opens an in-memory SQLite database with the source tests' users
// and table tables, and returns a manager whose default connection it is.
func testDB(t *testing.T) (*database.Manager, *database.Connection) {
	t.Helper()
	cfg, err := database.ParseConnectionConfig("sqlite", map[string]any{"driver": "sqlite", "database": ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	m := database.NewManager(database.Config{Default: "sqlite", Connections: map[string]database.ConnectionConfig{"sqlite": cfg}})
	t.Cleanup(func() { _ = m.Close() })
	conn, err := m.Connection()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, s := range []string{
		`create table users (id integer, type varchar not null, deleted_at datetime, meta text)`,
		`create table "table" (id_column integer, type varchar not null, active boolean default 1)`,
		`create table extra (type varchar, foo varchar, bar varchar, baz varchar, "not" varchar, closure integer)`,
	} {
		if err := conn.Statement(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	return m, conn
}

func insert(t *testing.T, conn *database.Connection, table string, rows ...map[string]any) {
	t.Helper()
	if err := query.Table(conn, table).Insert(context.Background(), rows...); err != nil {
		t.Fatal(err)
	}
}

func users(t *testing.T, conn *database.Connection, types ...string) {
	t.Helper()
	for i, ty := range types {
		insert(t, conn, "users", map[string]any{"id": i + 1, "type": ty})
	}
}

// passes validates data against rules with a verifier over m.
func passes(t *testing.T, m *database.Manager, rules validation.Rules, data map[string]any) bool {
	t.Helper()
	set, err := rules.Compile()
	if err != nil {
		t.Fatal(err)
	}
	r := set.Validate(validation.WithPresenceVerifier(context.Background(), NewVerifier(m)), data)
	if err := r.RuleError(); err != nil {
		t.Fatalf("rule error: %v", err)
	}
	return r.Passes()
}

// Source: ValidationExistsRuleTest::testItCorrectlyFormatsAStringVersionOfTheRule
func TestExistsString(t *testing.T) {
	cases := map[string]*ExistsRule{
		`exists:table,NULL,foo,"bar"`:         Exists("table").Where("foo", "bar"),
		`exists:table,column,foo,"bar"`:       Exists("table", "column").Where("foo", "bar"),
		`exists:mysql.users,column,foo,"bar"`: Exists("mysql.users", "column").Where("foo", "bar"),
		`exists:table,NULL`:                   Exists("table").WhereIn("x", 1, 2),
	}
	for want, r := range cases {
		if got := r.String(); got != want {
			t.Errorf("String() = %q, want %q", got, want)
		}
	}
}

// Source: ValidationExistsRuleTest::testItIgnoresSoftDeletes, testItOnlyTrashedSoftDeletes
func TestExistsTrashed(t *testing.T) {
	for want, r := range map[string]*ExistsRule{
		`exists:table,NULL,deleted_at,"NULL"`:         Exists("table").WithoutTrashed(),
		`exists:table,NULL,softdeleted_at,"NULL"`:     Exists("table").WithoutTrashed("softdeleted_at"),
		`exists:table,NULL,deleted_at,"NOT_NULL"`:     Exists("table").OnlyTrashed(),
		`exists:table,NULL,softdeleted_at,"NOT_NULL"`: Exists("table").OnlyTrashed("softdeleted_at"),
	} {
		if got := r.String(); got != want {
			t.Errorf("String() = %q, want %q", got, want)
		}
	}
}

// Source: ValidationExistsRuleTest::testItChoosesValidRecordsUsingWhereInRule,
// testItChoosesValidRecordsUsingWhereNotInRule,
// testItChoosesValidRecordsUsingConditionalModifiers,
// testItChoosesValidRecordsUsingWhereNotInAndWhereNotInRulesTogether
func TestExistsWhereIn(t *testing.T) {
	m, conn := testDB(t)
	users(t, conn, "foo", "bar", "baz", "other", "baz")
	cases := []struct {
		name string
		rule *ExistsRule
		ok   []any
		bad  []any
	}{
		{"in", Exists("users", "id").WhereIn("type", "foo", "bar"), []any{1, 2, []any{1, 2}}, []any{3, 4, []any{3, 4}}},
		{"in slice", Exists("users", "id").Where("type", []string{"foo", "bar"}), []any{1, 2}, []any{3}},
		{"not in", Exists("users", "id").WhereNotIn("type", "foo", "bar"), []any{3, 4, []any{3, 4}}, []any{1, 2, []any{1, 2}}},
		{"not in slice", Exists("users", "id").WhereNot("type", []any{"foo", "bar"}), []any{3}, []any{1}},
		{"conditional", Exists("users", "id").
			When(true, func(r *ExistsRule) { r.WhereNotIn("type", "foo", "bar") }).
			Unless(true, func(r *ExistsRule) { r.WhereNotIn("type", "baz", "other") }),
			[]any{3, 4, []any{3, 4}}, []any{1, 2, []any{1, 2}}},
		{"in and not in", Exists("users", "id").WhereIn("type", "foo", "bar", "baz").WhereNotIn("type", "foo", "bar"),
			[]any{3, 5, []any{3, 5}}, []any{1, 2, 4, []any{1, 2, 4}}},
	}
	for _, c := range cases {
		for _, id := range c.ok {
			if !passes(t, m, validation.Rules{"id": c.rule}, map[string]any{"id": id}) {
				t.Errorf("%s: %v should pass", c.name, id)
			}
		}
		for _, id := range c.bad {
			if passes(t, m, validation.Rules{"id": c.rule}, map[string]any{"id": id}) {
				t.Errorf("%s: %v should fail", c.name, id)
			}
		}
	}
}

// Source: ValidationExistsRuleTest::testItChoosesValidRecordsUsingWhereNotRule,
// testItAppliesEveryWhereNotOnTheSameColumn,
// testStringRuleAppliesEveryConditionOnTheSameColumn
func TestExistsWhereNot(t *testing.T) {
	m, conn := testDB(t)
	users(t, conn, "foo", "bar", "baz", "other", "baz")
	if passes(t, m, validation.Rules{"id": Exists("users", "id").WhereNot("type", "baz")}, map[string]any{"id": 3}) ||
		!passes(t, m, validation.Rules{"id": Exists("users", "id").WhereNot("type", "baz")}, map[string]any{"id": 4}) {
		t.Error("whereNot")
	}
	both := Exists("users", "id").WhereNot("type", "foo").WhereNot("type", "bar")
	str := "exists:users,id,type,!foo,type,!bar"
	for id, want := range map[int]bool{1: false, 2: false, 3: true} {
		if got := passes(t, m, validation.Rules{"id": both}, map[string]any{"id": id}); got != want {
			t.Errorf("object %d = %v", id, got)
		}
		if got := passes(t, m, validation.Rules{"id": str}, map[string]any{"id": id}); got != want {
			t.Errorf("string %d = %v", id, got)
		}
	}
}

type stringer string

func (s stringer) String() string { return string(s) }

// Source: ValidationExistsRuleTest::testWhereComparesValuesLiterally
func TestExistsWhereComparesLiterally(t *testing.T) {
	m, conn := testDB(t)
	users(t, conn, "foo", "NOT_NULL")
	breakout := `x\",id,NOT_NULL,type,"`
	cases := []struct {
		name string
		rule *ExistsRule
		id   int
		want bool
	}{
		{"NOT_NULL is not is not null", Exists("users", "id").Where("type", "NOT_NULL"), 1, false},
		{"NOT_NULL matches itself", Exists("users", "id").Where("type", "NOT_NULL"), 2, true},
		{"leading ! is not not equal", Exists("users", "id").Where("type", "!bar"), 1, false},
		{"Stringer NOT_NULL", Exists("users", "id").Where("type", stringer("NOT_NULL")), 1, false},
		{"backslash cannot override another where", Exists("users", "id").Where("id", 2).Where("type", breakout+"!"), 1, false},
		{"whereNot backslash cannot add wheres", Exists("users", "id").WhereNot("type", breakout+"foo"), 2, true},
	}
	for _, c := range cases {
		if got := passes(t, m, validation.Rules{"id": c.rule}, map[string]any{"id": c.id}); got != c.want {
			t.Errorf("%s = %v", c.name, got)
		}
	}
}

// Source: ValidationExistsRuleTest::testItIsAPartOfListRules
func TestExistsInList(t *testing.T) {
	m, conn := testDB(t)
	users(t, conn, "foo", "bar", "baz")
	for _, id := range []int{1, 2} {
		if !passes(t, m, validation.Rules{"id": []any{"required", Exists("users", "id")}}, map[string]any{"id": id}) {
			t.Errorf("%d should pass", id)
		}
	}
	// The failure is named "exists" and carries the rule's arguments.
	set := validation.Rules{"id": Exists("users", "id").Where("type", "foo")}.MustCompile()
	r := set.Validate(validation.WithPresenceVerifier(context.Background(), NewVerifier(m)), map[string]any{"id": 3})
	f := r.FailuresFor("id")
	if len(f) != 1 || f[0].Rule != "exists" || !reflect.DeepEqual(f[0].Args, []string{"users", "id", "type", "foo"}) {
		t.Errorf("failure = %#v", f)
	}
	if msg := r.Bag().First("id"); msg != "The selected id is invalid." {
		t.Errorf("message = %q", msg)
	}
}

// Source: ValidationUniqueRuleTest::testItCorrectlyFormatsAStringVersionOfTheRule,
// testItIgnoresSoftDeletes, testItOnlyTrashedSoftDeletes,
// testItHandlesNullPrimaryKeyInIgnoreModel (as Ignore(nil)),
// testItHandlesWhereWithSpecialValues
func TestUniqueString(t *testing.T) {
	cases := []struct {
		rule *UniqueRule
		want string
	}{
		{Unique("table").Where("foo", "bar"), `unique:table,NULL,NULL,id,foo,"bar"`},
		{Unique("table", "column").Ignore("Taylor, Otwell", "id_column").Where("foo", "bar"), `unique:table,column,"Taylor, Otwell",id_column,foo,"bar"`},
		{Unique("table", "column").Where("foo", "bar").
			When(true, func(r *UniqueRule) { r.Ignore("Taylor, Otwell", "id_column") }).
			Unless(true, func(r *UniqueRule) { r.Ignore("Chris", "id_column") }),
			`unique:table,column,"Taylor, Otwell",id_column,foo,"bar"`},
		{Unique("table", "column").Ignore(`Taylor, Otwell"'..-"`, "id_column").Where("foo", "bar"), `unique:table,column,"Taylor, Otwell\"\'..-\"",id_column,foo,"bar"`},
		{Unique("table", "column").Ignore(nil, "id_column").Where("foo", "bar"), `unique:table,column,NULL,id_column,foo,"bar"`},
		{Unique("table", "column").Ignore(1, "id_column").Where("foo", "bar"), `unique:table,column,"1",id_column,foo,"bar"`},
		{Unique("table").Where("foo", `"bar"`), `unique:table,NULL,NULL,id,foo,"""bar"""`},
		{Unique("mysql.table", "column").Where("foo", "bar"), `unique:mysql.table,column,NULL,id,foo,"bar"`},
		{Unique("table").WithoutTrashed(), `unique:table,NULL,NULL,id,deleted_at,"NULL"`},
		{Unique("table").WithoutTrashed("softdeleted_at"), `unique:table,NULL,NULL,id,softdeleted_at,"NULL"`},
		{Unique("table").OnlyTrashed(), `unique:table,NULL,NULL,id,deleted_at,"NOT_NULL"`},
		{Unique("table").OnlyTrashed("softdeleted_at"), `unique:table,NULL,NULL,id,softdeleted_at,"NOT_NULL"`},
		{Unique("table", "column").Where("foo", nil), `unique:table,column,NULL,id,foo,"NULL"`},
		{Unique("table", "column").WhereNot("foo", "bar"), `unique:table,column,NULL,id,foo,"!bar"`},
		{Unique("table", "column").WhereNull("foo"), `unique:table,column,NULL,id,foo,"NULL"`},
		{Unique("table", "column").WhereNotNull("foo"), `unique:table,column,NULL,id,foo,"NOT_NULL"`},
		{Unique("table", "column").Where("foo", 0), `unique:table,column,NULL,id,foo,"0"`},
		{Unique("table", "column").Where("foo", 0.13), `unique:table,column,NULL,id,foo,"0.13"`},
		{Unique("table", "column").Where("foo", true), `unique:table,column,NULL,id,foo,"1"`},
		{Unique("table", "column").Where("foo", false), `unique:table,column,NULL,id,foo,"0"`},
		{Unique("table", "column").WhereNot("foo", true), `unique:table,column,NULL,id,foo,"!1"`},
		{Unique("table", "column").WhereNot("foo", false), `unique:table,column,NULL,id,foo,"!0"`},
		{Unique("table", "column").Ignore(0), `unique:table,column,NULL,id`},
		{Unique("table", "column").Ignore("0"), `unique:table,column,NULL,id`},
	}
	for _, c := range cases {
		if got := c.rule.String(); got != c.want {
			t.Errorf("String() = %q, want %q", got, c.want)
		}
	}
	// The ignored id survives the round trip through the rule string.
	args := ruleArgs(Unique("table", "column").Ignore(`Taylor, Otwell"'..-"`, "id_column").Where("foo", "bar").String())
	v := validation.NewValue(context.Background(), "x", nil, false, nil)
	if got := kit.UniqueID(v, args[2]); got != `Taylor, Otwell"'..-"` || args[3] != "id_column" {
		t.Errorf("round trip = %#v %q", got, args)
	}
}

// Source: ValidationUniqueRuleTest::testItValidatesUniqueRuleWithBooleanWhere,
// testItComparesWhereValuesLiterally,
// testItValidatesUniqueRuleWithWhereInAndWhereNotIn
func TestUniqueValidates(t *testing.T) {
	m, conn := testDB(t)
	insert(t, conn, "table",
		map[string]any{"id_column": 1, "type": "admin", "active": false},
		map[string]any{"id_column": 2, "type": "admin", "active": true})
	check := func(name string, rule any, id int, want bool) {
		t.Helper()
		if got := passes(t, m, validation.Rules{"id_column": rule}, map[string]any{"id_column": id}); got != want {
			t.Errorf("%s(%d) = %v", name, id, got)
		}
	}
	check("where false", Unique("table", "id_column").Where("active", false), 1, false)
	check("where false", Unique("table", "id_column").Where("active", false), 2, true)
	check("whereNot false", Unique("table", "id_column").WhereNot("active", false), 1, true)
	check("whereNot false", Unique("table", "id_column").WhereNot("active", false), 2, false)
	check("literal !", Unique("table", "id_column").Where("type", "!user"), 1, true)

	insert(t, conn, "table",
		map[string]any{"id_column": 3, "type": "editor"},
		map[string]any{"id_column": 4, "type": "user"})
	_, _ = query.Table(conn, "table").Where("id_column", 2).Update(context.Background(), map[string]any{"type": "moderator"})
	in := Unique("table", "id_column").WhereIn("type", "admin", "moderator", "editor").WhereNotIn("type", "editor")
	for id, want := range map[int]bool{1: false, 2: false, 3: true, 4: true, 5: true} {
		check("in/not in", in, id, want)
	}

	// Ignore excludes the record being updated.
	check("ignore", Unique("table", "id_column").Ignore(1, "id_column"), 1, true)
	check("ignore other", Unique("table", "id_column").Ignore(2, "id_column"), 1, false)
	check("string ignore", "unique:table,id_column,1,id_column", 1, true)
}

func TestUsingCallbackAndFailures(t *testing.T) {
	m, conn := testDB(t)
	users(t, conn, "foo", "bar")
	r := Exists("users", "id").Using(func(q *query.Builder) { q.Where("type", "bar") })
	if passes(t, m, validation.Rules{"id": r}, map[string]any{"id": 1}) || !passes(t, m, validation.Rules{"id": r}, map[string]any{"id": 2}) {
		t.Error("using callback")
	}
	u := Unique("users", "id").Using(func(q *query.Builder) { q.Where("type", "bar") })
	set := validation.Rules{"id": u}.MustCompile()
	res := set.Validate(validation.WithPresenceVerifier(context.Background(), NewVerifier(m)), map[string]any{"id": 2})
	if f := res.FailuresFor("id"); len(f) != 1 || f[0].Rule != "unique" {
		t.Errorf("unique failure = %#v", f)
	}
	if msg := res.Bag().First("id"); msg != "The id has already been taken." {
		t.Errorf("message = %q", msg)
	}

	// A failed query is the result's error.
	set = validation.Rules{"id": Exists("missing_table", "id")}.MustCompile()
	res = set.Validate(validation.WithPresenceVerifier(context.Background(), NewVerifier(m)), map[string]any{"id": 1})
	var qe *database.QueryError
	if !errors.As(res.Err(), &qe) {
		t.Errorf("err = %v", res.Err())
	}
	// An unknown connection is an error too.
	set = validation.Rules{"id": "unique:nope.users"}.MustCompile()
	res = set.Validate(validation.WithPresenceVerifier(context.Background(), NewVerifier(m)), map[string]any{"id": 1})
	if res.Err() == nil || res.RuleError() == nil {
		t.Error("unknown connection")
	}
	if res = (validation.Rules{"id": "exists:nope.users"}).MustCompile().Validate(validation.WithPresenceVerifier(context.Background(), NewVerifier(m)), map[string]any{"id": []any{1}}); res.RuleError() == nil {
		t.Error("unknown connection (multi)")
	}
	// Ignored ids from the object pass through UniqueID.
	if res = (validation.Rules{"id": Unique("users", "id").Ignore(1)}).MustCompile().Validate(validation.WithPresenceVerifier(context.Background(), NewVerifier(m)), map[string]any{"id": 1}); !res.Passes() {
		t.Error("ignore object")
	}
}

// Source: ValidationDatabasePresenceVerifierTest::testBasicCount,
// testBasicCountWithClosures, testGetCountWithValidExcludeId,
// testIntegersAndBooleansAreComparedAsStrings
func TestVerifierQueries(t *testing.T) {
	m, conn := testDB(t)
	conn.EnableQueryLog()
	v := NewVerifier(m)
	ctx := context.Background()
	extra := []validation.Condition{
		{Column: "foo", Operator: validation.OpNull},
		{Column: "bar", Operator: validation.OpNotNull},
		{Column: "baz", Operator: validation.OpEqual, Value: "taylor"},
		{Column: "not", Operator: validation.OpNotEqual, Value: "admin"},
		{Query: func(q *query.Builder) { q.Where("closure", 1) }},
	}
	if _, err := v.GetCount(ctx, validation.PresenceQuery{Table: "extra", Column: "type", Value: "value", Extra: extra}); err != nil {
		t.Fatal(err)
	}
	if _, err := v.GetCount(ctx, validation.PresenceQuery{Table: "users", Column: "type", Value: "value", ExcludeID: 123}); err != nil {
		t.Fatal(err)
	}
	if _, err := v.GetCount(ctx, validation.PresenceQuery{Table: "users", Column: "type", Value: 0, ExcludeID: "NULL"}); err != nil {
		t.Fatal(err)
	}
	if _, err := v.GetMultiCount(ctx, validation.PresenceQuery{Table: "users", Column: "type", Values: []any{false, true, 7, "value"}}); err != nil {
		t.Fatal(err)
	}
	log := conn.QueryLog()
	if len(log) != 4 {
		t.Fatalf("log = %#v", log)
	}
	want := []struct {
		sql  string
		args []any
	}{
		{`select count(*) as "aggregate" from "extra" where "type" = ? and "foo" is null and "bar" is not null and "baz" = ? and "not" != ? and ("closure" = ?)`,
			[]any{"value", "taylor", "admin", 1}},
		{`select count(*) as "aggregate" from "users" where "type" = ? and "id" <> ?`, []any{"value", 123}},
		{`select count(*) as "aggregate" from "users" where "type" = ?`, []any{"0"}},
		{`select count(distinct "type") as "aggregate" from "users" where "type" in (?, ?, ?, ?)`, []any{"0", "1", "7", "value"}},
	}
	for i, w := range want {
		if log[i].SQL != w.sql || !reflect.DeepEqual(log[i].Bindings, w.args) {
			t.Errorf("query %d = %q %#v\nwant      %q %#v", i, log[i].SQL, log[i].Bindings, w.sql, w.args)
		}
	}

	// Bad conditions are errors.
	if _, err := v.GetCount(ctx, validation.PresenceQuery{Table: "users", Column: "type", Extra: []validation.Condition{{Query: 42}}}); err == nil {
		t.Error("bad callback")
	}
	if _, err := v.GetMultiCount(ctx, validation.PresenceQuery{Table: "users", Column: "type", Values: []any{1}, Extra: []validation.Condition{{Column: "x", Operator: "~"}}}); err == nil {
		t.Error("bad operator")
	}
	// In conditions and the default id column.
	conn.FlushQueryLog()
	if _, err := v.GetCount(ctx, validation.PresenceQuery{Connection: "sqlite", Table: "users", Column: "type", Value: "a", ExcludeID: 1, IDColumn: "",
		Extra: []validation.Condition{{Column: "id", Operator: validation.OpIn, Values: []any{1, 2}}, {Column: "id", Operator: validation.OpNotIn, Values: []any{3}}, {Column: "type", Value: "a"}}}); err != nil {
		t.Fatal(err)
	}
	if got := conn.QueryLog()[0].SQL; !strings.Contains(got, `"id" <> ? and "id" in (?, ?) and "id" not in (?) and "type" = ?`) {
		t.Errorf("in conditions = %q", got)
	}
}

func TestPrepareColumnAndValue(t *testing.T) {
	_, conn := testDB(t)
	b := query.Table(conn, "users")
	if got := prepareColumn(b, "meta->name"); !reflect.DeepEqual(got, query.Raw(`cast(json_extract("meta", '$."name"') as text)`)) {
		t.Errorf("sqlite json column = %#v", got)
	}
	if got := prepareColumn(b, "type"); got != "type" {
		t.Errorf("plain column = %#v", got)
	}
	pg := query.NewBuilder(conn, query.PostgresGrammar{}, nil)
	if got := prepareColumn(pg, "meta->name"); got != "meta->name" {
		t.Errorf("pg json column = %#v", got)
	}
	for in, want := range map[any]any{true: "1", false: "0", 7: "7", int64(8): "8", uint8(9): "9", "x": "x", 1.5: 1.5} {
		if got := prepareValue(in); got != want {
			t.Errorf("prepareValue(%#v) = %#v", in, got)
		}
	}
}

func TestHelpers(t *testing.T) {
	for in, want := range map[float64]string{0.13: "0.13", 1: "1", 1e25: "1.0E+25", 1.5e-7: "1.5E-7", -2.5e20: "-2.5E+20"} {
		if got := phpFloat(in); got != want {
			t.Errorf("phpFloat(%v) = %q, want %q", in, got, want)
		}
	}
	if formatValue(float32(0.5)) != "0.5" || formatValue(nil) != "" || formatValue(int64(3)) != "3" {
		t.Error("formatValue")
	}
	for v, want := range map[any]bool{nil: false, false: false, true: true, "": false, "0": false, "a": true, 0: false, 2: true,
		int64(0): false, int32(1): true, uint(0): false, uint64(1): true, 0.0: false, struct{}{}: true} {
		if got := truthy(v); got != want {
			t.Errorf("truthy(%#v) = %v", v, got)
		}
	}
	if got := addSlashes("a'b\"c\\d\x00"); got != `a\'b\"c\\d\0` {
		t.Errorf("addSlashes = %q", got)
	}
	for in, want := range map[string][]string{
		`unique:a,"b`:                 {"a", "b"},
		`unique:a,"b""c",d`:           {"a", `b"c`, "d"},
		`unique:a,"x\",y",z`:          {"a", `x\",y`, "z"},
		`unique:a,b"c,d`:              {"a", `b"c`, "d"},
		`unique:t,"Taylor, Otwell",x`: {"t", "Taylor, Otwell", "x"},
		`unique:`:                     {""},
	} {
		if got := ruleArgs(in); !reflect.DeepEqual(got, want) {
			t.Errorf("ruleArgs(%q) = %#v, want %#v", in, got, want)
		}
	}
	if vals, ok := sliceValues([]int{1}); !ok || len(vals) != 1 {
		t.Error("[]int")
	}
	if vals, ok := sliceValues([]int64{1}); !ok || len(vals) != 1 {
		t.Error("[]int64")
	}
}

// A query whose context carries a database manager counts the rows of
// that manager's database, not of the verifier's: applications in one
// process (parallel tests) check their own data.
func TestVerifierUsesTheManagerOfTheContext(t *testing.T) {
	mA, _ := testDB(t)
	mB, connB := testDB(t)
	insert(t, connB, "users", map[string]any{"id": 1, "type": "admin"})
	v := NewVerifier(mA)
	q := validation.PresenceQuery{Table: "users", Column: "type", Value: "admin"}
	if n, err := v.GetCount(context.Background(), q); err != nil || n != 0 {
		t.Errorf("without a manager in the context: %d, %v; want 0 (the verifier's database)", n, err)
	}
	if n, err := v.GetCount(database.WithManager(context.Background(), mB), q); err != nil || n != 1 {
		t.Errorf("with the other manager in the context: %d, %v; want 1", n, err)
	}
}
