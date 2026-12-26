package lsp

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/samehelhawary/golara-framework/internal/gen/katana/compiler"
)

// Typed completion inside a template's Go code ({{ idea. }}, @if(…),
// :status="…"): the word being completed is replaced in the template
// by a marker, the views are compiled in memory, the views package is
// type-checked with its imports read from the export data go list
// -export gives, and the marker's place in the generated Go says what
// to offer: the fields and methods of the value before the dot, the
// members of a package, or the names in scope.

// completeMarker stands for the word being completed.
const completeMarker = "zzKatanaComplete"

// More completion item kinds.
const (
	kindMethod    = 2
	kindFunction  = 3
	kindField     = 5
	kindVariable  = 6
	kindClass     = 7
	kindInterface = 8
	kindConstant  = 21
	kindStruct    = 22
)

// ListExports returns the export data files of the packages pkgs and
// their dependencies, by import path, as go list -export gives them in
// the module root. Server.ListExports defaults to it.
func ListExports(ctx context.Context, root string, pkgs []string) (map[string]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	args := append([]string{"list", "-e", "-export", "-deps", "-f", "{{.ImportPath}}\t{{.Export}}"}, pkgs...)
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = root
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errOut.String())
		if len(msg) > 400 {
			msg = msg[len(msg)-400:]
		}
		return nil, fmt.Errorf("go list -export in %s: %w: %s", root, err, msg)
	}
	exports := map[string]string{}
	sc := bufio.NewScanner(&out)
	for sc.Scan() {
		path, file, ok := strings.Cut(sc.Text(), "\t")
		if ok && file != "" {
			exports[path] = file
		}
	}
	return exports, nil
}

// typeEnv is what type-checking a module's views package needs: the
// export data of its imports, and an importer that reads it.
type typeEnv struct {
	key     string // the imports it was loaded for
	exports map[string]string
	err     error
	done    chan struct{} // closed when the load ends
	imp     types.Importer
}

// typeEnv returns the type environment of the module at root for the
// imports pkgs, loading it in the background when it is missing or was
// loaded for other imports, and waiting for it at most wait. It is nil
// when it is not loaded in time, could not be loaded, or the client
// does not allow running go.
func (s *Server) typeEnv(root string, pkgs []string, wait time.Duration) *typeEnv {
	key := strings.Join(pkgs, " ")
	s.mu.Lock()
	if !s.runApp {
		s.mu.Unlock()
		return nil
	}
	env := s.types[root]
	if env == nil || env.key != key && loaded(env) {
		env = &typeEnv{key: key, done: make(chan struct{})}
		s.types[root] = env
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			exports, err := s.ListExports(s.ctx, root, pkgs)
			s.mu.Lock()
			env.exports, env.err = exports, err
			s.mu.Unlock()
			close(env.done)
		}()
	}
	s.mu.Unlock()
	select {
	case <-env.done:
	case <-time.After(wait):
		return nil
	}
	if env.err != nil || env.key != key {
		return nil
	}
	if env.imp == nil {
		exports := env.exports
		env.imp = importer.ForCompiler(token.NewFileSet(), "gc", func(path string) (io.ReadCloser, error) {
			file, ok := exports[path]
			if !ok {
				return nil, errors.New("no export data for " + path)
			}
			return os.Open(file)
		})
	}
	return env
}

func loaded(env *typeEnv) bool {
	select {
	case <-env.done:
		return true
	default:
		return false
	}
}

// forgetTypes drops the type environment of the module at root, after
// a Go file of it changed: its export data may be out of date.
func (s *Server) forgetTypes(root string) {
	s.mu.Lock()
	if env := s.types[root]; env != nil && loaded(env) {
		delete(s.types, root)
	}
	s.mu.Unlock()
}

var (
	// The word being completed, maybe after a dot.
	wordBefore = regexp.MustCompile(`(\.?)(\w*)$`)
	wordAfter  = regexp.MustCompile(`^\w*`)
	// A directive's opening parenthesis.
	directiveOpen = regexp.MustCompile(`@\w+\s*\(`)
	// A bound attribute's value, not yet closed.
	boundValue = regexp.MustCompile(`\s:[\w.:-]+="[^"]*$`)
)

// inGoCode reports whether text, a template up to the cursor, ends
// inside Go code: an echo, a directive's arguments or a bound
// attribute of a component tag. It is only a cheap first test: the
// generated Go decides.
func inGoCode(text string) bool {
	open := max(strings.LastIndex(text, "{{"), strings.LastIndex(text, "{!!"))
	if open >= 0 && open > strings.LastIndex(text, "}}") && open > strings.LastIndex(text, "!!}") &&
		!strings.HasPrefix(text[open:], "{{--") && (open == 0 || text[open-1] != '@') {
		return true
	}
	line := text[strings.LastIndexByte(text, '\n')+1:]
	if locs := directiveOpen.FindAllStringIndex(line, -1); locs != nil {
		depth := 0
		for _, c := range line[locs[len(locs)-1][1]-1:] {
			switch c {
			case '(':
				depth++
			case ')':
				depth--
			}
		}
		if depth > 0 {
			return true
		}
	}
	return boundValue.MatchString(line) && openComponent(text) != ""
}

// overlay returns the open templates under the views root dir, by path
// relative to it, as they are in the editor.
func (s *Server) overlay(dir string) map[string][]byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	overlay := map[string][]byte{}
	for _, d := range s.docs {
		if rel, ok := relativeTemplate(dir, d.path); ok {
			overlay[rel] = []byte(d.text)
		}
	}
	return overlay
}

// relativeTemplate returns the path of a template relative to the views
// root dir, with / separators; ok is false outside it.
func relativeTemplate(dir, path string) (string, bool) {
	rel, err := filepath.Rel(dir, path)
	if err != nil || strings.HasPrefix(rel, "..") || !strings.HasSuffix(path, compiler.Suffix) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

// completeGo returns the completion items for the Go code at off in the
// template d, nil when off is not in Go code or nothing is known there.
func (s *Server) completeGo(d *document, off int, wait time.Duration) []CompletionItem {
	if !inGoCode(d.text[max(0, off-4000):off]) {
		return nil
	}
	dir, ok := viewsDir(d.path)
	if !ok {
		return nil
	}
	rel, ok := relativeTemplate(dir, d.path)
	if !ok {
		return nil
	}
	root, ok := moduleRoot(dir)
	if !ok {
		return nil
	}
	m := wordBefore.FindStringSubmatchIndex(d.text[:off])
	start := m[4]
	end := off + len(wordAfter.FindString(d.text[off:]))
	overlay := s.overlay(dir)
	overlay[rel] = []byte(d.text[:start] + completeMarker + d.text[end:])
	views, _ := compiler.CompileViews(compiler.Options{Dir: dir, Overlay: overlay})

	fset := token.NewFileSet()
	var files []*ast.File
	var self *ast.File
	generated := map[string]bool{}
	for _, v := range views {
		if v.Source == nil {
			continue
		}
		f, err := parser.ParseFile(fset, v.Name, v.Source, parser.SkipObjectResolution)
		if err != nil {
			continue
		}
		generated[v.Name] = true
		files = append(files, f)
		if v.Template == rel {
			self = f
		}
	}
	if self == nil {
		return nil
	}
	files = append(files, handWritten(fset, dir)...)
	imports := map[string]bool{}
	for _, f := range files {
		for _, im := range f.Imports {
			imports[strings.Trim(im.Path.Value, `"`)] = true
		}
	}
	pkgs := make([]string, 0, len(imports))
	for p := range imports {
		pkgs = append(pkgs, p)
	}
	sort.Strings(pkgs)
	env := s.typeEnv(root, pkgs, wait)
	if env == nil {
		return nil
	}
	info := &types.Info{
		Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{},
		Uses: map[*ast.Ident]types.Object{}, Scopes: map[ast.Node]*types.Scope{},
	}
	conf := types.Config{Importer: env.imp, Error: func(error) {}, FakeImportC: true}
	pkg, _ := conf.Check(self.Name.Name, fset, files, info)
	if pkg == nil {
		return nil
	}
	id, parent := findMarker(self)
	if id == nil || info.Defs[id] != nil {
		return nil
	}
	parens := !strings.HasPrefix(d.text[end:], "(")
	if sel, ok := parent.(*ast.SelectorExpr); ok && sel.Sel == id {
		return selectorItems(info, sel.X, pkg, parens)
	}
	return scopeItems(pkg, fset, id.Pos(), generated, d.text, parens)
}

// moduleRoot returns the directory of the go.mod above dir.
func moduleRoot(dir string) (string, bool) {
	for {
		if fileExists(filepath.Join(dir, "go.mod")) {
			return dir, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}

// handWritten parses the Go files of the views package that are not
// generated views or tests.
func handWritten(fset *token.FileSet, dir string) []*ast.File {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var files []*ast.File
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") ||
			strings.HasPrefix(name, "zz_") && strings.HasSuffix(name, ".katana.go") {
			continue
		}
		if f, err := parser.ParseFile(fset, filepath.Join(dir, name), nil, parser.SkipObjectResolution); err == nil {
			files = append(files, f)
		}
	}
	return files
}

// findMarker returns the marker's identifier in f and the node that
// holds it.
func findMarker(f *ast.File) (id *ast.Ident, parent ast.Node) {
	var stack []ast.Node
	ast.Inspect(f, func(n ast.Node) bool {
		if id != nil {
			return false
		}
		if n == nil {
			stack = stack[:len(stack)-1]
			return false
		}
		if x, ok := n.(*ast.Ident); ok && x.Name == completeMarker {
			id = x
			if len(stack) > 0 {
				parent = stack[len(stack)-1]
			}
			return false
		}
		stack = append(stack, n)
		return true
	})
	return id, parent
}

// selectorItems returns the members of x: those of a package, or the
// fields and methods of a value.
func selectorItems(info *types.Info, x ast.Expr, pkg *types.Package, parens bool) []CompletionItem {
	q := qualifier(pkg)
	if id, ok := x.(*ast.Ident); ok {
		if pn, ok := info.Uses[id].(*types.PkgName); ok {
			var items []CompletionItem
			scope := pn.Imported().Scope()
			for _, name := range scope.Names() {
				if obj := scope.Lookup(name); obj.Exported() {
					items = append(items, objectItem(obj, q, "", parens))
				}
			}
			return items
		}
	}
	tv, ok := info.Types[x]
	if !ok || tv.Type == nil || tv.IsType() {
		return nil
	}
	t := tv.Type
	visible := func(obj types.Object) bool { return obj.Exported() || obj.Pkg() == pkg }
	var items []CompletionItem
	seen := map[string]bool{}
	for i, f := range fields(t) {
		if visible(f) && !seen[f.Name()] {
			seen[f.Name()] = true
			items = append(items, objectItem(f, q, fmt.Sprintf("1%03d", i), parens))
		}
	}
	mt := t
	if _, ptr := t.(*types.Pointer); !ptr && !types.IsInterface(t) {
		mt = types.NewPointer(t)
	}
	ms := types.NewMethodSet(mt)
	for i := range ms.Len() {
		obj := ms.At(i).Obj()
		if visible(obj) && !seen[obj.Name()] {
			seen[obj.Name()] = true
			items = append(items, objectItem(obj, q, "2"+obj.Name(), parens))
		}
	}
	return items
}

// fields returns the fields of a struct, or a pointer to one, with the
// promoted fields of embedded structs after its own, shallowest first.
func fields(t types.Type) []*types.Var {
	var out []*types.Var
	seen := map[types.Type]bool{}
	level := []types.Type{t}
	for len(level) > 0 {
		var next []types.Type
		for _, t := range level {
			if p, ok := t.Underlying().(*types.Pointer); ok {
				t = p.Elem()
			}
			if seen[t] {
				continue
			}
			seen[t] = true
			st, ok := t.Underlying().(*types.Struct)
			if !ok {
				continue
			}
			for i := range st.NumFields() {
				f := st.Field(i)
				out = append(out, f)
				if f.Embedded() {
					next = append(next, f.Type())
				}
			}
		}
		level = next
	}
	return out
}

// scopeItems returns the names a template can use at pos: its
// variables, the hand-written declarations of the views package, the
// packages it imports with @use and the view helpers.
func scopeItems(pkg *types.Package, fset *token.FileSet, pos token.Pos, generated map[string]bool, template string, parens bool) []CompletionItem {
	q := qualifier(pkg)
	var items []CompletionItem
	seen := map[string]bool{completeMarker: true, "_": true, "d": true, "err": true}
	add := func(obj types.Object, sort string) {
		if name := obj.Name(); !seen[name] && !strings.HasPrefix(name, "__") {
			seen[name] = true
			items = append(items, objectItem(obj, q, sort, parens))
		}
	}
	for sc := pkg.Scope().Innermost(pos); sc != nil && sc != types.Universe; sc = sc.Parent() {
		for _, name := range sc.Names() {
			obj := sc.Lookup(name)
			switch {
			case sc == pkg.Scope():
				if p := fset.Position(obj.Pos()); !generated[filepath.Base(p.Filename)] {
					add(obj, "3"+name)
				}
			case sc.Parent() == pkg.Scope(): // the file's imports
				if pn, ok := obj.(*types.PkgName); ok && strings.Contains(template, `"`+pn.Imported().Path()+`"`) {
					add(obj, "4"+name)
				}
			case obj.Pos() < pos:
				add(obj, "1"+name)
			}
		}
	}
	for _, h := range compiler.Helpers() {
		if !seen[h.Name] {
			seen[h.Name] = true
			items = append(items, CompletionItem{
				Label: h.Name, Kind: kindFunction, Detail: "view helper → " + h.Func,
				InsertText: helperInsert(h.Name, parens), InsertTextFormat: snippet, SortText: "5" + h.Name,
			})
		}
	}
	return items
}

// qualifier writes other packages by their name.
func qualifier(pkg *types.Package) types.Qualifier {
	return func(p *types.Package) string {
		if p == pkg {
			return ""
		}
		return p.Name()
	}
}

// objectItem returns the completion item of obj.
func objectItem(obj types.Object, q types.Qualifier, sort string, parens bool) CompletionItem {
	it := CompletionItem{Label: obj.Name(), SortText: sort}
	if sort == "" {
		it.SortText = obj.Name()
	}
	switch o := obj.(type) {
	case *types.Var:
		it.Kind, it.Detail = kindVariable, types.TypeString(o.Type(), q)
		if o.IsField() {
			it.Kind = kindField
		}
	case *types.Func:
		sig, _ := o.Type().(*types.Signature)
		it.Kind, it.Detail = kindFunction, strings.TrimPrefix(types.ObjectString(o, q), "func ")
		if sig != nil && sig.Recv() != nil {
			it.Kind = kindMethod
			it.Detail = o.Name() + strings.TrimPrefix(types.TypeString(sig, q), "func")
		}
		// A method or function value is rarely what an echo wants: call
		// it, unless a parenthesis follows already.
		if sig != nil && parens {
			if sig.Params().Len() > 0 {
				it.InsertText, it.InsertTextFormat = o.Name()+"(${1})", snippet
			} else {
				it.InsertText = o.Name() + "()"
			}
		}
	case *types.Const:
		it.Kind, it.Detail = kindConstant, types.TypeString(o.Type(), q)
	case *types.TypeName:
		it.Kind, it.Detail = kindClass, types.TypeString(o.Type().Underlying(), q)
		switch o.Type().Underlying().(type) {
		case *types.Struct:
			it.Kind, it.Detail = kindStruct, "struct"
		case *types.Interface:
			it.Kind, it.Detail = kindInterface, "interface"
		}
	case *types.PkgName:
		it.Kind, it.Detail = kindModule, `"`+o.Imported().Path()+`"`
	}
	return it
}

func helperInsert(name string, parens bool) string {
	if parens {
		return name + "(${1})"
	}
	return name
}
