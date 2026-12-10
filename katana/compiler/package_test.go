package compiler

import (
	"path/filepath"
	"strings"
	"testing"
)

// generateBodies generates the views of a package made of templates and
// returns each view's render body by name.
func generateBodies(t *testing.T, templates map[string]string) (map[string]string, error) {
	t.Helper()
	dir := t.TempDir()
	for name, src := range templates {
		write(t, filepath.Join(dir, filepath.FromSlash(name)+Suffix), src)
	}
	files, err := Generate(Options{Dir: dir, Package: "views"})
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, f := range files {
		s := string(f.Source)
		head := "func " + f.Func + "(w *katana.Writer, d " + f.Func + "Data) error {\n"
		start := strings.Index(s, head)
		end := strings.LastIndex(s, "\treturn w.Err()\n}")
		out[f.View] = s[start+len(head) : end]
	}
	return out, nil
}

func contains(t *testing.T, body string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(body, p) {
			t.Errorf("generated code lacks %q:\n%s", p, body)
		}
	}
}

// In a generated package, static names call the views' functions with
// their real data types and defaults; props of the same name and type
// pass on to layouts and includes (the source framework passed every
// variable in scope).
// Source: BladeIncludesTest, BladeExtendsTest (package resolution)
func TestGeneratePackageViews(t *testing.T) {
	bodies, err := generateBodies(t, map[string]string{
		"layouts/app":   `@props(title string = "x", user string, count int)@yield("content")`,
		"partials/nav":  `@props(title int, active string)nav`,
		"partials/card": `@props(post string, key int)`,
		"partials/foot": `foot`,
		"page": `@props(title string, user string, count string, items []string)
@extends("layouts.app", {count: 3})
@include("partials.nav", {active: "home"})
@include("partials/foot")
@includeIf("partials.missing")
@includeIf("partials.foot")
@includeFirst(["partials.missing", "partials.foot"])
@includeFirst(["nope", "neither"])
@each("partials.card", items, "post", "partials.foot")
`,
		"first": `@extendsFirst(["nope", "layouts.app"])`,
	})
	if err != nil {
		t.Fatal(err)
	}
	page := bodies["page"]
	contains(t, page,
		// The layout gets title and user (same name and type), not count
		// (string here, int there), which the data sets.
		"__d1 := NewLayoutsAppData()\n\t\t__d1.Count = 3\n\t\t__d1.Title = d.Title\n\t\t__d1.User = d.User\n",
		// partials.nav's title is an int: not passed.
		"PartialsNav(w, PartialsNavData{Active: \"home\"})",
		"PartialsFoot(w, PartialsFootData{})",
		"view.IncludeFirst(w, []string{\"nope\", \"neither\"}, nil)",
		"for __k2, __v2 := range __items2",
		"PartialsCard(w, PartialsCardData{Post: __v2, Key: __k2})",
	)
	if n := strings.Count(page, "PartialsFoot(w"); n != 4 {
		t.Errorf("partials.foot rendered %d times, want 4 (include, includeIf, includeFirst, each's empty):\n%s", n, page)
	}
	if strings.Contains(page, "missing") {
		t.Errorf("@includeIf of a missing view emitted code:\n%s", page)
	}
	contains(t, bodies["first"], "LayoutsApp(w, NewLayoutsAppData())")
}

func TestGeneratePackageErrors(t *testing.T) {
	cases := map[string]map[string]string{
		`page.katana.html:1:10: unknown view "nope"`:                             {"page": `@include("nope")`},
		`page.katana.html:2:10: unknown view "nope"`:                             {"page": "x\n@extends(\"nope\")"},
		`page.katana.html:1:7: unknown view "nope"`:                              {"page": `@each("nope", x, "y")`},
		`page.katana.html:1:23: unknown view "gone"`:                             {"page": `@each("card", x, "y", "gone")`, "card": `@props(y int)`},
		`page.katana.html:1:19: view card has no prop z`:                         {"page": `@include("card", {z: 1})`, "card": `@props(y int)`},
		`page.katana.html:1:18: view card has no prop post`:                      {"page": `@each("card", x, "post")`, "card": `@props(y int)`},
		`page.katana.html:1:17: invalid Go @each items: expected 'EOF', found y`: {"page": `@each("card", x y, "post")`, "card": ``},
	}
	for want, templates := range cases {
		_, err := generateBodies(t, templates)
		if err == nil || err.Error() != want {
			t.Errorf("got %v, want %s", err, want)
		}
	}
}

// The layout call carries its line directive too.
func TestExtendsLineDirective(t *testing.T) {
	body := compileBody(t, "x\n@extends(\"a\")", CompileOptions{LineDirectives: true})
	if !strings.Contains(body, "/*line t.katana.html:2:1*/ if err := A(w, AData{}); err != nil {") {
		t.Errorf("no line directive on the layout call:\n%s", body)
	}
}
