package translation

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"testing/fstest"
)

func file(s string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(s)} }

func load(t *testing.T, l Loader, locale, group, namespace string) map[string]any {
	t.Helper()
	m, err := l.Load(locale, group, namespace)
	if err != nil {
		t.Fatalf("Load(%s, %s, %s): %v", locale, group, namespace, err)
	}
	return m
}

func eq(t *testing.T, got, want map[string]any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %#v, want %#v", got, want)
	}
}

func TestFileLoaderPaths(t *testing.T) {
	base := fstest.MapFS{"en/messages.json": file(`{"foo":"bar"}`), "en/admin/messages.json": file(`{"foo":"admin"}`), "en/list.json": file(`["messages"]`)}
	another := fstest.MapFS{"en/messages.json": file(`{"baz":"backagesplash"}`)}
	yet := fstest.MapFS{"en/messages.json": file(`{"qux":"quux","foo":"override"}`)}

	// Source: TranslationFileLoaderTest::testLoadMethodLoadsTranslationsFromAddedPath
	l := NewFileLoader(base)
	l.AddPath(another)
	eq(t, load(t, l, "en", "messages", "*"), map[string]any{"foo": "bar", "baz": "backagesplash"})

	// Source: testLoadMethodLoadsTranslationsFromMultipleAddedPaths / OverwritesExistingKeys
	l.AddPath(yet)
	eq(t, load(t, l, "en", "messages", ""), map[string]any{"foo": "override", "baz": "backagesplash", "qux": "quux"})
	if len(l.Paths()) != 3 {
		t.Error("Paths")
	}

	// Source: testLoadMethodAllowsGroupsInSubdirectories
	eq(t, load(t, NewFileLoader(base), "en", "admin/messages", "*"), map[string]any{"foo": "admin"})

	// Source: testLoadMethodHandlesMissingAddedPath / testEmptyArraysReturnedWhenFilesDontExist
	missing := NewFileLoader(base, fstest.MapFS{})
	eq(t, load(t, missing, "en", "messages", "*"), map[string]any{"foo": "bar"})
	eq(t, load(t, missing, "en", "foo", "*"), map[string]any{})

	// Source: testLoadMethodWithoutNamespacesProperlyCallsLoader (a list file)
	eq(t, load(t, NewFileLoader(base), "en", "list", "*"), map[string]any{"0": "messages"})

	// Nested groups merge recursively.
	nested := NewFileLoader(
		fstest.MapFS{"en/v.json": file(`{"between":{"numeric":"a","string":"b"},"list":["x","y"]}`)},
		fstest.MapFS{"en/v.json": file(`{"between":{"string":"B"},"list":["X"]}`)},
	)
	eq(t, load(t, nested, "en", "v", "*"), map[string]any{"between": map[string]any{"numeric": "a", "string": "B"}, "list": []any{"X", "y"}})
}

func TestFileLoaderRejectsPathTraversal(t *testing.T) {
	// Source: testLoadMethodIgnoresLocalesAndGroupsContainingPathTraversal
	l := NewFileLoader(fstest.MapFS{"secret/config.json": file(`{"a":"b"}`)})
	l.AddNamespace("namespace", fstest.MapFS{})
	for _, c := range [][3]string{
		{"../secret", "config", "*"}, {"..\\secret", "config", "*"}, {"..", "secret/config", "*"},
		{"en\x00", "messages", "*"}, {"en", "../../secret/config", "*"}, {"en", "..\\secret\\config", "*"},
		{"../secret", "config", "namespace"}, {"../secret", "*", "*"}, {"", "x", "*"},
	} {
		if m := load(t, l, c[0], c[1], c[2]); len(m) != 0 {
			t.Errorf("%q loaded %v", c, m)
		}
	}
	if m := load(t, l, "en", "/abs", "*"); len(m) != 0 {
		t.Error("invalid fs path")
	}
}

func TestFileLoaderNamespaces(t *testing.T) {
	pkg := fstest.MapFS{"en/foo.json": file(`{"foo":"bar"}`)}
	// Source: testLoadMethodWithNamespacesProperlyCallsLoader (+WithMultiplePaths)
	l := NewFileLoader(fstest.MapFS{}, fstest.MapFS{})
	l.AddNamespace("namespace", pkg)
	eq(t, load(t, l, "en", "foo", "namespace"), map[string]any{"foo": "bar"})

	// Source: ...AndLoadsLocalOverrides (+WithMultiplePaths, WithMissingKey)
	first := fstest.MapFS{"vendor/namespace/en/foo.json": file(`{"foo":"override","baz":"boom"}`)}
	second := fstest.MapFS{"vendor/namespace/en/foo.json": file(`{"baz":"boom-2"}`)}
	l2 := NewFileLoader(first, second)
	l2.AddNamespace("namespace", pkg)
	eq(t, load(t, l2, "en", "foo", "namespace"), map[string]any{"foo": "override", "baz": "boom-2"})

	// Source: testEmptyArraysReturnedWhenFilesDontExistForNamespacedItems
	eq(t, load(t, l2, "en", "foo", "bar"), map[string]any{})

	// Source: testAllRegisteredNamespaceReturnProperly
	l2.AddNamespace("namespace2", fstest.MapFS{})
	if ns := l2.Namespaces(); len(ns) != 2 || ns["namespace"] == nil {
		t.Errorf("Namespaces = %v", ns)
	}
}

func TestFileLoaderJSON(t *testing.T) {
	base := fstest.MapFS{"en.json": file(`{"404":"Page not found","foo":"bar"}`)}
	another := fstest.MapFS{"en.json": file(`{"404":"Not found","500":"Server error","foo":"backagebar","baz":"backagesplash"}`)}
	// Source: testLoadMethodForJSONProperlyCallsLoader(ForMultiplePaths), PreservesNumericKeys
	l := NewFileLoader(base)
	l.AddJSONPath(another)
	eq(t, load(t, l, "en", "*", "*"), map[string]any{"404": "Page not found", "500": "Server error", "foo": "bar", "baz": "backagesplash"})
	// Source: testAllAddedJsonPathsReturnProperly
	if len(l.JSONPaths()) != 1 {
		t.Error("JSONPaths")
	}

	// Source: testLoadMethodThrowExceptionWhenProvideInvalidJSON
	bad := NewFileLoader(fstest.MapFS{"en.json": file(`.{"foo":"cricket"}`), "en/g.json": file(`{`)})
	if _, err := bad.Load("en", "*", "*"); err == nil {
		t.Error("invalid JSON strings file")
	}
	if _, err := bad.Load("en", "g", "*"); err == nil {
		t.Error("invalid JSON group file")
	}
	if _, err := bad.Load("../x", "*", "*"); err != nil {
		t.Error("unsafe locale should load nothing")
	}
	broken := NewFileLoader(errFS{})
	if _, err := broken.Load("en", "*", "*"); err == nil {
		t.Error("read errors are returned")
	}
	if _, err := broken.Load("en", "g", "*"); err == nil {
		t.Error("read errors are returned for groups")
	}
	broken.AddNamespace("ns", errFS{})
	if _, err := broken.Load("en", "g", "ns"); err == nil {
		t.Error("read errors are returned for namespaces")
	}
}

type errFS struct{}

func (errFS) Open(string) (fs.File, error) { return nil, errors.New("disk on fire") }

func TestMapLoader(t *testing.T) {
	l := NewMapLoader().AddMessages("en", "foo", map[string]any{"a": "b"}).AddMessages("en", "foo", map[string]any{"c": "d"}, "pkg")
	eq(t, load(t, l, "en", "foo", ""), map[string]any{"a": "b"})
	eq(t, load(t, l, "en", "foo", "pkg"), map[string]any{"c": "d"})
	eq(t, load(t, l, "fr", "foo", "*"), map[string]any{})
	l.AddNamespace("x", nil)
	l.AddJSONPath(nil)
	if len(l.Namespaces()) != 0 {
		t.Error("Namespaces")
	}
	tr := newT(t, l, "en")
	tr.AddNamespace("x", nil)
	tr.AddJSONPath(nil)
	if tr.Get(ctx, "foo.a", nil) != "b" || tr.Get(ctx, "pkg::foo.c", nil) != "d" {
		t.Error("translator over MapLoader")
	}
}

func TestDefaultLang(t *testing.T) {
	// The embedded lines must match the source framework's lang/en files:
	// 138 leaf lines in validation, 3 in auth, 2 in pagination, 5 in
	// passwords.
	for group, want := range map[string]int{"validation": 138, "auth": 3, "pagination": 2, "passwords": 5} {
		data, err := fs.ReadFile(DefaultLang(), "en/"+group+".json")
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(data, &m); err != nil {
			t.Fatal(err)
		}
		if n := leaves(m); n != want {
			t.Errorf("%s has %d lines, want %d", group, n, want)
		}
	}
	tr := newT(t, NewFileLoader(DefaultLang()), "en")
	if got := tr.Get(ctx, "validation.required", Args{"attribute": "title"}); got != "The title field is required." {
		t.Error(got)
	}
	if got := tr.Get(ctx, "validation.between.numeric", Args{"attribute": "age", "min": 1, "max": 9}); got != "The age field must be between 1 and 9." {
		t.Error(got)
	}
	if got := tr.Get(ctx, "auth.throttle", Args{"seconds": 30}); got != "Too many login attempts. Please try again in 30 seconds." {
		t.Error(got)
	}
	defer func() {
		if recover() == nil {
			t.Error("mustSub should panic on a bad dir")
		}
	}()
	mustSub(embedded, "../x")
}

func leaves(v any) int {
	switch x := v.(type) {
	case map[string]any:
		n := 0
		for _, e := range x {
			n += leaves(e)
		}
		return n
	case []any:
		n := 0
		for _, e := range x {
			n += leaves(e)
		}
		return n
	}
	return 1
}

func TestFacade(t *testing.T) {
	prev := Default()
	t.Cleanup(func() { SetDefault(prev) })

	SetDefault(nil)
	if T(ctx, "hello :name", Args{"name": "x"}) != "hello x" || T(ctx, "plain") != "plain" {
		t.Error("T without a translator")
	}
	if Choice(ctx, "apple|apples", 2) != "apples" || Choice(ctx, ":count apple|:count apples", 3, Args{"x": 1}) != "3 apples" {
		t.Error("Choice without a translator")
	}
	if Choice(ctx, ":count", 1, Args{"count": "one"}) != "one" {
		t.Error("Choice keeps a given count")
	}

	tr := newT(t, NewMapLoader().AddMessages("en", "m", map[string]any{"hi": "Hi :name", "n": "one|many"}), "en")
	SetDefault(tr)
	if Default() != tr || T(ctx, "m.hi", Args{"name": "Ann"}) != "Hi Ann" || T(ctx, "m.hi") != "Hi :name" {
		t.Error("T")
	}
	if Choice(ctx, "m.n", 5) != "many" || Choice(ctx, "m.n", 1, Args{}) != "one" {
		t.Error("Choice")
	}
}

func BenchmarkGetHit(b *testing.B) {
	tr := MustNew(NewFileLoader(DefaultLang()), "en", WithFallback("en"))
	_ = tr.Get(ctx, "validation.required", nil)
	b.ReportAllocs()
	for b.Loop() {
		_ = tr.Get(ctx, "validation.between.numeric", nil)
	}
}

func BenchmarkGetReplace(b *testing.B) {
	tr := MustNew(NewFileLoader(DefaultLang()), "en", WithFallback("en"))
	args := Args{"attribute": "title", "max": 255}
	b.ReportAllocs()
	for b.Loop() {
		_ = tr.Get(ctx, "validation.max.string", args)
	}
}

func BenchmarkChoice(b *testing.B) {
	tr := MustNew(NewMapLoader().AddMessages("en", "m", map[string]any{"apples": "{0} none|{1} one apple|[2,*] :count apples"}), "en", WithFallback("en"))
	b.ReportAllocs()
	for b.Loop() {
		_ = tr.Choice(ctx, "m.apples", 7, nil)
	}
}

// A key that is not a valid file name on every system (a colon, on
// Windows) is a missing line, not a load error.
func TestKeyThatIsNotAFileNameIsNotALoadError(t *testing.T) {
	var loadErrs []error
	dir := t.TempDir()
	// The locale's folder is there, as in an application with group files:
	// without it, any name is a missing path.
	if err := os.Mkdir(filepath.Join(dir, "en"), 0o755); err != nil {
		t.Fatal(err)
	}
	tr := MustNew(NewFileLoader(DefaultLang(), os.DirFS(dir)), "en",
		WithLoadErrorHandler(func(err error) { loadErrs = append(loadErrs, err) }))
	const key = "(and :count more errors)"
	if got := tr.Get(context.Background(), key, Args{"count": 2}); got != "(and 2 more errors)" {
		t.Errorf("Get = %q", got)
	}
	// Windows refuses these in file names with another error than the
	// colon's ("The filename, directory name, or volume label syntax is
	// incorrect.").
	for _, key := range []string{"What happened?", "Two * three", "A <b> tag", `Say "hi"`, "This | that"} {
		if got := tr.Get(context.Background(), key, nil); got != key {
			t.Errorf("Get(%q) = %q", key, got)
		}
	}
	if len(loadErrs) != 0 {
		t.Errorf("load errors: %v", loadErrs)
	}
}
