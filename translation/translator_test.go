package translation

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeLoader returns preset lines and records the loads, standing in for
// the source tests' loader doubles.
type fsFS = fs.FS

type fakeLoader struct {
	mu    sync.Mutex
	lines map[string]map[string]any // "locale|group|namespace"
	calls []string
	err   error
}

func newFake() *fakeLoader { return &fakeLoader{lines: map[string]map[string]any{}} }

func (f *fakeLoader) set(locale, group, namespace string, lines map[string]any) *fakeLoader {
	f.lines[locale+"|"+group+"|"+namespace] = lines
	return f
}

func (f *fakeLoader) Load(locale, group, namespace string) (map[string]any, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := locale + "|" + group + "|" + namespace
	f.calls = append(f.calls, k)
	return f.lines[k], f.err
}

func (*fakeLoader) AddNamespace(string, fsFS)   {}
func (*fakeLoader) AddJSONPath(fsFS)            {}
func (*fakeLoader) Namespaces() map[string]fsFS { return nil }

func newT(t *testing.T, l Loader, locale string, opts ...Option) *Translator {
	t.Helper()
	tr, err := New(l, locale, opts...)
	if err != nil {
		t.Fatal(err)
	}
	return tr
}

var ctx = context.Background()

func TestSetLocaleRejectsPathTraversal(t *testing.T) {
	// Source: TranslationTranslatorTest::testSetLocaleRejectsPathTraversal
	tr := newT(t, newFake(), "en")
	for _, l := range []string{"../secret", "..\\secret", "..", "en\x00"} {
		if err := tr.SetLocale(l); !errors.Is(err, ErrInvalidLocale) || err.Error() != "Invalid characters present in locale." {
			t.Errorf("%q: %v", l, err)
		}
	}
	if tr.Locale() != "en" {
		t.Errorf("locale = %q", tr.Locale())
	}
	if _, err := New(newFake(), "../x"); err == nil {
		t.Error("New should reject an invalid locale")
	}
	defer func() {
		if recover() == nil {
			t.Error("MustNew should panic")
		}
	}()
	MustNew(newFake(), "..")
}

func TestHas(t *testing.T) {
	// Source: testHasMethodReturnsFalseWhenReturnedTranslationIsNull
	tr := newT(t, newFake().set("en", "foo", "*", map[string]any{"foo": "bar"}), "en")
	if !tr.HasForLocale(ctx, "foo.foo") || !tr.Has(ctx, "foo.foo") {
		t.Error("existing line")
	}
	if tr.HasForLocale(ctx, "foo.missing") {
		t.Error("missing line")
	}
	if !tr.HasForLocale(ctx, "foo") {
		t.Error("a whole group is an array line")
	}
	// A line equal to its key does not count (the source compares with the key).
	tr2 := newT(t, newFake().set("en", "a", "*", map[string]any{"b": "a.b"}), "en")
	if tr2.Has(ctx, "a.b") {
		t.Error("line equal to the key")
	}
	// JSON lines count even when empty.
	tr3 := newT(t, newFake().set("en", "*", "*", map[string]any{"Hello": ""}), "en")
	if !tr3.Has(ctx, "Hello") {
		t.Error("empty JSON line")
	}
	// Fallback is used by Has, not by HasForLocale.
	tr4 := newT(t, newFake().set("lv", "foo", "*", map[string]any{"x": "y"}), "en", WithFallback("lv"))
	if !tr4.Has(ctx, "foo.x") || tr4.HasForLocale(ctx, "foo.x") {
		t.Error("fallback handling")
	}
}

func TestGetLoadsAndRetrieves(t *testing.T) {
	// Source: testGetMethodProperlyLoadsAndRetrievesItem / ArrayItem
	f := newFake().set("en", "bar", "foo", map[string]any{
		"foo": "foo", "baz": "breeze :foo",
		"qux": []any{"tree :foo", "breeze :foo", map[string]any{"rock": "tree :foo"}},
	})
	tr := newT(t, f, "en")
	if got := tr.GetAny(ctx, "foo::bar.qux", Args{"foo": "bar"}, "en"); !reflect.DeepEqual(got, []any{"tree bar", "breeze bar", map[string]any{"rock": "tree bar"}}) {
		t.Errorf("array item = %#v", got)
	}
	if got := tr.Get(ctx, "foo::bar.baz", Args{"foo": "bar"}, "en"); got != "breeze bar" {
		t.Errorf("baz = %q", got)
	}
	if got := tr.Get(ctx, "foo::bar.foo", nil); got != "foo" {
		t.Errorf("foo = %q", got)
	}
	whole, _ := tr.GetAny(ctx, "foo::bar", Args{"foo": "bar"}).(map[string]any)
	if whole["baz"] != "breeze bar" {
		t.Errorf("whole group = %#v", whole)
	}
	if got := tr.Get(ctx, "foo::bar.qux", nil); got != "foo::bar.qux" {
		t.Errorf("Get of an array line = %q, want the key", got)
	}
	if got := tr.Get(ctx, "foo::bar.qux.2.rock", Args{"foo": "x"}); got != "tree x" {
		t.Errorf("nested item = %q", got)
	}
}

func TestStringAndArray(t *testing.T) {
	// Source: testStringMethod... / testArrayMethod...
	f := newFake().set("en", "bar", "foo", map[string]any{"baz": "breeze :foo", "arr": []any{"breeze :foo"}})
	tr := newT(t, f, "en")
	if s, err := tr.String(ctx, "foo::bar.baz", Args{"foo": "bar"}, "en"); err != nil || s != "breeze bar" {
		t.Errorf("String = %q, %v", s, err)
	}
	if _, err := tr.String(ctx, "foo::bar.arr", nil, "en"); err == nil || err.Error() != "Translation value for key [foo::bar.arr] must be a string, array given." {
		t.Errorf("String of an array: %v", err)
	}
	if a, err := tr.Array(ctx, "foo::bar.arr", Args{"foo": "bar"}, "en"); err != nil || !reflect.DeepEqual(a, []any{"breeze bar"}) {
		t.Errorf("Array = %#v, %v", a, err)
	}
	if _, err := tr.Array(ctx, "foo::bar.baz", nil, "en"); err == nil || err.Error() != "Translation value for key [foo::bar.baz] must be an array, string given." {
		t.Errorf("Array of a string: %v", err)
	}
	if phpType(3) != "int" {
		t.Error("phpType")
	}
}

func TestGetMissingReturnsKey(t *testing.T) {
	// Source: testGetMethodForNonExistingReturnsSameKey
	f := newFake().set("en", "bar", "foo", map[string]any{"foo": "foo"})
	tr := newT(t, f, "en")
	for _, k := range []string{"foo::unknown", "foo::bar.unknown", "foo::unknown.bar"} {
		if got := tr.Get(ctx, k, Args{"foo": "bar"}, "en"); got != k {
			t.Errorf("%s = %q", k, got)
		}
	}
	// Source: testGetJsonForNonExistingReturnsSameKey(AndReplaces), testEmptyFallbacks
	if got := tr.Get(ctx, "Foo that bar", nil); got != "Foo that bar" {
		t.Error(got)
	}
	if got := tr.Get(ctx, "foo :message", Args{"message": "baz"}); got != "foo baz" {
		t.Error(got)
	}
	if got := tr.Get(ctx, "foo :message", Args{"message": nil}); got != "foo " {
		t.Errorf("nil replacement = %q", got)
	}
}

func TestReplacements(t *testing.T) {
	f := newFake().
		set("en", "foo", "*", map[string]any{"bar": "breeze <p>test</p>"}).
		set("en", "bar", "foo", map[string]any{"caps": "breeze :0 :Foo :BAR", "long": "breeze :foo :foobar"}).
		set("en", "*", "*", map[string]any{
			"foo :i:c :u":               "bar :i:c :u",
			"Hello :foo!":               "Hello :foo!",
			"foo :i :c":                 "bar :i :c",
			"to :name I give :greeting": ":greeting :name",
			"test":                      "the date is :date",
		})
	tr := newT(t, f, "en")
	tests := []struct {
		key  string
		args Args
		want string
	}{
		// Source: testTransMethodProperlyLoadsAndRetrievesItemWithHTMLInTheMessage
		{"foo.bar", nil, "breeze <p>test</p>"},
		// Source: testGetMethodProperlyLoadsAndRetrievesItemWithCapitalization
		{"foo::bar.caps", Args{"0": "john", "foo": "bar", "bar": "foo"}, "breeze john Bar FOO"},
		// Source: testGetMethodProperlyLoadsAndRetrievesItemWithLongestReplacementsFirst
		{"foo::bar.long", Args{"foo": "bar", "foobar": "taylor"}, "breeze bar taylor"},
		{"foo::bar.long", Args{"foo": "foo bar baz", "foobar": "taylor"}, "breeze foo bar baz taylor"},
		// Source: testGetJsonReplaces / HasAtomicReplacements / ForAssociativeInput / PreservesOrder
		{"foo :i:c :u", Args{"i": "one", "c": "two", "u": "three"}, "bar onetwo three"},
		{"Hello :foo!", Args{"foo": "baz:bar", "bar": "abcdef"}, "Hello baz:bar!"},
		{"foo :i :c", Args{"i": "eye", "c": "see"}, "bar eye see"},
		{"to :name I give :greeting", Args{"name": "David", "greeting": "Greetings"}, "Greetings David"},
		{"test", Args{"date": time.Date(1970, 1, 1, 0, 0, 0, 0, time.UTC)}, "the date is 1970-01-01 00:00:00 +0000 UTC"},
		{"x :a :b :c :d :e", Args{"a": 3, "b": 1.5, "c": true, "d": false, "e": errors.New("err")}, "x 3 1.5 1  err"},
	}
	for _, tt := range tests {
		if got := tr.Get(ctx, tt.key, tt.args); got != tt.want {
			t.Errorf("%s = %q, want %q", tt.key, got, tt.want)
		}
	}

	// Source: testGetJsonReplacesWithStringable
	Stringable(tr, func(d time.Time) string { return d.Format("2 Jan 2006") })
	if got := tr.Get(ctx, "test", Args{"date": time.Unix(0, 0).UTC()}); got != "the date is 1 Jan 1970" {
		t.Errorf("stringable = %q", got)
	}
	// Source: testGetJsonReplacesWithEnums (fmt.Stringer is Go's enum equivalent)
	if got := tr.Get(ctx, "v:version", Args{"version": stringer("13")}); got != "v13" {
		t.Errorf("stringer = %q", got)
	}
}

type stringer string

func (s stringer) String() string { return string(s) }

func TestTagReplacements(t *testing.T) {
	// Source: testTagReplacements / testTagReplacementsHandleMultipleOfSameTag
	tr := newT(t, newFake(), "en")
	got := tr.Get(ctx, "We have some nice <docs-link>documentation</docs-link>", Args{
		"docs-link": TagFunc(func(c string) string { return `<a href="https://example.com/docs">` + c + `</a>` }),
	})
	if got != `We have some nice <a href="https://example.com/docs">documentation</a>` {
		t.Error(got)
	}
	got = tr.Get(ctx, "<bold-this>bold</bold-this> something else <bold-this>also bold</bold-this>", Args{
		"bold-this": func(c string) string { return "<b>" + c + "</b>" },
	})
	if got != "<b>bold</b> something else <b>also bold</b>" {
		t.Error(got)
	}
}

func TestFallbackAndLocales(t *testing.T) {
	// Source: testGetMethodProperlyLoadsAndRetrievesItemForFallback
	f := newFake().set("lv", "bar", "foo", map[string]any{"foo": "foo", "baz": "breeze :foo"})
	tr := newT(t, f, "en")
	tr.SetFallback("lv")
	if tr.Fallback() != "lv" {
		t.Error("fallback")
	}
	if got := tr.Get(ctx, "foo::bar.baz", Args{"foo": "bar"}, "en"); got != "breeze bar" {
		t.Errorf("fallback line = %q", got)
	}

	// Source: testGetDoesNotCallGetLineTwiceForMissingKeyWhenLocaleMatchesFallback
	f2 := newFake()
	tr2 := newT(t, f2, "en", WithFallback("en"))
	tr2.Get(ctx, "messages.test", nil, "en")
	if !slices.Equal(f2.calls, []string{"en|*|*", "en|messages|*"}) {
		t.Errorf("loads = %v", f2.calls)
	}

	// Source: testGetMethodProperlyLoadsAndRetrievesItemForGlobalNamespace, testGetJson...
	f3 := newFake().set("en", "foo", "*", map[string]any{"bar": "breeze :foo"}).set("en", "*", "*", map[string]any{"foo": "one"})
	tr3 := newT(t, f3, "en")
	if tr3.Get(ctx, "foo.bar", Args{"foo": "bar"}) != "breeze bar" || tr3.Get(ctx, "foo", nil) != "one" {
		t.Error("global namespace / JSON")
	}

	// Source: testDetermineLocalesUsingMethod
	f4 := newFake()
	tr4 := newT(t, f4, "en")
	var seen []string
	tr4.DetermineLocalesUsing(func(l []string) []string { seen = l; return []string{"en", "lz", "en"} })
	if tr4.Get(ctx, "foo", nil) != "foo" || !slices.Equal(seen, []string{"en"}) {
		t.Errorf("determine got %v", seen)
	}
	if !slices.Equal(f4.calls, []string{"en|*|*", "en|foo|*", "lz|foo|*"}) {
		t.Errorf("loads = %v", f4.calls)
	}

	// Locale from context.
	f5 := newFake().set("fr", "m", "*", map[string]any{"hi": "salut"}).set("en", "m", "*", map[string]any{"hi": "hello"})
	tr5 := newT(t, f5, "en")
	fr := WithLocale(ctx, "fr")
	if tr5.Get(fr, "m.hi", nil) != "salut" || tr5.Get(ctx, "m.hi", nil) != "hello" || tr5.Get(fr, "m.hi", nil, "en") != "hello" {
		t.Error("context locale")
	}
	if l, ok := LocaleFrom(fr); !ok || l != "fr" {
		t.Error("LocaleFrom")
	}
	if _, ok := LocaleFrom(nil); ok { //nolint:staticcheck // nil context is handled
		t.Error("LocaleFrom(nil)")
	}
	if err := tr5.SetLocale("fr"); err != nil || tr5.Get(ctx, "m.hi", nil) != "salut" {
		t.Error("SetLocale")
	}
	if v, ok := tr5.GetOK(ctx, "m.hi", nil); !ok || v != "salut" {
		t.Error("GetOK hit")
	}
	if v, ok := tr5.GetOK(ctx, "m.none :x", Args{"x": "y"}); ok || v != "m.none y" {
		t.Errorf("GetOK miss = %q %v", v, ok)
	}
}

func TestChoice(t *testing.T) {
	f := newFake().
		set("en", "m", "*", map[string]any{"apples": "{0} none|{1} one apple|[2,*] :count apples", "foos": "{1} :count foos|[2,*] :count foos"}).
		set("fr", "m", "*", map[string]any{"pommes": "pomme|pommes"})
	tr := newT(t, f, "en", WithFallback("en"))
	// Source: testChoiceMethodProperlyLoadsAndRetrievesItemForAnInt / AFloat
	if got := tr.Choice(ctx, "m.apples", 10, nil); got != "10 apples" {
		t.Error(got)
	}
	if got := tr.Choice(ctx, "m.apples", 1.2, nil); got != " one apple" { // no condition matches 1.2; the en rule picks form 1, unstripped as in the source
		t.Error(got)
	}
	// Source: testChoiceMethodProperlyCountsCollectionsAndLoadsAndRetrievesItem
	if got := tr.Choice(ctx, "m.apples", []any{"foo", "bar", "baz"}, nil); got != "3 apples" {
		t.Error(got)
	}
	if got := tr.Choice(ctx, "m.apples", lenner(1), nil); got != "one apple" {
		t.Error(got)
	}
	// Source: testChoiceMethodProperlyUsesCustomCountReplacement
	if got := tr.Choice(ctx, "m.foos", 1234, Args{"count": "1,234"}); got != "1,234 foos" {
		t.Error(got)
	}
	// Source: testChoiceMethodProperlySelectsLocaleForChoose: cs has no line, so the
	// fallback's plural rules apply.
	cs := newT(t, f, "cs", WithFallback("en"))
	if got := cs.Choice(ctx, "m.apples", 0, nil); got != "none" {
		t.Error(got)
	}
	// Source: testChoiceMethodUsesLocalesFromDetermineLocalesUsing
	frCA := newT(t, f, "fr_CA", WithFallback("en"), WithLocaleResolver(func(l []string) []string { return append(l, "fr") }))
	if got := frCA.Choice(ctx, "m.pommes", 0, nil); got != "pomme" { // French: 0 is singular
		t.Errorf("fr choice = %q", got)
	}
	if got := tr.Choice(ctx, "m.apples", nil, nil); got != "none" {
		t.Errorf("nil count = %q", got)
	}
}

type lenner int

func (l lenner) Len() int { return int(l) }

func TestMissingKeyHandler(t *testing.T) {
	var calls int
	var tr *Translator
	tr = newT(t, newFake(), "en", WithMissingKeyHandler(func(c context.Context, key string, _ Args, locale string, fallback bool) string {
		calls++
		_ = tr.Get(c, "nested.missing", nil) // must not recurse
		if key == "keep" {
			return ""
		}
		return fmt.Sprintf("[%s:%s:%v]", key, locale, fallback)
	}))
	if got := tr.Get(ctx, "a.b", nil); got != "[a.b:en:true]" || calls != 1 {
		t.Errorf("handler = %q (%d calls)", got, calls)
	}
	if got := tr.Get(ctx, "keep", nil); got != "keep" {
		t.Error(got)
	}
	calls = 0
	if tr.Has(ctx, "a.b") || calls != 0 {
		t.Error("Has must not call the missing-key handler")
	}
	tr.HandleMissingKeysUsing(nil)
	if tr.Get(ctx, "a.b", nil) != "a.b" {
		t.Error("handler removed")
	}
	if tr.handleMissing(nil, "k", nil, "en", true) != "k" { //nolint:staticcheck // nil ctx is tolerated
		t.Error("nil ctx")
	}
	tr.HandleMissingKeysUsing(func(c context.Context, key string, _ Args, _ string, _ bool) string { return "x" })
	if tr.handleMissing(nil, "k", nil, "en", true) != "x" { //nolint:staticcheck // nil ctx is tolerated
		t.Error("nil ctx with handler")
	}
}

func TestAddLinesAndLoad(t *testing.T) {
	f := newFake().set("en", "messages", "*", map[string]any{"from": "file"})
	tr := newT(t, f, "en")
	tr.AddLines(map[string]string{"messages.hello": "Hello :name", "messages.nested.deep": "Deep"}, "en")
	tr.AddLines(map[string]string{"pkg.title": "Title"}, "en", "vendor")
	if tr.Get(ctx, "messages.hello", Args{"name": "Ann"}) != "Hello Ann" || tr.Get(ctx, "messages.nested.deep", nil) != "Deep" {
		t.Error("added lines")
	}
	if tr.Get(ctx, "vendor::pkg.title", nil) != "Title" {
		t.Error("namespaced lines")
	}
	// As in the source, a group given lines is considered loaded.
	if tr.Get(ctx, "messages.from", nil) != "messages.from" {
		t.Error("AddLines should mark the group loaded")
	}
	f.err = errors.New("broken")
	var reported error
	tr2 := newT(t, f, "en", WithLoadErrorHandler(func(err error) { reported = err }))
	if err := tr2.Load("*", "messages", "en"); err == nil || reported == nil {
		t.Error("load errors are returned and reported")
	}
	if err := tr2.Load("*", "messages", "en"); err != nil {
		t.Error("a failed catalog is cached")
	}
	if tr.Loader() != Loader(f) {
		t.Error("Loader")
	}
}

func TestParse(t *testing.T) {
	for _, tt := range []struct{ key, ns, group, item string }{
		{"foo.bar", "*", "foo", "bar"},
		{"foo", "*", "foo", ""},
		{"foo.bar.baz", "*", "foo", "bar.baz"},
		{"pkg::foo.bar", "pkg", "foo", "bar"},
		{"pkg::foo", "pkg", "foo", ""},
		{"pkg::foo.bar::x", "pkg", "foo", "bar"},
	} {
		ns, g, i := Parse(tt.key)
		if ns != tt.ns || g != tt.group || i != tt.item {
			t.Errorf("Parse(%q) = %q %q %q", tt.key, ns, g, i)
		}
	}
}

func TestConcurrentUse(t *testing.T) {
	f := newFake().set("en", "m", "*", map[string]any{"a": "A :x"})
	tr := newT(t, f, "en")
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Go(func() {
			for j := range 200 {
				if tr.Get(ctx, "m.a", Args{"x": i}) != fmt.Sprintf("A %d", i) {
					t.Error("wrong line")
					return
				}
				if j%50 == 0 {
					tr.AddLines(map[string]string{fmt.Sprintf("n.k%d", i): "v"}, "en")
				}
			}
		})
	}
	wg.Wait()
	loads := 0
	for _, c := range f.calls {
		if c == "en|m|*" {
			loads++
		}
	}
	if loads != 1 {
		t.Errorf("group loaded %d times", loads)
	}
}

func TestStrtrAndLookup(t *testing.T) {
	tr := newT(t, newFake(), "en")
	if tr.makeReplacements("no colon", Args{"a": "x"}) != "no colon" {
		t.Error("no placeholders")
	}
	if tr.makeReplacements("a: :b :Émile :ÉMILE :émile", Args{"b": "B", "émile": "zoé"}) != "a: B Zoé ZOÉ zoé" {
		t.Errorf("non-ASCII keys: %q", tr.makeReplacements("a: :b :Émile :ÉMILE :émile", Args{"b": "B", "émile": "zoé"}))
	}
	// As in PHP: "name" (after "Name") assigns :Name = ucfirst("low") last.
	if tr.makeReplacements(":Name :name", Args{"Name": "raw", "name": "low"}) != "Low low" {
		t.Errorf("colliding variants: %q", tr.makeReplacements(":Name :name", Args{"Name": "raw", "name": "low"}))
	}
	if tr.makeReplacements("<b>x</b> :t", Args{"b": TagFunc(strings.ToUpper)}) != "X :t" {
		t.Error("tags only")
	}
	many := Args{"a": 1, "b": 2, "c": 3, "d": 4, "e": 5, "f": 6, "g": 7, "h": 8, "i": 9}
	if tr.makeReplacements(":a:i", many) != "19" {
		t.Error("more than eight args")
	}
	m := map[string]any{"a.b": "exact", "x": map[string]any{"y": []any{"zero", "one"}}, "s": "str"}
	for _, tt := range []struct {
		item string
		want any
		ok   bool
	}{
		{"a.b", "exact", true}, {"x.y.1", "one", true}, {"x.y.5", nil, false}, {"x.y.z", nil, false},
		{"x.missing", nil, false}, {"s.t", nil, false}, {"nodot", nil, false},
	} {
		got, ok := lookup(m, tt.item)
		if ok != tt.ok || (ok && got != tt.want) {
			t.Errorf("lookup(%q) = %v %v", tt.item, got, ok)
		}
	}
	if toString(int8(1))+toString(int16(2))+toString(int32(3))+toString(int64(4))+toString(uint(5))+
		toString(uint8(6))+toString(uint16(7))+toString(uint32(8))+toString(uint64(9))+toString(float32(0.5))+
		toString(struct{}{}) != "1234567890.5{}" {
		t.Error("toString")
	}
	for _, n := range []any{int8(2), int16(2), int32(2), int64(2), uint(2), uint8(2), uint16(2), uint32(2), uint64(2), float32(2), "2", []string{"a", "b"}, map[string]any{"a": 1, "b": 2}, map[string]string{"a": "", "b": ""}, counter(2)} {
		if _, f := countOf(n); f != 2 {
			t.Errorf("countOf(%T) = %v", n, f)
		}
	}
	if c, f := countOf("abc"); c != "abc" || f != 0 {
		t.Error("non-numeric string")
	}
	if c, f := countOf(struct{}{}); f != 0 || c == nil {
		t.Error("unknown type")
	}
}

type counter int

func (c counter) Count() int { return int(c) }
