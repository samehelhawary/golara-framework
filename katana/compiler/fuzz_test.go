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

// seedTemplates adds every golden template as a fuzz seed.
func seedTemplates(f *testing.F) {
	paths, _ := filepath.Glob("testdata/*.txtar")
	for _, p := range paths {
		raw, err := os.ReadFile(p)
		if err != nil {
			f.Fatal(err)
		}
		for _, s := range parseArchive(string(raw)).files {
			if strings.HasSuffix(s.name, ".katana") {
				f.Add(s.data)
			}
		}
	}
	for _, s := range []string{"@", "{{", "@{{", "{!!", "@@", "@if(", "@verbatim", "{{--", "@go", "@foreach(a as b)@break(9)@endforeach",
		"<x-", "<x-a", "</x-", "<x-slot:", "<x-a {{", "<x-a b=\"{{", "<x-a @class(", "<x-a :$", "<x-dynamic-component :component=\"n\">"} {
		f.Add(s)
	}
}

// FuzzParse checks that parsing never panics and that positions stay in
// the template.
func FuzzParse(f *testing.F) {
	seedTemplates(f)
	f.Fuzz(func(t *testing.T, src string) {
		tpl, err := Parse("f.katana.html", []byte(src))
		if err != nil {
			if !strings.HasPrefix(err.Error(), "f.katana.html:") {
				t.Fatalf("error without position: %v", err)
			}
			return
		}
		var walk func([]Node)
		walk = func(ns []Node) {
			for _, n := range ns {
				if p := n.Position(); p.Offset < 0 || p.Offset > len(src)+3 || p.Line < 1 || p.Col < 1 {
					t.Fatalf("position %+v outside the template", p)
				}
				if d, ok := n.(*Directive); ok {
					walk(d.Body)
					for _, b := range d.Branches {
						walk(b.Body)
					}
				}
			}
		}
		walk(tpl.Nodes)
	})
}

// FuzzCompile checks that a template either fails with a positioned
// error or compiles into one well-formed Go file whose only
// declarations are the view's: template content cannot inject Go.
func FuzzCompile(f *testing.F) {
	seedTemplates(f)
	f.Fuzz(func(t *testing.T, src string) {
		out, err := CompileSource("f.katana.html", []byte(src), CompileOptions{View: "t", LineDirectives: len(src)%2 == 0})
		if err != nil {
			if !strings.HasPrefix(err.Error(), "f.katana.html:") {
				t.Fatalf("unexpected error: %v", err)
			}
			return
		}
		file, err := parser.ParseFile(token.NewFileSet(), "", out, 0)
		if err != nil {
			t.Fatalf("generated code does not parse: %v\n%s", err, out)
		}
		funcs := 0
		for _, d := range file.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Recv != nil || !allowedFuncs[d.Name.Name] {
					t.Fatalf("unexpected func %s\n%s", d.Name.Name, out)
				}
				funcs++
			case *ast.GenDecl:
				if d.Tok == token.TYPE && (len(d.Specs) != 1 || d.Specs[0].(*ast.TypeSpec).Name.Name != "TData") {
					t.Fatalf("unexpected type declaration\n%s", out)
				}
				if d.Tok != token.TYPE && d.Tok != token.IMPORT {
					t.Fatalf("unexpected %s declaration\n%s", d.Tok, out)
				}
			}
		}
		if funcs == 0 {
			t.Fatalf("no render function\n%s", out)
		}
	})
}

// allowedFuncs are the functions a generated view may declare.
var allowedFuncs = map[string]bool{"T": true, "NewTData": true, "TDataFromMap": true, "init": true}
