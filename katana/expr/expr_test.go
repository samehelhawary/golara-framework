package expr

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/katana"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// user is a RuntimeValue.
type user struct {
	name string
	tags []any
}

func (u *user) KatanaField(name string) (any, bool) {
	switch name {
	case "name", "Name":
		return u.name, true
	case "tags":
		return u.tags, true
	}
	return nil, false
}

type stringer struct{}

func (stringer) String() string { return "<s>" }

var at = time.Date(2026, 3, 4, 5, 6, 7, 8_000_000, time.UTC)

func env() Map {
	return Map{
		Vars: map[string]any{
			"n": 7, "f": 2.5, "s": "Hi", "empty": "", "yes": true, "no": false, "nothing": nil,
			"list": []any{1, "two", 3.0}, "strs": []string{"a", "b"}, "ints": []int{3, 1, 2},
			"m":      map[string]any{"title": "T", "nested": map[string]any{"x": 1}, "zero": 0},
			"sm":     map[string]string{"k": "v"},
			"u":      &user{name: "Ann", tags: []any{"x"}},
			"h":      katana.HTML("<b>"),
			"t":      at,
			"num":    json.Number("12"),
			"fnum":   json.Number("1.5"),
			"u64":    uint64(5),
			"i8":     int8(-3),
			"f32":    float32(0.5),
			"str":    stringer{},
			"rows":   []map[string]any{{"id": 1}},
			"ptrStr": new(string),
		},
		Funcs: map[string]Func{
			"double": func(_ context.Context, args []any) (any, error) {
				n, _ := ToInt(args[0])
				return n * 2, nil
			},
			"fail": func(context.Context, []any) (any, error) { return nil, errors.New("boom") },
			// upper replaced by the environment.
			"upper": func(_ context.Context, args []any) (any, error) { return "UP:" + ToString(args[0]), nil },
		},
	}
}

func eval(t *testing.T, src string) (any, error) {
	t.Helper()
	x, err := Parse(src)
	if err != nil {
		return nil, err
	}
	ctx := chrono.WithClock(context.Background(), chrono.NewFake(at))
	return x.Eval(ctx, env())
}

func TestEval(t *testing.T) {
	tests := []struct {
		src  string
		want any
	}{
		// literals
		{`1`, 1}, {`-1`, -1}, {`1.5`, 1.5}, {`-1.5`, -1.5}, {`0x1F`, 31}, {`1_000`, 1000}, {`1e3`, 1000.0},
		{`"a\tb"`, "a\tb"}, {`'it\'s'`, "it's"}, {"`raw\\n`", `raw\n`}, {`true`, true}, {`false`, false},
		{`nil`, nil}, {`null`, nil},
		// variables and fields
		{`n`, 7}, {`$n`, 7}, {`m.title`, "T"}, {`m.Title`, "T"}, {`m->title`, "T"}, {`m["title"]`, "T"},
		{`m.nested.x`, 1}, {`m.missing`, nil}, {`sm.k`, "v"}, {`sm["k"]`, "v"}, {`u.name`, "Ann"},
		{`u.Name`, "Ann"}, {`u["name"]`, "Ann"}, {`list[1]`, "two"}, {`strs[0]`, "b"[:0] + "a"}, {`ints[2]`, 2},
		{`rows[0].id`, 1}, {`u.tags[0]`, "x"},
		// arithmetic
		{`n + 1`, 8}, {`n - 10`, -3}, {`n * 2`, 14}, {`n / 2`, 3}, {`n % 4`, 3}, {`n / 2.0`, 3.5},
		{`f * 2`, 5.0}, {`7.5 % 2`, 1.5}, {`-n`, -7}, {`+n`, 7}, {`-f`, -2.5}, {`num + 1`, 13}, {`fnum * 2`, 3.0},
		{`u64 + i8`, 2}, {`f32 * 2`, 1.0}, {`1 + 2 * 3`, 7}, {`(1 + 2) * 3`, 9},
		// strings
		{`s + "!"`, "Hi!"}, {`"n=" + n`, "n=7"}, {`f + "x"`, "2.5x"}, {`h + "x"`, "<b>x"},
		// comparison
		{`n == 7`, true}, {`n == 7.0`, true}, {`n != 7`, false}, {`n === 7`, true}, {`n === 7.0`, false},
		{`n !== "7"`, true}, {`"7" == n`, false}, {`s == "Hi"`, true}, {`h == "<b>"`, true},
		{`n < 8`, true}, {`n <= 7`, true}, {`n > 7`, false}, {`n >= 7.5`, false}, {`"a" < "b"`, true},
		{`t == t`, true}, {`t < t`, false}, {`nil == nothing`, true}, {`nil == 0`, false}, {`yes == true`, true},
		{`list == [1, "two", 3]`, true}, {`m == {title: "T"}`, false}, {`{a: 1} == {a: 1.0}`, true},
		{`u == u`, true}, {`list == list`, true}, {`strs == strs`, false},
		// logic
		{`yes && no`, false}, {`yes || no`, true}, {`!yes`, false}, {`not no`, true}, {`yes and n`, true},
		{`no or empty`, false}, {`no && undefined`, false}, {`yes || undefined`, true}, {`!empty`, true},
		// ternary and coalescing
		{`yes ? "a" : "b"`, "a"}, {`no ? "a" : "b"`, "b"}, {`s ?: "x"`, "Hi"}, {`empty ?: "x"`, "x"},
		{`undefined ?? "d"`, "d"}, {`m.missing.deep ?? "d"`, "d"}, {`nothing ?? m.title`, "T"},
		{`list[9] ?? "none"`, "none"}, {`u.nope ?? 1`, 1}, {`n ?? 1`, 7}, {`a ?? b ?? 3`, 3},
		{`no ? 1 : yes ? 2 : 3`, 2},
		// lists and maps
		{`[1, 2,][1]`, 2}, {`['k' => 1]["k"]`, 1}, {`{a: 1, "b c": 2, 3: 4}["b c"]`, 2}, {`{3: 4}["3"]`, 4},
		{`count([])`, 0}, {`count({})`, 0},
		// special forms
		{`isset(n)`, true}, {`isset(undefined)`, false}, {`isset(n, nothing)`, false}, {`isset(m.title, m.nested.x)`, true},
		{`empty(undefined)`, true}, {`empty(m.zero)`, true}, {`empty(list)`, false}, {`empty("0")`, false},
		{`default(undefined, "d")`, "d"}, {`default(s, "d")`, "Hi"}, {`default(empty, n)`, 7},
		// functions
		{`double(n)`, 14}, {`upper(s)`, "UP:Hi"},
	}
	for _, tt := range tests {
		got, err := eval(t, tt.src)
		if err != nil {
			t.Errorf("%s: %v", tt.src, err)
			continue
		}
		if !Identical(got, tt.want) {
			t.Errorf("%s = %#v, want %#v", tt.src, got, tt.want)
		}
	}
}

func TestBuiltins(t *testing.T) {
	tests := []struct {
		src  string
		want any
	}{
		{`len(s)`, 2}, {`count(list)`, 3}, {`count(m)`, 3}, {`count(nothing)`, 0}, {`len(h)`, 3}, {`len(sm)`, 1},
		{`count(ints)`, 3}, {`count(rows)`, 1},
		{`lower("AbC")`, "abc"}, {`ucfirst("élan")`, "Élan"}, {`lcfirst("ABC")`, "aBC"},
		{`trim("  x ")`, "x"}, {`trim("--x-", "-")`, "x"},
		{`e("<a & 'b'>")`, katana.HTML("&lt;a &amp; &#039;b&#039;&gt;")}, {`e(h)`, katana.HTML("<b>")},
		{`json({a: [1, "x/y"]})`, `{"a":[1,"x\/y"]}`}, {`json(s)`, `"Hi"`},
		{`date("Y-m-d H:i:s", t)`, "2026-03-04 05:06:07"},
		{`date("D, d M y \\a\\t g:i A", t)`, "Wed, 04 Mar 26 at 5:06 AM"},
		{`date("l jS F, N w z W n t L o G h a u v e T P p O Z U", t)`, "Wednesday 4th March, 3 3 62 10 3 31 0 2026 5 05 am 008000 008 UTC UTC +00:00 Z +0000 0 1772600767"},
		{`date("c|r", t)`, "2026-03-04T05:06:07+00:00|Wed, 04 Mar 2026 05:06:07 +0000"},
		{`date("Y", "2025-01-02")`, "2025"}, {`date("Y", "2024-05-06 07:08:09")`, "2024"},
		{`date("Y-m-d", "2023-01-02T03:04:05Z")`, "2023-01-02"}, {`date("Y", 0)`, "1970"}, {`date("Y", 1.5)`, "1970"},
		{`date("Y")`, "2026"}, {`now() == t`, true},
		{`number_format(1234567.891)`, "1,234,568"}, {`number_format(1234.5, 2)`, "1,234.50"},
		{`number_format(-1234.567, 2, ",", ".")`, "-1.234,57"}, {`number_format(0.5)`, "1"}, {`number_format(-0.4)`, "0"},
		{`number_format("12")`, "12"},
		{`str_limit("Hello world", 5)`, "Hello..."}, {`str_limit("Hello world", 5, "!")`, "Hello!"}, {`str_limit("Hi")`, "Hi"},
		{`replace("a-b-c", "-", "+")`, "a+b+c"}, {`contains("abc", "b")`, true}, {`starts_with("abc", "a")`, true},
		{`ends_with("abc", "x")`, false},
		{`implode(", ", list)`, "1, two, 3"}, {`join(strs, "-")`, "a-b"}, {`join(strs)`, "a, b"}, {`implode("|", sm)`, "v"},
		{`join({b: 2, a: 1}, "")`, "12"},
		{`in_array(2, ints)`, true}, {`in_array("two", list)`, true}, {`in_array(9, list)`, false},
		{`round(2.5)`, 3.0}, {`round(-2.5)`, -3.0}, {`round(1.2345, 2)`, 1.23}, {`round("3.7")`, 4.0},
		{`abs(-3)`, 3}, {`abs(3)`, 3}, {`abs(-2.5)`, 2.5},
		{`min(3, 1, 2)`, 1}, {`max(3, 1.5, 2)`, 3}, {`min(ints)`, 1}, {`max(["a", "c", "b"])`, "c"},
		{`int("42")`, 42}, {`int(4.9)`, 4}, {`int(yes)`, 1}, {`int(no)`, 0}, {`int(nil)`, 0}, {`int(" 3.5 ")`, 3},
		{`float("2.5")`, 2.5}, {`float(2)`, 2.0}, {`float(nil)`, 0.0},
		{`str(1.5)`, "1.5"}, {`str(t)`, "2026-03-04 05:06:07"}, {`str(yes)`, "true"}, {`str(nothing)`, ""}, {`str(str)`, "<s>"},
	}
	for _, tt := range tests {
		got, err := eval(t, tt.src)
		if err != nil {
			t.Errorf("%s: %v", tt.src, err)
			continue
		}
		if !Identical(got, tt.want) {
			t.Errorf("%s = %#v, want %#v", tt.src, got, tt.want)
		}
	}
}

func TestEvalErrors(t *testing.T) {
	tests := []struct {
		src string
		is  error
		msg string
		col int
	}{
		{`undefined`, ErrUndefined, "undefined variable undefined", 1},
		{`n + nope`, ErrUndefined, "variable nope", 5},
		{`u.nope`, ErrUndefined, "field nope", 3},
		{`nothing.x`, ErrType, "cannot read x of nil", 9},
		{`n.x`, ErrType, "cannot read field x of int", 3},
		{`list[3]`, ErrIndex, "index 3 with length 3", 5},
		{`list[-1]`, ErrIndex, "index -1", 5},
		{`list["a"]`, ErrType, "list index must be an integer", 5},
		{`s[0]`, ErrType, "cannot index string", 2},
		{`m[list]`, ErrType, "map key must be a string", 2},
		{`{(n): 1}`, nil, "expected a key", 2},
		{`[list => 1]`, ErrType, "map key", 2},
		{`n / 0`, ErrType, "division by zero", 3},
		{`f / 0`, ErrType, "division by zero", 3},
		{`n % 0`, ErrType, "division by zero", 3},
		{`list - 1`, ErrType, "cannot apply - to []interface {} and int", 6},
		{`s * 2`, ErrType, "cannot apply *", 3},
		{`-s`, ErrType, "- needs a number", 1},
		{`s < 1`, ErrType, "cannot compare string and int", 3},
		{`nope()`, ErrUnknownFunc, "unknown function nope", 1},
		{`fail()`, nil, "fail: boom", 1},
		{`count(n)`, ErrType, "has no length", 1},
		{`count(1, 2)`, ErrType, "takes 1 argument", 1},
		{`trim()`, ErrType, "takes 1 to 2 arguments", 1},
		{`isset()`, ErrType, "isset needs", 1},
		{`empty(1, 2)`, ErrType, "empty takes", 1},
		{`default(1)`, ErrType, "default takes", 1},
		{`date("Y", list)`, ErrType, "is not a time", 1},
		{`date("Y", "yesterday")`, ErrType, "cannot read", 1},
		{`number_format("x")`, ErrType, "not a number", 1},
		{`number_format(1, -1)`, ErrType, "decimals", 1},
		{`str_limit("x", "y")`, ErrType, "limit", 1},
		{`round("x")`, ErrType, "not a number", 1},
		{`round(1, "x")`, ErrType, "precision", 1},
		{`abs("x")`, ErrType, "not a number", 1},
		{`min()`, ErrType, "at least one", 1},
		{`max(1, "a")`, ErrType, "cannot compare", 1},
		{`int("x")`, ErrType, "cannot convert", 1},
		{`float(list)`, ErrType, "cannot convert", 1},
		{`join(n, ",")`, ErrType, "cannot range", 1},
		{`in_array(1, s)`, ErrType, "cannot range", 1},
		{`now(1)`, ErrType, "takes 0", 1},
		{`json(fail)`, ErrUndefined, "", 6},
		{`[1][0] + (yes ? nope : 1)`, ErrUndefined, "nope", 17},
		{`yes ?: nope`, nil, "", 0},
		{`no ?: nope`, ErrUndefined, "nope", 7},
		{`no ? 1 : nope`, ErrUndefined, "nope", 10},
		{`nope ? 1 : 2`, ErrUndefined, "nope", 1},
		{`yes && nope`, ErrUndefined, "nope", 8},
		{`no || nope`, ErrUndefined, "nope", 7},
		{`nope == 1`, ErrUndefined, "nope", 1},
		{`1 == nope`, ErrUndefined, "nope", 6},
		{`!nope`, ErrUndefined, "nope", 2},
		{`[nope]`, ErrUndefined, "nope", 2},
		{`{a: nope}`, ErrUndefined, "nope", 5},
		{`{a: 1}[nope]`, ErrUndefined, "nope", 8},
		{`nope[0]`, ErrUndefined, "nope", 1},
		{`default(nope, nope2)`, ErrUndefined, "nope2", 15},
		{`isset(list[nope])`, ErrUndefined, "nope", 12},
		{`nope ?? nope2`, ErrUndefined, "nope2", 9},
	}
	for _, tt := range tests {
		_, err := eval(t, tt.src)
		if tt.msg == "" && tt.is == nil {
			if err != nil {
				t.Errorf("%s: unexpected error %v", tt.src, err)
			}
			continue
		}
		if err == nil {
			t.Errorf("%s: no error", tt.src)
			continue
		}
		if tt.is != nil && !errors.Is(err, tt.is) {
			t.Errorf("%s: error %v is not %v", tt.src, err, tt.is)
		}
		if !strings.Contains(err.Error(), tt.msg) {
			t.Errorf("%s: error %q lacks %q", tt.src, err, tt.msg)
		}
		var ee *Error
		if !errors.As(err, &ee) {
			t.Errorf("%s: %T is not *Error", tt.src, err)
		} else if tt.col > 0 && ee.Col != tt.col {
			t.Errorf("%s: error at column %d, want %d (%v)", tt.src, ee.Col, tt.col, err)
		}
	}
}

func TestParseErrors(t *testing.T) {
	tests := []struct {
		src       string
		msg       string
		line, col int
	}{
		{``, "unexpected end of expression", 1, 1},
		{`1 +`, "unexpected end", 1, 4},
		{`(1`, `expected ")"`, 1, 3},
		{`a b`, "unexpected name b", 1, 3},
		{`a = 1`, "assignment is not supported", 1, 3},
		{`a # b`, "unexpected character '#'", 1, 3},
		{`$ 1`, "$ must be followed", 1, 1},
		{`"abc`, "string is not closed", 1, 1},
		{"\"a\nb\"", "string is not closed", 1, 1},
		{`"\q"`, "malformed string", 1, 1},
		{`12abc`, "malformed number", 1, 1},
		{`08`, "malformed number", 1, 1},
		{`0x`, "malformed number", 1, 1},
		{`a.`, "expected a field name", 1, 3},
		{`a.b()`, "method calls are not supported", 1, 3},
		{`"x"(1)`, "only named functions", 1, 4},
		{`f(1 2)`, `expected , or ")"`, 1, 5},
		{`[1 2]`, `expected , or "]"`, 1, 4},
		{`[1, 'a' => 2]`, "mixes keyed", 1, 5},
		{`['a' => 2, 1]`, "mixes keyed", 1, 12},
		{`{a 1}`, "expected : after the key", 1, 4},
		{`{a: 1 b: 2}`, `expected , or "}"`, 1, 7},
		{`{[1]: 2}`, "expected a key", 1, 2},
		{`a ? b`, `expected ":"`, 1, 6},
		{`and`, "unexpected and", 1, 1},
		{`a[1`, `expected "]"`, 1, 4},
		{"a +\n  )", `unexpected ")"`, 2, 3},
		{strings.Repeat("(", 300) + "1" + strings.Repeat(")", 300), "nested too deeply", 1, 0},
		{strings.Repeat("!", 300) + "1", "nested too deeply", 1, 0},
		{strings.Repeat("a ?? ", 300) + "1", "nested too deeply", 1, 0},
	}
	for _, tt := range tests {
		_, err := Parse(tt.src)
		var ee *Error
		if !errors.As(err, &ee) {
			t.Errorf("%q: error %v is not *Error", tt.src, err)
			continue
		}
		if !errors.Is(err, ErrSyntax) || !strings.Contains(err.Error(), tt.msg) {
			t.Errorf("%q: error %q, want %q", tt.src, err, tt.msg)
		}
		if ee.Line != tt.line || (tt.col > 0 && ee.Col != tt.col) {
			t.Errorf("%q: at %d:%d, want %d:%d", tt.src, ee.Line, ee.Col, tt.line, tt.col)
		}
	}
}

func TestParseList(t *testing.T) {
	xs, err := ParseList(` "a", f(1, 2) , [3, 4], `)
	if err != nil {
		t.Fatal(err)
	}
	if len(xs) != 3 || xs[0].String() != `"a"` || xs[1].String() != `f(1, 2)` || xs[2].String() != `[3, 4]` {
		t.Fatalf("list = %v", xs)
	}
	if c := xs[1].Calls(); len(c) != 1 || c[0].Name != "f" || c[0].Offset != 6 {
		t.Errorf("calls = %+v", c)
	}
	if xs, err := ParseList("  "); err != nil || len(xs) != 0 {
		t.Errorf("blank list = %v, %v", xs, err)
	}
	if _, err := ParseList(`1 2`); err == nil || !strings.Contains(err.Error(), "expected , or the end") {
		t.Errorf("err = %v", err)
	}
	if _, err := ParseList(`1, )`); err == nil {
		t.Error("bad element parsed")
	}
	if _, err := ParseList(`"x`); err == nil {
		t.Error("bad token parsed")
	}
	// Evaluation errors point into the whole list.
	xs, _ = ParseList(`1, nope`)
	_, err = xs[1].Eval(context.Background(), Map{})
	var ee *Error
	if !errors.As(err, &ee) || ee.Offset != 3 {
		t.Errorf("err = %#v", err)
	}
}

func TestExprAccessors(t *testing.T) {
	x, _ := Parse(`$user`)
	if name, ok := x.Ident(); !ok || name != "user" {
		t.Errorf("Ident = %q, %v", name, ok)
	}
	x, _ = Parse(`user.name`)
	if _, ok := x.Ident(); ok {
		t.Error("a field is not an ident")
	}
	if x.String() != "user.name" {
		t.Errorf("String = %q", x.String())
	}
	x, _ = Parse(`missing`)
	if v, err := x.EvalOrNil(context.Background(), nil); v != nil || err != nil {
		t.Errorf("EvalOrNil = %v, %v", v, err)
	}
	if _, err := x.Eval(context.Background(), nil); !errors.Is(err, ErrUndefined) {
		t.Errorf("nil env Eval = %v", err)
	}
	x, _ = Parse(`upper("a")`)
	if v, err := x.Eval(context.Background(), nil); v != "A" || err != nil {
		t.Errorf("builtin with nil env = %v, %v", v, err)
	}
}

func TestValues(t *testing.T) {
	type tc struct {
		v      any
		truthy bool
		str    string
	}
	for _, c := range []tc{
		{nil, false, ""}, {true, true, "true"}, {false, false, "false"}, {"", false, ""}, {"0", true, "0"},
		{0, false, "0"}, {1, true, "1"}, {0.0, false, "0"}, {1e21, true, "1e+21"}, {1e-7, true, "1e-07"}, {0.25, true, "0.25"},
		{int64(-2), true, "-2"}, {json.Number("0"), false, "0"}, {json.Number("x"), true, "x"}, {[]any{}, false, "[]"},
		{[]any{1}, true, "[1]"}, {map[string]any{}, false, "map[]"}, {katana.HTML(""), false, ""}, {katana.HTML("<b>"), true, "<b>"},
		{at, true, "2026-03-04 05:06:07"}, {stringer{}, false, "<s>"}, {&user{}, true, "&{ []}"}, {uint8(3), true, "3"}, {float32(1.5), true, "1.5"},
	} {
		if Truthy(c.v) != c.truthy {
			t.Errorf("Truthy(%#v) = %v", c.v, !c.truthy)
		}
		if s := ToString(c.v); s != c.str {
			t.Errorf("ToString(%#v) = %q, want %q", c.v, s, c.str)
		}
	}
	for _, v := range []any{int16(1), int32(1), uint(1), uint16(1), uint32(1), uint64(1)} {
		if n, ok := ToInt(v); !ok || n != 1 {
			t.Errorf("ToInt(%T) = %v %v", v, n, ok)
		}
	}
	if n, ok := ToInt(uint64(1 << 63)); !ok || n == 0 {
		t.Errorf("ToInt(huge) = %v %v", n, ok)
	}
	if _, ok := ToInt(json.Number("1e400")); ok {
		t.Error("ToInt of an infinite number")
	}
	if _, ok := ToInt(list()); ok {
		t.Error("ToInt of a list")
	}
	if f, ok := ToFloat(katana.HTML(" 2 ")); !ok || f != 2 {
		t.Errorf("ToFloat = %v %v", f, ok)
	}
	if _, ok := ToFloat("x"); ok {
		t.Error("ToFloat of text")
	}
	// Equal and Identical across kinds.
	if !Equal(uint64(3), 3.0) || Equal(1, "1") || Equal("a", 1) || Equal(true, 1) || !Equal(at, at.In(time.FixedZone("X", 3600))) ||
		Equal(at, 1) || Equal([]any{1}, []any{2}) || Equal(map[string]any{"a": 1}, map[string]any{"b": 1}) ||
		Equal(map[string]any{"a": 1}, []any{}) || !Equal(stringer{}, stringer{}) || Identical(1, 1.0) || !Identical("a", katana.HTML("a")) {
		t.Error("Equal/Identical")
	}
	if c, err := Compare(json.Number("2"), 1.5); err != nil || c != 1 {
		t.Errorf("Compare = %v %v", c, err)
	}
	if c, _ := Compare(1.5, 1.5); c != 0 {
		t.Error("Compare equal floats")
	}
	if _, err := Compare(0.0/zero(), 1.0); err == nil {
		t.Error("Compare NaN")
	}
	if c, _ := Compare(at, at.Add(time.Second)); c != -1 {
		t.Error("Compare times")
	}
	if _, err := Binary("^", 1, 2); err == nil {
		t.Error("unknown operator")
	}
	for _, op := range []string{"<", "<=", ">", ">="} {
		if _, err := Binary(op, 1, "a"); err == nil {
			t.Errorf("%s across kinds", op)
		}
	}
}

func zero() float64 { return 0 }

func list() []any { return []any{1} }

func TestFieldIndexIterate(t *testing.T) {
	maps := []any{
		map[string]string{"a": "x"}, map[string]int{"a": 1}, map[string]float64{"a": 1}, map[string]bool{"a": true},
		map[string][]any{"a": {1}}, map[string]map[string]any{"a": {"b": 1}},
	}
	for _, m := range maps {
		if _, ok, err := Field(m, "a"); !ok || err != nil {
			t.Errorf("Field(%T) = %v %v", m, ok, err)
		}
		if _, ok, err := Field(m, "A"); !ok || err != nil {
			t.Errorf("Field(%T, A) = %v %v", m, ok, err)
		}
		if _, ok, _ := Field(m, "zz"); ok {
			t.Errorf("Field(%T, zz) found", m)
		}
		if _, ok, err := Index(m, "a"); !ok || err != nil {
			t.Errorf("Index(%T) = %v %v", m, ok, err)
		}
		if n, ok := Len(m); !ok || n != 1 {
			t.Errorf("Len(%T) = %v", m, n)
		}
		var keys []any
		if err := Iterate(m, func(k, _ any) error { keys = append(keys, k); return nil }); err != nil || len(keys) != 1 {
			t.Errorf("Iterate(%T) = %v %v", m, keys, err)
		}
	}
	if v, ok, err := Index(map[string]any{"1": "one"}, 1); v != "one" || !ok || err != nil {
		t.Errorf("numeric map key = %v %v %v", v, ok, err)
	}
	lists := []any{[]any{1}, []string{"a"}, []int{1}, []int64{1}, []float64{1}, []bool{true}, []map[string]any{{}},
		[]katana.HTML{"<b>"}, []time.Time{at}}
	for _, l := range lists {
		if v, ok, err := Index(l, 0); v == nil || !ok || err != nil {
			t.Errorf("Index(%T) = %v %v %v", l, v, ok, err)
		}
		if n, ok := Len(l); !ok || n != 1 {
			t.Errorf("Len(%T) = %v", l, n)
		}
		calls := 0
		if err := Iterate(l, func(k, v any) error { calls++; return nil }); err != nil || calls != 1 {
			t.Errorf("Iterate(%T) = %v %v", l, calls, err)
		}
	}
	if n, ok := Len(lenType(4)); !ok || n != 4 {
		t.Error("Len of a Len() value")
	}
	if _, ok := Len(3); ok {
		t.Error("Len of an int")
	}
	var got []any
	_ = Iterate(3, func(k, _ any) error { got = append(got, k); return nil })
	if len(got) != 3 || got[2] != 2 {
		t.Errorf("Iterate(3) = %v", got)
	}
	if err := Iterate(nil, func(any, any) error { return errors.New("called") }); err != nil {
		t.Error("Iterate(nil) called fn")
	}
	if err := Iterate("abc", nil); !errors.Is(err, ErrType) {
		t.Errorf("Iterate(string) = %v", err)
	}
	stop := errors.New("stop")
	if err := Iterate([]any{1, 2}, func(any, any) error { return stop }); !errors.Is(err, stop) {
		t.Error("Iterate does not stop")
	}
	if err := Iterate(2, func(any, any) error { return stop }); !errors.Is(err, stop) {
		t.Error("Iterate(int) does not stop")
	}
	if err := Iterate(map[string]any{"a": 1}, func(any, any) error { return stop }); !errors.Is(err, stop) {
		t.Error("Iterate(map) does not stop")
	}
	if _, _, err := Index(map[string]any{}, []any{}); !errors.Is(err, ErrType) {
		t.Error("Index with a list key")
	}
}

type lenType int

func (l lenType) Len() int { return int(l) }

func TestFuncOf(t *testing.T) {
	ctx := context.Background()
	fns := []struct {
		fn   any
		args []any
		want any
	}{
		{Func(func(context.Context, []any) (any, error) { return 1, nil }), nil, 1},
		{func(context.Context, []any) (any, error) { return 2, nil }, nil, 2},
		{func(_ context.Context, a ...any) (any, error) { return len(a), nil }, []any{1, 2}, 2},
		{func(a ...any) any { return len(a) }, []any{1}, 1},
		{func(a ...any) (any, error) { return len(a), nil }, nil, 0},
		{func() any { return "x" }, nil, "x"},
		{func() (any, error) { return "y", nil }, nil, "y"},
		{func(a any) any { return a }, []any{3}, 3},
		{func(a any) (any, error) { return a, nil }, []any{4}, 4},
		{func(a any) string { return ToString(a) }, []any{5}, "5"},
		{func(a any) bool { return a == nil }, []any{nil}, true},
		{func(s string) string { return s + "!" }, []any{6}, "6!"},
		{func(s string) (string, error) { return s, nil }, []any{"z"}, "z"},
		{func(s string) bool { return s == "" }, []any{""}, true},
	}
	for i, f := range fns {
		fn, err := FuncOf(f.fn)
		if err != nil {
			t.Fatalf("%d: %v", i, err)
		}
		got, err := fn(ctx, f.args)
		if err != nil || !Identical(got, f.want) {
			t.Errorf("%d: %T = %v, %v", i, f.fn, got, err)
		}
	}
	for _, bad := range []any{nil, 1, func(int) int { return 0 }} {
		if _, err := FuncOf(bad); !errors.Is(err, ErrFuncShape) {
			t.Errorf("FuncOf(%T) = %v", bad, err)
		}
	}
	one, _ := FuncOf(func(a any) any { return a })
	if _, err := one(ctx, nil); err == nil {
		t.Error("arity not checked")
	}
	zeroArg, _ := FuncOf(func() any { return 1 })
	if _, err := zeroArg(ctx, []any{1}); err == nil {
		t.Error("arity not checked")
	}
	zeroArgErr, _ := FuncOf(func() (any, error) { return 1, nil })
	if _, err := zeroArgErr(ctx, []any{1}); err == nil {
		t.Error("arity not checked")
	}
	if _, err := Funcs(map[string]any{"ok": func() any { return 1 }, "bad": 3}); err == nil || !strings.Contains(err.Error(), "function bad") {
		t.Errorf("Funcs = %v", err)
	}
	if fs, err := Funcs(map[string]any{"ok": func() any { return 1 }}); err != nil || len(fs) != 1 {
		t.Errorf("Funcs = %v %v", fs, err)
	}
}

func TestBuiltinNames(t *testing.T) {
	names := Builtins()
	for _, want := range []string{"count", "date", "default", "e", "empty", "isset", "json", "upper"} {
		found := false
		for _, n := range names {
			found = found || n == want
		}
		if !found {
			t.Errorf("Builtins lacks %s", want)
		}
	}
	if _, ok := Builtin("isset"); ok {
		t.Error("isset is a special form, not a Func")
	}
	if f, ok := Builtin("upper"); !ok || f == nil {
		t.Error("Builtin(upper)")
	}
	if !IsSpecialForm("default") || IsSpecialForm("upper") {
		t.Error("IsSpecialForm")
	}
	if FormatDate(at, `\Y\`) != "Y" {
		t.Errorf("FormatDate escape = %q", FormatDate(at, `\Y\`))
	}
	if NumberFormat(999.999, 2, ".", ",") != "1,000.00" {
		t.Error("NumberFormat carry")
	}
	if s := FormatDate(time.Date(2026, 1, 11, 13, 0, 0, 0, time.UTC), "jS g a H N"); s != "11th 1 pm 13 7" {
		t.Errorf("FormatDate = %q", s)
	}
	for d, suf := range map[int]string{1: "st", 2: "nd", 3: "rd", 4: "th", 22: "nd", 13: "th"} {
		if ordinalSuffix(d) != suf {
			t.Errorf("ordinalSuffix(%d)", d)
		}
	}
	if s := FormatDate(time.Date(2026, 1, 1, 0, 0, 0, 0, time.FixedZone("X", 3600)), "p W"); s != "+01:00 01" {
		t.Errorf("FormatDate zone = %q", s)
	}
}

func BenchmarkEval(b *testing.B) {
	x, err := Parse(`user.name + " has " + count(items) + " items" + (count(items) > 2 ? "!" : "")`)
	if err != nil {
		b.Fatal(err)
	}
	e := Map{Vars: map[string]any{"user": map[string]any{"name": "Ann"}, "items": []any{1, 2, 3}}}
	ctx := context.Background()
	b.ReportAllocs()
	for b.Loop() {
		if _, err := x.Eval(ctx, e); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkParse(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		if _, err := Parse(`a.b[c] + f(1, "x") * 2 > 3 ? m ?? n : [1, 2]`); err != nil {
			b.Fatal(err)
		}
	}
}
