package parity

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/internal/gen/katana/compiler"
	"github.com/samehelhawary/golara-framework/katana"
	"github.com/samehelhawary/golara-framework/katana/dynamic"
	"github.com/samehelhawary/golara-framework/view"
)

// The checked-in generated code is what golara gen views produces now.
func TestGeneratedIsCurrent(t *testing.T) {
	files, err := compiler.Generate(compiler.Options{Dir: ".", LineDirectives: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 16 {
		t.Fatalf("%d views", len(files))
	}
	for _, f := range files {
		have, err := os.ReadFile(f.Name)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(bytes.ReplaceAll(have, []byte("\r\n"), []byte("\n")), f.Source) {
			t.Errorf("%s is stale: run go generate", f.Name)
		}
	}
}

// loader reads the templates of this directory by view name.
func loader(_ context.Context, name string) (string, error) {
	b, err := os.ReadFile(filepath.FromSlash(strings.ReplaceAll(name, ".", "/")) + ".katana.html")
	if errors.Is(err, fs.ErrNotExist) {
		return "", dynamic.ErrNotFound
	}
	return strings.ReplaceAll(string(b), "\r\n", "\n"), err
}

func compiled(t *testing.T, fn func(w *katana.Writer) error) string {
	t.Helper()
	w := katana.NewWriter(context.Background())
	if err := fn(w); err != nil {
		t.Fatal(err)
	}
	if err := w.Err(); err != nil {
		t.Fatal(err)
	}
	return w.String()
}

func runtime(t *testing.T, name string, data map[string]any) string {
	t.Helper()
	src, err := loader(context.Background(), name)
	if err != nil {
		t.Fatal(err)
	}
	tpl, err := dynamic.Parse(src, dynamic.WithName(name), dynamic.WithLoader(loader))
	if err != nil {
		t.Fatal(err)
	}
	out, err := tpl.ExecuteString(context.Background(), data)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func same(t *testing.T, label, want, got string) {
	t.Helper()
	if want != got {
		t.Errorf("%s: compiled and runtime output differ\ncompiled %q\nruntime  %q", label, want, got)
	}
}

func usersData(users []User) []any {
	out := make([]any, len(users))
	for i, u := range users {
		out[i] = map[string]any{"Name": u.Name, "Admin": u.Admin, "Roles": u.Roles}
	}
	return out
}

// The same template and equivalent data render byte for byte the same
// compiled and at run time: text, newlines dropped after directives,
// escaping, numbers, loops and the loop variable, @json/@js, @class.
func TestFlowParity(t *testing.T) {
	note := "hi <b> & 'q'"
	users := []User{
		{Name: "Ann <A>", Admin: true, Roles: []string{"a", "skip", "b"}},
		{Name: "Bob", Roles: []string{"x", "stop", "y"}},
		{Name: "Cy"},
	}
	tags := []string{"<x>", "a/b", "é"}
	cases := []struct {
		name  string
		typed FlowData
		data  map[string]any
	}{
		{"three", FlowData{Users: users, N: 3, Mode: "grid", Note: &note, Tags: tags},
			map[string]any{"users": usersData(users), "n": 3, "mode": "grid", "note": note, "tags": tags}},
		{"one", FlowData{Users: users[:1], N: 1, Mode: "list"},
			map[string]any{"users": usersData(users[:1]), "n": 1}},
		{"none", FlowData{N: 0, Mode: "list"}, map[string]any{"users": []any{}, "n": 0}},
		{"many", FlowData{Users: users[1:], N: 7, Mode: "list", Tags: []string{}},
			map[string]any{"users": usersData(users[1:]), "n": 7, "tags": []string{}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			want := compiled(t, func(w *katana.Writer) error { return Flow(w, c.typed) })
			got := runtime(t, "flow", c.data)
			same(t, c.name, want, got)
		})
	}
}

func TestListParity(t *testing.T) {
	items := []Item{{ID: 1, Name: "Tea & <cake>", Price: 2.5}, {ID: 2, Name: "Coffee", Price: 10}, {ID: 3, Name: "Ünïcode", Price: 0.1 + 0.2}}
	data := make([]any, len(items))
	for i, it := range items {
		data[i] = map[string]any{"ID": it.ID, "Name": it.Name, "Price": it.Price}
	}
	want := compiled(t, func(w *katana.Writer) error { return List(w, ListData{Title: "Menu \"today\"", Items: items}) })
	got := runtime(t, "list", map[string]any{"title": "Menu \"today\"", "items": data})
	same(t, "list", want, got)
}

// Layouts, sections, @parent, stacks, @once, includes and @each through
// the loader.
func TestLayoutParity(t *testing.T) {
	posts := []Post{{ID: 1, Title: "First <post>"}, {ID: 2, Title: "Second"}}
	data := []any{map[string]any{"ID": 1, "Title": "First <post>"}, map[string]any{"ID": 2, "Title": "Second"}}
	want := compiled(t, func(w *katana.Writer) error { return PostsIndex(w, PostsIndexData{Title: "News", Posts: posts}) })
	got := runtime(t, "posts.index", map[string]any{"title": "News", "posts": data})
	same(t, "posts", want, got)

	want = compiled(t, func(w *katana.Writer) error { return PostsIndex(w, PostsIndexData{Title: "Empty"}) })
	got = runtime(t, "posts.index", map[string]any{"title": "Empty", "posts": []any{}})
	same(t, "no posts", want, got)
}

// katana.ToData turns the typed data into runtime data with the same
// output.
func TestToDataParity(t *testing.T) {
	items := []Item{{ID: 7, Name: "A&B", Price: 1.25, Tags: []string{"x"}}}
	conv, err := katana.ToData(map[string]any{"title": "T", "items": items})
	if err != nil {
		t.Fatal(err)
	}
	want := compiled(t, func(w *katana.Writer) error { return List(w, ListData{Title: "T", Items: items}) })
	got := runtime(t, "list", conv.(map[string]any))
	same(t, "todata", want, got)
}

// Rendered by name with a map, as c.View does, the compiled views give
// the runtime output too; maps of the wrong types are refused.
func TestByNameParity(t *testing.T) {
	ctx := context.Background()
	note := "n"
	cases := []struct {
		name         string
		typed, plain map[string]any
	}{
		{"flow", map[string]any{"users": []User{{Name: "A", Roles: []string{"r"}}}, "n": 2, "mode": "m", "note": &note, "tags": []string{"t"}},
			map[string]any{"users": usersData([]User{{Name: "A", Roles: []string{"r"}}}), "n": 2, "mode": "m", "note": note, "tags": []string{"t"}}},
		{"list", map[string]any{"title": "L", "items": []Item{{ID: 1, Name: "x", Price: 1}}},
			map[string]any{"title": "L", "items": []any{map[string]any{"ID": 1, "Name": "x", "Price": 1.0}}}},
		{"posts.index", map[string]any{"title": "P", "posts": []Post{{ID: 1, Title: "t"}}},
			map[string]any{"title": "P", "posts": []any{map[string]any{"ID": 1, "Title": "t"}}}},
		{"posts.item", map[string]any{"post": Post{ID: 1, Title: "t"}, "key": 4},
			map[string]any{"post": map[string]any{"ID": 1, "Title": "t"}, "key": 4}},
		{"partials.flash", map[string]any{"message": "m", "level": "warn"}, map[string]any{"message": "m", "level": "warn"}},
		{"layouts.app", map[string]any{"title": "T"}, map[string]any{"title": "T"}},
	}
	for _, c := range cases {
		want, err := view.RenderString(ctx, c.name, c.typed)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		same(t, c.name, want, runtime(t, c.name, c.plain))
		// Every prop of the wrong type is refused by the compiled view.
		for k := range c.typed {
			if _, err := view.RenderString(ctx, c.name, map[string]any{k: struct{}{}}); !errors.Is(err, view.ErrDataType) {
				t.Errorf("%s.%s: wrong type gave %v", c.name, k, err)
			}
		}
	}
}

// Component tags, slots, props, attribute bags, @aware, forwarded
// attributes, dynamic components and @component blocks.
func TestComponentParity(t *testing.T) {
	cases := []struct {
		name  string
		typed CompsData
		data  map[string]any
	}{
		{"full", CompsData{User: "Ann <A>", Count: 3, Active: true, Msg: "m&m's", Dyn: "alert"},
			map[string]any{"user": "Ann <A>", "count": 3, "active": true, "msg": "m&m's", "dyn": "alert"}},
		{"zero", CompsData{Dyn: "button"}, map[string]any{"user": "", "count": 0, "active": false, "msg": "", "dyn": "button"}},
		{"icon", CompsData{User: "x", Count: 1, Dyn: "icon"}, map[string]any{"user": "x", "count": 1, "dyn": "icon"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			want := compiled(t, func(w *katana.Writer) error { return Comps(w, c.typed) })
			got := runtime(t, "comps", c.data)
			same(t, c.name, want, got)
		})
	}
}

// @pushOnce, @prependOnce, @pushIf, @fragment and @while, and rendering
// fragments only.
func TestStacksParity(t *testing.T) {
	for _, n := range []int{0, 1, 3} {
		want := compiled(t, func(w *katana.Writer) error { return Stacks(w, StacksData{N: n}) })
		got := runtime(t, "stacks", map[string]any{"n": n})
		same(t, "stacks", want, got)

		var cw, rw bytes.Buffer
		if err := view.RenderFuncFragment(context.Background(), &cw, Stacks, StacksData{N: n}, "note", "list"); err != nil {
			t.Fatal(err)
		}
		src, _ := loader(context.Background(), "stacks")
		tpl, err := dynamic.Parse(src, dynamic.WithName("stacks"))
		if err != nil {
			t.Fatal(err)
		}
		if err := tpl.ExecuteFragment(context.Background(), &rw, map[string]any{"n": n}, "note", "list"); err != nil {
			t.Fatal(err)
		}
		same(t, "fragments", cw.String(), rw.String())
	}
}
