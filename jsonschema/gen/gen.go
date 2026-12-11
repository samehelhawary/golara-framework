// Package gen implements golara gen schemas: JSON Schemas for structs,
// written at build time.
//
// The source framework has no struct reflection to copy; its schemas are
// built by hand. Golara adds jsonschema.FromStruct[T](), and since the
// core does not use reflect, the schema of each struct marked
//
//	//golara:schema
//
// is written by this generator into a file of the same package, with an
// init that registers it (jsonschema.Register[T]).
//
// Properties follow the fields in order. A field's name is its json tag
// name (the field name without one); fields tagged json:"-" and unexported
// fields are skipped; embedded structs of the package are flattened, as
// encoding/json does. Field types map to schema types:
//
//	string                       string
//	bool                         boolean
//	int…, uint…                  integer
//	float32, float64             number
//	time.Time                    string, format date-time
//	[]T, [N]T                    array with items T ([]byte: string)
//	map[string]T                 object
//	*T                           T, nullable
//	a //golara:schema struct     its object schema
//	a named type of the package  its underlying type
//
// A field is required unless it is a pointer, has omitempty or omitzero,
// or is tagged jsonschema:"optional". The field's doc comment becomes its
// description, the type's doc comment the object's. The jsonschema tag
// adds keywords, comma separated:
//
//	required, optional, nullable, unique
//	min=N, max=N, multipleOf=N   (lengths, bounds or item counts)
//	pattern=RE, format=F, title=T, description=D
//	enum=a|b|c                   (values parsed for the field's type)
//
// A tag value cannot contain a comma; use the doc comment for a long
// description.
package gen

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// DefaultDir is the directory scanned without an argument.
const DefaultDir = "."

// DefaultOutput is the name of the generated file.
const DefaultOutput = "zz_schemas.go"

const pkgPath = "github.com/samehelhawary/golara-framework/jsonschema"

// ErrStale is returned by Check when the generated file is out of date.
var ErrStale = errors.New("gen schemas: generated file is out of date")

// Options configure Generate.
type Options struct {
	Dir    string // the package directory
	Output string // the generated file's name (DefaultOutput)
}

// Result is the outcome of Generate.
type Result struct {
	Path   string   // the generated file
	Source []byte   // nil when the package has no marked structs
	Types  []string // the marked struct types, in source order
}

type structInfo struct {
	name   string
	doc    string
	st     *ast.StructType
	marked bool
}

type generator struct {
	structs map[string]*structInfo
	named   map[string]ast.Expr // other named types: name -> underlying
	timePkg map[string]bool     // import names of "time" per file (merged)
}

// Generate reads the package in opts.Dir and renders the schema file.
func Generate(opts Options) (*Result, error) {
	dir := opts.Dir
	if dir == "" {
		dir = DefaultDir
	}
	out := opts.Output
	if out == "" {
		out = DefaultOutput
	}
	fset := token.NewFileSet()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("gen schemas: %w", err)
	}
	g := &generator{structs: map[string]*structInfo{}, named: map[string]ast.Expr{}, timePkg: map[string]bool{}}
	var order []string
	pkg := ""
	for _, e := range entries {
		n := e.Name()
		if e.IsDir() || !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") || n == out {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(dir, n), nil, parser.ParseComments)
		if err != nil {
			return nil, fmt.Errorf("gen schemas: %w", err)
		}
		pkg = f.Name.Name
		for _, imp := range f.Imports {
			if p, _ := strconv.Unquote(imp.Path.Value); p == "time" {
				name := "time"
				if imp.Name != nil {
					name = imp.Name.Name
				}
				g.timePkg[name] = true
			}
		}
		for _, decl := range f.Decls {
			gd, ok := decl.(*ast.GenDecl)
			if !ok || gd.Tok != token.TYPE {
				continue
			}
			for _, spec := range gd.Specs {
				ts := spec.(*ast.TypeSpec)
				doc := ts.Doc
				if doc == nil && len(gd.Specs) == 1 {
					doc = gd.Doc
				}
				st, isStruct := ts.Type.(*ast.StructType)
				if !isStruct {
					g.named[ts.Name.Name] = ts.Type
					continue
				}
				info := &structInfo{name: ts.Name.Name, st: st, doc: docText(doc), marked: hasDirective(doc)}
				g.structs[info.name] = info
				if info.marked {
					order = append(order, info.name)
				}
			}
		}
	}
	res := &Result{Path: filepath.Join(dir, out), Types: order}
	if len(order) == 0 {
		return res, nil
	}
	src, err := g.render(pkg, order)
	if err != nil {
		return nil, err
	}
	res.Source = src
	return res, nil
}

func hasDirective(doc *ast.CommentGroup) bool {
	if doc == nil {
		return false
	}
	for _, c := range doc.List {
		if strings.TrimSpace(strings.TrimPrefix(c.Text, "//")) == "golara:schema" {
			return true
		}
	}
	return false
}

// docText is the comment text without directives, joined into one line.
func docText(doc *ast.CommentGroup) string {
	if doc == nil {
		return ""
	}
	var lines []string
	for _, l := range strings.Split(doc.Text(), "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "golara:") {
			continue
		}
		lines = append(lines, l)
	}
	return strings.Join(lines, " ")
}

func (g *generator) render(pkg string, order []string) ([]byte, error) {
	var b bytes.Buffer
	b.WriteString("// Code generated by golara gen schemas; DO NOT EDIT.\n\n")
	fmt.Fprintf(&b, "package %s\n\nimport \"%s\"\n\nfunc init() {\n", pkg, pkgPath)
	for _, name := range order {
		fmt.Fprintf(&b, "\tjsonschema.Register[%s](jsonSchema%s)\n", name, name)
	}
	b.WriteString("}\n")
	for _, name := range order {
		info := g.structs[name]
		props, err := g.properties(info, []string{name})
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(&b, "\n// jsonSchema%s is the JSON Schema of %s.\nfunc jsonSchema%s() *jsonschema.ObjectType {\n\treturn jsonschema.Object(", name, name, name)
		for _, p := range props {
			fmt.Fprintf(&b, "\n\t\tjsonschema.P(%s, %s),", strconv.Quote(p.name), p.expr)
		}
		if len(props) > 0 {
			b.WriteString("\n\t")
		}
		b.WriteString(")")
		if info.doc != "" {
			fmt.Fprintf(&b, ".Description(%s)", strconv.Quote(info.doc))
		}
		b.WriteString("\n}\n")
	}
	src, err := format.Source(b.Bytes())
	if err != nil {
		return nil, fmt.Errorf("gen schemas: format: %w", err)
	}
	return src, nil
}

type prop struct{ name, expr string }

func (g *generator) properties(info *structInfo, stack []string) ([]prop, error) {
	var out []prop
	for _, f := range info.st.Fields.List {
		tag := ""
		if f.Tag != nil {
			tag, _ = strconv.Unquote(f.Tag.Value)
		}
		jsonName, jsonOpts := tagValue(tag, "json")
		if len(f.Names) == 0 { // embedded
			if jsonName != "" {
				return nil, fmt.Errorf("gen schemas: %s: named embedded fields are not supported", info.name)
			}
			typ := f.Type
			if star, ok := typ.(*ast.StarExpr); ok {
				typ = star.X
			}
			id, ok := typ.(*ast.Ident)
			emb, known := g.structs[identName(id, ok)]
			if !ok || !known {
				return nil, fmt.Errorf("gen schemas: %s: embedded %s is not a struct of the package", info.name, exprString(f.Type))
			}
			if slices.Contains(stack, emb.name) {
				return nil, fmt.Errorf("gen schemas: %s embeds itself", emb.name)
			}
			sub, err := g.properties(emb, append(stack, emb.name))
			if err != nil {
				return nil, err
			}
			out = append(out, sub...)
			continue
		}
		for _, n := range f.Names {
			if !n.IsExported() || jsonName == "-" && !slices.Contains(jsonOpts, "") {
				continue
			}
			name := jsonName
			if name == "" {
				name = n.Name
			}
			expr, err := g.fieldExpr(info.name, n.Name, f, jsonOpts, tag, stack)
			if err != nil {
				return nil, err
			}
			out = append(out, prop{name, expr})
		}
	}
	return out, nil
}

func identName(id *ast.Ident, ok bool) string {
	if !ok {
		return ""
	}
	return id.Name
}

// tagValue returns a struct tag key's name part and options.
func tagValue(tag, key string) (string, []string) {
	v, ok := lookupTag(tag, key)
	if !ok {
		return "", nil
	}
	parts := strings.Split(v, ",")
	return parts[0], parts[1:]
}

func lookupTag(tag, key string) (string, bool) {
	for tag != "" {
		tag = strings.TrimLeft(tag, " ")
		i := strings.Index(tag, ":")
		if i <= 0 || i+1 >= len(tag) || tag[i+1] != '"' {
			return "", false
		}
		name := tag[:i]
		rest := tag[i+1:]
		j := 1
		for j < len(rest) && rest[j] != '"' {
			if rest[j] == '\\' {
				j++
			}
			j++
		}
		if j >= len(rest) {
			return "", false
		}
		val, err := strconv.Unquote(rest[:j+1])
		if err != nil {
			return "", false
		}
		if name == key {
			return val, true
		}
		tag = rest[j+1:]
	}
	return "", false
}

func (g *generator) fieldExpr(owner, field string, f *ast.Field, jsonOpts []string, tag string, stack []string) (string, error) {
	opts := map[string]string{}
	var flags []string
	if raw, ok := lookupTag(tag, "jsonschema"); ok && raw != "" {
		for part := range strings.SplitSeq(raw, ",") {
			part = strings.TrimSpace(part)
			if k, v, ok := strings.Cut(part, "="); ok {
				opts[k] = v
			} else if part != "" {
				flags = append(flags, part)
			}
		}
	}
	typ := f.Type
	nullable := false
	if star, ok := typ.(*ast.StarExpr); ok {
		typ, nullable = star.X, true
	}
	kind, expr, err := g.typeExpr(typ, stack)
	if err != nil {
		return "", fmt.Errorf("gen schemas: %s.%s: %w", owner, field, err)
	}
	var b strings.Builder
	b.WriteString(expr)
	for _, k := range []string{"min", "max", "multipleOf"} {
		v, ok := opts[k]
		if !ok {
			continue
		}
		if k == "multipleOf" && kind != "integer" && kind != "number" {
			return "", fmt.Errorf("gen schemas: %s.%s: multipleOf needs a numeric field", owner, field)
		}
		lit, err := numberLiteral(kind, v)
		if err != nil {
			return "", fmt.Errorf("gen schemas: %s.%s: %s: %w", owner, field, k, err)
		}
		method := map[string]string{"min": "Min", "max": "Max", "multipleOf": "MultipleOf"}[k]
		fmt.Fprintf(&b, ".%s(%s)", method, lit)
	}
	for _, k := range []string{"pattern", "format"} {
		if v, ok := opts[k]; ok {
			if kind != "string" {
				return "", fmt.Errorf("gen schemas: %s.%s: %s needs a string field", owner, field, k)
			}
			fmt.Fprintf(&b, ".%s(%s)", strings.ToUpper(k[:1])+k[1:], strconv.Quote(v))
		}
	}
	if v, ok := opts["enum"]; ok {
		var vals []string
		for e := range strings.SplitSeq(v, "|") {
			lit, err := enumLiteral(kind, e)
			if err != nil {
				return "", fmt.Errorf("gen schemas: %s.%s: enum: %w", owner, field, err)
			}
			vals = append(vals, lit)
		}
		fmt.Fprintf(&b, ".Enum(%s)", strings.Join(vals, ", "))
	}
	if v, ok := opts["title"]; ok {
		fmt.Fprintf(&b, ".Title(%s)", strconv.Quote(v))
	}
	desc := docText(f.Doc)
	if desc == "" {
		desc = docText(f.Comment)
	}
	if v, ok := opts["description"]; ok {
		desc = v
	}
	if desc != "" {
		fmt.Fprintf(&b, ".Description(%s)", strconv.Quote(desc))
	}
	if slices.Contains(flags, "unique") {
		if kind != "array" {
			return "", fmt.Errorf("gen schemas: %s.%s: unique needs a slice field", owner, field)
		}
		b.WriteString(".Unique()")
	}
	if nullable || slices.Contains(flags, "nullable") {
		b.WriteString(".Nullable()")
	}
	required := !nullable && !slices.Contains(jsonOpts, "omitempty") && !slices.Contains(jsonOpts, "omitzero")
	if slices.Contains(flags, "optional") {
		required = false
	}
	if slices.Contains(flags, "required") {
		required = true
	}
	if required {
		b.WriteString(".Required()")
	}
	for _, fl := range flags {
		if !slices.Contains([]string{"required", "optional", "nullable", "unique"}, fl) {
			return "", fmt.Errorf("gen schemas: %s.%s: unknown jsonschema option %q", owner, field, fl)
		}
	}
	for k := range opts {
		if !slices.Contains([]string{"min", "max", "multipleOf", "pattern", "format", "enum", "title", "description"}, k) {
			return "", fmt.Errorf("gen schemas: %s.%s: unknown jsonschema option %q", owner, field, k)
		}
	}
	return b.String(), nil
}

// typeExpr returns the schema kind of a Go type and the expression that
// builds it.
func (g *generator) typeExpr(e ast.Expr, stack []string) (kind, expr string, err error) {
	switch t := e.(type) {
	case *ast.Ident:
		switch t.Name {
		case "string":
			return "string", "jsonschema.String()", nil
		case "bool":
			return "boolean", "jsonschema.Boolean()", nil
		case "int", "int8", "int16", "int32", "int64", "uint", "uint8", "uint16", "uint32", "uint64", "uintptr", "byte", "rune":
			return "integer", "jsonschema.Integer()", nil
		case "float32", "float64":
			return "number", "jsonschema.Number()", nil
		case "any":
			return "", "", errors.New("interface fields have no schema type")
		}
		if s, ok := g.structs[t.Name]; ok {
			if slices.Contains(stack, s.name) {
				return "", "", fmt.Errorf("%s refers to itself; recursive schemas are not supported", s.name)
			}
			if s.marked {
				return "object", "jsonSchema" + s.name + "()", nil
			}
			return "", "", fmt.Errorf("struct %s is not marked //golara:schema", s.name)
		}
		if u, ok := g.named[t.Name]; ok {
			if slices.Contains(stack, t.Name) {
				return "", "", fmt.Errorf("type %s refers to itself", t.Name)
			}
			return g.typeExpr(u, append(stack, t.Name))
		}
		return "", "", fmt.Errorf("unsupported type %s", t.Name)
	case *ast.SelectorExpr:
		if pkg, ok := t.X.(*ast.Ident); ok && g.timePkg[pkg.Name] && t.Sel.Name == "Time" {
			return "string", `jsonschema.String().Format("date-time")`, nil
		}
	case *ast.ArrayType:
		if id, ok := t.Elt.(*ast.Ident); ok && (id.Name == "byte" || id.Name == "uint8") && t.Len == nil {
			return "string", "jsonschema.String()", nil
		}
		elt := t.Elt
		nullable := false
		if star, ok := elt.(*ast.StarExpr); ok {
			elt, nullable = star.X, true
		}
		_, item, err := g.typeExpr(elt, stack)
		if err != nil {
			return "", "", err
		}
		if nullable {
			item += ".Nullable()"
		}
		return "array", "jsonschema.Array().Items(" + item + ")", nil
	case *ast.MapType:
		if id, ok := t.Key.(*ast.Ident); ok && id.Name == "string" {
			return "object", "jsonschema.Object()", nil
		}
	case *ast.InterfaceType:
		return "", "", errors.New("interface fields have no schema type")
	}
	return "", "", fmt.Errorf("unsupported type %s", exprString(e))
}

func exprString(e ast.Expr) string {
	var b bytes.Buffer
	_ = format.Node(&b, token.NewFileSet(), e)
	return b.String()
}

func numberLiteral(kind, v string) (string, error) {
	switch kind {
	case "integer", "string", "array":
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return "", fmt.Errorf("%q is not an integer", v)
		}
		return strconv.FormatInt(n, 10), nil
	case "number":
		f, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return "", fmt.Errorf("%q is not a number", v)
		}
		return strconv.FormatFloat(f, 'g', -1, 64), nil
	}
	return "", fmt.Errorf("min and max need a string, number or slice field")
}

func enumLiteral(kind, v string) (string, error) {
	switch kind {
	case "string":
		return strconv.Quote(v), nil
	case "integer":
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return "", fmt.Errorf("%q is not an integer", v)
		}
		return strconv.FormatInt(n, 10), nil
	case "number":
		f, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return "", fmt.Errorf("%q is not a number", v)
		}
		return strconv.FormatFloat(f, 'g', -1, 64), nil
	case "boolean":
		b, err := strconv.ParseBool(v)
		if err != nil {
			return "", fmt.Errorf("%q is not a boolean", v)
		}
		return strconv.FormatBool(b), nil
	}
	return "", fmt.Errorf("enum needs a string, number or boolean field")
}

// Write writes the generated file, or removes a stale one when the package
// has no marked structs. It reports whether anything changed.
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

// Check reports ErrStale when the file on disk differs from r.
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
