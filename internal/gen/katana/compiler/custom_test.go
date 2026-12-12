package compiler

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

func TestCustomDirectiveDeclarations(t *testing.T) {
	head := "package views\n\nimport k \"github.com/samehelhawary/golara-framework/katana\"\n\n"
	for _, c := range []struct{ src, err string }{
		// Source: BladeCustomTest::testInvalidCustomNames, testInvalidCustomNames2
		{"//katana:directive custom-custom\nfunc f(w *k.Writer) {}", "invalid directive name"},
		{"//katana:directive custom:custom\nfunc f(w *k.Writer) {}", "invalid directive name"},
		{"type T struct{}\n//katana:directive a\nfunc (T) f(w *k.Writer) {}", "plain function"},
		{"//katana:directive a\nfunc f[X any](w *k.Writer) {}", "plain function"},
		{"//katana:if a\nfunc f() int { return 0 }", "must return bool"},
		{"//katana:if a\nfunc f() (bool, error) { return false, nil }", "must return bool"},
		{"//katana:directive a\nfunc f() {}", "take the *katana.Writer first"},
		{"//katana:directive a\nfunc f(w k.Writer) {}", "take the *katana.Writer first"},
		{"//katana:directive a\nfunc f(w *other.Writer) {}", "take the *katana.Writer first"},
		{"//katana:directive a\nfunc f(w *k.Writer) string { return \"\" }", "nothing or an error"},
		{"//katana:directive a\nfunc f(w *k.Writer) {}\n//katana:if A\nfunc g() bool { return true }", "also declared by f"},
		{"//katana:directive a\nfunc f(w *k.Writer) {}\n//katana:other b\n//not a directive\nfunc g() {}", ""},
	} {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, "d.go", head+c.src, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		_, err = goDirectives(fset, []*ast.File{f})
		switch {
		case c.err == "" && err != nil:
			t.Errorf("%q: %v", c.src, err)
		case c.err != "" && (err == nil || !strings.Contains(err.Error(), c.err)):
			t.Errorf("%q: err = %v, want %q", c.src, err, c.err)
		}
	}
}

// Custom directives reach templates through Generate, and a bad
// declaration fails it.
func TestGenerateCustomDirectives(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "d.go"), "package views\n\nimport \"github.com/samehelhawary/golara-framework/katana\"\n\n//katana:directive hello\nfunc hello(w *katana.Writer, name string) { w.Raw(name) }\n")
	write(t, filepath.Join(dir, "page"+Suffix), "@hello('x')")
	files, err := Generate(Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(files[0].Source), `hello(w, "x")`) {
		t.Errorf("generated:\n%s", files[0].Source)
	}
	write(t, filepath.Join(dir, "d.go"), "package views\n\n//katana:directive hello\nfunc hello() {}\n")
	if _, err := Generate(Options{Dir: dir}); err == nil || !strings.Contains(err.Error(), "d.go:3") {
		t.Errorf("err = %v", err)
	}
}

// A namespace prefixes the registered and composed name only.
func TestGenerateNamespace(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "tailwind"+Suffix), "x")
	files, err := Generate(Options{Dir: dir, Package: "views", Namespace: "pagination"})
	if err != nil {
		t.Fatal(err)
	}
	src := string(files[0].Source)
	for _, want := range []string{`"pagination::tailwind",`, `view.Compose(w, "pagination::tailwind", d)`, "func Tailwind("} {
		if !strings.Contains(src, want) {
			t.Errorf("missing %s in\n%s", want, src)
		}
	}
}
