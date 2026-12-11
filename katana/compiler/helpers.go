package compiler

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
)

// helper is a source framework view helper a template can call by its
// name (route("home"), old("email"), __("auth.failed")); the compiler
// rewrites the call to the runtime function that takes the view's writer
// or context, unless the views package declares a function of that name.
type helper struct {
	pkg, name string // the runtime function
	arg       string // inserted first argument: "w", "w.Context()" or ""
}

var helpers = map[string]helper{
	"route":        {KatanaImport, "Route", "w"},
	"url":          {KatanaImport, "URL", "w"},
	"asset":        {KatanaImport, "Asset", "w"},
	"secure_asset": {KatanaImport, "SecureAsset", "w"},
	"old":          {KatanaImport, "Old", "w"},
	"config":       {KatanaImport, "Config", "w"},
	"session":      {KatanaImport, "SessionGet", "w"},
	"csrf_token":   {KatanaImport, "CSRFToken", "w"},
	"csrf_field":   {KatanaImport, "CSRFFieldHTML", "w"},
	"method_field": {KatanaImport, "MethodFieldHTML", ""},
	"__":           {translationImport, "T", "w.Context()"},
	"trans":        {translationImport, "T", "w.Context()"},
	"trans_choice": {translationImport, "Choice", "w.Context()"},
}

// rewriteHelpers replaces the calls of x to view helpers with calls of
// their runtime functions.
func (e *emitter) rewriteHelpers(x ast.Node) {
	ast.Inspect(x, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		id, ok := call.Fun.(*ast.Ident)
		if !ok {
			return true
		}
		h, ok := helpers[id.Name]
		if !ok || e.opts.decls[id.Name] {
			return true
		}
		base := "katana"
		if h.pkg == translationImport {
			base = "translation"
		}
		call.Fun = &ast.SelectorExpr{X: ast.NewIdent(e.pkg(h.pkg, base)), Sel: ast.NewIdent(h.name)}
		if h.arg != "" {
			call.Args = append([]ast.Expr{ast.NewIdent(h.arg)}, call.Args...)
		}
		return true
	})
}

// declaredNames returns the package-level functions and variables of the
// hand-written Go files of dir, which shadow the view helpers.
func declaredNames(dir string) map[string]bool {
	out := map[string]bool{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return out
	}
	fset := token.NewFileSet()
	for _, en := range entries {
		name := en.Name()
		path := filepath.Join(dir, name)
		if en.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") || isGenerated(path) {
			continue
		}
		f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			continue
		}
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil {
					out[d.Name.Name] = true
				}
			case *ast.GenDecl:
				for _, s := range d.Specs {
					if vs, ok := s.(*ast.ValueSpec); ok {
						for _, n := range vs.Names {
							out[n.Name] = true
						}
					}
				}
			}
		}
	}
	return out
}
