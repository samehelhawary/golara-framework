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

// The helpers work in the props given in braces to @extends and @include
// too, as in a translated title.
func TestViewHelpersInDataProps(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "layout"+Suffix), "@props(title string)\n<title>{{ title }}</title>@yield(\"content\")")
	write(t, filepath.Join(dir, "row"+Suffix), "@props(label string)\n{{ label }}")
	write(t, filepath.Join(dir, "page"+Suffix), `@extends("layout", {title: __("Send a ticket")})
@section("content")@include("row", {label: config("app.name")})@endsection`)
	files, err := Generate(Options{Dir: dir, Package: "views"})
	if err != nil {
		t.Fatal(err)
	}
	var src string
	for _, f := range files {
		if strings.Contains(f.Name, "page") {
			src = string(f.Source)
		}
	}
	contains(t, src, `translation.T(w.Context(), "Send a ticket")`, `katana.Config(w, "app.name")`,
		`"github.com/samehelhawary/golara-framework/translation"`)
}

// @include passes the props the included view shares with the template
// (same name and type); @includeIsolated passes only the data given.
func TestIncludeIsolated(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "row"+Suffix), "@props(title string = \"x\", n int = 0)\n{{ title }}")
	write(t, filepath.Join(dir, "page"+Suffix), "@props(title string, n int)\n@include(\"row\")\n@includeIsolated(\"row\")\n@includeIsolated(\"row\", {n: 2})")
	files, err := Generate(Options{Dir: dir, Package: "views"})
	if err != nil {
		t.Fatal(err)
	}
	var src string
	for _, f := range files {
		if f.View == "page" {
			src = string(f.Source)
		}
	}
	if got := strings.Count(src, ".Title = d.Title"); got != 1 {
		t.Errorf("d.Title passed %d times, want once (by @include):\n%s", got, src)
	}
	if got := strings.Count(src, ".N = d.N"); got != 1 {
		t.Errorf("d.N passed %d times, want once:\n%s", got, src)
	}
	contains(t, src, ".N = 2")
}
