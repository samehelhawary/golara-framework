package katana

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"
)

// U spells \u escapes as #: U("#0022") is a backslash, u, 0022.
func U(s string) string { return strings.ReplaceAll(s, "#", `\`+"u") }

func jsOf(t *testing.T, v any, flags ...JSONFlag) string {
	t.Helper()
	h, err := JSFrom(v, flags...)
	if err != nil {
		t.Fatal(err)
	}
	return string(h)
}

// Source: SupportJsTest::testScalars
func TestJsScalars(t *testing.T) {
	eq(t, jsOf(t, false), "false")
	eq(t, jsOf(t, true), "true")
	eq(t, jsOf(t, 1), "1")
	eq(t, jsOf(t, 1.1), "1.1")
	eq(t, jsOf(t, []int{}), "[]")
	eq(t, jsOf(t, map[string]int{}), "{}")
	eq(t, jsOf(t, nil), "null")
	eq(t, jsOf(t, "Hello world"), "'Hello world'")
	eq(t, jsOf(t, "Hèlló world"), "'Hèlló world'")
	eq(t, jsOf(t, `<div class="foo">'quoted html'</div>`),
		U(`'#003Cdiv class=#0022foo#0022#003E#0027quoted html#0027#003C\/div#003E'`))
}

// Source: SupportJsTest::testArrays
func TestJsArrays(t *testing.T) {
	eq(t, jsOf(t, []string{"hello", "world"}), U(`JSON.parse('[#0022hello#0022,#0022world#0022]')`))
	eq(t, jsOf(t, map[string]string{"bar": "world", "foo": "hello"}), U(`JSON.parse('{#0022bar#0022:#0022world#0022,#0022foo#0022:#0022hello#0022}')`))
}

// Source: SupportJsTest::testObjects
func TestJsObjects(t *testing.T) {
	v := struct {
		Foo string `json:"foo"`
		Bar string `json:"bar"`
	}{"hello", "world"}
	eq(t, jsOf(t, v), U(`JSON.parse('{#0022foo#0022:#0022hello#0022,#0022bar#0022:#0022world#0022}')`))
}

type jsonSelf struct{ Foo string }

func (jsonSelf) MarshalJSON() ([]byte, error) { return []byte(`{"foo":"hello","bar":"world"}`), nil }

type jsonString struct{}

func (jsonString) MarshalJSON() ([]byte, error) { return []byte(`"hi"`), nil }

type htmlOnly struct{}

func (htmlOnly) ToHTML() HTML { return "<p>Hello, World!</p>" }

type htmlJSON struct{ jsonSelf }

func (htmlJSON) ToHTML() HTML { return "<p>Hello, World!</p>" }

type jsSelf struct{}

func (jsSelf) ToJS() HTML { return "window.x" }

type color string

type level int

// Source: SupportJsTest::testJsonSerializable
// Source: SupportJsTest::testJsonable
// Source: SupportJsTest::testArrayable
// Source: SupportJsTest::testHtmlable
// Source: SupportJsTest::testBackedEnums
func TestJsMarshalers(t *testing.T) {
	want := U(`JSON.parse('{#0022foo#0022:#0022hello#0022,#0022bar#0022:#0022world#0022}')`)
	eq(t, jsOf(t, jsonSelf{Foo: "not hello"}), want)
	eq(t, jsOf(t, htmlOnly{}), U(`'#003Cp#003EHello, World!#003C\/p#003E'`))
	eq(t, jsOf(t, HTML("<b>")), U(`'#003Cb#003E'`))
	eq(t, jsOf(t, htmlJSON{}), want)
	eq(t, jsOf(t, jsonString{}), U(`JSON.parse('#0022hi#0022')`))
	eq(t, jsOf(t, color("Hello world")), "'Hello world'")
	eq(t, jsOf(t, level(2)), "2")
	eq(t, jsOf(t, jsSelf{}), "window.x")
	d := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	eq(t, jsOf(t, d), U(`JSON.parse('#00222026-01-02T03:04:05Z#0022')`))
	eq(t, jsOf(t, []int{1, 2}, JSONPretty), `JSON.parse('[\n    1,\n    2\n]')`)
	if _, err := JSFrom(func() {}); err == nil {
		t.Error("a func encodes")
	}
}

// Source: BladeJsonTest::testStatementIsCompiledWithSafeDefaultEncodingOptions
// Source: BladeJsonTest::testEncodingOptionsCanBeOverwritten
func TestJSON(t *testing.T) {
	render := func(v any, flags ...JSONFlag) string {
		w := NewWriter(context.Background())
		JSON(w, v, flags...)
		if w.Err() != nil {
			return "error: " + w.Err().Error()
		}
		return w.String()
	}
	v := map[string]any{"a": `<b>'x'&"y"</b>`, "p": "a/b", "u": "é😀"}
	eq(t, render(v), U(`{"a":"#003Cb#003E#0027x#0027#0026#0022y#0022#003C\/b#003E","p":"a\/b","u":"#00e9#d83d#de00"}`))
	eq(t, render(v, JSONUnescapedSlashes|JSONUnescapedUnicode), `{"a":"<b>'x'&\"y\"</b>","p":"a/b","u":"é😀"}`)
	eq(t, render([]any{1, []string{"a"}, map[string]int{"k": 2}, nil, true}, JSONForceObject),
		`{"0":1,"1":{"0":"a"},"2":{"k":2},"3":null,"4":true}`)
	eq(t, render(map[string][]int{"a": {1, 2}}, JSONPretty), "{\n    \"a\": [\n        1,\n        2\n    ]\n}")
	eq(t, render([]int{}, JSONPretty), "[]")
	eq(t, render("tab\tnl\n"+string(rune(0x2028))), U(`"tab\tnl\n#2028"`))
	eq(t, render(make(chan int))[:6], "error:")
}

type money int

type moneyList []money

func TestStringable(t *testing.T) {
	t.Cleanup(resetStringables)
	// Source: BladeEchoHandlerTest::testBladeHandlerCanInterceptRegularEchos
	// Source: BladeEchoHandlerTest::testBladeHandlerCanInterceptRawEchos
	// Source: BladeEchoHandlerTest::testBladeHandlerCanInterceptEscapedEchos
	// Source: BladeEchoHandlerTest::testHandlerLogicWorksCorrectly
	Stringable(func(m money) string { return "$" + strconv.Itoa(int(m)) + "<" })
	w := NewWriter(context.Background())
	Escape(w, money(5))
	w.Raw("|")
	Unescaped(w, money(6))
	eq(t, w.String(), "$5&lt;|$6<")

	// Source: BladeEchoHandlerTest::testHandlerWorksWithIterables
	Stringable(func(l moneyList) string {
		s := make([]string, len(l))
		for i, m := range l {
			s[i] = strconv.Itoa(int(m))
		}
		return strings.Join(s, ", ")
	})
	w.Reset(context.Background())
	Escape(w, moneyList{1, 2, 3})
	eq(t, w.String(), "1, 2, 3")

	// A later handler for the same type wins; interfaces match too.
	Stringable(func(m money) string { return "M" })
	Stringable(func(e error) string { return "handled: " + e.Error() })
	w.Reset(context.Background())
	Escape(w, money(1))
	Escape(w, errors.New("x"))
	eq(t, w.String(), "Mhandled: x")

	// Source: BladeEchoHandlerTest::testHandlerWorksWithNonStringables
	w.Reset(context.Background())
	Escape(w, "foo"+"bar")
	Escape(w, 1+2)
	Unescaped(w, "&nbsp;")
	Escape(w, HTML("<i>"))
	eq(t, w.String(), "foobar3&nbsp;<i>")
	if n := testing.AllocsPerRun(100, func() { w.Reset(context.Background()); Escape(w, "x"); Escape(w, 7) }); n != 0 {
		t.Errorf("echo allocates %v times with handlers", n)
	}
}

// Source: BladeJsTest::testStatementIsCompiledWithoutAnyOptions (runtime)
func TestJSWriter(t *testing.T) {
	w := NewWriter(context.Background())
	JS(w, "a'b")
	JS(w, []int{1}, JSONForceObject)
	eq(t, w.String(), U(`'a#0027b'JSON.parse('{#00220#0022:1}')`))
	JS(w, func() {})
	if w.Err() == nil {
		t.Error("JS of a func does not fail")
	}
}

func TestDump(t *testing.T) {
	w := NewWriter(context.Background())
	Dump(w, "<a>", []int{1})
	eq(t, w.String(), `<pre class="katana-dump">&quot;&lt;a&gt;&quot;</pre><pre class="katana-dump">[]int{1}</pre>`)
	eq(t, ErrDumped.Error(), "katana: @dd stopped the render")
	var _ json.Marshaler = jsonSelf{}
}
