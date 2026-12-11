package scaffold

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
)

// ProvidersFile is the application's provider list, relative to the base
// path: the source framework's bootstrap/providers.php. It holds
//
//	func Providers() []foundation.Provider {
//		return []foundation.Provider{
//			providers.AppServiceProvider{},
//		}
//	}
//
// which the application passes to Builder.WithProviders.
const ProvidersFile = "bootstrap/providers.go"

// AddProviderToBootstrapFile adds the provider type typ of the package
// importPath to the list in the Providers function of the Go file at
// file, importing the package when needed, and keeps the list sorted and
// free of duplicates (the source framework's
// ServiceProvider::addProviderToBootstrapFile). It reports false, doing
// nothing, when the file does not exist.
func AddProviderToBootstrapFile(file, importPath, typ string) (bool, error) {
	return editProviders(file, func(pkg string, elems []string) []string {
		return append(elems, pkg+"."+typ+"{}")
	}, importPath)
}

// RemoveProviderFromBootstrapFile removes the provider type typ of the
// package importPath from the list (the source framework's
// removeProviderFromBootstrapFile). It reports false when the file does
// not exist.
func RemoveProviderFromBootstrapFile(file, importPath, typ string) (bool, error) {
	return editProviders(file, func(pkg string, elems []string) []string {
		return slices.DeleteFunc(elems, func(e string) bool {
			e = strings.TrimPrefix(e, "&")
			return e == pkg+"."+typ+"{}"
		})
	}, importPath)
}

// editProviders rewrites the elements of the slice literal Providers
// returns with edit, which receives the name the file uses for
// importPath. The file's other content is kept.
func editProviders(file string, edit func(pkg string, elems []string) []string, importPath string) (bool, error) {
	src, err := os.ReadFile(file)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, file, src, parser.ParseComments)
	if err != nil {
		return false, err
	}
	lit := providersLiteral(f)
	if lit == nil {
		return false, fmt.Errorf("scaffold: %s has no func Providers returning a []foundation.Provider literal", file)
	}
	pkg, imported := importName(f, importPath)
	var elems []string
	for _, e := range lit.Elts {
		elems = append(elems, string(src[fset.Position(e.Pos()).Offset:fset.Position(e.End()).Offset]))
	}
	elems = edit(pkg, elems)
	slices.Sort(elems)
	elems = slices.Compact(elems)

	var b bytes.Buffer
	open, closing := fset.Position(lit.Lbrace).Offset, fset.Position(lit.Rbrace).Offset
	b.Write(src[:open+1])
	b.WriteString("\n")
	for _, e := range elems {
		b.WriteString("\t\t" + e + ",\n")
	}
	b.WriteString("\t")
	b.Write(src[closing:])
	out := b.Bytes()
	if !imported && slices.ContainsFunc(elems, func(e string) bool { return strings.HasPrefix(strings.TrimPrefix(e, "&"), pkg+".") }) {
		out = addImport(fset, f, out, importPath)
	}
	formatted, err := format.Source(out)
	if err != nil {
		return false, fmt.Errorf("scaffold: rewrite %s: %w", file, err)
	}
	if err := os.WriteFile(file, formatted, 0o644); err != nil { //nolint:gosec // source files are meant to be readable
		return false, err
	}
	return true, nil
}

// providersLiteral returns the composite literal func Providers returns.
func providersLiteral(f *ast.File) *ast.CompositeLit {
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Name.Name != "Providers" || fn.Body == nil {
			continue
		}
		var lit *ast.CompositeLit
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			if ret, ok := n.(*ast.ReturnStmt); ok && len(ret.Results) == 1 && lit == nil {
				lit, _ = ret.Results[0].(*ast.CompositeLit)
			}
			return lit == nil
		})
		return lit
	}
	return nil
}

// importName returns the name the file uses for importPath and whether it
// is imported.
func importName(f *ast.File, importPath string) (string, bool) {
	for _, imp := range f.Imports {
		p, _ := strconv.Unquote(imp.Path.Value)
		if p != importPath {
			continue
		}
		if imp.Name != nil {
			return imp.Name.Name, true
		}
		return path.Base(p), true
	}
	return path.Base(importPath), false
}

// addImport adds importPath to src, f's source rewritten after f was
// parsed only after its imports: offsets before the provider list are
// unchanged.
func addImport(fset *token.FileSet, f *ast.File, src []byte, importPath string) []byte {
	spec := strconv.Quote(importPath)
	for _, d := range f.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok || gd.Tok != token.IMPORT {
			continue
		}
		if gd.Lparen.IsValid() {
			at := fset.Position(gd.Rparen).Offset
			return slices.Concat(src[:at], []byte("\n\t"+spec+"\n"), src[at:])
		}
		at := fset.Position(gd.End()).Offset
		return slices.Concat(src[:at], []byte("\nimport "+spec+"\n"), src[at:])
	}
	at := fset.Position(f.Name.End()).Offset
	return slices.Concat(src[:at], []byte("\n\nimport "+spec+"\n"), src[at:])
}
