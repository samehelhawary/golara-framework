package http

import (
	"encoding/json"
	stderrors "errors"
	stdhttp "net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/errors"
)

func TestDecodeBrackets(t *testing.T) {
	tests := []struct {
		name  string
		query string
		want  string
	}{
		{"plain", "a=1&b=2", `{"a":"1","b":"2"}`},
		{"last wins", "a=1&a=2", `{"a":"2"}`},
		{"list", "a[]=1&a[]=2", `{"a":["1","2"]}`},
		{"map", "u[name]=x&u[age]=3", `{"u":{"age":"3","name":"x"}}`},
		{"nested list", "u[tags][]=a&u[tags][]=b", `{"u":{"tags":["a","b"]}}`},
		{"indexed", "a[1]=y&a[0]=x", `{"a":["x","y"]}`},
		{"sparse stays map", "a[0]=x&a[2]=z", `{"a":{"0":"x","2":"z"}}`},
		{"malformed", "a[b=1", `{"a[b":"1"}`},
		{"empty value", "a=", `{"a":""}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := newCtx(t, req("GET", "/?"+tt.query, nil))
			got, _ := json.Marshal(c.QueryAll())
			if string(got) != tt.want {
				t.Errorf("got %s, want %s", got, tt.want)
			}
		})
	}
}

func TestInputSources(t *testing.T) {
	// Source: HttpRequestTest::testInputMethod, testQueryMethod, testPostMethod, testJsonRequestFillsRequestBodyParams
	t.Run("query", func(t *testing.T) {
		c, _ := newCtx(t, req("GET", "/?name=Taylor&user[age]=30", nil))
		if c.Input("name") != "Taylor" || c.Input("user.age") != "30" || c.Input("missing", "def") != "def" {
			t.Errorf("query input wrong: %v", c.All())
		}
		if c.Query("name") != "Taylor" || c.Query("nope", "x") != "x" {
			t.Error("Query getter wrong")
		}
		if v, ok := c.QueryValue("user"); !ok || v.(map[string]any)["age"] != "30" {
			t.Error("QueryValue wrong")
		}
	})
	t.Run("form body wins over query", func(t *testing.T) {
		c, _ := newCtx(t, formReq("POST", "/?name=query&only=q", "name=body&tags[]=a&tags[]=b"))
		if c.Input("name") != "body" || c.Input("only") != "q" {
			t.Errorf("merge precedence wrong: %v", c.All())
		}
		if got := c.Input("tags.1"); got != "b" {
			t.Errorf("tags.1 = %v", got)
		}
	})
	t.Run("json", func(t *testing.T) {
		c, _ := newCtx(t, jsonReq("POST", "/?q=1", `{"user":{"name":"Taylor","roles":["admin"]},"n":5}`))
		if c.Input("user.name") != "Taylor" || c.Input("user.roles.0") != "admin" || c.Integer("n") != 5 || c.Input("q") != "1" {
			t.Errorf("json input wrong: %v", c.All())
		}
		if m, ok := c.JSONBody().(map[string]any); !ok || m["n"] != float64(5) {
			t.Errorf("JSONBody = %v", c.JSONBody())
		}
	})
	t.Run("json top-level list", func(t *testing.T) {
		// Source: HttpRequestTest::testJSONMethodDecodesTopLevelZero
		c, _ := newCtx(t, jsonReq("POST", "/", `["a","b"]`))
		if c.Input("1") != "b" {
			t.Errorf("list body = %v", c.All())
		}
	})
	t.Run("json scalar and empty", func(t *testing.T) {
		// Source: HttpRequestTest::testItDoesNotGenerateJsonErrorsForEmptyContent
		c, _ := newCtx(t, jsonReq("POST", "/", ``))
		if err := c.ParseInput(); err != nil || len(c.All()) != 0 {
			t.Errorf("empty JSON: err=%v all=%v", err, c.All())
		}
		c2, _ := newCtx(t, jsonReq("POST", "/", `0`))
		if c2.JSONBody() != float64(0) || len(c2.All()) != 0 {
			t.Errorf("scalar JSON: %v", c2.JSONBody())
		}
	})
	t.Run("malformed json", func(t *testing.T) {
		c, _ := newCtx(t, jsonReq("POST", "/", `{"a":`))
		err := c.ParseInput()
		if errors.StatusOf(err) != 400 {
			t.Errorf("ParseInput = %v, want 400", err)
		}
		if c.Input("a") != nil {
			t.Error("malformed body should read as empty")
		}
	})
	t.Run("too large", func(t *testing.T) {
		c, _ := newCtx(t, jsonReq("POST", "/", `{"a":"`+strings.Repeat("x", 100)+`"}`))
		c.SetMaxBodyBytes(10)
		if err := c.ParseInput(); errors.StatusOf(err) != 413 {
			t.Errorf("ParseInput = %v, want 413", err)
		}
		f, _ := newCtx(t, formReq("POST", "/", "a="+strings.Repeat("x", 100)))
		f.SetMaxBodyBytes(10)
		if err := f.ParseInput(); errors.StatusOf(err) != 413 {
			t.Errorf("form ParseInput = %v, want 413", err)
		}
	})
	t.Run("default max body", func(t *testing.T) {
		old := DefaultMaxBodyBytes
		DefaultMaxBodyBytes = 5
		t.Cleanup(func() { DefaultMaxBodyBytes = old })
		c, _ := newCtx(t, jsonReq("POST", "/", `{"a":"long"}`))
		if err := c.ParseInput(); errors.StatusOf(err) != 413 {
			t.Errorf("ParseInput = %v", err)
		}
	})
	t.Run("malformed form", func(t *testing.T) {
		c, _ := newCtx(t, formReq("POST", "/", "a=%zz"))
		if err := c.ParseInput(); errors.StatusOf(err) != 400 {
			t.Errorf("ParseInput = %v, want 400", err)
		}
	})
	t.Run("unknown content type is ignored", func(t *testing.T) {
		c, _ := newCtx(t, req("POST", "/", strings.NewReader("raw"), "Content-Type", "text/plain"))
		if err := c.ParseInput(); err != nil || len(c.All()) != 0 {
			t.Errorf("text body: err=%v all=%v", err, c.All())
		}
	})
}

func TestInputPresence(t *testing.T) {
	// Source: HttpRequestTest::testHasMethod, testMissingMethod, testHasAnyMethod,
	// testFilledMethod, testIsNotFilledMethod, testFilledAnyMethod, testNullValues
	c, _ := newCtx(t, jsonReq("POST", "/", `{"name":"Taylor","age":"","city":null,"foo":{"bar":null,"baz":""},"empty":[],"zero":"0","spaces":"  "}`))
	tests := []struct {
		name string
		got  bool
		want bool
	}{
		{"Has name", c.Has("name"), true},
		{"Has many", c.Has("name", "age", "city"), true},
		{"Has nested null", c.Has("foo.bar"), true},
		{"Has missing", c.Has("name", "nope"), false},
		{"HasAny", c.HasAny("nope", "age"), true},
		{"HasAny none", c.HasAny("nope", "nada"), false},
		{"Missing", c.Missing("nope"), true},
		{"Missing present", c.Missing("name"), false},
		{"Filled name", c.Filled("name"), true},
		{"Filled zero", c.Filled("zero"), true},
		{"Filled empty", c.Filled("age"), false},
		{"Filled spaces", c.Filled("spaces"), false},
		{"Filled null", c.Filled("city"), false},
		{"Filled empty list", c.Filled("empty"), false},
		{"Filled missing", c.Filled("nope"), false},
		{"AnyFilled", c.AnyFilled("age", "name"), true},
		{"AnyFilled none", c.AnyFilled("age", "city"), false},
		{"IsNotFilled", c.IsNotFilled("age", "city", "foo.baz"), true},
		{"IsNotFilled false", c.IsNotFilled("age", "name"), false},
	}
	for _, tt := range tests {
		if tt.got != tt.want {
			t.Errorf("%s = %v, want %v", tt.name, tt.got, tt.want)
		}
	}
}

func TestTypedGetters(t *testing.T) {
	// Source: HttpRequestTest::testStringMethod, testBooleanMethod, testIntegerMethod,
	// testFloatMethod, testDateMethod (InteractsWithData contracts)
	c, _ := newCtx(t, jsonReq("POST", "/", `{"int":"123","intish":"12abc","neg":"-7","word":"abc","float":"1.5e2","num":42,"t":"true","on":"on","yes":"YES","one":1,"f":"false","zero":"0","b":true,"date":"2026-12-09","dt":"09/12/2026 10:00","list":[1,2],"blank":""}`))
	ints := map[string]int{"int": 123, "intish": 12, "neg": -7, "word": 0, "num": 42, "b": 1, "list": 1, "blank": 0}
	for k, want := range ints {
		if got := c.Integer(k); got != want {
			t.Errorf("Integer(%s) = %d, want %d", k, got, want)
		}
	}
	if c.Integer("missing", 9) != 9 || c.Integer("missing") != 0 {
		t.Error("Integer default wrong")
	}
	floats := map[string]float64{"float": 150, "int": 123, "word": 0, "num": 42, "intish": 12}
	for k, want := range floats {
		if got := c.Float(k); got != want {
			t.Errorf("Float(%s) = %v, want %v", k, got, want)
		}
	}
	if c.Float("missing", 2.5) != 2.5 || c.Float("missing") != 0 {
		t.Error("Float default wrong")
	}
	bools := map[string]bool{"t": true, "on": true, "yes": true, "one": true, "b": true, "f": false, "zero": false, "word": false, "blank": false}
	for k, want := range bools {
		if got := c.Boolean(k); got != want {
			t.Errorf("Boolean(%s) = %v, want %v", k, got, want)
		}
	}
	if !c.Boolean("missing", true) || c.Boolean("missing") {
		t.Error("Boolean default wrong")
	}
	if c.InputString("num") != "42" || c.InputString("b") != "1" || c.InputString("list") != "" || c.InputString("missing", "d") != "d" {
		t.Error("InputString conversions wrong")
	}

	d, err := c.Date("date", "", nil)
	if err != nil || !d.Equal(time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("Date = %v, %v", d, err)
	}
	cairo := time.FixedZone("EET", 2*3600)
	d2, err := c.Date("dt", "02/01/2006 15:04", cairo)
	if err != nil || d2.Hour() != 10 || d2.Location() != cairo {
		t.Errorf("Date with layout = %v, %v", d2, err)
	}
	if z, err := c.Date("blank", "", nil); err != nil || !z.IsZero() {
		t.Error("blank date should be zero")
	}
	if _, err := c.Date("word", "", nil); err == nil {
		t.Error("unparseable date should fail")
	}
}

func TestAllOnlyExceptKeys(t *testing.T) {
	// Source: HttpRequestTest::testAllMethod, testKeysMethod, testOnlyMethod, testExceptMethod
	c, _ := newCtx(t, jsonReq("POST", "/?q=1", `{"name":"Taylor","age":null,"developer":{"name":"Taylor","skills":["php"]}}`))
	if got := c.Keys(); !reflect.DeepEqual(got, []string{"age", "developer", "name", "q"}) {
		t.Errorf("Keys = %v", got)
	}
	only := c.Only("name", "developer.skills", "missing")
	want := map[string]any{"name": "Taylor", "developer": map[string]any{"skills": []any{"php"}}}
	if !reflect.DeepEqual(only, want) {
		t.Errorf("Only = %v", only)
	}
	except := c.Except("developer.name", "q", "age")
	want = map[string]any{"name": "Taylor", "developer": map[string]any{"skills": []any{"php"}}}
	if !reflect.DeepEqual(except, want) {
		t.Errorf("Except = %v", except)
	}
	// All returns a copy.
	c.All()["name"] = "changed"
	if c.Input("name") != "Taylor" {
		t.Error("All must not alias the input")
	}
}

func TestMerge(t *testing.T) {
	// Source: HttpRequestTest::testMergeMethod, testMergeIfMissingMethod,
	// testMergeMethodTreatsAsterisksAsLiteralKeys
	c, _ := newCtx(t, req("GET", "/?name=Taylor", nil))
	c.Merge(map[string]any{"buddy": "Dayle", "*": "star"})
	if c.Input("buddy") != "Dayle" || c.Input("name") != "Taylor" || c.All()["*"] != "star" {
		t.Errorf("Merge: %v", c.All())
	}
	c.MergeIfMissing(map[string]any{"name": "Other", "city": "Cairo"})
	if c.Input("name") != "Taylor" || c.Input("city") != "Cairo" {
		t.Errorf("MergeIfMissing: %v", c.All())
	}
	j, _ := newCtx(t, jsonReq("POST", "/", `{"a":1}`))
	j.Merge(map[string]any{"b": 2})
	if j.Integer("a") != 1 || j.Integer("b") != 2 {
		t.Error("Merge on JSON body failed")
	}
}

func TestInputOptions(t *testing.T) {
	// Source: Foundation\Http\Middleware\TrimStrings and ConvertEmptyStringsToNull behaviour
	c, _ := newCtx(t, jsonReq("POST", "/?q=%20x%20&e=", `{"name":"  Taylor ","password":" secret ","blank":"   ","nested":{"a":" b ","list":[" c ",""]}}`))
	if c.Input("name") != "  Taylor " {
		t.Fatal("input must be raw before options are set")
	}
	c.SetInputOptions(InputOptions{Trim: true, TrimExcept: []string{"password"}, EmptyToNil: true})
	if c.InputOptions().TrimExcept[0] != "password" {
		t.Error("InputOptions not stored")
	}
	checks := map[string]any{
		"name": "Taylor", "password": " secret ", "blank": nil,
		"nested.a": "b", "nested.list.0": "c", "nested.list.1": nil,
		"q": "x", "e": nil,
	}
	for k, want := range checks {
		if got := c.Input(k); got != want {
			t.Errorf("Input(%s) = %#v, want %#v", k, got, want)
		}
	}
	// The raw JSON body is untouched.
	if c.JSONBody().(map[string]any)["name"] != "  Taylor " {
		t.Error("options must not mutate the decoded JSON body")
	}

	f, _ := newCtx(t, formReq("POST", "/", "a=+x+&b="))
	f.SetInputOptions(InputOptions{Trim: true, EmptyToNil: true})
	if f.Input("a") != "x" || f.Input("b") != nil {
		t.Errorf("form options: %v", f.All())
	}
	f.ensureBody()
	f.SetInputOptions(InputOptions{})
	if f.Input("a") != " x " {
		t.Errorf("re-parse without options: %q", f.Input("a"))
	}
}

func TestBind(t *testing.T) {
	type payload struct {
		Name string `json:"name"`
		Age  int    `json:"age"`
	}
	c, _ := newCtx(t, jsonReq("POST", "/", `{"name":"Taylor","age":30}`))
	p, err := Bind[payload](c)
	if err != nil || p.Name != "Taylor" || p.Age != 30 {
		t.Errorf("Bind = %+v, %v", p, err)
	}
	if c.Input("name") != "Taylor" {
		t.Error("Bind must not consume the body")
	}

	bad, _ := newCtx(t, jsonReq("POST", "/", `{"name":`))
	if _, err := Bind[payload](bad); errors.StatusOf(err) != 400 {
		t.Errorf("malformed Bind = %v", err)
	}
	wrongType, _ := newCtx(t, jsonReq("POST", "/", `{"age":"x"}`))
	if _, err := Bind[payload](wrongType); errors.StatusOf(err) != 400 {
		t.Errorf("type mismatch Bind = %v", err)
	}
	form, _ := newCtx(t, formReq("POST", "/", "name=x"))
	if _, err := Bind[payload](form); errors.StatusOf(err) != 415 {
		t.Errorf("form Bind = %v", err)
	}
	empty, _ := newCtx(t, jsonReq("POST", "/", ""))
	if p, err := Bind[payload](empty); err != nil || p != (payload{}) {
		t.Errorf("empty Bind = %+v, %v", p, err)
	}
}

func TestLeadingFloat(t *testing.T) {
	tests := []struct {
		in      string
		intOnly bool
		want    float64
	}{
		{"  42abc", true, 42}, {"-3.7", true, -3}, {"+5", true, 5}, {"abc", false, 0},
		{"1.5e3x", false, 1500}, {"2e", false, 2}, {".5", false, 0.5}, {"7.", false, 7}, {"-", false, 0},
	}
	for _, tt := range tests {
		if got := leadingFloat(tt.in, tt.intOnly); got != tt.want {
			t.Errorf("leadingFloat(%q, %v) = %v, want %v", tt.in, tt.intOnly, got, tt.want)
		}
	}
	if intval(nil) != 0 || intval(int64(3)) != 3 || intval(map[string]any{}) != 0 || intval(struct{}{}) != 0 || intval(false) != 0 || intval([]any{}) != 0 {
		t.Error("intval edge cases")
	}
	if floatval(true) != 1 || boolval(1) != true || boolval(float64(1)) != true || boolval(nil) {
		t.Error("floatval/boolval edge cases")
	}
	if stringify(false) != "" || stringify(int64(4)) != "4" || stringify(json.Number("5")) != "5" || stringify(3) != "3" || stringify(time.Second) != "1s" || stringify(struct{ A int }{1}) != "{1}" || stringify(nil) != "" {
		t.Error("stringify edge cases")
	}
}

func TestBodyErrorWrapsCause(t *testing.T) {
	cause := stderrors.New("boom")
	err := bodyError(cause, "Bad.")
	if !stderrors.Is(err, cause) || errors.StatusOf(err) != 400 || err.Error() != "Bad." {
		t.Errorf("bodyError = %v", err)
	}
	if !slices.Contains([]string{"x"}, "x") {
		t.Fail()
	}
}

func TestTrimMatchesSourceRules(t *testing.T) {
	// Source: TrimStringsTest (invisible characters, wildcard except keys)
	c, _ := newCtx(t, formReq("POST", "/", "name=%E2%80%8B+Taylor%EF%BB%BF+&items[0][name]=+a+&items[0][note]=+b+&password=+secret+"))
	c.SetInputOptions(InputOptions{Trim: true, TrimExcept: []string{"password", "items.*.name"}})
	if got := c.InputString("name"); got != "Taylor" {
		t.Errorf("name = %q, want invisible characters trimmed", got)
	}
	if got := c.InputString("items.0.name"); got != " a " {
		t.Errorf("items.0.name = %q, want untouched (wildcard except)", got)
	}
	if got := c.InputString("items.0.note"); got != "b" {
		t.Errorf("items.0.note = %q, want trimmed", got)
	}
	if got := c.InputString("password"); got != " secret " {
		t.Errorf("password = %q, want untouched", got)
	}
}

func TestDeleteFormBodyIsParsed(t *testing.T) {
	req := httptest.NewRequest(stdhttp.MethodDelete, "/x?q=1", strings.NewReader("password=secret&q=2"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	c := AcquireCtx(httptest.NewRecorder(), req)
	defer ReleaseCtx(c)
	if got := c.InputString("password"); got != "secret" {
		t.Errorf("password = %q, want secret", got)
	}
	if got := c.R.Form["q"]; len(got) != 2 || got[0] != "2" || got[1] != "1" {
		t.Errorf("Form[q] = %v, want [2 1]", got)
	}
}
