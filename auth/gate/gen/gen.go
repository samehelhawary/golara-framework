// Package gen implements golara gen policies: policy dispatch written at
// build time.
//
// The source framework finds a policy's method for an ability by name at
// run time (method_exists, then a dynamic call). Here every exported type
// of the package whose name ends in "Policy" gets, in the generated file,
// the three methods of gate.PolicyHandler: a switch from each ability to
// its method. A policy method is
//
//	Name(ctx context.Context, u U, args...) R
//
// with R one of bool, gate.Response, (bool, error) or (gate.Response,
// error). Its abilities are its name with a lower-case first letter and
// the dashed form ("ForceDelete" answers "forceDelete" and
// "force-delete"). An argument of another type, or a missing one, makes
// the method abstain. A method with the comment //golara:guests is called
// for guests (with the zero U); others are not, which is what a non-null
// user type does in the source. An optional
//
//	Before(ctx context.Context, u U, ability string) R
//
// runs before every method (//golara:guests applies to it too).
//
// RegisterPolicies registers each policy for its model type: the type
// named by a //golara:policy <Type> comment on the policy type, else the
// type of the first model argument of its methods (View, Update, Delete,
// Restore, ForceDelete first). That is the source's policy
// auto-discovery and #[UsePolicy], decided once, at build time.
//
// A policy is built by its constructor New<Type>() when the package has
// one without parameters, else as the zero value (a pointer to it when a
// method has a pointer receiver).
package gen

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/printer"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// DefaultDir is the directory scanned without an argument.
const DefaultDir = "app/policies"

// DefaultOutput is the name of the generated file.
const DefaultOutput = "zz_policies.go"

const gatePath = "github.com/samehelhawary/golara-framework/auth/gate"

// ErrStale is returned by Check when the generated file is out of date.
var ErrStale = errors.New("gen policies: generated file is out of date")

// Options configure Generate.
type Options struct {
	Dir    string // the policy package directory
	Output string // the generated file's name (DefaultOutput)
}

// Method is one policy method.
type Method struct {
	Name      string
	Abilities []string
	User      string   // the user type
	Args      []string // the argument types after the user
	Result    string   // bool, response, bool-error or response-error
	Guests    bool
}

// Policy is one discovered policy.
type Policy struct {
	Type    string
	Model   string // the model type it is registered for, "" for none
	Pointer bool   // the generated methods have a pointer receiver
	Make    string // the expression that builds it
	Before  *Method
	Methods []Method
}

// Result is what Generate produced.
type Result struct {
	Path     string // the generated file
	Source   []byte // nil when the package has no policies
	Policies []Policy
}

type rawMethod struct {
	file    *ast.File
	fn      *ast.FuncDecl
	pointer bool
}

type typeDecl struct {
	file     *ast.File
	isStruct bool
	model    string // //golara:policy
}

// Generate scans opts.Dir and returns the generated file.
func Generate(opts Options) (*Result, error) {
	if opts.Output == "" {
		opts.Output = DefaultOutput
	}
	fset := token.NewFileSet()
	entries, err := os.ReadDir(opts.Dir)
	if err != nil {
		return nil, err
	}
	var (
		pkgName string
		types   = map[string]typeDecl{}
		ctors   = map[string]bool{}
		methods = map[string][]rawMethod{}
		imports = map[string]string{} // name → path
	)
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") || name == opts.Output {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(opts.Dir, name), nil, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		if pkgName == "" {
			pkgName = f.Name.Name
		}
		for _, decl := range f.Decls {
			switch d := decl.(type) {
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					ts, ok := spec.(*ast.TypeSpec)
					if !ok || ts.TypeParams != nil || !ast.IsExported(ts.Name.Name) || !strings.HasSuffix(ts.Name.Name, "Policy") {
						continue
					}
					_, isStruct := ts.Type.(*ast.StructType)
					doc := ts.Doc
					if doc == nil && len(d.Specs) == 1 {
						doc = d.Doc
					}
					types[ts.Name.Name] = typeDecl{file: f, isStruct: isStruct, model: directive(doc, "policy")}
				}
			case *ast.FuncDecl:
				if d.Recv == nil {
					if strings.HasPrefix(d.Name.Name, "New") && d.Type.Params.NumFields() == 0 && d.Type.Results.NumFields() == 1 && d.Type.TypeParams == nil {
						ctors[d.Name.Name] = true
					}
					continue
				}
				typeName, pointer, ok := receiver(d)
				if ok && ast.IsExported(d.Name.Name) {
					methods[typeName] = append(methods[typeName], rawMethod{f, d, pointer})
				}
			}
		}
	}

	var found []Policy
	for _, typeName := range slices.Sorted(mapKeys(types)) {
		td := types[typeName]
		p := Policy{Type: typeName}
		pim := map[string]string{} // the imports this policy's code needs
		for _, rm := range methods[typeName] {
			if rm.pointer {
				p.Pointer = true
			}
			switch rm.fn.Name.Name {
			case "GateHas", "GateBefore", "GateCall":
				continue
			}
			mim := map[string]string{}
			m, ok, err := parseMethod(fset, rm, mim)
			if err != nil {
				return nil, err
			}
			if !ok {
				continue
			}
			if m.Name == "Before" {
				if len(m.Args) != 1 || m.Args[0] != "string" {
					continue
				}
				m.Args = nil
				p.Before = &m
			} else {
				p.Methods = append(p.Methods, m)
			}
			if err := mergeImports(pim, mim); err != nil {
				return nil, err
			}
		}
		if len(p.Methods) == 0 {
			continue
		}
		if err := mergeImports(imports, pim); err != nil {
			return nil, err
		}
		slices.SortFunc(p.Methods, func(a, b Method) int { return strings.Compare(a.Name, b.Name) })
		p.Model = td.model
		if p.Model != "" {
			if err := importsOf(td.file, p.Model, imports); err != nil {
				return nil, err
			}
		} else {
			p.Model = guessModel(p.Methods)
		}
		p.Make = construct(typeName, p.Pointer, td.isStruct, ctors)
		found = append(found, p)
	}
	res := &Result{Path: filepath.Join(opts.Dir, opts.Output), Policies: found}
	if len(found) == 0 {
		return res, nil
	}
	src, err := render(pkgName, found, imports)
	if err != nil {
		return nil, err
	}
	res.Source = src
	return res, nil
}

func mapKeys[V any](m map[string]V) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

// directive returns the argument of //golara:<name> in doc, "" when
// absent; a bare directive gives "true".
func directive(doc *ast.CommentGroup, name string) string {
	if doc == nil {
		return ""
	}
	prefix := "//golara:" + name
	for _, c := range doc.List {
		if rest, ok := strings.CutPrefix(c.Text, prefix); ok && (rest == "" || rest[0] == ' ' || rest[0] == '\t') {
			if rest = strings.TrimSpace(rest); rest != "" {
				return rest
			}
			return "true"
		}
	}
	return ""
}

var preferred = []string{"View", "Update", "Delete", "Restore", "ForceDelete"}

func guessModel(ms []Method) string {
	for _, name := range preferred {
		for _, m := range ms {
			if m.Name == name && len(m.Args) > 0 {
				return m.Args[0]
			}
		}
	}
	for _, m := range ms {
		if len(m.Args) > 0 {
			return m.Args[0]
		}
	}
	return ""
}

func receiver(d *ast.FuncDecl) (name string, pointer, ok bool) {
	if len(d.Recv.List) != 1 {
		return "", false, false
	}
	t := d.Recv.List[0].Type
	if s, isStar := t.(*ast.StarExpr); isStar {
		t, pointer = s.X, true
	}
	id, isIdent := t.(*ast.Ident)
	if !isIdent {
		return "", false, false // generic receivers are skipped
	}
	return id.Name, pointer, true
}

// parseMethod reads a policy method; ok is false when its signature is
// not one.
func parseMethod(fset *token.FileSet, rm rawMethod, imports map[string]string) (m Method, ok bool, err error) {
	d, f := rm.fn, rm.file
	var params []ast.Expr
	for _, p := range d.Type.Params.List {
		n := max(len(p.Names), 1)
		for range n {
			params = append(params, p.Type)
		}
	}
	if len(params) < 2 || !isContext(f, params[0]) {
		return m, false, nil
	}
	for _, p := range params {
		if _, variadic := p.(*ast.Ellipsis); variadic {
			return m, false, nil
		}
	}
	m.Result = resultKind(f, d.Type.Results)
	if m.Result == "" {
		return m, false, nil
	}
	m.Name = d.Name.Name
	m.Guests = directive(d.Doc, "guests") != ""
	types := make([]string, 0, len(params)-1)
	for _, p := range params[1:] {
		if err := collectImports(f, p, imports); err != nil {
			return m, false, err
		}
		var buf bytes.Buffer
		if err := printer.Fprint(&buf, fset, p); err != nil {
			return m, false, err
		}
		types = append(types, buf.String())
	}
	m.User, m.Args = types[0], types[1:]
	m.Abilities = abilities(m.Name)
	return m, true, nil
}

// abilities returns the ability names of a method: "forceDelete" and
// "force-delete" for ForceDelete.
func abilities(name string) []string {
	r := []rune(name)
	r[0] = unicode.ToLower(r[0])
	camel := string(r)
	var b strings.Builder
	for i, c := range r {
		if unicode.IsUpper(c) && i > 0 && (unicode.IsLower(r[i-1]) || unicode.IsDigit(r[i-1])) {
			b.WriteByte('-')
		}
		b.WriteRune(unicode.ToLower(c))
	}
	if dashed := b.String(); dashed != camel && strings.Contains(dashed, "-") {
		return []string{camel, dashed}
	}
	return []string{camel}
}

func isContext(f *ast.File, e ast.Expr) bool {
	sel, ok := e.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Context" {
		return false
	}
	x, ok := sel.X.(*ast.Ident)
	return ok && importPath(f, x.Name) == "context"
}

func isIdent(e ast.Expr, name string) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == name
}

func isResponse(f *ast.File, e ast.Expr) bool {
	sel, ok := e.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Response" {
		return false
	}
	x, ok := sel.X.(*ast.Ident)
	return ok && importPath(f, x.Name) == gatePath
}

func resultKind(f *ast.File, res *ast.FieldList) string {
	var out []ast.Expr
	if res != nil {
		for _, r := range res.List {
			for range max(len(r.Names), 1) {
				out = append(out, r.Type)
			}
		}
	}
	switch {
	case len(out) == 1 && isIdent(out[0], "bool"):
		return "bool"
	case len(out) == 1 && isResponse(f, out[0]):
		return "response"
	case len(out) == 2 && isIdent(out[1], "error") && isIdent(out[0], "bool"):
		return "bool-error"
	case len(out) == 2 && isIdent(out[1], "error") && isResponse(f, out[0]):
		return "response-error"
	}
	return ""
}

// importPath returns the path of the import named name in f.
func importPath(f *ast.File, name string) string {
	for _, imp := range f.Imports {
		p, _ := strconv.Unquote(imp.Path.Value)
		n := path.Base(p)
		if imp.Name != nil {
			n = imp.Name.Name
		}
		if n == name {
			return p
		}
	}
	return ""
}

// importsOf records the imports a type expression written in a
// directive needs.
func importsOf(f *ast.File, typeExpr string, into map[string]string) error {
	e, err := parser.ParseExpr(typeExpr)
	if err != nil {
		return fmt.Errorf("gen policies: //golara:policy %s: %w", typeExpr, err)
	}
	return collectImports(f, e, into)
}

func mergeImports(into, from map[string]string) error {
	for n, p := range from {
		if prev, ok := into[n]; ok && prev != p {
			return fmt.Errorf("gen policies: import name %s refers to both %s and %s", n, prev, p)
		}
		into[n] = p
	}
	return nil
}

func collectImports(f *ast.File, expr ast.Expr, into map[string]string) error {
	var err error
	ast.Inspect(expr, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		x, ok := sel.X.(*ast.Ident)
		if !ok {
			return true
		}
		p := importPath(f, x.Name)
		if p == "" {
			err = fmt.Errorf("gen policies: %s: no import for %s", f.Name.Name, x.Name)
			return false
		}
		if prev, ok := into[x.Name]; ok && prev != p {
			err = fmt.Errorf("gen policies: import name %s refers to both %s and %s", x.Name, prev, p)
			return false
		}
		into[x.Name] = p
		return false
	})
	return err
}

func construct(typeName string, pointer, isStruct bool, ctors map[string]bool) string {
	switch {
	case ctors["New"+typeName]:
		return "New" + typeName + "()"
	case isStruct && pointer:
		return "&" + typeName + "{}"
	case isStruct:
		return typeName + "{}"
	case pointer:
		return "new(" + typeName + ")"
	default:
		return "*new(" + typeName + ")"
	}
}

func render(pkg string, ps []Policy, imports map[string]string) ([]byte, error) {
	gt, ctxName := "gate", "context"
	if p, ok := imports["gate"]; ok && p != gatePath {
		gt = "golaragate"
	}
	if p, ok := imports["context"]; ok && p != "context" {
		ctxName = "stdcontext"
	}
	var b bytes.Buffer
	b.WriteString("// Code generated by golara gen policies. DO NOT EDIT.\n\n")
	fmt.Fprintf(&b, "package %s\n\nimport (\n", pkg)
	if ctxName == "context" {
		b.WriteString("\t\"context\"\n")
	} else {
		b.WriteString("\tstdcontext \"context\"\n")
	}
	if gt == "gate" {
		fmt.Fprintf(&b, "\t%q\n", gatePath)
	} else {
		fmt.Fprintf(&b, "\tgolaragate %q\n", gatePath)
	}
	for _, n := range slices.Sorted(mapKeys(imports)) {
		p := imports[n]
		if (n == "gate" && p == gatePath) || (n == "context" && p == "context") {
			continue
		}
		if path.Base(p) == n {
			fmt.Fprintf(&b, "\t%q\n", p)
		} else {
			fmt.Fprintf(&b, "\t%s %q\n", n, p)
		}
	}
	b.WriteString(")\n\n")

	b.WriteString("// RegisterPolicies registers the policies of this package with g.\n")
	fmt.Fprintf(&b, "func RegisterPolicies(g *%s.Gate) {\n", gt)
	for _, p := range ps {
		if p.Model != "" {
			fmt.Fprintf(&b, "\t%s.Policy[%s](g, %s)\n", gt, p.Model, p.Make)
		} else {
			fmt.Fprintf(&b, "\t// %s takes no model argument: register it with g.Resource or g.DefineMethod.\n", p.Type)
		}
	}
	b.WriteString("}\n")

	zero := gt + ".Response{}, nil"
	for _, p := range ps {
		recv := "p " + p.Type
		if p.Pointer {
			recv = "p *" + p.Type
		}
		fmt.Fprintf(&b, "\n// GateHas implements %s.PolicyHandler.\nfunc (%s) GateHas(ability string) bool {\n\tswitch ability {\n\tcase ", gt, recv)
		var all []string
		for _, m := range p.Methods {
			for _, a := range m.Abilities {
				all = append(all, strconv.Quote(a))
			}
		}
		b.WriteString(strings.Join(all, ", "))
		b.WriteString(":\n\t\treturn true\n\t}\n\treturn false\n}\n")

		fmt.Fprintf(&b, "\n// GateBefore implements %s.PolicyHandler.\nfunc (%s) GateBefore(ctx %s.Context, user any, ability string, args []any) (%s.Response, error) {\n", gt, recv, ctxName, gt)
		if p.Before == nil {
			fmt.Fprintf(&b, "\treturn %s\n}\n", zero)
		} else {
			writeCall(&b, gt, p.Before, "ability")
			b.WriteString("}\n")
		}

		fmt.Fprintf(&b, "\n// GateCall implements %s.PolicyHandler.\nfunc (%s) GateCall(ctx %s.Context, user any, ability string, args []any) (%s.Response, error) {\n\tswitch ability {\n", gt, recv, ctxName, gt)
		for _, m := range p.Methods {
			quoted := make([]string, len(m.Abilities))
			for i, a := range m.Abilities {
				quoted[i] = strconv.Quote(a)
			}
			fmt.Fprintf(&b, "\tcase %s:\n", strings.Join(quoted, ", "))
			writeCall(&b, gt, &m, "")
		}
		fmt.Fprintf(&b, "\t}\n\treturn %s\n}\n", zero)
	}
	return format.Source(b.Bytes())
}

// writeCall writes the body that calls m: the guest and type checks,
// then the call adapted to (gate.Response, error). extra is an argument
// passed after the user (the ability, for Before).
func writeCall(b *bytes.Buffer, gt string, m *Method, extra string) {
	zero := gt + ".Response{}, nil"
	if !m.Guests {
		fmt.Fprintf(b, "\tif user == nil {\n\t\treturn %s\n\t}\n", zero)
	}
	fmt.Fprintf(b, "\tu, ok := %s.AsUser[%s](user)\n\tif !ok {\n\t\treturn %s\n\t}\n", gt, m.User, zero)
	args := []string{"ctx", "u"}
	if extra != "" {
		args = append(args, extra)
	}
	for i, t := range m.Args {
		fmt.Fprintf(b, "\ta%d, ok := %s.Arg[%s](args, %d)\n\tif !ok {\n\t\treturn %s\n\t}\n", i, gt, t, i, zero)
		args = append(args, "a"+strconv.Itoa(i))
	}
	call := "p." + m.Name + "(" + strings.Join(args, ", ") + ")"
	switch m.Result {
	case "bool":
		fmt.Fprintf(b, "\treturn %s.When(%s), nil\n", gt, call)
	case "response":
		fmt.Fprintf(b, "\treturn %s, nil\n", call)
	case "bool-error":
		fmt.Fprintf(b, "\tallowed, err := %s\n\treturn %s.When(allowed), err\n", call, gt)
	case "response-error":
		fmt.Fprintf(b, "\treturn %s\n", call)
	}
}

// Write writes the generated file, or removes a stale one when the
// package has no policies. changed reports whether anything changed.
func Write(r *Result) (changed bool, err error) {
	old, readErr := os.ReadFile(r.Path)
	if r.Source == nil {
		if readErr != nil {
			return false, nil
		}
		return true, os.Remove(r.Path)
	}
	if readErr == nil && bytes.Equal(old, r.Source) {
		return false, nil
	}
	return true, os.WriteFile(r.Path, r.Source, 0o600)
}

// Check returns ErrStale when the file on disk differs from r.
func Check(r *Result) error {
	old, err := os.ReadFile(r.Path)
	switch {
	case r.Source == nil && err != nil:
		return nil
	case r.Source == nil || err != nil || !bytes.Equal(old, r.Source):
		return fmt.Errorf("%w: %s", ErrStale, filepath.ToSlash(r.Path))
	}
	return nil
}
