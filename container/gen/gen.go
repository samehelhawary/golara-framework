// Package gen implements golara gen di: the container wiring the source
// framework builds at run time through reflection (autowiring and the
// container attributes) is generated once, as plain Go.
//
// # Directives
//
// A constructor, a struct type or a handler method takes part when its doc
// comment has a //golara:inject line or a lifetime line:
//
//	//golara:singleton iface=Sender
//	//golara:inject from=config:mail.from
//	func NewMailer(cfg *config.Repository, from string) (*Mailer, error)
//
//	//golara:inject
//	type ReportCommand struct {
//		Mailer *Mailer        `inject:""`
//		Disk   *filesystem.Adapter `inject:"disk:reports"`
//	}
//
//	//golara:inject post=route:post user=user
//	func (h *PostController) Show(c *http.Ctx, post int64, user *models.User, svc *PostService) error
//
// The lifetime lines are //golara:bind (a new value for every resolution,
// the default), //golara:singleton and //golara:scoped. They take options:
// name=N registers a named service, tags=a,b tags it, iface=I also
// resolves it as the interface I (container.Alias), and env=production
// (or env=local,testing) registers it only in those environments, the
// source framework's #[Bind(environments: ...)].
//
// # Sources
//
// A constructor parameter, a struct field (its inject tag) or a handler
// parameter is resolved from the container by its type unless a source
// says otherwise. The //golara:inject line maps parameter names to
// sources (param=source); a field's inject tag is its source:
//
//	""             the container, by type (container.Make)
//	named:N        the service registered as N (container.MakeNamed)
//	tagged:T       the services tagged T; the type is []E (container.Tagged)
//	config:key     the configuration value, converted to the type (config.Get)
//	db, db:C       the default database connection, or connection C
//	cache, cache:S the default cache store, or store S
//	log, log:C     the application logger, or log channel C
//	disk, disk:D   the default filesystem disk, or disk D
//
// and, for handler parameters only:
//
//	route:P        the route parameter P (string, int, int64 or uint64; a
//	               value that does not convert is a 404)
//	user, user:G   the authenticated user, of the parameter's type (401
//	               for a guest), from the default guard or guard G
//	context:K      the request's context data K (ctxdata.Value), the zero
//	               value when it is missing or of another type
//
// A handler's *http.Ctx and context.Context parameters are the request's;
// a constructor's container.Resolver parameter is the resolver building it.
//
// # Output
//
// Generate writes wire_gen.go beside the sources, with
//
//	func RegisterDI(c *container.Container) error
//
// which registers every constructor and struct with its lifetime and
// options; call it from Builder.WithBindings or a provider's Register. Each
// handler method M gets a method MHandler() http.Handler that resolves its
// parameters for every request and calls M. Dependencies on services the
// package itself provides as plain bindings are built by calling their
// generated factories directly, without a container lookup; everything
// else goes through the container, so services from other packages, Extend
// and the contextual bindings of container.When apply. Factories resolve
// through container.For[T], so When[T, Need] bindings reach them.
//
// Cycles among the package's providers and parameters that cannot be
// injected are reported at generation time with their position.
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
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// DefaultOutput is the name of the generated file.
const DefaultOutput = "wire_gen.go"

const (
	containerPath  = "github.com/samehelhawary/golara-framework/container"
	foundationPath = "github.com/samehelhawary/golara-framework/foundation"
	configPath     = "github.com/samehelhawary/golara-framework/config"
	httpPath       = "github.com/samehelhawary/golara-framework/http"
	authPath       = "github.com/samehelhawary/golara-framework/auth"
	errorsPath     = "github.com/samehelhawary/golara-framework/errors"
	ctxdataPath    = "github.com/samehelhawary/golara-framework/ctxdata"
)

// ErrStale is returned by Check when the generated file is out of date.
var ErrStale = errors.New("gen di: generated file is out of date")

// Options configure Generate.
type Options struct {
	Dir    string // the package directory
	Output string // the generated file's name (DefaultOutput)
}

// Provider is one generated injector.
type Provider struct {
	Kind     string // "constructor", "struct" or "handler"
	Name     string // the constructor, the struct type, or Type.Method
	Type     string // the registered type; empty for a handler
	Lifetime string // "bind", "singleton" or "scoped"; empty for a handler
}

// Result is what Generate produced.
type Result struct {
	Path      string // the generated file
	Source    []byte // nil when the package has nothing to inject
	Providers []Provider
}

// Write writes the generated file, or removes a stale one when nothing is
// injected. It reports whether the file changed.
func Write(r *Result) (bool, error) {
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

// source is where one value comes from.
type source struct {
	kind string // "", named, tagged, config, db, cache, log, disk, route, user, ctx, http, resolver
	arg  string
}

// dep is one parameter or field to resolve.
type dep struct {
	name  string // the field name, for a struct
	typ   ast.Expr
	tstr  string
	src   source
	file  *ast.File
	where token.Pos
}

// provider is one constructor, struct or handler found in the package.
type provider struct {
	kind     string
	name     string // constructor name, struct type or method name
	recv     string // handler receiver type
	recvPtr  bool
	typ      ast.Expr // registered type (constructor result, *Struct)
	tstr     string
	returns  bool // constructor returns an error
	deps     []dep
	lifetime string
	named    string
	tags     []string
	iface    string
	envs     []string
	file     *ast.File
	pos      token.Pos
}

type parsed struct {
	fset      *token.FileSet
	pkg       string
	providers []*provider
	methods   map[string]bool // Type.Method of every method in the package
	imports   *importSet
}

// Generate reads the package in opts.Dir and returns the wiring for its
// annotated constructors, structs and handlers.
func Generate(opts Options) (*Result, error) {
	if opts.Output == "" {
		opts.Output = DefaultOutput
	}
	p, err := parse(opts)
	if err != nil {
		return nil, err
	}
	res := &Result{Path: filepath.Join(opts.Dir, opts.Output)}
	if len(p.providers) == 0 {
		return res, nil
	}
	if err := p.validate(); err != nil {
		return nil, err
	}
	src, err := p.render()
	if err != nil {
		return nil, err
	}
	res.Source = src
	for _, pr := range p.providers {
		out := Provider{Kind: pr.kind, Name: pr.name, Type: pr.tstr, Lifetime: pr.lifetime}
		if pr.kind == "handler" {
			out.Name, out.Type, out.Lifetime = pr.recv+"."+pr.name, "", ""
		}
		res.Providers = append(res.Providers, out)
	}
	return res, nil
}

func parse(opts Options) (*parsed, error) {
	entries, err := os.ReadDir(opts.Dir)
	if err != nil {
		return nil, err
	}
	p := &parsed{fset: token.NewFileSet(), methods: map[string]bool{}, imports: newImportSet()}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") || name == opts.Output {
			continue
		}
		f, err := parser.ParseFile(p.fset, filepath.Join(opts.Dir, name), nil, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		if p.pkg == "" {
			p.pkg = f.Name.Name
		}
		for _, decl := range f.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				if d.Recv != nil {
					if t, _, ok := receiver(d); ok {
						p.methods[t+"."+d.Name.Name] = true
					}
				}
				dirs, err := p.directives(d.Doc)
				if err != nil {
					return nil, err
				}
				if dirs == nil {
					continue
				}
				pr, err := p.function(f, d, dirs)
				if err != nil {
					return nil, err
				}
				p.providers = append(p.providers, pr)
			case *ast.GenDecl:
				if d.Tok != token.TYPE {
					continue
				}
				for _, spec := range d.Specs {
					ts := spec.(*ast.TypeSpec)
					doc := ts.Doc
					if doc == nil && len(d.Specs) == 1 {
						doc = d.Doc
					}
					dirs, err := p.directives(doc)
					if err != nil {
						return nil, err
					}
					if dirs == nil {
						continue
					}
					pr, err := p.structType(f, ts, dirs)
					if err != nil {
						return nil, err
					}
					p.providers = append(p.providers, pr)
				}
			}
		}
	}
	slices.SortStableFunc(p.providers, func(a, b *provider) int {
		return strings.Compare(a.kind+" "+a.recv+"."+a.name, b.kind+" "+b.recv+"."+b.name)
	})
	return p, nil
}

// directives is what a doc comment's //golara: lines say; nil when none.
type directives struct {
	sources  map[string]string // param → source, from //golara:inject
	lifetime string
	opts     map[string]string
	pos      token.Pos
}

func (p *parsed) directives(doc *ast.CommentGroup) (*directives, error) {
	if doc == nil {
		return nil, nil
	}
	var d *directives
	for _, c := range doc.List {
		text, ok := strings.CutPrefix(c.Text, "//golara:")
		if !ok {
			continue
		}
		fields := strings.Fields(text)
		if len(fields) == 0 {
			continue
		}
		verb := fields[0]
		if !slices.Contains([]string{"inject", "bind", "singleton", "scoped"}, verb) {
			continue
		}
		if d == nil {
			d = &directives{sources: map[string]string{}, opts: map[string]string{}, pos: c.Pos()}
		}
		pairs := map[string]string{}
		for _, f := range fields[1:] {
			k, v, ok := strings.Cut(f, "=")
			if !ok || k == "" {
				return nil, p.errorf(c.Pos(), "golara:%s: %q is not key=value", verb, f)
			}
			pairs[k] = v
		}
		if verb == "inject" {
			for k, v := range pairs {
				d.sources[k] = v
			}
			continue
		}
		if d.lifetime != "" {
			return nil, p.errorf(c.Pos(), "both golara:%s and golara:%s", d.lifetime, verb)
		}
		d.lifetime = verb
		for k, v := range pairs {
			if !slices.Contains([]string{"name", "tags", "iface", "env"}, k) {
				return nil, p.errorf(c.Pos(), "golara:%s: unknown option %q (name, tags, iface, env)", verb, k)
			}
			d.opts[k] = v
		}
	}
	return d, nil
}

func (p *parsed) errorf(pos token.Pos, format string, args ...any) error {
	at := p.fset.Position(pos)
	return fmt.Errorf("%s:%d: gen di: %s", filepath.ToSlash(at.Filename), at.Line, fmt.Sprintf(format, args...))
}

func (p *parsed) apply(pr *provider, d *directives) error {
	pr.lifetime = d.lifetime
	if pr.lifetime == "" {
		pr.lifetime = "bind"
	}
	pr.named = d.opts["name"]
	if t := d.opts["tags"]; t != "" {
		pr.tags = strings.Split(t, ",")
	}
	if e := d.opts["env"]; e != "" {
		pr.envs = strings.Split(e, ",")
	}
	if i := d.opts["iface"]; i != "" {
		expr, err := parser.ParseExpr(i)
		if err != nil {
			return p.errorf(d.pos, "iface=%s is not a type", i)
		}
		if err := p.imports.collect(pr.file, expr); err != nil {
			return p.errorf(d.pos, "%v", err)
		}
		pr.iface = i
	}
	return nil
}

func (p *parsed) function(f *ast.File, d *ast.FuncDecl, dirs *directives) (*provider, error) {
	if d.Type.TypeParams != nil {
		return nil, p.errorf(d.Pos(), "%s: generic functions cannot be injected", d.Name.Name)
	}
	if d.Recv != nil {
		return p.handler(f, d, dirs)
	}
	pr := &provider{kind: "constructor", name: d.Name.Name, file: f, pos: d.Pos()}
	res := d.Type.Results
	switch {
	case res == nil || res.NumFields() == 0 || res.NumFields() > 2:
		return nil, p.errorf(d.Pos(), "%s must return T or (T, error)", d.Name.Name)
	case res.NumFields() == 2:
		if id, ok := res.List[len(res.List)-1].Type.(*ast.Ident); !ok || id.Name != "error" {
			return nil, p.errorf(d.Pos(), "%s must return T or (T, error)", d.Name.Name)
		}
		pr.returns = true
	}
	pr.typ = res.List[0].Type
	pr.tstr = p.expr(pr.typ)
	if err := p.imports.collect(f, pr.typ); err != nil {
		return nil, p.errorf(d.Pos(), "%v", err)
	}
	if err := p.apply(pr, dirs); err != nil {
		return nil, err
	}
	deps, err := p.params(f, d, dirs, false)
	if err != nil {
		return nil, err
	}
	pr.deps = deps
	return pr, nil
}

func (p *parsed) handler(f *ast.File, d *ast.FuncDecl, dirs *directives) (*provider, error) {
	recv, ptr, ok := receiver(d)
	if !ok {
		return nil, p.errorf(d.Pos(), "%s: unsupported receiver", d.Name.Name)
	}
	if dirs.lifetime != "" {
		return nil, p.errorf(d.Pos(), "%s.%s: a handler method takes golara:inject, not golara:%s", recv, d.Name.Name, dirs.lifetime)
	}
	res := d.Type.Results
	if res == nil || res.NumFields() != 1 {
		return nil, p.errorf(d.Pos(), "%s.%s must return error", recv, d.Name.Name)
	}
	if id, ok := res.List[0].Type.(*ast.Ident); !ok || id.Name != "error" {
		return nil, p.errorf(d.Pos(), "%s.%s must return error", recv, d.Name.Name)
	}
	pr := &provider{kind: "handler", name: d.Name.Name, recv: recv, recvPtr: ptr, file: f, pos: d.Pos()}
	deps, err := p.params(f, d, dirs, true)
	if err != nil {
		return nil, err
	}
	hasCtx := false
	for _, dp := range deps {
		if dp.src.kind == "http" {
			hasCtx = true
		}
	}
	if !hasCtx {
		return nil, p.errorf(d.Pos(), "%s.%s: a handler takes a *http.Ctx parameter", recv, d.Name.Name)
	}
	pr.deps = deps
	return pr, nil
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
		return "", false, false
	}
	return id.Name, pointer, true
}

func (p *parsed) params(f *ast.File, d *ast.FuncDecl, dirs *directives, handler bool) ([]dep, error) {
	var deps []dep
	used := map[string]bool{}
	for i, field := range d.Type.Params.List {
		if _, ok := field.Type.(*ast.Ellipsis); ok {
			return nil, p.errorf(field.Pos(), "%s: variadic parameters cannot be injected", d.Name.Name)
		}
		names := field.Names
		if len(names) == 0 {
			names = []*ast.Ident{ast.NewIdent("_" + strconv.Itoa(i))}
		}
		for _, n := range names {
			spec, has := dirs.sources[n.Name]
			used[n.Name] = true
			if has && spec == "" {
				has = false
			}
			dp := dep{name: n.Name, typ: field.Type, tstr: p.expr(field.Type), file: f, where: n.Pos()}
			src, err := p.source(f, field.Type, spec, has, handler, n.Pos())
			if err != nil {
				return nil, err
			}
			dp.src = src
			if src.kind != "http" && src.kind != "ctx" && src.kind != "resolver" {
				if err := p.imports.collect(f, field.Type); err != nil {
					return nil, p.errorf(n.Pos(), "%v", err)
				}
			}
			deps = append(deps, dp)
		}
	}
	for k := range dirs.sources {
		if !used[k] {
			return nil, p.errorf(dirs.pos, "%s has no parameter %q", d.Name.Name, k)
		}
	}
	return deps, nil
}

func (p *parsed) structType(f *ast.File, ts *ast.TypeSpec, dirs *directives) (*provider, error) {
	st, ok := ts.Type.(*ast.StructType)
	if !ok || ts.TypeParams != nil {
		return nil, p.errorf(ts.Pos(), "%s: only non-generic struct types can be injected", ts.Name.Name)
	}
	if len(dirs.sources) > 0 {
		return nil, p.errorf(dirs.pos, "%s: a struct's sources are its fields' inject tags", ts.Name.Name)
	}
	pr := &provider{kind: "struct", name: ts.Name.Name, file: f, pos: ts.Pos()}
	pr.typ = &ast.StarExpr{X: ast.NewIdent(ts.Name.Name)}
	pr.tstr = "*" + ts.Name.Name
	if err := p.apply(pr, dirs); err != nil {
		return nil, err
	}
	for _, field := range st.Fields.List {
		if field.Tag == nil {
			continue
		}
		raw, err := strconv.Unquote(field.Tag.Value)
		if err != nil {
			continue
		}
		spec, has := lookupTag(raw, "inject")
		if !has {
			continue
		}
		if len(field.Names) == 0 {
			return nil, p.errorf(field.Pos(), "%s: embedded fields cannot be injected", ts.Name.Name)
		}
		src, err := p.source(f, field.Type, spec, spec != "", false, field.Pos())
		if err != nil {
			return nil, err
		}
		if err := p.imports.collect(f, field.Type); err != nil {
			return nil, p.errorf(field.Pos(), "%v", err)
		}
		for _, n := range field.Names {
			pr.deps = append(pr.deps, dep{name: n.Name, typ: field.Type, tstr: p.expr(field.Type), src: src, file: f, where: n.Pos()})
		}
	}
	return pr, nil
}

// source works out where a value of type typ comes from.
func (p *parsed) source(f *ast.File, typ ast.Expr, spec string, has, handler bool, pos token.Pos) (source, error) {
	switch p.importPath(f, typ) {
	case httpPath + ".*Ctx":
		if !handler {
			return source{}, p.errorf(pos, "*http.Ctx can only be injected into a handler")
		}
		return source{kind: "http"}, nil
	case "context.Context":
		if !handler {
			return source{}, p.errorf(pos, "context.Context cannot be injected into a constructor; take a container.Resolver or resolve per request")
		}
		return source{kind: "ctx"}, nil
	case containerPath + ".Resolver":
		if handler {
			return source{}, p.errorf(pos, "container.Resolver cannot be injected into a handler")
		}
		return source{kind: "resolver"}, nil
	}
	if !has {
		return source{}, nil
	}
	kind, arg, _ := strings.Cut(spec, ":")
	switch kind {
	case "named", "tagged", "config", "route", "context":
		if arg == "" {
			return source{}, p.errorf(pos, "inject %q needs a name: %s:<name>", spec, kind)
		}
	case "db", "cache", "log", "disk", "user":
	default:
		return source{}, p.errorf(pos, "unknown inject source %q", spec)
	}
	switch kind {
	case "route", "user", "context":
		if !handler {
			return source{}, p.errorf(pos, "inject %q is only for handler parameters", spec)
		}
	case "tagged":
		if at, ok := typ.(*ast.ArrayType); !ok || at.Len != nil {
			return source{}, p.errorf(pos, "inject %q needs a slice type", spec)
		}
	}
	if kind == "route" {
		if id, ok := typ.(*ast.Ident); !ok || !slices.Contains([]string{"string", "int", "int64", "uint64"}, id.Name) {
			return source{}, p.errorf(pos, "route parameter %q must be a string, int, int64 or uint64", arg)
		}
	}
	return source{kind: kind, arg: arg}, nil
}

// importPath names typ by its package path: "pkg/path.*Name", "context.Context".
func (p *parsed) importPath(f *ast.File, typ ast.Expr) string {
	star := ""
	if s, ok := typ.(*ast.StarExpr); ok {
		typ, star = s.X, "*"
	}
	sel, ok := typ.(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok {
		return ""
	}
	for _, im := range f.Imports {
		path, _ := strconv.Unquote(im.Path.Value)
		if importName(im, path) == id.Name {
			return path + "." + star + sel.Sel.Name
		}
	}
	return ""
}

func (p *parsed) expr(e ast.Expr) string {
	var buf bytes.Buffer
	_ = printer.Fprint(&buf, p.fset, e)
	return buf.String()
}

// local returns the same-package provider a by-type dependency of type
// tstr resolves to, or nil.
func (p *parsed) local(d dep) *provider {
	if d.src.kind != "" {
		return nil
	}
	for _, pr := range p.providers {
		if pr.kind == "handler" || pr.named != "" {
			continue
		}
		if pr.tstr == d.tstr || (pr.iface != "" && pr.iface == d.tstr) {
			return pr
		}
	}
	return nil
}

// direct reports whether a dependency on pr can call its factory instead
// of the container: a plain, unconditional binding.
func direct(pr *provider) bool {
	return pr != nil && pr.lifetime == "bind" && len(pr.envs) == 0 && len(pr.tags) == 0
}

func (p *parsed) validate() error {
	seen := map[string]*provider{}
	for _, pr := range p.providers {
		if pr.kind == "handler" {
			if p.methods[pr.recv+"."+pr.name+"Handler"] {
				return p.errorf(pr.pos, "%s already has a method %sHandler", pr.recv, pr.name)
			}
			continue
		}
		key := pr.tstr + "#" + pr.named
		if prev, ok := seen[key]; ok && len(pr.envs) == 0 && len(prev.envs) == 0 {
			at := p.fset.Position(prev.pos)
			return p.errorf(pr.pos, "%s is also provided by %s (%s:%d)", pr.tstr, prev.name, filepath.ToSlash(at.Filename), at.Line)
		}
		seen[key] = pr
	}
	// Cycles among the package's own providers.
	state := map[*provider]int{}
	var stack []*provider
	var visit func(pr *provider) error
	visit = func(pr *provider) error {
		switch state[pr] {
		case 1:
			i := slices.Index(stack, pr)
			names := make([]string, 0, len(stack)-i+1)
			for _, s := range stack[i:] {
				names = append(names, s.tstr)
			}
			names = append(names, pr.tstr)
			return p.errorf(pr.pos, "dependency cycle: %s", strings.Join(names, " -> "))
		case 2:
			return nil
		}
		state[pr] = 1
		stack = append(stack, pr)
		for _, d := range pr.deps {
			if dep := p.local(d); dep != nil {
				if err := visit(dep); err != nil {
					return err
				}
			}
		}
		stack = stack[:len(stack)-1]
		state[pr] = 2
		return nil
	}
	for _, pr := range p.providers {
		if err := visit(pr); err != nil {
			return err
		}
	}
	return nil
}

// importSet is the generated file's imports: name → path.
type importSet struct {
	byName map[string]string
}

func newImportSet() *importSet { return &importSet{byName: map[string]string{}} }

func importName(im *ast.ImportSpec, path string) string {
	if im.Name != nil {
		return im.Name.Name
	}
	return filepath.Base(path)
}

// collect adds the imports the package selectors in e use, as file f
// names them.
func (s *importSet) collect(f *ast.File, e ast.Expr) error {
	var err error
	ast.Inspect(e, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		id, ok := sel.X.(*ast.Ident)
		if !ok {
			return true
		}
		for _, im := range f.Imports {
			path, _ := strconv.Unquote(im.Path.Value)
			if importName(im, path) != id.Name {
				continue
			}
			if prev, ok := s.byName[id.Name]; ok && prev != path {
				err = fmt.Errorf("the name %s means both %q and %q", id.Name, prev, path)
				return false
			}
			s.byName[id.Name] = path
			return false
		}
		err = fmt.Errorf("no import for %s", id.Name)
		return false
	})
	return err
}

// framework returns the name the generated file uses for a framework
// package, adding its import.
func (s *importSet) framework(path string) string {
	base := filepath.Base(path)
	for name, p := range s.byName {
		if p == path {
			return name
		}
	}
	name := base
	if _, taken := s.byName[name]; taken {
		name = "golara" + base
	}
	s.byName[name] = path
	return name
}

func (p *parsed) render() ([]byte, error) {
	var b bytes.Buffer
	im := p.imports
	ctr := im.framework(containerPath)
	needResolver := false

	var body bytes.Buffer
	// RegisterDI.
	needApp := false
	for _, pr := range p.providers {
		if pr.kind != "handler" && len(pr.envs) > 0 {
			needApp = true
		}
	}
	fmt.Fprintf(&body, "// RegisterDI registers the package's injectable services with c. Call\n")
	fmt.Fprintf(&body, "// it from foundation.Builder.WithBindings or a provider's Register.\n")
	fmt.Fprintf(&body, "func RegisterDI(c *%s.Container) error {\n", ctr)
	if needApp {
		fnd := im.framework(foundationPath)
		fmt.Fprintf(&body, "app, err := %s.Make[*%s.App](c)\nif err != nil {\nreturn err\n}\nenv := app.Environment()\n", ctr, fnd)
	}
	registered := 0
	for _, pr := range p.providers {
		if pr.kind == "handler" {
			continue
		}
		registered++
		var opts []string
		if pr.named != "" {
			opts = append(opts, fmt.Sprintf("%s.Named(%q)", ctr, pr.named))
		}
		if len(pr.tags) > 0 {
			q := make([]string, len(pr.tags))
			for i, t := range pr.tags {
				q[i] = strconv.Quote(t)
			}
			opts = append(opts, fmt.Sprintf("%s.Tags(%s)", ctr, strings.Join(q, ", ")))
		}
		fn := map[string]string{"bind": "Bind", "singleton": "Singleton", "scoped": "Scoped"}[pr.lifetime]
		args := append([]string{"c", factoryName(pr)}, opts...)
		reg := fmt.Sprintf("%s.%s[%s](%s)\n", ctr, fn, pr.tstr, strings.Join(args, ", "))
		if pr.iface != "" {
			var aopts string
			if pr.named != "" {
				aopts = fmt.Sprintf(", %s.Named(%q)", ctr, pr.named)
			}
			reg += fmt.Sprintf("%s.Alias[%s, %s](c%s)\n", ctr, pr.iface, pr.tstr, aopts)
		}
		if len(pr.envs) > 0 {
			q := make([]string, len(pr.envs))
			for i, e := range pr.envs {
				q[i] = strconv.Quote(e)
			}
			fmt.Fprintf(&body, "switch env {\ncase %s:\n%s}\n", strings.Join(q, ", "), reg)
		} else {
			body.WriteString(reg)
		}
	}
	if registered == 0 {
		body.WriteString("_ = c\n")
	}
	body.WriteString("return nil\n}\n")

	for _, pr := range p.providers {
		body.WriteString("\n")
		var err error
		switch pr.kind {
		case "constructor":
			err = p.renderConstructor(&body, pr)
		case "struct":
			err = p.renderStruct(&body, pr)
		case "handler":
			needResolver = true
			err = p.renderHandler(&body, pr)
		}
		if err != nil {
			return nil, err
		}
	}
	if needResolver {
		fnd := im.framework(foundationPath)
		errs := im.framework(errorsPath)
		ctx := im.framework("context")
		fmt.Fprintf(&body, `
// diResolver returns the resolver for a request: the container scope in
// ctx, else the container of the application handling it.
func diResolver(ctx %s.Context) (%s.Resolver, error) {
	if r := %s.FromContext(ctx); r != nil {
		return r, nil
	}
	if app := %s.FromContext(ctx); app != nil {
		return app.Container(), nil
	}
	return nil, %s.New("gen di: no application in the request context")
}
`, ctx, ctr, ctr, fnd, errs)
	}

	b.WriteString("// Code generated by golara gen di. DO NOT EDIT.\n\n")
	fmt.Fprintf(&b, "package %s\n\n", p.pkg)
	used, err := usedNames(body.Bytes())
	if err != nil {
		return nil, fmt.Errorf("gen di: %w\n%s", err, body.Bytes())
	}
	names := make([]string, 0, len(im.byName))
	for n := range im.byName {
		if used[n] {
			names = append(names, n)
		}
	}
	std := func(path string) bool { return !strings.Contains(strings.Split(path, "/")[0], ".") }
	slices.SortFunc(names, func(a, c string) int {
		pa, pc := im.byName[a], im.byName[c]
		if std(pa) != std(pc) {
			if std(pa) {
				return -1
			}
			return 1
		}
		return strings.Compare(pa, pc)
	})
	b.WriteString("import (\n")
	for i, n := range names {
		path := im.byName[n]
		if i > 0 && std(im.byName[names[i-1]]) && !std(path) {
			b.WriteString("\n")
		}
		if filepath.Base(path) == n {
			fmt.Fprintf(&b, "%q\n", path)
		} else {
			fmt.Fprintf(&b, "%s %q\n", n, path)
		}
	}
	b.WriteString(")\n\n")
	b.Write(body.Bytes())
	src, err := format.Source(b.Bytes())
	if err != nil {
		return nil, fmt.Errorf("gen di: format: %w\n%s", err, b.Bytes())
	}
	return src, nil
}

// usedNames returns the package names the generated declarations use.
func usedNames(body []byte) (map[string]bool, error) {
	f, err := parser.ParseFile(token.NewFileSet(), "", append([]byte("package p\n"), body...), parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	used := map[string]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok {
			if id, ok := sel.X.(*ast.Ident); ok {
				used[id.Name] = true
			}
		}
		return true
	})
	return used, nil
}

func factoryName(pr *provider) string {
	if pr.kind == "struct" {
		return "diInject" + pr.name
	}
	return "di" + strings.ToUpper(pr.name[:1]) + pr.name[1:]
}

// resolve writes the statements that put dependency d into target, which
// they declare when declare is set, returning ret on error.
func (p *parsed) resolve(w *bytes.Buffer, d dep, target string, declare bool, ret string) {
	im := p.imports
	ctr := im.framework(containerPath)
	value := func(expr string) {
		op := "="
		if declare {
			op = ":="
		}
		fmt.Fprintf(w, "%s %s %s\n", target, op, expr)
	}
	withErr := func(expr string) {
		if declare {
			fmt.Fprintf(w, "var %s %s\n", target, d.tstr)
		}
		fmt.Fprintf(w, "%s, err = %s\nif err != nil {\nreturn %s\n}\n", target, expr, ret)
	}
	switch d.src.kind {
	case "":
		if l := p.local(d); direct(l) {
			withErr(factoryName(l) + "(r)")
			return
		}
		withErr(fmt.Sprintf("%s.Make[%s](r)", ctr, d.tstr))
	case "named":
		withErr(fmt.Sprintf("%s.MakeNamed[%s](r, %q)", ctr, d.tstr, d.src.arg))
	case "tagged":
		elem := p.expr(d.typ.(*ast.ArrayType).Elt)
		withErr(fmt.Sprintf("%s.Tagged[%s](r, %q)", ctr, elem, d.src.arg))
	case "config":
		value(fmt.Sprintf("%s.Get[%s](app.Config(), %q)", im.framework(configPath), d.tstr, d.src.arg))
	case "db":
		withErr(fmt.Sprintf("app.DB().Connection(%s)", quoteOpt(d.src.arg)))
	case "cache":
		withErr(fmt.Sprintf("app.Cache().Store(%s)", quoteOpt(d.src.arg)))
	case "disk":
		withErr(fmt.Sprintf("app.Storage().Disk(%s)", quoteOpt(d.src.arg)))
	case "log":
		if d.src.arg == "" {
			value("app.Logger()")
			return
		}
		withErr(fmt.Sprintf("app.LogManager().Channel(%q)", d.src.arg))
	case "resolver":
		value("r")
	}
}

func quoteOpt(s string) string {
	if s == "" {
		return ""
	}
	return strconv.Quote(s)
}

func needsApp(deps []dep) bool {
	for _, d := range deps {
		switch d.src.kind {
		case "config", "db", "cache", "disk", "log":
			return true
		}
	}
	return false
}

func (p *parsed) prelude(w *bytes.Buffer, pr *provider, deps []dep, ret string) {
	if len(deps) == 0 {
		return
	}
	ctr := p.imports.framework(containerPath)
	fmt.Fprintf(w, "r = %s.For[%s](r)\n", ctr, pr.tstr)
	if needsApp(deps) {
		fnd := p.imports.framework(foundationPath)
		fmt.Fprintf(w, "app, err := %s.Make[*%s.App](r)\nif err != nil {\nreturn %s\n}\n", ctr, fnd, ret)
	} else if needsErr(deps) {
		w.WriteString("var err error\n")
	}
}

func needsErr(deps []dep) bool {
	for _, d := range deps {
		switch d.src.kind {
		case "config", "resolver", "http", "ctx":
		case "log":
			if d.src.arg != "" {
				return true
			}
		default:
			return true
		}
	}
	return false
}

func (p *parsed) renderConstructor(w *bytes.Buffer, pr *provider) error {
	ctr := p.imports.framework(containerPath)
	fmt.Fprintf(w, "// %s builds %s with %s.\n", factoryName(pr), pr.tstr, pr.name)
	fmt.Fprintf(w, "func %s(r %s.Resolver) (%s, error) {\n", factoryName(pr), ctr, pr.tstr)
	if needsErr(pr.deps) || needsApp(pr.deps) {
		w.WriteString("var zero " + pr.tstr + "\n")
	}
	p.prelude(w, pr, pr.deps, "zero, err")
	args := make([]string, len(pr.deps))
	for i, d := range pr.deps {
		args[i] = "p" + strconv.Itoa(i)
		p.resolve(w, d, args[i], true, "zero, err")
	}
	call := fmt.Sprintf("%s(%s)", pr.name, strings.Join(args, ", "))
	if pr.returns {
		fmt.Fprintf(w, "return %s\n}\n", call)
	} else {
		fmt.Fprintf(w, "return %s, nil\n}\n", call)
	}
	return nil
}

func (p *parsed) renderStruct(w *bytes.Buffer, pr *provider) error {
	ctr := p.imports.framework(containerPath)
	fmt.Fprintf(w, "// %s builds %s and fills its inject fields.\n", factoryName(pr), pr.tstr)
	fmt.Fprintf(w, "func %s(r %s.Resolver) (*%s, error) {\n", factoryName(pr), ctr, pr.name)
	p.prelude(w, pr, pr.deps, "nil, err")
	fmt.Fprintf(w, "v := &%s{}\n", pr.name)
	for _, d := range pr.deps {
		p.resolve(w, d, "v."+d.name, false, "nil, err")
	}
	w.WriteString("return v, nil\n}\n")
	return nil
}

func (p *parsed) renderHandler(w *bytes.Buffer, pr *provider) error {
	im := p.imports
	h := im.framework(httpPath)
	recv := pr.recv
	if pr.recvPtr {
		recv = "*" + recv
	}
	resolverDeps := false
	for _, d := range pr.deps {
		switch d.src.kind {
		case "http", "ctx", "route", "user", "context":
		default:
			resolverDeps = true
		}
	}
	fmt.Fprintf(w, "// %sHandler returns %s as an %s.Handler whose parameters are\n// injected for every request.\n", pr.name, pr.name, h)
	fmt.Fprintf(w, "func (h %s) %sHandler() %s.Handler {\n", recv, pr.name, h)
	fmt.Fprintf(w, "return func(c *%s.Ctx) error {\n", h)
	if resolverDeps {
		w.WriteString("r, err := diResolver(c.Context())\nif err != nil {\nreturn err\n}\n")
		if needsApp(pr.deps) {
			ctr := im.framework(containerPath)
			fnd := im.framework(foundationPath)
			fmt.Fprintf(w, "app, err := %s.Make[*%s.App](r)\nif err != nil {\nreturn err\n}\n", ctr, fnd)
		}
	}
	errs := ""
	args := make([]string, len(pr.deps))
	for i, d := range pr.deps {
		v := "p" + strconv.Itoa(i)
		args[i] = v
		switch d.src.kind {
		case "http":
			args[i] = "c"
		case "ctx":
			args[i] = "c.Context()"
		case "route":
			errs = im.framework(errorsPath)
			p.routeParam(w, d, v, errs)
		case "user":
			a := im.framework(authPath)
			errs = im.framework(errorsPath)
			guard := ""
			if d.src.arg != "" {
				guard = ", " + strconv.Quote(d.src.arg)
			}
			fmt.Fprintf(w, "%s, ok := %s.UserAs[%s](c%s)\nif !ok {\nreturn %s.HTTP(401, \"Unauthenticated.\")\n}\n", v, a, d.tstr, guard, errs)
		case "context":
			fmt.Fprintf(w, "%s, _ := %s.Value[%s](c.Context(), %q)\n", v, im.framework(ctxdataPath), d.tstr, d.src.arg)
		default:
			p.resolve(w, d, v, true, "err")
		}
	}
	fmt.Fprintf(w, "return h.%s(%s)\n}\n}\n", pr.name, strings.Join(args, ", "))
	return nil
}

func (p *parsed) routeParam(w *bytes.Buffer, d dep, v, errs string) {
	t := d.typ.(*ast.Ident).Name
	get := fmt.Sprintf("c.Param(%q)", d.src.arg)
	if t == "string" {
		fmt.Fprintf(w, "%s := %s\n", v, get)
		return
	}
	sc := p.imports.framework("strconv")
	conv := map[string]string{
		"int":    fmt.Sprintf("%s.Atoi(%s)", sc, get),
		"int64":  fmt.Sprintf("%s.ParseInt(%s, 10, 64)", sc, get),
		"uint64": fmt.Sprintf("%s.ParseUint(%s, 10, 64)", sc, get),
	}[t]
	fmt.Fprintf(w, "%s, perr := %s\nif perr != nil {\nreturn %s.HTTP(404)\n}\n", v, conv, errs)
}

// lookupTag returns the value of key in a struct tag, following the
// conventional `key:"value" key2:"value"` syntax, and whether it is set.
func lookupTag(tag, key string) (string, bool) {
	for tag != "" {
		i := 0
		for i < len(tag) && tag[i] == ' ' {
			i++
		}
		tag = tag[i:]
		if tag == "" {
			break
		}
		i = 0
		for i < len(tag) && tag[i] > ' ' && tag[i] != ':' && tag[i] != '"' && tag[i] != 0x7f {
			i++
		}
		if i == 0 || i+1 >= len(tag) || tag[i] != ':' || tag[i+1] != '"' {
			break
		}
		name := tag[:i]
		tag = tag[i+1:]
		i = 1
		for i < len(tag) && tag[i] != '"' {
			if tag[i] == '\\' {
				i++
			}
			i++
		}
		if i >= len(tag) {
			break
		}
		qvalue := tag[:i+1]
		tag = tag[i+1:]
		if name == key {
			v, err := strconv.Unquote(qvalue)
			if err != nil {
				break
			}
			return v, true
		}
	}
	return "", false
}
