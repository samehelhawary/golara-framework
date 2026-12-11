package compiler

import (
	"path/filepath"
	"strings"
	"testing"
)

// The source framework's view helpers are called by name; the compiler
// passes them the writer (or its context). A function of the views
// package with a helper's name shadows it.
func TestViewHelpers(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "page"+Suffix), `<a href="{{ route("posts.show", post) }}">{{ __("Hello :name", map[string]any{"name": name}) }}</a>
<link href="{{ asset("css/app.css") }}">{{ url("about") }} {{ old("email", "") }} {{ config("app.name") }}
{{ csrf_token() }} {!! csrf_field() !!} {!! method_field("put") !!} {{ session("status") }} {{ trans_choice("apples", 3) }}
@if(old("remember") != nil) {{ secure_asset("x.js") }} @endif`)
	files, err := Generate(Options{Dir: dir, Package: "views"})
	if err != nil {
		t.Fatal(err)
	}
	src := string(files[0].Source)
	contains(t, src,
		`katana.Route(w, "posts.show", post)`, `translation.T(w.Context(), "Hello :name", map[string]any{"name": name})`,
		`katana.Asset(w, "css/app.css")`, `katana.URL(w, "about")`, `katana.Old(w, "email", "")`,
		`katana.Config(w, "app.name")`, `katana.CSRFToken(w)`, `katana.CSRFFieldHTML(w)`,
		`katana.MethodFieldHTML("put")`, `katana.SessionGet(w, "status")`,
		`translation.Choice(w.Context(), "apples", 3)`, `katana.Old(w, "remember") != nil`,
		`katana.SecureAsset(w, "x.js")`, `"github.com/samehelhawary/golara-framework/translation"`)

	// Shadowing.
	write(t, filepath.Join(dir, "helpers.go"), "package views\n\nfunc route(name string) string { return name }\n\nvar old = func(string) string { return \"\" }\n")
	files, err = Generate(Options{Dir: dir, Package: "views"})
	if err != nil {
		t.Fatal(err)
	}
	src = string(files[0].Source)
	contains(t, src, `route("posts.show", post)`, `old("email", "")`, `katana.Asset(w, "css/app.css")`)
	if strings.Contains(src, "katana.Route(") || strings.Contains(src, "katana.Old(") {
		t.Errorf("a package function should shadow the helper:\n%s", src)
	}
}
