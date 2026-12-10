package example

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/katana"
	"github.com/samehelhawary/golara-framework/view"
)

const componentsPage = `<div class="alert alert-error mb-4" role="alert">Hi Ann &lt;a&gt;</div>
<div class="alert alert-info" role="alert" id="a2"><strong class="t">Heads up</strong> Ann &lt;a&gt; Details for Ann &lt;a&gt;</div>
<button type="button" class="btn primary active" disabled="disabled">Save</button>
<ul class="menu-purple" data-x="1"><li class="text-purple">One</li>
<li class="text-purple">Two</li></ul>
<li class="text-gray">Alone</li>
<span class="badge b">new (3)</span>
<section class="card"><header class="card-header h">Title</header>Body<footer>Foot Ann &lt;a&gt;</footer><i>aside</i></section>
<div class="alert alert-primary p" role="alert">forwarded</div>
<div class="alert alert-warn d" role="alert">dyn Dynamic body</div>
<button type="button" class="btn">Legacy</button>
`

// Components rendered: props from static values (with echoes) and bound
// ones, the attribute bag (merge, class, flags), named slots with
// attributes, an undeclared slot, @aware from an enclosing tag, a
// class-based component (@data with New and ShouldRender), props
// arriving through a forwarded bag, a dynamic component and the older
// @component block.
// Source: ComponentTest, BladeComponentTagCompilerTest, BladePropsTest,
// BladeComponentsTest, DynamicComponentTest (rendered output)
func TestComponents(t *testing.T) {
	got := render(t, func(w *katana.Writer) error {
		return PagesComponents(w, PagesComponentsData{User: "Ann <a>", Count: 3, Active: true, Dynamic: "alert"})
	})
	if got != componentsPage {
		t.Errorf("got\n%s\nwant\n%s", got, componentsPage)
	}
}

// Rendering a component by name: props from the map or from attributes
// (converted), slots, and the errors of a value that does not convert
// and of an unknown component.
func TestComponentByName(t *testing.T) {
	w := katana.NewWriter(context.Background())
	attrs := katana.AttributesOf("kind", katana.HTML("warn"), "message", "by <name>", "class", "x")
	if err := view.Include(w, "components.alert", map[string]any{"attributes": attrs, "slot": katana.HTML("<b>slot</b>")}); err != nil {
		t.Fatal(err)
	}
	want := `<div class="alert alert-warn x" role="alert">by &lt;name&gt; <b>slot</b></div>` + "\n"
	if got := w.String(); got != want {
		t.Errorf("got %q, want %q", got, want)
	}

	// A prop given in the map wins over the attribute of the same name.
	w.Reset(context.Background())
	if err := view.Include(w, "components.alert", map[string]any{"kind": "danger", "attributes": attrs}); err != nil {
		t.Fatal(err)
	}
	if got := w.String(); !strings.Contains(got, "alert-danger") || strings.Contains(got, "kind=") {
		t.Errorf("got %q", got)
	}

	w.Reset(context.Background())
	bad := katana.AttributesOf("count", "many")
	err := view.Include(w, "components.badge", map[string]any{"attributes": bad})
	if !errors.Is(err, view.ErrDataType) {
		t.Errorf("err = %v, want ErrDataType", err)
	}

	err = view.Component(w, "nope", katana.Attributes{}, katana.Slot{}, nil)
	if !errors.Is(err, view.ErrComponentNotFound) {
		t.Errorf("err = %v, want ErrComponentNotFound", err)
	}
	for name, want := range map[string]string{"alert": "components.alert", "button": "components.button.index", "menu.item": "components.menu.item", "menu": "components.menu"} {
		if got, ok := view.ComponentView(name); !ok || got != want {
			t.Errorf("ComponentView(%q) = %q, %v; want %q", name, got, ok, want)
		}
	}
}

// A class-based component renders from its own struct, and skips the
// render when ShouldRender says so.
func TestClassComponent(t *testing.T) {
	got := render(t, func(w *katana.Writer) error {
		return ComponentsBadge(w, Badge{Label: "hot", Count: 2})
	})
	if got != `<span class="badge">hot (2)</span>`+"\n" {
		t.Errorf("got %q", got)
	}
	if got := render(t, func(w *katana.Writer) error { return ComponentsBadge(w, Badge{}) }); got != "" {
		t.Errorf("ShouldRender false rendered %q", got)
	}
}

func dashboardPosts(n int) []Post {
	posts := make([]Post, n)
	for i := range posts {
		posts[i] = Post{ID: i + 1, Title: "Post <" + string(rune('a'+i%26)) + ">"}
	}
	return posts
}

func TestDashboard(t *testing.T) {
	got := render(t, func(w *katana.Writer) error {
		return PagesDashboard(w, PagesDashboardData{Title: "Dash", Posts: dashboardPosts(2)})
	})
	for _, want := range []string{
		`<title>Dash</title>`,
		`<header class="card-header">Dash</header>`,
		// Each component's template ends with a newline, which it keeps
		// (as in the source framework) unless it ends a trimmed slot.
		"<li class=\"text-gray\"><button type=\"button\" class=\"btn link\" data-id=\"1\">Post &lt;a&gt;</button>\n <span class=\"badge\">new (1)</span></li>",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in\n%s", want, got)
		}
	}
}

// BenchmarkRenderLayoutComponents renders a page extending a layout,
// with a card holding 100 rows of three nested components each.
func BenchmarkRenderLayoutComponents(b *testing.B) {
	data := PagesDashboardData{Title: "Dash", Posts: dashboardPosts(100)}
	b.ReportAllocs()
	for b.Loop() {
		w := katana.Acquire(context.Background())
		if err := PagesDashboard(w, data); err != nil {
			b.Fatal(err)
		}
		katana.Release(w)
	}
}
