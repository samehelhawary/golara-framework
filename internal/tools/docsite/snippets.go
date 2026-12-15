package main

import (
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Snippet is a ```go block of a page.
//
// The fence's info string after "go" takes space-separated options:
//
//   - ignore: not compiled (an intentional fragment; keep these rare).
//   - group=NAME: compiled in one package with the page's other blocks of
//     the same group, in order, so a later block may use what an earlier
//     one declares.
//   - gen=models: run golara gen models on the package before compiling.
//
// A block that starts with "package" is a whole file. A block of
// top-level declarations is a file of the group's package. Anything else
// is a list of statements, compiled as the body of a function returning
// error. Imports may be left out: they are added from the identifiers
// the block uses (see importTable). Every package also declares the
// variables ctx, app, r, c, t and db (see prelude), which statement blocks
// may use without declaring them.
//
// A page may also hold hidden declarations in an HTML comment:
//
//	<!-- go:prelude
//	func index(c *http.Ctx) error { return nil }
//	-->
//
// They are added to every package of the page, except the ones that
// already declare the same name, so snippets can use handlers and types
// the page does not show.
type Snippet struct {
	Page      string
	Line      int // the fence's line in the page, 1-based
	Code      string
	Ignore    bool
	Group     string
	GenModels bool
}

var fenceRe = regexp.MustCompile("^(\\s*)(```+)\\s*([^`]*)$")

// Snippets returns the ```go blocks of a page.
func Snippets(p *Page) ([]Snippet, error) {
	var out []Snippet
	lines := strings.Split(string(p.Src), "\n")
	for i := 0; i < len(lines); i++ {
		m := fenceRe.FindStringSubmatch(strings.TrimRight(lines[i], "\r"))
		if m == nil {
			continue
		}
		indent, fence, info := m[1], m[2], strings.Fields(m[3])
		start := i
		var body []string
		for i++; i < len(lines); i++ {
			l := strings.TrimRight(lines[i], "\r")
			if strings.TrimSpace(l) == fence {
				break
			}
			body = append(body, strings.TrimPrefix(l, indent))
		}
		if i == len(lines) {
			return nil, fmt.Errorf("%s:%d: unclosed code fence", p.Path, start+1)
		}
		if len(info) == 0 || info[0] != "go" {
			continue
		}
		s := Snippet{Page: p.Path, Line: start + 1, Code: strings.Join(body, "\n") + "\n"}
		for _, opt := range info[1:] {
			switch k, v, _ := strings.Cut(opt, "="); k {
			case "ignore":
				s.Ignore = true
			case "group":
				s.Group = v
			case "gen":
				if v != "models" {
					return nil, fmt.Errorf("%s:%d: unknown gen=%s", p.Path, s.Line, v)
				}
				s.GenModels = true
			default:
				return nil, fmt.Errorf("%s:%d: unknown option %q", p.Path, s.Line, opt)
			}
		}
		out = append(out, s)
	}
	return out, nil
}

// importTable maps the package names snippets use to import paths.
var importTable = map[string]string{
	// The framework.
	"auth": "auth", "gate": "auth/gate", "passwords": "auth/passwords", "bridge": "bridge", "broadcast": "broadcast",
	"bus": "bus", "cache": "cache", "ratelimit": "cache/ratelimit", "concurrency": "concurrency",
	"config": "config", "env": "config/env", "console": "console", "container": "container",
	"crypt": "crypt", "ctxdata": "ctxdata", "database": "database", "migrate": "database/migrate",
	"query": "database/query", "schema": "database/schema", "seed": "database/seed",
	"strata": "database/strata", "factory": "database/strata/factory", "errors": "errors",
	"events": "events", "filesystem": "filesystem", "foundation": "foundation", "hash": "hash",
	"http": "http", "client": "http/client", "middleware": "http/middleware",
	"resource": "http/resource", "image": "image", "katana": "katana", "dynamic": "katana/dynamic",
	"expr": "katana/expr", "log": "log", "mail": "mail",
	"notify": "notify", "pagination": "pagination", "pipeline": "pipeline", "process": "process",
	"queue": "queue", "redis": "redis", "routing": "routing", "schedule": "schedule",
	"session": "session", "support": "support", "arr": "support/arr", "chrono": "support/chrono",
	"collection": "support/collection", "fluent": "support/fluent", "number": "support/number",
	"seq": "support/seq", "str": "support/str", "uri": "support/uri", "gtest": "testing",
	"translation": "translation", "validation": "validation", "rule": "validation/rule",
	"view": "view", "vite": "vite", "maintenance": "foundation/maintenance",
	"messagebag": "support/messagebag", "jsonschema": "jsonschema", "timebox": "support/timebox",
	"inflector": "support/inflector", "omap": "support/omap", "routebind": "database/strata/routebind", "authprovider": "database/strata/authprovider",
	"dbrule": "validation/dbrule", "notifications": "auth/notifications", "htest": "http/httptest",
	"tinker": "console/tinker", "feature": "feature",
	"workflow": "workflow", "workflowtest": "workflow/workflowtest",
}

// stdTable maps the standard library names snippets use to import paths.
var stdTable = map[string]string{
	"context": "context", "fmt": "fmt", "time": "time", "strings": "strings", "os": "os",
	"io": "io", "slog": "log/slog", "stdhttp": "net/http", "testing": "testing", "sql": "database/sql",
	"json": "encoding/json", "strconv": "strconv", "slices": "slices", "maps": "maps",
	"sync": "sync", "filepath": "path/filepath", "bytes": "bytes", "embed": "embed",
	"httptest": "net/http/httptest", "url": "net/url", "signal": "os/signal", "syscall": "syscall",
	"cmp": "cmp", "iter": "iter", "math": "math", "regexp": "regexp", "bufio": "bufio", "sort": "sort",
	"base64": "encoding/base64", "rand": "math/rand/v2", "atomic": "sync/atomic", "exec": "os/exec",
	"driver": "database/sql/driver", "csv": "encoding/csv", "runtime": "runtime",
}

const module = "github.com/samehelhawary/golara-framework"

// importFor returns the import line for a package name a snippet uses.
func importFor(name string) (string, bool) {
	if p, ok := importTable[name]; ok {
		if path.Base(p) != name {
			return name + " " + strconv.Quote(module+"/"+p), true
		}
		return strconv.Quote(module + "/" + p), true
	}
	if p, ok := stdTable[name]; ok {
		if name == "stdhttp" {
			return `stdhttp "net/http"`, true
		}
		return strconv.Quote(p), true
	}
	return "", false
}

// prelude declares what statement blocks may use without declaring it.
const prelude = `
import (
	"context"
	"database/sql"
	"testing"

	"github.com/samehelhawary/golara-framework/foundation"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
)

var (
	ctx context.Context
	app *foundation.App
	r   *routing.Router
	c   *http.Ctx
	t   *testing.T
	db  *sql.DB
)

var _, _, _, _, _, _ = ctx, app, r, c, t, db
`

// File turns a snippet into a Go source file of package pkg; fn names
// the function a statement block becomes.
func (s Snippet) File(pkg string, fn int) ([]byte, error) {
	code := s.Code
	var src string
	switch {
	case strings.HasPrefix(strings.TrimSpace(code), "package "):
		// Keep the code, but put it in pkg.
		i := strings.Index(code, "package ")
		end := strings.IndexByte(code[i:], '\n')
		src = code[:i] + "package " + pkg + code[i+end:]
	case parses("package p\n" + code):
		src = "package " + pkg + "\n\n" + code
	default:
		body := code
		if names := declared(code); len(names) > 0 {
			body += "_ = []any{" + strings.Join(names, ", ") + "}\n"
		}
		src = fmt.Sprintf("package %s\n\nfunc _snippet%d() error {\n%s\nreturn nil\n}\n", pkg, fn, body)
	}
	src, err := addImports(src)
	if err != nil {
		return nil, fmt.Errorf("%s:%d: %w", s.Page, s.Line, err)
	}
	b, err := format.Source([]byte(src))
	if err != nil {
		return nil, fmt.Errorf("%s:%d: %w\n%s", s.Page, s.Line, err, src)
	}
	return b, nil
}

func parses(src string) bool {
	_, err := parser.ParseFile(token.NewFileSet(), "", src, parser.SkipObjectResolution)
	return err == nil
}

// declared returns the names a statement list declares at its top level
// with := or var, so the wrapper can use them.
func declared(code string) []string {
	f, err := parser.ParseFile(token.NewFileSet(), "", "package p\nfunc _() {\n"+code+"\n}", 0)
	if err != nil {
		return nil
	}
	var names []string
	add := func(id *ast.Ident) {
		if id.Name != "_" && !slices.Contains(names, id.Name) {
			names = append(names, id.Name)
		}
	}
	for _, st := range f.Decls[0].(*ast.FuncDecl).Body.List {
		switch st := st.(type) {
		case *ast.AssignStmt:
			if st.Tok == token.DEFINE {
				for _, l := range st.Lhs {
					if id, ok := l.(*ast.Ident); ok {
						add(id)
					}
				}
			}
		case *ast.DeclStmt:
			if gd, ok := st.Decl.(*ast.GenDecl); ok && gd.Tok == token.VAR {
				for _, sp := range gd.Specs {
					for _, id := range sp.(*ast.ValueSpec).Names {
						add(id)
					}
				}
			}
		}
	}
	return names
}

// addImports adds an import for every unresolved package name src uses
// that it does not import.
func addImports(src string) (string, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "", src, parser.ParseComments)
	if err != nil {
		return "", err
	}
	have := map[string]bool{}
	for _, imp := range f.Imports {
		p, _ := strconv.Unquote(imp.Path.Value)
		name := filepath.Base(p)
		if imp.Name != nil {
			name = imp.Name.Name
		}
		have[name] = true
	}
	declaredHere := map[string]bool{}
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			if d.Recv == nil {
				declaredHere[d.Name.Name] = true
			}
		case *ast.GenDecl:
			for _, sp := range d.Specs {
				switch sp := sp.(type) {
				case *ast.TypeSpec:
					declaredHere[sp.Name.Name] = true
				case *ast.ValueSpec:
					for _, n := range sp.Names {
						declaredHere[n.Name] = true
					}
				}
			}
		}
	}
	need := map[string]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if id, ok := sel.X.(*ast.Ident); ok && id.Obj == nil && !have[id.Name] && !declaredHere[id.Name] && !preludeVar[id.Name] {
			if _, ok := importFor(id.Name); ok {
				need[id.Name] = true
			}
		}
		return true
	})
	if len(need) == 0 {
		return src, nil
	}
	var lines []string
	for name := range need {
		imp, _ := importFor(name)
		lines = append(lines, imp)
	}
	slices.Sort(lines)
	block := "import (\n\t" + strings.Join(lines, "\n\t") + "\n)\n"
	at := fset.Position(f.Name.End()).Offset
	return src[:at] + "\n\n" + block + src[at:], nil
}

var preludeVar = map[string]bool{"ctx": true, "app": true, "r": true, "c": true, "t": true, "db": true}

// WritePackages writes every compiled snippet of the site into
// sub-directories of dir, one package per page and group, and returns
// the directories of the packages to run gen models on, and which
// snippet each written file came from.
func (s *Site) WritePackages(dir string) (genModels []string, origin map[string]Snippet, err error) {
	origin = map[string]Snippet{}
	n := 0
	for _, p := range s.sorted() {
		snips, err := Snippets(p)
		if err != nil {
			return nil, nil, err
		}
		pagePrelude := PagePrelude(p)
		written := map[string][]string{} // package dir â†’ its snippet sources
		for _, sn := range snips {
			if sn.Ignore {
				continue
			}
			n++
			pkgDir := pkgName(p.Path, sn.Group, n)
			full := filepath.Join(dir, pkgDir)
			if err := os.MkdirAll(full, 0o755); err != nil {
				return nil, nil, err
			}
			src, err := sn.File(pkgDir, n)
			if err != nil {
				return nil, nil, err
			}
			name := fmt.Sprintf("s%03d.go", n)
			if err := os.WriteFile(filepath.Join(full, name), src, 0o600); err != nil {
				return nil, nil, err
			}
			written[pkgDir] = append(written[pkgDir], string(src))
			origin[filepath.ToSlash(filepath.Join(pkgDir, name))] = sn
			if sn.GenModels && !slices.Contains(genModels, full) {
				genModels = append(genModels, full)
			}
		}
		for pkgDir, srcs := range written {
			pre, err := preludeFile(pkgDir, pagePrelude, srcs)
			if err != nil {
				return nil, nil, fmt.Errorf("%s: go:prelude: %w", p.Path, err)
			}
			if err := os.WriteFile(filepath.Join(dir, pkgDir, "prelude.go"), pre, 0o600); err != nil {
				return nil, nil, err
			}
		}
	}
	return genModels, origin, nil
}

var pagePreludeRe = regexp.MustCompile(`(?s)<!--\s*go:prelude\s*\n(.*?)-->`)

// PagePrelude returns the hidden declarations of a page.
func PagePrelude(p *Page) string {
	var b strings.Builder
	for _, m := range pagePreludeRe.FindAllStringSubmatch(string(p.Src), -1) {
		b.WriteString(m[1])
		b.WriteString("\n")
	}
	return b.String()
}

// preludeFile builds a package's prelude.go: the shared variables, plus
// the page's hidden declarations that the package's snippets do not
// declare themselves.
func preludeFile(pkg, pagePrelude string, srcs []string) ([]byte, error) {
	taken := map[string]bool{}
	for _, src := range srcs {
		f, err := parser.ParseFile(token.NewFileSet(), "", src, parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		for name := range topLevel(f) {
			taken[name] = true
		}
	}
	var extra strings.Builder
	if pagePrelude != "" {
		fset := token.NewFileSet()
		src := "package p\n" + pagePrelude
		f, err := parser.ParseFile(fset, "", src, parser.ParseComments)
		if err != nil {
			return nil, err
		}
		for _, d := range f.Decls {
			keep := true
			for name := range declNames(d) {
				if taken[name] {
					keep = false
				}
			}
			if keep {
				extra.WriteString(src[fset.Position(d.Pos()).Offset:fset.Position(d.End()).Offset])
				extra.WriteString("\n\n")
			}
		}
	}
	code := "package " + pkg + "\n" + prelude + "\n" + extra.String()
	code, err := addImports(code)
	if err != nil {
		return nil, err
	}
	return format.Source([]byte(code))
}

// topLevel returns the names a file declares at package level.
func topLevel(f *ast.File) map[string]bool {
	names := map[string]bool{}
	for _, d := range f.Decls {
		for n := range declNames(d) {
			names[n] = true
		}
	}
	return names
}

func declNames(d ast.Decl) map[string]bool {
	names := map[string]bool{}
	switch d := d.(type) {
	case *ast.FuncDecl:
		if d.Recv == nil {
			names[d.Name.Name] = true
		} else {
			// A method: keyed by receiver type and name.
			names[recvName(d)+"."+d.Name.Name] = true
		}
	case *ast.GenDecl:
		for _, sp := range d.Specs {
			switch sp := sp.(type) {
			case *ast.TypeSpec:
				names[sp.Name.Name] = true
			case *ast.ValueSpec:
				for _, id := range sp.Names {
					names[id.Name] = true
				}
			}
		}
	}
	return names
}

func recvName(d *ast.FuncDecl) string {
	t := d.Recv.List[0].Type
	if st, ok := t.(*ast.StarExpr); ok {
		t = st.X
	}
	if id, ok := t.(*ast.Ident); ok {
		return id.Name
	}
	return ""
}

var nonIdent = regexp.MustCompile(`[^a-z0-9]+`)

// pkgName names a snippet's package: one per page and group, or one per
// ungrouped block.
func pkgName(page, group string, n int) string {
	base := nonIdent.ReplaceAllString(strings.ToLower(strings.TrimSuffix(page, ".md")), "_")
	if group != "" {
		return "p_" + base + "_" + nonIdent.ReplaceAllString(strings.ToLower(group), "_")
	}
	return fmt.Sprintf("p_%s_%d", base, n)
}

// prettyOrigin rewrites file:line references in out to the page lines
// the files came from.
func prettyOrigin(out []byte, origin map[string]Snippet) []byte {
	re := regexp.MustCompile(`([\w./\\-]*(p_[a-z0-9_]+[/\\]s\d{3}\.go)):(\d+)(:\d+)?`)
	return re.ReplaceAllFunc(out, func(m []byte) []byte {
		sm := re.FindSubmatch(m)
		key := filepath.ToSlash(string(sm[2]))
		sn, ok := origin[key]
		if !ok {
			return m
		}
		return fmt.Appendf(nil, "%s (snippet at %s:%d) %s:%s", m, sn.Page, sn.Line, filepath.Base(key), sm[3])
	})
}
