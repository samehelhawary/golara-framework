// Package gen implements golara gen events: event discovery at build time.
//
// The source framework scans the listener directory at runtime and reads
// each listener's handle() signature. Here the scan happens once, when the
// code is generated: every exported type in the package with a method
//
//	Handle(ctx context.Context, e E) error
//
// is a listener of E, and Generate writes RegisterListeners, which
// registers them all:
//
//	func RegisterListeners(d *events.Dispatcher) {
//		events.ListenHandler[orders.Shipped](d, SendShipmentMail{})
//	}
//
// A listener is built by its constructor New<Type>() when the package has
// one without parameters, else as the zero value (a pointer to it for a
// pointer receiver).
//
// A listener type with a ShouldQueue() method is also registered with the
// queue (queue.RegisterListener, in an init function) under the name
// "<package>.<Type>", so the worker can build it and handle the queued
// event: the source framework's CallQueuedListener names the class.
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
)

// DefaultDir is the directory scanned without an argument.
const DefaultDir = "app/listeners"

// DefaultOutput is the name of the generated file.
const DefaultOutput = "zz_events.go"

const eventsPath = "github.com/samehelhawary/golara-framework/events"

const queuePath = "github.com/samehelhawary/golara-framework/queue"

// ErrStale is returned by Check when the generated file is out of date.
var ErrStale = errors.New("gen events: generated file is out of date")

// Options configure Generate.
type Options struct {
	Dir    string // the listener package directory
	Output string // the generated file's name (DefaultOutput)
}

// Listener is one discovered listener.
type Listener struct {
	Type  string // the listener type
	Event string // the event type, as written in the package
	Make  string // the expression that builds the listener
	// Queued is set for a ShouldQueue listener, registered with the
	// queue under Name as the type ListenerType.
	Queued       bool
	Name         string
	ListenerType string
}

// Result is what Generate produced.
type Result struct {
	Path      string // the generated file
	Source    []byte // nil when the package has no listeners
	Listeners []Listener
}

type typeInfo struct {
	isStruct bool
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
		types   = map[string]typeInfo{}
		ctors   = map[string]bool{}
		ctorOut = map[string]string{} // constructor → its result type
		queued  = map[string]bool{}   // types with a ShouldQueue method
		found   []Listener
		imports = map[string]string{} // name → path
	)
	type pending struct {
		file     *ast.File
		fn       *ast.FuncDecl
		typeName string
		pointer  bool
	}
	var handlers []pending
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") || name == opts.Output {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(opts.Dir, name), nil, parser.SkipObjectResolution)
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
					if ts, ok := spec.(*ast.TypeSpec); ok && ts.TypeParams == nil {
						_, isStruct := ts.Type.(*ast.StructType)
						types[ts.Name.Name] = typeInfo{isStruct: isStruct}
					}
				}
			case *ast.FuncDecl:
				if d.Recv == nil {
					if strings.HasPrefix(d.Name.Name, "New") && d.Type.Params.NumFields() == 0 && d.Type.Results.NumFields() == 1 && d.Type.TypeParams == nil {
						ctors[d.Name.Name] = true
						var buf bytes.Buffer
						_ = printer.Fprint(&buf, fset, d.Type.Results.List[0].Type)
						ctorOut[d.Name.Name] = buf.String()
					}
					continue
				}
				typeName, pointer, ok := receiver(d)
				if ok && d.Name.Name == "ShouldQueue" && d.Type.Params.NumFields() == 0 && d.Type.Results.NumFields() == 0 {
					queued[typeName] = true
				}
				if !ok || d.Name.Name != "Handle" || !ast.IsExported(typeName) || !isHandle(f, d) {
					continue
				}
				handlers = append(handlers, pending{f, d, typeName, pointer})
			}
		}
	}
	for _, h := range handlers {
		if _, ok := types[h.typeName]; !ok {
			continue // a generic type or one declared elsewhere
		}
		evExpr := h.fn.Type.Params.List[len(h.fn.Type.Params.List)-1].Type
		if err := collectImports(h.file, evExpr, imports); err != nil {
			return nil, err
		}
		var buf bytes.Buffer
		if err := printer.Fprint(&buf, fset, evExpr); err != nil {
			return nil, err
		}
		l := Listener{Type: h.typeName, Event: buf.String(), Make: construct(h.typeName, h.pointer, types[h.typeName], ctors)}
		if queued[h.typeName] {
			l.Queued, l.Name = true, pkgName+"."+h.typeName
			switch {
			case ctors["New"+h.typeName]:
				l.ListenerType = ctorOut["New"+h.typeName]
			case h.pointer:
				l.ListenerType = "*" + h.typeName
			default:
				l.ListenerType = h.typeName
			}
		}
		found = append(found, l)
	}
	slices.SortFunc(found, func(a, b Listener) int {
		return strings.Compare(a.Type+" "+a.Event, b.Type+" "+b.Event)
	})
	res := &Result{Path: filepath.Join(opts.Dir, opts.Output), Listeners: found}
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

// isHandle reports whether d is Handle(context.Context, E) error.
func isHandle(f *ast.File, d *ast.FuncDecl) bool {
	var params []ast.Expr
	for _, p := range d.Type.Params.List {
		n := len(p.Names)
		if n == 0 {
			n = 1
		}
		for range n {
			params = append(params, p.Type)
		}
	}
	if len(params) != 2 || d.Type.Results.NumFields() != 1 {
		return false
	}
	if id, ok := d.Type.Results.List[0].Type.(*ast.Ident); !ok || id.Name != "error" {
		return false
	}
	sel, ok := params[0].(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Context" {
		return false
	}
	x, ok := sel.X.(*ast.Ident)
	return ok && importPath(f, x.Name) == "context"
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
			err = fmt.Errorf("gen events: %s: no import for %s", f.Name.Name, x.Name)
			return false
		}
		if prev, ok := into[x.Name]; ok && prev != p {
			err = fmt.Errorf("gen events: import name %s refers to both %s and %s", x.Name, prev, p)
			return false
		}
		into[x.Name] = p
		return false
	})
	return err
}

func construct(typeName string, pointer bool, info typeInfo, ctors map[string]bool) string {
	switch {
	case ctors["New"+typeName]:
		return "New" + typeName + "()"
	case info.isStruct && pointer:
		return "&" + typeName + "{}"
	case info.isStruct:
		return typeName + "{}"
	case pointer:
		return "new(" + typeName + ")"
	default:
		return "*new(" + typeName + ")"
	}
}

func render(pkg string, ls []Listener, imports map[string]string) ([]byte, error) {
	events := "events"
	if p, ok := imports["events"]; ok && p != eventsPath {
		events = "golaraevents"
	}
	var b bytes.Buffer
	b.WriteString("// Code generated by golara gen events. DO NOT EDIT.\n\n")
	fmt.Fprintf(&b, "package %s\n\nimport (\n", pkg)
	if events == "events" {
		fmt.Fprintf(&b, "\t%q\n", eventsPath)
	} else {
		fmt.Fprintf(&b, "\tgolaraevents %q\n", eventsPath)
	}
	queue := ""
	for _, l := range ls {
		if l.Queued {
			queue = "queue"
			if p, ok := imports["queue"]; ok && p != queuePath {
				queue = "golaraqueue"
			}
			break
		}
	}
	switch queue {
	case "queue":
		if _, ok := imports["queue"]; !ok {
			fmt.Fprintf(&b, "\t%q\n", queuePath)
		}
	case "golaraqueue":
		fmt.Fprintf(&b, "\tgolaraqueue %q\n", queuePath)
	}
	names := make([]string, 0, len(imports))
	for n := range imports {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, n := range names {
		p := imports[n]
		if p == eventsPath && n == "events" {
			continue
		}
		if path.Base(p) == n {
			fmt.Fprintf(&b, "\t%q\n", p)
		} else {
			fmt.Fprintf(&b, "\t%s %q\n", n, p)
		}
	}
	b.WriteString(")\n\n")
	b.WriteString("// RegisterListeners registers the listeners of this package with d.\n")
	fmt.Fprintf(&b, "func RegisterListeners(d *%s.Dispatcher) {\n", events)
	for _, l := range ls {
		fmt.Fprintf(&b, "\t%s.ListenHandler[%s](d, %s)\n", events, l.Event, l.Make)
	}
	b.WriteString("}\n")
	if queue != "" {
		b.WriteString("\n// The queued listeners, which the queue worker builds by name.\nfunc init() {\n")
		for _, l := range ls {
			if l.Queued {
				fmt.Fprintf(&b, "\t%s.RegisterListener[%s, %s](%q, func() %s { return %s })\n", queue, l.ListenerType, l.Event, l.Name, l.ListenerType, l.Make)
			}
		}
		b.WriteString("}\n")
	}
	return format.Source(b.Bytes())
}

// Write writes the generated file, or removes a stale one when the
// package has no listeners. changed reports whether anything changed.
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
