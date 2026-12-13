package compiler

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNameCases(t *testing.T) {
	for in, want := range map[string]string{"user-id": "userId", "user_id": "userId", "-a": "a", "userId": "userId", "x-data-y": "xDataY"} {
		if got := camel(in); got != want {
			t.Errorf("camel(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{"userId": "user-id", "userID": "user-id", "HTMLBody": "html-body", "a_B": "a_b", "x": "x"} {
		if got := kebab(in); got != want {
			t.Errorf("kebab(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{"User": "user", "UserID": "userID", "URL": "url", "HTMLBody": "htmlBody", "lower": "lower", "ÉCOLE": "école"} {
		if got := lowerFirst(in); got != want {
			t.Errorf("lowerFirst(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]bool{"title": true, "card-footer": true, "-a": false, "a-": false, "a.b": false} {
		if got := validSlotName(in); got != want {
			t.Errorf("validSlotName(%q) = %v", in, got)
		}
	}
}

func TestGoTypes(t *testing.T) {
	src := `package views

import (
	k "github.com/samehelhawary/golara-framework/katana"
	"net/url"
	other "example.com/other"
	"bad
)

type Card struct {
	k.Component
	Link    *url.URL
	A, B    string
	hidden  bool
	Other   other.T
}

type List[T any] struct{ Items []T }

type NotStruct int

func (c *Card) ShouldRender() bool { return true }
func (c Card) Render() bool { return true }
func (x *pkg.T) ShouldRender() bool { return true }
func NewCard() Card { return Card{} }
func NewMissing() Card { return Card{} }
func NewNotStruct(x int) NotStruct { return 0 }
`
	f, _ := parser.ParseFile(token.NewFileSet(), "types.go", src, parser.SkipObjectResolution)
	types := goTypes([]*ast.File{f})
	c := types["Card"]
	if c == nil || !c.Component || !c.New || !c.ShouldRender {
		t.Fatalf("Card = %+v", c)
	}
	if _, ok := types["List"]; ok {
		t.Error("generic types are not data types")
	}
	props := c.props()
	var names []string
	for _, p := range props {
		names = append(names, p.Name+":"+p.Type)
	}
	if got := strings.Join(names, " "); got != "link:*url.URL a:string b:string other:other.T" {
		t.Errorf("props = %s", got)
	}
	if props[0].imports["url"] != "net/url" || props[3].imports["other"] != "example.com/other" {
		t.Errorf("imports = %v %v", props[0].imports, props[3].imports)
	}
}

// @data in a generated package: the Go files of the views directory
// declare the types; a component's type must embed katana.Component;
// imports of field types reach the generated file.
func TestGenerateData(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "types.go"), `package views

import (
	"time"

	"github.com/samehelhawary/golara-framework/katana"
)

type Badge struct {
	katana.Component
	Since time.Time
}

type Plain struct{ Title string }
`)
	write(t, filepath.Join(dir, "types_test.go"), "package views\nthis is not Go\n")
	write(t, filepath.Join(dir, "components", "badge"+Suffix), "@data(Badge)\n{{ since }}")
	write(t, filepath.Join(dir, "page"+Suffix), "@data(Plain)\n<x-badge :since=\"t\" />")
	files, err := Generate(Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if f.View == "components.badge" && !strings.Contains(string(f.Source), "\"time\"") {
			t.Errorf("components.badge does not import time:\n%s", f.Source)
		}
	}

	write(t, filepath.Join(dir, "components", "plain"+Suffix), "@data(Plain)")
	if _, err := Generate(Options{Dir: dir}); err == nil || !strings.Contains(err.Error(), "must embed katana.Component") {
		t.Errorf("err = %v", err)
	}
	if err := os.Remove(filepath.Join(dir, "components", "plain"+Suffix)); err != nil {
		t.Fatal(err)
	}

	write(t, filepath.Join(dir, "broken.go"), "package views\nfunc (\n")
	if _, err := Generate(Options{Dir: dir}); err == nil {
		t.Error("a Go file that does not parse is an error")
	}
	if _, _, err := readGoTypes(filepath.Join(dir, "missing")); err == nil {
		t.Error("readGoTypes of a missing directory")
	}
}

// A @data field type whose package the template imports under another
// name is an error.
func TestDataImportClash(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "types.go"), "package views\n\nimport \"time\"\n\ntype P struct{ At time.Time }\n")
	write(t, filepath.Join(dir, "p"+Suffix), "@use(\"time\", tm)\n@data(P)")
	if _, err := Generate(Options{Dir: dir}); err == nil || !strings.Contains(err.Error(), "imported as time") {
		t.Errorf("err = %v", err)
	}
}

// Component views use their own index entries when compiled in a
// package: an @include of a component passes props like any view, and
// line directives cover tags.
func TestComponentLineDirectives(t *testing.T) {
	out, err := CompileSource("t.katana.html", []byte("<x-alert :a=\"1\">\n<x-slot:t>x</x-slot>\n</x-alert>"), CompileOptions{View: "t", LineDirectives: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"/*line t.katana.html:1*/ {", "/*line t.katana.html:2*/ {", "/*line t.katana.html:3*/ __c1.Slot"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("missing %s in\n%s", want, out)
		}
	}
}

// A component named with one letter is not mistaken for a malformed
// namespaced name.
func TestOneLetterComponent(t *testing.T) {
	out, err := CompileSource("t.katana.html", []byte(`<x-a />`), CompileOptions{View: "t"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "ComponentsA(w, ") {
		t.Errorf("no call of ComponentsA in\n%s", out)
	}
}
