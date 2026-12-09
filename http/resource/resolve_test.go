package resource

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"
)

// render resolves v without a request and encodes it.
func render(t *testing.T, v any) string {
	t.Helper()
	out, missing, err := resolve(nil, v)
	if err != nil {
		t.Fatal(err)
	}
	if missing {
		return "<missing>"
	}
	var b bytes.Buffer
	if err := newEncoder(&b).write(out); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// The filter cases of ResourceTest (ConditionallyLoadsAttributes::filter).
func TestFilterMerges(t *testing.T) {
	for name, tt := range map[string]struct {
		in   any
		want string
	}{
		// Source: testLeadingMergeKeyedValueIsMergedCorrectly
		"leading keyed merge": {Map{Merge(Map{{"name", "mohamed"}, {"location", "hurghada"}})}, `{"name":"mohamed","location":"hurghada"}`},
		// Source: testLeadingMergeKeyedValueIsMergedCorrectlyWhenFirstValueIsMissing
		"merge with missing first": {Map{Merge(Map{{"x", Missing}, {"name", "mohamed"}, {"location", "hurghada"}})}, `{"name":"mohamed","location":"hurghada"}`},
		// Source: testLeadingMergeValueIsMergedCorrectly
		"list merges": {[]any{Merge([]any{"First", "Second"}), "Taylor", "Mohamed", Merge([]any{"Adam", "Matt"}), "Jeffrey", Merge([]any{"Abigail", "Lydia"})},
			`["First","Second","Taylor","Mohamed","Adam","Matt","Jeffrey","Abigail","Lydia"]`},
		// Source: testMergeValuesMayBeMissing
		"missing merge": {[]any{Merge([]any{"First", "Second"}), "Taylor", "Mohamed", MergeWhen(false, []any{"Adam", "Matt"}), "Jeffrey", Merge([]any{"Abigail", "Lydia"})},
			`["First","Second","Taylor","Mohamed","Jeffrey","Abigail","Lydia"]`},
		// Source: testInitialMergeValuesMayBeMissing
		"initial missing merge": {[]any{MergeWhen(false, []any{"First", "Second"}), "Taylor", "Mohamed", MergeWhen(true, []any{"Adam", "Matt"}), "Jeffrey", Merge([]any{"Abigail", "Lydia"})},
			`["Taylor","Mohamed","Adam","Matt","Jeffrey","Abigail","Lydia"]`},
		// Source: testAllMergeValuesMayBeMissing
		"all missing": {[]any{MergeWhen(false, []any{"First", "Second"}), "Taylor", "Mohamed", MergeWhen(false, []any{"Adam", "Matt"}), "Jeffrey", MergeWhen(false, []any{"Abigail", "Lydia"})},
			`["Taylor","Mohamed","Jeffrey"]`},
		// Source: testMergeValuesMayFallbackToDefaults
		"defaults": {[]any{MergeUnless(false, []any{"Taylor", "Mohamed"}, []any{"First", "Second"}), MergeWhen(false, []any{"Adam", "Matt"}, []any{"Abigail", "Lydia"}), "Jeffrey"},
			`["Taylor","Mohamed","Abigail","Lydia","Jeffrey"]`},
		// Source: testNestedMerges
		"nested": {[]any{MergeWhen(true, []any{[]any{"Something"}}), []any{MergeWhen(true, []any{"First", MergeWhen(true, []any{"Second"})}), "Third"}, []any{"Fourth"}},
			`[["Something"],["First","Second","Third"],["Fourth"]]`},
		// Source: testItStripsNumericKeys / missing values in lists
		"missing in list": {[]any{"a", Missing, When(false, "b"), "c"}, `["a","c"]`},
		"empty map":       {Map{}, `[]`},
		"all missing map": {Map{{"a", Missing}}, `[]`},
		"merge unless":    {Map{MergeUnless(true, Map{{"a", 1}}), {"b", 2}}, `{"b":2}`},
		"merge default":   {Map{MergeWhen(false, Map{{"a", 1}}, func() any { return Map{{"c", 3}} })}, `{"c":3}`},
		"merge nil":       {Map{Merge(nil), {"b", 2}}, `{"b":2}`},
		"merge empty":     {Map{Merge([]any{}), {"b", 2}}, `{"b":2}`},
		"list empty obj":  {[]any{Merge(Map{}), 1}, `[1]`},
		"list scalar":     {[]any{Merge(5), 1}, `[5,1]`},
		"list merge nil":  {[]any{Merge(nil), 1}, `[1]`},
		"list merge miss": {[]any{Merge(Missing), 1}, `[1]`},
		// The left value wins, as PHP's array union does for merges.
		"duplicate keys": {Map{{"a", 1}, Merge(Map{{"a", 2}, {"b", 3}}), {"b", 4}}, `{"a":1,"b":3}`},
		"map list":       {[]Map{{{"a", 1}}, {{"b", When(false, 2)}}}, `[{"a":1},[]]`},
		"missing":        {Missing, `<missing>`},
	} {
		t.Run(name, func(t *testing.T) {
			if got := render(t, tt.in); got != tt.want {
				t.Errorf("got %s, want %s", got, tt.want)
			}
		})
	}
}

func TestFilterErrors(t *testing.T) {
	boom := errors.New("boom")
	for name, in := range map[string]any{
		"list into map":   Map{Merge([]any{1})},
		"scalar into map": Map{Merge(1)},
		"map into list":   []any{Merge(Map{{"a", 1}})},
		"bad key":         Map{{1, 2}},
		"field in list":   []any{Field{"a", 1}},
		"bare merge":      Merge(Map{}),
		"bare field":      Field{"a", 1},
		"error value":     Map{{"a", errorValue{boom}}},
		"nested map err":  Map{{"a", Map{{1, 2}}}},
		"nested list err": []any{[]any{Field{"a", 1}}},
		"merged err":      Map{Merge(Map{{1, 2}})},
		"list merged err": []any{Merge([]any{Field{"a", 1}})},
		"map slice err":   []Map{{{1, 2}}},
	} {
		if _, _, err := resolve(nil, in); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

// writeString must match encoding/json without HTML escaping.
func TestWriteStringMatchesEncodingJSON(t *testing.T) {
	for _, s := range []string{
		"", "plain", `quote " and \ backslash`, "<html> & 'x'", "tab\tnew\nline\rret\bbs\fff",
		"\x00\x01\x1f\x7f", "héllo wörld ✓ 日本", "bad \xff utf8 \xc3", "sep     end", "/slash/",
	} {
		var want bytes.Buffer
		enc := json.NewEncoder(&want)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(s); err != nil {
			t.Fatal(err)
		}
		var got bytes.Buffer
		writeString(&got, s)
		if got.String() != strings.TrimSuffix(want.String(), "\n") {
			t.Errorf("%q: got %s, want %s", s, got.String(), want.String())
		}
	}
}

func TestEncoderValues(t *testing.T) {
	type point struct {
		X int `json:"x"`
	}
	got := render(t, []any{nil, true, 1, int64(2), int32(3), uint(4), uint64(5), 1.5, "s", json.RawMessage(`{"r":1}`), json.RawMessage(nil), point{7}, []string{"<a>"}})
	want := `[null,true,1,2,3,4,5,1.5,"s",{"r":1},null,{"x":7},["<a>"]]`
	if got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	var b bytes.Buffer
	if err := newEncoder(&b).write(math.Inf(1)); err == nil {
		t.Error("Inf encoded")
	}
	if err := newEncoder(&b).write(object{{"a", math.NaN()}}); err == nil {
		t.Error("NaN in object encoded")
	}
	if err := newEncoder(&b).write(list{math.NaN()}); err == nil {
		t.Error("NaN in list encoded")
	}
}

func TestMergeRecursive(t *testing.T) {
	a := object{{"data", 1}, {"meta", object{{"x", 1}}}, {"list", list{1}}, {"s", "a"}, {"l2", list{1}}, {"o2", object{{"k", 1}}}}
	b := object{{"meta", object{{"y", 2}}}, {"list", 2}, {"s", list{"b", "c"}}, {"new", 3}, {"l2", list{2}}, {"o2", 5}, {"data", "d"}}
	var buf bytes.Buffer
	if err := newEncoder(&buf).write(mergeRecursive(a, b)); err != nil {
		t.Fatal(err)
	}
	want := `{"data":[1,"d"],"meta":{"x":1,"y":2},"list":[1,2],"s":["a","b","c"],"l2":[1,2],"o2":[{"k":1},5],"new":3}`
	if buf.String() != want {
		t.Errorf("got %s, want %s", buf.String(), want)
	}
}

func TestRawValue(t *testing.T) {
	v, err := rawValue([]byte(` {"a":1,"a":2,"b":[1]} `))
	if err != nil {
		t.Fatal(err)
	}
	if o, ok := v.(object); !ok || len(o) != 2 || string(o[0].v.(json.RawMessage)) != "2" {
		t.Errorf("object = %#v", v)
	}
	if v, _ := rawValue([]byte(`[1]`)); string(v.(json.RawMessage)) != "[1]" {
		t.Errorf("list = %#v", v)
	}
	for _, bad := range []string{`{`, `{"a"`, `{1:2}`, `{"a":}`} {
		if _, err := rawValue([]byte(bad)); err == nil {
			t.Errorf("%s: no error", bad)
		}
	}
}

func TestConditionals(t *testing.T) {
	calls := 0
	lazy := func() any { calls++; return "lazy" }
	for name, tt := range map[string]struct {
		got, want any
	}{
		"when true":       {When(true, "v"), "v"},
		"when false":      {When(false, "v"), Missing},
		"when default":    {When(false, "v", "d"), "d"},
		"when lazy def":   {When(false, "v", func() any { return "d" }), "d"},
		"unless":          {Unless(false, "v"), "v"},
		"unless missing":  {Unless(true, "v"), Missing},
		"null nil":        {WhenNull(nil), nil},
		"null value":      {WhenNull(1), Missing},
		"null default":    {WhenNull(1, "d"), "d"},
		"not null":        {WhenNotNull(1), 1},
		"not null nil":    {WhenNotNull(nil), Missing},
		"not null def":    {WhenNotNull(nil, "d"), "d"},
		"transform":       {Transform("x", func(v any) any { return v.(string) + "!" }), "x!"},
		"transform blank": {Transform("  ", func(v any) any { return v }), Missing},
		"transform def":   {Transform(nil, func(v any) any { return v }, "d"), "d"},
		"transform zero":  {Transform(0, func(v any) any { return v }), 0},
		"transform map":   {Transform(Map{}, func(v any) any { return v }, 1), 1},
		"transform list":  {Transform([]any{}, func(v any) any { return v }, 1), 1},
		"apply func":      {apply(func(v any) any { return v.(int) + 1 }, 1), 2},
		"apply lazy":      {apply(func() any { return "x" }, 1), "x"},
		"apply plain":     {apply("p", 1), "p"},
	} {
		if tt.got != tt.want {
			t.Errorf("%s = %v, want %v", name, tt.got, tt.want)
		}
	}
	if When(false, lazy) != Missing || calls != 0 {
		t.Error("lazy value called for a false condition")
	}
	if When(true, lazy) != "lazy" || calls != 1 {
		t.Error("lazy value not called")
	}
}
