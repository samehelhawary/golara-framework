package view

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/katana"
)

type postData struct {
	Title string
	Seen  []string
}

// composed returns a view function that calls Compose as generated views
// do, then writes the data.
func composed[D any](name string, write func(w *katana.Writer, d D)) func(*katana.Writer, D) error {
	return func(w *katana.Writer, d D) error {
		d = Compose(w, name, d)
		write(w, d)
		return w.Err()
	}
}

func writePost(w *katana.Writer, d postData) {
	katana.Escape(w, d.Title+":"+strings.Join(d.Seen, ","))
}

func resetEvents(t *testing.T) {
	t.Helper()
	old := evs.Load()
	evs.Store(nil)
	t.Cleanup(func() { evs.Store(old) })
}

func seen(tag string) func(context.Context, *postData) {
	return func(_ context.Context, d *postData) { d.Seen = append(d.Seen, tag) }
}

func runPost(t *testing.T, name string) (string, error) {
	t.Helper()
	w := katana.NewWriter(context.Background())
	err := composed(name, writePost)(w, postData{Title: "t"})
	return w.String(), err
}

// Source: ViewFactoryTest::testCallComposerDoesDispatchEventsWhenIsNecessary,
// testComposersAreProperlyRegistered, testCallComposerCallsProperEvent,
// testCallCreatorsDoesDispatchEventsWhenIsNecessary (creators run before composers)
func TestComposersAndCreators(t *testing.T) {
	resetEvents(t)
	if got, _ := runPost(t, "posts.show"); got != "t:" {
		t.Fatalf("no listeners: %q", got)
	}
	Composer("posts.show", seen("composer"))
	Creator("posts.show", seen("creator"))
	Composer("posts.index", seen("other"))
	got, err := runPost(t, "posts.show")
	if err != nil || got != "t:creator,composer" {
		t.Fatalf("got %q, %v", got, err)
	}
	if !HasComposers("posts.show") || !HasComposers("posts/index") || HasComposers("users.show") {
		t.Error("HasComposers")
	}
	// The match cache is dropped by a later registration.
	Composer("posts.show", seen("late"))
	if got, _ := runPost(t, "posts.show"); got != "t:creator,composer,late" {
		t.Errorf("after late registration: %q", got)
	}
}

// Source: ViewFactoryTest::testCallComposersDoesDispatchEventsWhenIsNecessaryUsingWildcards,
// …UsingNamespacedWildcards, …UsingNamespacedNestedWildcards, …UsingNormalizedNames,
// testCallCreatorsDoesDispatchEventsWhenIsNecessaryUsingWildcards (and the namespaced/nested/normalized creator variants),
// testComposersAreRegisteredWithSlashAndDot, testCallComposerDoesDispatchEventsWhenIsNecessaryAndUsingTheArrayFormat,
// testComposersCanBeMassRegistered
func TestComposerPatterns(t *testing.T) {
	resetEvents(t)
	Composer("*", seen("all"))
	Composer("posts.*", seen("posts"))
	Composer("admin.*.show", seen("nested"))
	Composer("posts/show", seen("slash"))
	Composers([]string{"a.one", "a.two"}, seen("mass"))
	Creator("pos*", seen("create"))
	tests := map[string]string{
		"posts.show":       "t:create,slash,all,posts",
		"posts/edit":       "t:create,all,posts",
		"admin.users.show": "t:all,nested",
		"admin.show":       "t:all",
		"a.one":            "t:mass,all",
		"a.two":            "t:mass,all",
		"b":                "t:all",
	}
	for name, want := range tests {
		if got, err := runPost(t, name); err != nil || got != want {
			t.Errorf("%s: %q, %v; want %q", name, got, err, want)
		}
	}
}

func TestMatch(t *testing.T) {
	tests := []struct {
		pattern, name string
		want          bool
	}{
		{"a", "a", true}, {"a", "b", false}, {"*", "anything.at.all", true},
		{"a.*", "a.b.c", true}, {"a.*", "b.a", false}, {"*.show", "posts.show", true},
		{"*.show", "posts.shows", false}, {"a*b*c", "axxbyyc", true}, {"a*b*c", "axxc", false},
		{"a/*", "a.b", true}, {"a**", "a", true}, {"*b", "a", false},
	}
	for _, tt := range tests {
		if got := Match(tt.pattern, tt.name); got != tt.want {
			t.Errorf("Match(%q, %q) = %v", tt.pattern, tt.name, got)
		}
	}
}

type otherData struct{ N int }

// Composers are typed: an exact-name composer of another data type fails
// the render (or panics at registration when the view is known); a
// wildcard one skips views of other types.
func TestComposerTypes(t *testing.T) {
	resetEvents(t)
	Composer("posts.show", func(_ context.Context, d *otherData) { d.N++ })
	Composer("posts.*", func(_ context.Context, d *otherData) { d.N++ })
	_, err := runPost(t, "posts.show")
	if !errors.Is(err, ErrDataType) || !strings.Contains(err.Error(), "*view.otherData") {
		t.Errorf("exact mismatch = %v", err)
	}
	if got, err := runPost(t, "posts.edit"); err != nil || got != "t:" {
		t.Errorf("wildcard mismatch: %q, %v", got, err)
	}

	reset(t)
	Register(Typed(Binding[postData]{Name: "known", Func: composed("known", writePost)}))
	Composer("known", seen("ok")) // same type: fine
	Composer("unknown", func(context.Context, *otherData) {})
	Composer("kn*", func(context.Context, *otherData) {})
	func() {
		defer func() {
			r := recover()
			if r == nil || !strings.Contains(r.(string), "takes *view.otherData, but the view's data is *view.postData") {
				t.Errorf("registration mismatch panic = %v", r)
			}
		}()
		Creator("known", func(context.Context, *otherData) {})
	}()
	Register(plainView{})
	Composer("plain", func(context.Context, *otherData) {}) // not a typed view: no check
}

type plainView struct{}

func (plainView) Name() string                         { return "plain" }
func (plainView) Render(w *katana.Writer, _ any) error { w.Raw("plain"); return nil }

// Untyped composers see every view's data, by name.
// Source: ViewFactoryTest::testClassCallbacks, testClassCallbacksWithMethods (method values instead of "Class@method")
func TestComposerFunc(t *testing.T) {
	resetEvents(t)
	var names []string
	ComposerFunc("*", func(_ context.Context, name string, data any) {
		names = append(names, name)
		if d, ok := data.(*postData); ok {
			d.Title = "changed"
		}
	})
	CreatorFunc("posts.*", func(_ context.Context, name string, _ any) { names = append(names, "create:"+name) })
	if got, _ := runPost(t, "posts.show"); got != "changed:" {
		t.Errorf("composer did not change data: %q", got)
	}
	w := katana.NewWriter(context.Background())
	_ = composed("other", func(w *katana.Writer, d otherData) { katana.Escape(w, d.N) })(w, otherData{N: 3})
	if !slices.Equal(names, []string{"create:posts.show", "posts.show", "other"}) || w.String() != "3" {
		t.Errorf("names = %v, out %q", names, w.String())
	}
	type ctxKey struct{}
	ComposerFunc("ctx", func(ctx context.Context, _ string, data any) {
		d := data.(*postData)
		d.Seen = append(d.Seen, ctx.Value(ctxKey{}).(string))
	})
	w = katana.NewWriter(context.WithValue(context.Background(), ctxKey{}, "from ctx"))
	_ = composed("ctx", writePost)(w, postData{})
	// Exact listeners run before wildcard ones.
	if w.String() != "changed:from ctx" {
		t.Errorf("ctx composer = %q", w.String())
	}
}

func BenchmarkComposeNone(b *testing.B) {
	old := evs.Load()
	evs.Store(nil)
	defer evs.Store(old)
	w := katana.NewWriter(context.Background())
	d := postData{}
	b.ReportAllocs()
	for b.Loop() {
		d = Compose(w, "posts.show", d)
	}
}

func BenchmarkComposeUnmatched(b *testing.B) {
	old := evs.Load()
	evs.Store(nil)
	defer evs.Store(old)
	Composer("users.*", func(context.Context, *postData) {})
	w := katana.NewWriter(context.Background())
	d := postData{}
	b.ReportAllocs()
	for b.Loop() {
		d = Compose(w, "posts.show", d)
	}
}
