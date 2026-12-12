package validation

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

// mockVerifier records presence queries and answers with fixed counts.
type mockVerifier struct {
	calls []string
	got   []PresenceQuery
	count []int64
	err   error
}

func (m *mockVerifier) answer(kind string, q PresenceQuery) (int64, error) {
	m.calls = append(m.calls, kind)
	m.got = append(m.got, q)
	if m.err != nil {
		return 0, m.err
	}
	if len(m.count) == 0 {
		return 0, nil
	}
	n := m.count[0]
	m.count = m.count[1:]
	return n, nil
}

func (m *mockVerifier) GetCount(_ context.Context, q PresenceQuery) (int64, error) {
	return m.answer("count", q)
}

func (m *mockVerifier) GetMultiCount(_ context.Context, q PresenceQuery) (int64, error) {
	return m.answer("multi", q)
}

func presenceRun(t *testing.T, rules Rules, data map[string]any, m *mockVerifier) *Result {
	t.Helper()
	set, err := rules.Compile()
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	return set.Validate(WithPresenceVerifier(context.Background(), m), data)
}

// Source: ValidationValidatorTest::testValidateUnique
func TestValidateUnique(t *testing.T) {
	cases := []struct {
		rule  string
		data  map[string]any
		count int64
		pass  bool
		want  PresenceQuery
	}{
		{"Unique:users", map[string]any{"email": "foo"}, 0, true,
			PresenceQuery{Table: "users", Column: "email", Value: "foo"}},
		{"Unique:connection.users", map[string]any{"email": "foo"}, 0, true,
			PresenceQuery{Connection: "connection", Table: "users", Column: "email", Value: "foo"}},
		{"Unique:users,email_addr,1", map[string]any{"email": "foo"}, 1, false,
			PresenceQuery{Table: "users", Column: "email_addr", Value: "foo", ExcludeID: "1", IDColumn: "id"}},
		{"Unique:users,email_addr,1,id_col", map[string]any{"email": "foo"}, 2, false,
			PresenceQuery{Table: "users", Column: "email_addr", Value: "foo", ExcludeID: "1", IDColumn: "id_col"}},
		{"Unique:users,email_addr,NULL,id_col,foo,bar", map[string]any{"email": "foo"}, 2, false,
			PresenceQuery{Table: "users", Column: "email_addr", Value: "foo", IDColumn: "id_col",
				Extra: []Condition{{Column: "foo", Operator: OpEqual, Value: "bar"}}}},
	}
	for _, c := range cases {
		m := &mockVerifier{count: []int64{c.count}}
		r := presenceRun(t, Rules{"email": c.rule}, c.data, m)
		if r.Passes() != c.pass {
			t.Errorf("%s: passes = %v", c.rule, r.Passes())
		}
		if len(m.got) != 1 || !reflect.DeepEqual(m.got[0], c.want) {
			t.Errorf("%s: query = %#v, want %#v", c.rule, m.got, c.want)
		}
	}

	// The ignored id can come from another attribute, with asterisks
	// replaced by the attribute's position.
	m := &mockVerifier{count: []int64{1}}
	r := presenceRun(t, Rules{"users.*.email": "Unique:users,email,[users.*.id]"},
		map[string]any{"users": []any{map[string]any{"id": 1, "email": "foo"}}}, m)
	want := PresenceQuery{Table: "users", Column: "email", Value: "foo", ExcludeID: "1", IDColumn: "id"}
	if r.Passes() || len(m.got) != 1 || !reflect.DeepEqual(m.got[0], want) {
		t.Errorf("wildcard id: passes=%v query=%#v", r.Passes(), m.got)
	}
}

// Source: ValidationValidatorTest::testValidateUniqueAndExistsSendsCorrectFieldNameToDBWithArrays
func TestPresenceRulesGuessColumnForWildcards(t *testing.T) {
	m := &mockVerifier{count: []int64{0, 1}}
	r := presenceRun(t, Rules{"*.email": "unique:users", "*.type": "exists:user_types"},
		map[string]any{"0": map[string]any{"email": "foo", "type": "bar"}}, m)
	if !r.Passes() {
		t.Fatalf("failures = %v", r.Failures())
	}
	cols := map[string]string{}
	for _, q := range m.got {
		cols[q.Table] = q.Column
	}
	if cols["users"] != "email" || cols["user_types"] != "type" {
		t.Errorf("columns = %v", cols)
	}
	if got := queryColumn("", &Value{Attribute: "items.3", Pattern: "items.*"}); got != "items.3" {
		t.Errorf("numeric last segment = %q", got)
	}
}

// Source: ValidationValidatorTest::testValidationExists
func TestValidationExists(t *testing.T) {
	cases := []struct {
		rule  string
		value any
		kind  string
		count int64
		pass  bool
		want  PresenceQuery
	}{
		{"Exists:users", "foo", "count", 1, true, PresenceQuery{Table: "users", Column: "email", Value: "foo"}},
		{"Exists:users,email,account_id,1,name,taylor", "foo", "count", 1, true,
			PresenceQuery{Table: "users", Column: "email", Value: "foo", Extra: []Condition{
				{Column: "account_id", Operator: OpEqual, Value: "1"}, {Column: "name", Operator: OpEqual, Value: "taylor"},
			}}},
		{"Exists:users,email_addr", "foo", "count", 0, false, PresenceQuery{Table: "users", Column: "email_addr", Value: "foo"}},
		{"Exists:users,email_addr", []any{"foo"}, "multi", 0, false,
			PresenceQuery{Table: "users", Column: "email_addr", Values: []any{"foo"}}},
		{"Exists:connection.users", "foo", "count", 1, true,
			PresenceQuery{Connection: "connection", Table: "users", Column: "email", Value: "foo"}},
		// Duplicates count once.
		{"exists:users,email_addr", []any{"foo", "foo"}, "multi", 1, true,
			PresenceQuery{Table: "users", Column: "email_addr", Values: []any{"foo", "foo"}}},
	}
	for _, c := range cases {
		m := &mockVerifier{count: []int64{c.count}}
		r := presenceRun(t, Rules{"email": c.rule}, map[string]any{"email": c.value}, m)
		if r.Passes() != c.pass {
			t.Errorf("%s %v: passes = %v", c.rule, c.value, r.Passes())
		}
		if len(m.calls) != 1 || m.calls[0] != c.kind || !reflect.DeepEqual(m.got[0], c.want) {
			t.Errorf("%s %v: calls=%v query=%#v, want %#v", c.rule, c.value, m.calls, m.got, c.want)
		}
	}

	// An empty array has nothing to look up.
	m := &mockVerifier{}
	if r := presenceRun(t, Rules{"email": "exists:users"}, map[string]any{"email": []any{}}, m); !r.Passes() || len(m.calls) != 0 {
		t.Errorf("empty array: passes=%v calls=%v", r.Passes(), m.calls)
	}
	// A map is an array too.
	m = &mockVerifier{count: []int64{2}}
	if r := presenceRun(t, Rules{"ids": "exists:users,id"}, map[string]any{"ids": map[string]any{"a": 1, "b": 2}}, m); !r.Passes() || m.calls[0] != "multi" {
		t.Errorf("map: passes=%v calls=%v", r.Passes(), m.calls)
	}
}

// Source: ValidationValidatorTest::testValidationExistsIsNotCalledUnnecessarily
func TestValidationExistsIsNotCalledUnnecessarily(t *testing.T) {
	m := &mockVerifier{}
	if r := presenceRun(t, Rules{"id": "Integer|Exists:users,id"}, map[string]any{"id": "foo"}, m); r.Passes() || len(m.calls) != 0 {
		t.Errorf("after failure: passes=%v calls=%v", r.Passes(), m.calls)
	}
	m = &mockVerifier{count: []int64{1}}
	if r := presenceRun(t, Rules{"id": "Integer|Exists:users,id"}, map[string]any{"id": "1"}, m); !r.Passes() || len(m.calls) != 1 {
		t.Errorf("valid: passes=%v calls=%v", r.Passes(), m.calls)
	}
}

func TestPresenceErrors(t *testing.T) {
	// A verifier error fails the rule and becomes the result's error.
	boom := errors.New("boom")
	m := &mockVerifier{err: boom}
	r := presenceRun(t, Rules{"email": "unique:users", "name": "exists:users"}, map[string]any{"email": "a", "name": "b"}, m)
	if !r.Fails() || !errors.Is(r.Err(), boom) || !errors.Is(r.RuleError(), boom) {
		t.Errorf("verifier error: fails=%v err=%v", r.Fails(), r.Err())
	}

	// Without any verifier the rules report ErrNoPresenceVerifier.
	old := SetPresenceVerifier(nil)
	t.Cleanup(func() { SetPresenceVerifier(old) })
	set := Rules{"email": "unique:users"}.MustCompile()
	r = set.Validate(context.Background(), map[string]any{"email": "a"})
	if !errors.Is(r.Err(), ErrNoPresenceVerifier) {
		t.Errorf("no verifier: %v", r.Err())
	}
	set = Rules{"email": "exists:users"}.MustCompile()
	if r = set.Validate(context.Background(), map[string]any{"email": "a"}); !errors.Is(r.Err(), ErrNoPresenceVerifier) {
		t.Errorf("no verifier (exists): %v", r.Err())
	}
	set = Rules{"email": "exists:users"}.MustCompile()
	if r = set.Validate(context.Background(), map[string]any{"email": []any{"a"}}); !errors.Is(r.Err(), ErrNoPresenceVerifier) {
		t.Errorf("no verifier (exists array): %v", r.Err())
	}

	// The default verifier is used when the context has none.
	def := &mockVerifier{count: []int64{0}}
	SetPresenceVerifier(def)
	if got := SetPresenceVerifier(def); got != def {
		t.Errorf("SetPresenceVerifier returned %v", got)
	}
	if r = (Rules{"email": "unique:users"}).MustCompile().Validate(context.Background(), map[string]any{"email": "a"}); !r.Passes() || len(def.calls) != 1 {
		t.Errorf("default verifier: passes=%v calls=%v", r.Passes(), def.calls)
	}
	if PresenceVerifierFrom(nil) != def { //nolint:staticcheck // nil context falls back to the default
		t.Error("nil context")
	}

	// ReportError outside a run is kept on the Value.
	v := NewValue(context.Background(), "a", "x", true, nil)
	v.ReportError(nil)
	v.ReportError(boom)
	v.ReportError(errors.New("second"))
	if !errors.Is(v.ReportedError(), boom) {
		t.Errorf("value error = %v", v.ReportedError())
	}
	// Inside a run only the first error is kept.
	r = &Result{}
	v = &Value{scope: r}
	v.ReportError(boom)
	v.ReportError(errors.New("second"))
	if !errors.Is(r.RuleError(), boom) {
		t.Errorf("run error = %v", r.RuleError())
	}
}

func TestExtraConditions(t *testing.T) {
	got := ExtraConditions([]string{"foo", "NULL", "bar", "NOT_NULL", "baz", "taylor", "not", "!admin", "dangling"})
	want := []Condition{
		{Column: "foo", Operator: OpNull},
		{Column: "bar", Operator: OpNotNull},
		{Column: "baz", Operator: OpEqual, Value: "taylor"},
		{Column: "not", Operator: OpNotEqual, Value: "admin"},
		{Column: "dangling", Operator: OpNull},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("conditions = %#v", got)
	}
}

func TestUniqueIDAndParseTable(t *testing.T) {
	v := NewValue(context.Background(), "email", "x", true, map[string]any{"user": map[string]any{"id": 7, "nil": nil, "word": "NULL"}})
	cases := map[string]any{
		"1":             "1",
		" +7 ":          "7",
		"01":            "01",
		"null":          nil,
		"NULL":          nil,
		"[user.id]":     "7",
		"[user.nil]":    nil,
		"[user.word]":   nil,
		`Taylor\"s`:     `Taylor"s`,
		`a\\b\0`:        "a\\b\x00",
		`trailing\`:     "trailing",
		"[unterminated": "[unterminated",
	}
	for in, want := range cases {
		if got := uniqueID(v, in); got != want {
			t.Errorf("uniqueID(%q) = %#v, want %#v", in, got, want)
		}
	}
	if c, tb := parseTable("mysql.users"); c != "mysql" || tb != "users" {
		t.Errorf("parseTable = %q %q", c, tb)
	}
	if c, tb := parseTable("users"); c != "" || tb != "users" {
		t.Errorf("parseTable = %q %q", c, tb)
	}
}

func TestPresenceRuleSkipForObjects(t *testing.T) {
	named := &compiledRule{custom: RuleFn(nil), label: "unique"}
	if !isPresenceRule(named) || isPresenceRule(&compiledRule{custom: RuleFn(nil), label: "closure"}) ||
		!isPresenceRule(&compiledRule{name: "exists"}) {
		t.Error("isPresenceRule")
	}
}
