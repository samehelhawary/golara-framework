package compiler

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// goStruct is a struct type declared in the views package's hand-written
// Go files, which a template can take as its data with @data (the
// source framework's class-based components).
type goStruct struct {
	Name   string
	Fields []goField // exported, not embedded
	// Component: the struct embeds katana.Component.
	Component bool
	// New: the package declares func New<Name>() <Name>.
	New bool
	// ShouldRender: the type has a ShouldRender() bool method.
	ShouldRender bool
}

type goField struct {
	Name, Type string
	// imports maps the package names the type uses to their paths.
	imports map[string]string
}

// props returns the struct's fields as props, named with a lower-case
// first word (UserID → userID, URL → url).
func (s *goStruct) props() []prop {
	out := make([]prop, len(s.Fields))
	for i, f := range s.Fields {
		out[i] = prop{Name: lowerFirst(f.Name), Field: f.Name, Type: f.Type, imports: f.imports}
	}
	return out
}

// lowerFirst lower-cases the first word of an exported Go name: User →
// user, UserID → userID, URL → url, HTMLBody → htmlBody.
func lowerFirst(name string) string {
	runes := []rune(name)
	n := 0
	for n < len(runes) && unicode.IsUpper(runes[n]) {
		n++
	}
	switch {
	case n == 0:
		return name
	case n == 1 || n == len(runes):
	default:
		if unicode.IsLower(runes[n]) {
			n-- // the last upper-case letter starts the next word
		}
	}
	for i := 0; i < n; i++ {
		runes[i] = unicode.ToLower(runes[i])
	}
	return string(runes)
}

// readGoTypes parses the hand-written Go files of dir (not tests, not
// generated views) for their struct types and custom directives.
func readGoTypes(dir string) (map[string]*goStruct, map[string]*customDirective, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, err
	}
	fset := token.NewFileSet()
	var files []*ast.File
	for _, e := range entries {
		name := e.Name()
		path := filepath.Join(dir, name)
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") || isGenerated(path) {
			continue
		}
		f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution|parser.ParseComments)
		if err != nil {
			return nil, nil, err
		}
		files = append(files, f)
	}
	dirs, err := goDirectives(fset, files)
	if err != nil {
		return nil, nil, err
	}
	return goTypes(files), dirs, nil
}

// goTypes collects the struct types of a package's files.
func goTypes(files []*ast.File) map[string]*goStruct {
	types := map[string]*goStruct{}
	type fn struct {
		name, recv string
		params     int
		result     string
	}
	var funcs []fn
	for _, f := range files {
		imports := fileImports(f)
		for _, decl := range f.Decls {
			switch decl := decl.(type) {
			case *ast.GenDecl:
				for _, spec := range decl.Specs {
					ts, ok := spec.(*ast.TypeSpec)
					if !ok || ts.TypeParams != nil {
						continue
					}
					st, ok := ts.Type.(*ast.StructType)
					if !ok {
						continue
					}
					types[ts.Name.Name] = structOf(ts.Name.Name, st, imports)
				}
			case *ast.FuncDecl:
				x := fn{name: decl.Name.Name, params: decl.Type.Params.NumFields()}
				if decl.Recv != nil && len(decl.Recv.List) == 1 {
					x.recv = recvName(decl.Recv.List[0].Type)
				}
				if r := decl.Type.Results; r != nil && r.NumFields() == 1 {
					x.result = printNode(r.List[0].Type)
				}
				funcs = append(funcs, x)
			}
		}
	}
	for _, f := range funcs {
		switch {
		case f.recv == "" && strings.HasPrefix(f.name, "New") && f.params == 0:
			if st := types[f.name[3:]]; st != nil && f.result == st.Name {
				st.New = true
			}
		case f.recv != "" && f.name == "ShouldRender" && f.params == 0 && f.result == "bool":
			if st := types[f.recv]; st != nil {
				st.ShouldRender = true
			}
		}
	}
	return types
}

func recvName(x ast.Expr) string {
	if s, ok := x.(*ast.StarExpr); ok {
		x = s.X
	}
	if id, ok := x.(*ast.Ident); ok {
		return id.Name
	}
	return ""
}

// fileImports maps a file's package names to import paths (the last
// element of the path when the import has no name).
func fileImports(f *ast.File) map[string]string {
	out := map[string]string{}
	for _, imp := range f.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		name := path[strings.LastIndex(path, "/")+1:]
		if imp.Name != nil {
			name = imp.Name.Name
		}
		out[name] = path
	}
	return out
}

func structOf(name string, st *ast.StructType, imports map[string]string) *goStruct {
	s := &goStruct{Name: name}
	for _, f := range st.Fields.List {
		if len(f.Names) == 0 {
			if sel, ok := f.Type.(*ast.SelectorExpr); ok && sel.Sel.Name == "Component" {
				if id, ok := sel.X.(*ast.Ident); ok && imports[id.Name] == KatanaImport {
					s.Component = true
				}
			}
			continue
		}
		typ := printNode(f.Type)
		used := map[string]string{}
		ast.Inspect(f.Type, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok {
				if id, ok := sel.X.(*ast.Ident); ok {
					if path, ok := imports[id.Name]; ok {
						used[id.Name] = path
					}
				}
			}
			return true
		})
		for _, n := range f.Names {
			if r, _ := utf8.DecodeRuneInString(n.Name); !unicode.IsUpper(r) {
				continue
			}
			s.Fields = append(s.Fields, goField{Name: n.Name, Type: typ, imports: used})
		}
	}
	return s
}
