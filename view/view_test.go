package view

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/samehelhawary/golara-framework/katana"
)

type pageData struct{ Title string }

func page(w *katana.Writer, d pageData) error {
	w.Raw("<h1>")
	katana.Escape(w, d.Title)
	w.Raw("</h1>")
	return w.Err()
}

func reset(t *testing.T) {
	t.Helper()
	old := registry.Load()
	registry.Store(nil)
	t.Cleanup(func() { registry.Store(old) })
}

func renderView(t *testing.T, v View, data any) (string, error) {
	t.Helper()
	w := katana.NewWriter(context.Background())
	err := v.Render(w, data)
	return w.String(), err
}

// Source: ViewFactoryTest::testExistsPassesAndFailsViews, testFirstCreatesNewViewInstanceWithProperPath
func TestRegistry(t *testing.T) {
	reset(t)
	if Exists("x") || Names() != nil {
		t.Fatal("empty registry")
	}
	if _, ok := Lookup("x"); ok {
		t.Fatal("lookup on empty registry")
	}
	Register(Typed(Binding[pageData]{Name: "pages.home", Func: page}), Typed(Binding[pageData]{Name: "pages/about", Func: page}))
	if !Exists("pages.home") || !Exists("pages/home") || !Exists("pages.about") || Exists("pages.missing") {
		t.Error("Exists")
	}
	if got := Names(); !slices.Equal(got, []string{"pages.about", "pages.home"}) {
		t.Errorf("Names = %v", got)
	}
	v, err := First("nope", "pages.about", "pages.home")
	if err != nil || v.Name() != "pages/about" {
		t.Errorf("First = %v, %v", v, err)
	}
	if _, err := First("a", "b"); !errors.Is(err, ErrNotFound) {
		t.Errorf("First missing = %v", err)
	}
	defer func() {
		if recover() == nil {
			t.Error("duplicate registration did not panic")
		}
	}()
	Register(Typed(Binding[pageData]{Name: "pages.home", Func: page}))
}

func TestTypedData(t *testing.T) {
	plain := Typed(Binding[pageData]{Name: "p", Func: page})
	full := Typed(Binding[pageData]{Name: "f", Func: page,
		New: func() pageData { return pageData{Title: "default"} },
		FromMap: func(m map[string]any) (pageData, error) {
			d := pageData{Title: "default"}
			if v, ok := m["title"]; ok {
				s, ok := v.(string)
				if !ok {
					return d, fmt.Errorf("%w: title", ErrDataType)
				}
				d.Title = s
			}
			return d, nil
		}})
	tests := []struct {
		v    View
		data any
		want string
		err  error
	}{
		{plain, pageData{"<a>"}, "<h1>&lt;a&gt;</h1>", nil},
		{plain, &pageData{"p"}, "<h1>p</h1>", nil},
		{plain, (*pageData)(nil), "<h1></h1>", nil},
		{plain, nil, "<h1></h1>", nil},
		{plain, map[string]any{}, "", ErrDataType},
		{plain, 42, "", ErrDataType},
		{full, nil, "<h1>default</h1>", nil},
		{full, map[string]any{"title": "m"}, "<h1>m</h1>", nil},
		{full, map[string]any{"title": 1}, "", ErrDataType},
	}
	for i, tt := range tests {
		got, err := renderView(t, tt.v, tt.data)
		if !errors.Is(err, tt.err) || (tt.err == nil && got != tt.want) {
			t.Errorf("%d: %q, %v; want %q, %v", i, got, err, tt.want, tt.err)
		}
	}
}

// Source: BladeIncludesTest (runtime side of dynamic includes)
func TestInclude(t *testing.T) {
	reset(t)
	Register(Typed(Binding[pageData]{Name: "a", Func: page}), Typed(Binding[pageData]{Name: "b", Func: page}))
	w := katana.NewWriter(context.Background())
	if err := Include(w, "a", pageData{"1"}); err != nil {
		t.Fatal(err)
	}
	if err := Include(w, "zz", nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing include = %v", err)
	}
	if err := IncludeIf(w, "zz", nil); err != nil {
		t.Error(err)
	}
	if err := IncludeIf(w, "b", pageData{"2"}); err != nil {
		t.Error(err)
	}
	if err := IncludeFirst(w, []string{"zz", "b"}, pageData{"3"}); err != nil {
		t.Error(err)
	}
	if err := IncludeFirst(w, []string{"zz"}, nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("IncludeFirst missing = %v", err)
	}
	if got := w.String(); got != "<h1>1</h1><h1>2</h1><h1>3</h1>" {
		t.Errorf("output = %q", got)
	}
	if d := Compose(w, "a", pageData{Title: "same"}); d.Title != "same" {
		t.Errorf("Compose without listeners changed the data: %+v", d)
	}
}

type nameForData struct{ N int }

func TestNameFor(t *testing.T) {
	reset(t)
	if NameFor[pageData]() != "" {
		t.Errorf("empty registry")
	}
	Register(Typed(Binding[pageData]{Name: "pages.show", Func: page}))
	Register(Typed(Binding[nameForData]{Name: "a", Func: func(*katana.Writer, nameForData) error { return nil }}),
		Typed(Binding[nameForData]{Name: "b", Func: func(*katana.Writer, nameForData) error { return nil }}))
	if got := NameFor[pageData](); got != "pages.show" {
		t.Errorf("NameFor = %q", got)
	}
	if got := NameFor[nameForData](); got != "" {
		t.Errorf("an ambiguous data type should give no name, got %q", got)
	}
	if got := NameFor[int](); got != "" {
		t.Errorf("unknown type = %q", got)
	}
}
