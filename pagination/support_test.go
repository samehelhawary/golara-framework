package pagination

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	stdhttp "net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/katana"
)

// --- resolvers --------------------------------------------------------------

func TestDefaultResolversWithRequest(t *testing.T) {
	r := httptest.NewRequest("GET", "http://example.test/users/?page=3&cursor="+idCursor(7, true)+"&q=a+b&tags[]=x", nil)
	ctx := WithRequest(context.Background(), r)
	eq(t, "path", ResolveCurrentPath(ctx), "http://example.test/users")
	eq(t, "page", ResolveCurrentPage(ctx, "page"), 3)
	eq(t, "missing page", ResolveCurrentPage(ctx, "other"), 1)
	if c := ResolveCurrentCursor(ctx, "cursor"); c == nil || c.Encode() != idCursor(7, true) {
		t.Errorf("cursor = %+v", c)
	}
	if c := ResolveCurrentCursor(ctx, "nope"); c != nil {
		t.Errorf("cursor = %+v", c)
	}
	q := ResolveQueryString(ctx)
	if len(q) != 4 || q[2] != (Param{"q", "a b"}) || q[3].Key != "tags[]" {
		t.Errorf("query = %v", q)
	}

	// Paginators read the request from Options.Context.
	p := NewLengthAware(ctx, items(2), 10, 2, 0).WithQueryString()
	eq(t, "current", p.CurrentPage(), 3)
	eq(t, "url", p.URL(4), "/?cursor="+idCursor(7, true)+"&q=a%20b&tags%5B%5D=x&page=4")
	s := NewSimple(ctx, items(3), 2, 0).WithQueryString()
	eq(t, "simple page", s.CurrentPage(), 3)
	eq(t, "simple name", s.PageName(), "page")

	tls := httptest.NewRequest("POST", "https://example.test/", strings.NewReader("page=5"))
	tls.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if err := tls.ParseForm(); err != nil {
		t.Fatal(err)
	}
	ctx = WithRequest(context.Background(), tls)
	eq(t, "tls path", ResolveCurrentPath(ctx), "https://example.test")
	eq(t, "form page", ResolveCurrentPage(ctx, "page"), 5)
	plain := WithRequest(context.Background(), httptest.NewRequest("GET", "/x", nil))
	eq(t, "no form", ResolveCurrentPage(plain, "page"), 1)
}

type fakeCtx struct {
	context.Context
	in map[string]string
}

func (f fakeCtx) URL() string { return "http://ctx.test/list" }
func (f fakeCtx) InputString(key string, _ ...string) string {
	return f.in[key]
}
func (f fakeCtx) QueryAll() map[string]any { return map[string]any{"b": "2", "a": "1"} }

func TestDefaultResolversWithFrameworkCtx(t *testing.T) {
	ctx := fakeCtx{Context: context.Background(), in: map[string]string{"page": "4", "bad": "04"}}
	eq(t, "path", ResolveCurrentPath(ctx), "http://ctx.test/list")
	eq(t, "page", ResolveCurrentPage(ctx, "page"), 4)
	eq(t, "bad", ResolveCurrentPage(ctx, "bad"), 1)
	eq(t, "query", buildQuery(ResolveQueryString(ctx)), "a=1&b=2")

	bg := context.Background()
	eq(t, "bg path", ResolveCurrentPath(bg), "/")
	eq(t, "bg query", len(ResolveQueryString(bg)), 0)
	eq(t, "bg page", ResolveCurrentPage(bg, "page"), 1)
	//nolint:staticcheck // nil contexts are tolerated on purpose
	eq(t, "nil path", ResolveCurrentPath(nil), "/")
	//nolint:staticcheck // nil contexts are tolerated on purpose
	eq(t, "nil query", len(ResolveQueryString(nil)), 0)
	//nolint:staticcheck // nil contexts are tolerated on purpose
	eq(t, "nil page", ResolveCurrentPage(nil, "page"), 1)
}

func TestCustomResolvers(t *testing.T) {
	SetCurrentPathResolver(func(context.Context) string { return "/custom" })
	SetQueryStringResolver(func(context.Context) []Param { return []Param{{"x", 1}} })
	SetCurrentCursorResolver(func(context.Context, string) *Cursor { return NewCursor(nil, true) })
	t.Cleanup(func() {
		SetCurrentPathResolver(nil)
		SetQueryStringResolver(nil)
		SetCurrentCursorResolver(nil)
	})
	ctx := context.Background()
	eq(t, "path", ResolveCurrentPath(ctx), "/custom")
	eq(t, "query", buildQuery(ResolveQueryString(ctx)), "x=1")
	if c := ResolveCurrentCursor(ctx, "cursor"); c == nil || !c.PointsToNextItems() {
		t.Errorf("cursor = %+v", c)
	}
}

func TestValidInt(t *testing.T) {
	for s, want := range map[string]int{"1": 1, " 12 ": 12, "-3": -3, "+4": 4, "0": 0} {
		if n, ok := validInt(s); !ok || n != want {
			t.Errorf("validInt(%q) = %d, %v", s, n, ok)
		}
	}
	for _, s := range []string{"", "01", "1.5", "abc", "--1", "+", "99999999999999999999"} {
		if _, ok := validInt(s); ok {
			t.Errorf("validInt(%q) accepted", s)
		}
	}
	if q := parseQuery("a=%zz&%zz=b&&c"); len(q) != 3 || q[0].Value != "%zz" || q[1].Key != "%zz" || q[2] != (Param{"c", ""}) {
		t.Errorf("parseQuery = %v", q)
	}
}

// --- query building ---------------------------------------------------------

type str struct{}

func (str) String() string { return "stringer" }

func TestBuildQuery(t *testing.T) {
	at := time.Date(2024, 5, 6, 7, 8, 9, 0, time.UTC)
	got := buildQuery([]Param{
		{"s", "a/b~c"}, {"t", true}, {"f", false}, {"n", nil}, {"i64", int64(-5)}, {"i32", int32(3)},
		{"u", uint(7)}, {"u64", uint64(8)}, {"fl", 2.0}, {"fl2", 0.5}, {"f32", float32(1.25)}, {"big", 1e20},
		{"b", []byte("raw")}, {"at", at}, {"str", str{}}, {"x", struct{ A int }{1}},
		{"m", map[string]any{"z": 1, "a": []any{"p", "q"}}}, {"ms", map[string]string{"k": "v"}},
		{"nested", []Param{{"k", "v"}}},
	})
	want := "s=a%2Fb~c&t=1&f=0&i64=-5&i32=3&u=7&u64=8&fl=2&fl2=0.5&f32=1.25&big=1.0E%2B20&b=raw&at=2024-05-06%2007%3A08%3A09" +
		"&str=stringer&x=%7B1%7D&m%5Ba%5D%5B0%5D=p&m%5Ba%5D%5B1%5D=q&m%5Bz%5D=1&ms%5Bk%5D=v&nested%5Bk%5D=v"
	eq(t, "query", got, want)
}

// --- PHP JSON ---------------------------------------------------------------

func TestPHPJSON(t *testing.T) {
	var b bytes.Buffer
	phpJSON(&b, []Param{
		{"nil", nil}, {"b", []byte("x")}, {"bool", false}, {"i8", int8(-1)}, {"u", uint16(2)},
		{"f32", float32(0.5)}, {"big", 1e25}, {"small", 1.5e-7}, {"inf", math.Inf(1)}, {"nan", math.NaN()},
		{"t", time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)}, {"list", []any{1, "a"}},
		{"map", map[string]any{"b": 1, "a": 2}}, {"str", str{}}, {"other", struct{}{}},
		{"esc", "\"\\\b\f\n\r\t\x01\x7f\U0001F600" + string([]byte{0xff})},
	})
	want := `{"nil":null,"b":"x","bool":false,"i8":-1,"u":2,"f32":0.5,"big":1.0e+25,"small":1.5e-07,"inf":0,"nan":0,` +
		`"t":"2024-01-02 03:04:05","list":[1,"a"],"map":{"a":2,"b":1},"str":"stringer","other":"{}",` +
		`"esc":"\"\\\b\f\n\r\t\u0001` + "\x7f" + `\ud83d\ude00\ufffd"}`
	eq(t, "json", b.String(), want)
	for _, v := range []any{nil, false, 0, int64(0), 0.0, "", "0"} {
		if truthy(v) {
			t.Errorf("truthy(%#v)", v)
		}
	}
	for _, v := range []any{true, 1, int64(2), 0.5, "x", []any{}} {
		if !truthy(v) {
			t.Errorf("!truthy(%#v)", v)
		}
	}
}

// --- translation ------------------------------------------------------------

func TestSetTranslator(t *testing.T) {
	SetTranslator(func(_ context.Context, key string, _ map[string]any) string { return "[" + key + "]" })
	p := NewLengthAware(context.Background(), items(1), 1, 1, 1)
	eq(t, "label", p.LinkCollection()[0].Label, "[pagination.previous]")
	SetTranslator(nil)
	eq(t, "label", p.LinkCollection()[0].Label, "&laquo; Previous")
	eq(t, "replace", trans(context.Background(), "Go to page :page", map[string]any{"page": 3}), "Go to page 3")
}

// --- views ------------------------------------------------------------------

func TestViews(t *testing.T) {
	t.Cleanup(UseTailwind)
	p := NewLengthAware(context.Background(), items(1), 20, 1, 10, Options{Path: "/u"})
	html := string(p.Links())
	for _, want := range []string{`href="/u?page=9" rel="prev"`, `aria-current="page"`, `>10</span>`, `href="/u?page=11" rel="next"`,
		`&laquo; Previous`, `aria-label="Go to page 12"`, `...`, `<span class="font-medium">10</span>`,
		"aria-label=\"\u00ab Previous\"", "aria-label=\"Next \u00bb\""} {
		if !strings.Contains(html, want) {
			t.Errorf("tailwind lacks %q", want)
		}
	}
	if strings.Contains(html, "&amp;laquo;") || strings.Contains(html, "&amp;raquo;") {
		t.Error("an aria-label escapes the entity again, so a screen reader reads its name")
	}
	empty := NewLengthAware(context.Background(), items(0), 0, 1, 1)
	eq(t, "no pages", string(empty.Links()), "")

	for _, use := range []func(){UseBootstrap, UseBootstrapThree, UseBootstrapFour, UseBootstrapFive, UseTailwind} {
		use()
		if h := p.Links(); !strings.Contains(string(h), `/u?page=11`) {
			t.Errorf("%s lacks the next link: %s", DefaultView(), h)
		}
		s := NewSimple(context.Background(), items(3), 2, 2, Options{Path: "/s"})
		if h := s.Links(); !strings.Contains(string(h), `/s?page=1`) || !strings.Contains(string(h), `/s?page=3`) {
			t.Errorf("%s: %s", DefaultSimpleView(), h)
		}
		c := NewCursorPaginator(context.Background(), idItems(1, 2, 3), 2, nil, Options{Path: "/c", Parameters: []string{"id"}})
		if h := c.Links(); !strings.Contains(string(h), "/c?cursor="+idCursor(2, true)) {
			t.Errorf("%s: %s", DefaultSimpleView(), h)
		}
	}
	first := NewSimple(context.Background(), items(1), 2, 1)
	eq(t, "single simple page", string(first.Links()), "")
	if h := p.Links("pagination::semantic-ui"); !strings.Contains(string(h), `class="item active"`) {
		t.Errorf("semantic: %s", h)
	}
	if h := p.Links("missing"); h != "" {
		t.Errorf("missing view = %q", h)
	}

	RegisterView("custom", viewFunc(func(w io.Writer, d *ViewData) error {
		_, err := io.WriteString(w, d.Text("pagination.next")+"|"+string(d.Lang("pagination.previous"))+"|"+d.GoToPage(2)+"|"+d.Data["x"].(string))
		return err
	}))
	if _, ok := LookupView("pagination::custom"); !ok {
		t.Fatal("custom view not found")
	}
	var b strings.Builder
	data := map[string]any{"x": "extra"}
	if err := p.Render(&b, "custom", data); err != nil {
		t.Fatal(err)
	}
	eq(t, "custom", b.String(), "Next &raquo;|&laquo; Previous|Go to page 2|extra")
	for _, render := range []func() error{
		func() error {
			return NewSimple(context.Background(), items(1), 1, 1).Render(io.Discard, "custom", data)
		},
		func() error {
			return NewCursorPaginator(context.Background(), idItems(1), 1, nil).Render(io.Discard, "custom", data)
		},
		func() error { return p.Render(io.Discard, "", nil) },
	} {
		if err := render(); err != nil {
			t.Error(err)
		}
	}
	if err := p.Render(io.Discard, "nope", nil); err == nil || !strings.Contains(err.Error(), "[nope]") {
		t.Errorf("err = %v", err)
	}
	RegisterView("failing", viewFunc(func(io.Writer, *ViewData) error { return errors.New("x") }))
	eq(t, "failing", string(p.Links("failing")), "")
}

type viewFunc func(io.Writer, *ViewData) error

func (f viewFunc) Render(w io.Writer, d *ViewData) error { return f(w, d) }

// --- HTTP round trip --------------------------------------------------------

func TestPaginatorInHandler(t *testing.T) {
	h := stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		ctx := WithRequest(r.Context(), r)
		p := NewLengthAware(ctx, items(2), 6, 2, 0, Options{Path: ResolveCurrentPath(ctx)})
		enc := json.NewEncoder(w)
		enc.SetEscapeHTML(false)
		_ = enc.Encode(p)
	})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "http://h.test/items?page=2", nil))
	var m map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	if m["next_page_url"] != "http://h.test/items?page=3" || m["current_page"] != 2.0 {
		t.Errorf("body = %s", rec.Body)
	}
	if _, err := url.Parse(m["prev_page_url"].(string)); err != nil {
		t.Error(err)
	}
}

// --- benchmark ----------------------------------------------------------------

func BenchmarkLengthAwareJSON(b *testing.B) {
	rows := make([]map[string]any, 15)
	for i := range rows {
		rows[i] = map[string]any{"id": i + 1, "name": "user", "email": "user@example.test"}
	}
	p := NewLengthAware(context.Background(), rows, 1000, 15, 7, Options{Path: "http://example.test/users"})
	b.ReportAllocs()
	for b.Loop() {
		if _, err := p.MarshalJSON(); err != nil {
			b.Fatal(err)
		}
	}
}

// Links is trusted HTML: echoed in a Katana view it is not escaped.
func TestLinksInKatanaView(t *testing.T) {
	p := NewLengthAware(context.Background(), items(1), 20, 1, 2, Options{Path: "/u"})
	w := katana.NewWriter(context.Background())
	katana.Escape(w, p.Links())
	if got := w.String(); got != string(p.Links()) || !strings.Contains(got, `href="/u?page=3" rel="next"`) {
		t.Errorf("echoed links = %s", got)
	}
}
